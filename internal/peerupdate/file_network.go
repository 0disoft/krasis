package peerupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/0disoft/krasis/internal/peerupdate/filetransfer"
)

const (
	deviceFileControlPath = "/v1/device-file"
	fileBatchControlPath  = "/v3/device-file"
	fileBatchFrameLimit   = 256 << 10
	deviceFileDataPath    = "/v1/device-file/data"
	deviceFileFrameLimit  = 4096
	deviceFileIDHeader    = "X-Krasis-File-ID"
)

type deviceFileRoute struct {
	minimumGeneration         int
	control, resumable, batch bool
}

func deviceFileRouteForPath(path string) deviceFileRoute {
	switch path {
	case deviceFileControlPath:
		return deviceFileRoute{minimumGeneration: FileTransferGeneration, control: true}
	case deviceFileDataPath:
		return deviceFileRoute{minimumGeneration: FileTransferGeneration}
	case fileResumeControlPath:
		return deviceFileRoute{minimumGeneration: FileResumeGeneration, control: true, resumable: true}
	case fileResumeDataPath:
		return deviceFileRoute{minimumGeneration: FileResumeGeneration, resumable: true}
	case fileBatchControlPath:
		return deviceFileRoute{minimumGeneration: FileBatchGeneration, control: true, resumable: true, batch: true}
	default:
		return deviceFileRoute{}
	}
}

type fileReceipt struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Offset *int64 `json:"offset,omitempty"`
}

func fileReceiptStateAllowed(state string, resumable bool) bool {
	return (state == fileAccepted || terminalFileState(state)) && (resumable || state != fileCanceled)
}

type fileFrame struct {
	Offer        *FileOffer        `json:"offer,omitempty"`
	Receipt      *fileReceipt      `json:"receipt,omitempty"`
	Batch        *fileBatchOffer   `json:"batch,omitempty"`
	BatchFile    string            `json:"batchFile,omitempty"`
	BatchReceipt *fileBatchReceipt `json:"batchReceipt,omitempty"`
	batchMode    bool
}

func readFileFrame(body io.Reader) (fileFrame, error) {
	return readFileFrameMode(body, false)
}

func readFileFrameMode(body io.Reader, resumable bool) (fileFrame, error) {
	return readFileFrameWire(body, resumable, false)
}

func readFileFrameWire(body io.Reader, resumable, batch bool) (fileFrame, error) {
	var frame *fileFrame
	limit := int64(deviceFileFrameLimit)
	if batch {
		limit = fileBatchFrameLimit
	}
	lr := &io.LimitedReader{R: body, N: limit + 1}
	d := json.NewDecoder(lr)
	d.DisallowUnknownFields()
	if err := d.Decode(&frame); err != nil || frame == nil || d.Decode(new(any)) != io.EOF || lr.N == 0 {
		return fileFrame{}, ErrDenied
	}
	if frame.Offer != nil && (!frame.Offer.valid() || frame.Offer.Folder != "" && frame.BatchFile == "" || frame.Offer.extended() && !resumable) {
		return fileFrame{}, ErrDenied
	}
	if receipt := frame.Receipt; receipt != nil {
		if !validID(receipt.ID, 32) || ((receipt.Offset != nil) != (resumable && receipt.State == fileAccepted)) ||
			(receipt.Offset != nil && (*receipt.Offset < 0 || *receipt.Offset > MaxDeviceFileBytes)) {
			return fileFrame{}, ErrDenied
		}
		if !fileReceiptStateAllowed(receipt.State, resumable) {
			return fileFrame{}, ErrDenied
		}
	}
	if !batch && (frame.Batch != nil || frame.BatchFile != "" || frame.BatchReceipt != nil) {
		return fileFrame{}, ErrDenied
	}
	if frame.Batch != nil && !frame.Batch.fileManifest.valid() ||
		frame.BatchFile != "" && (!validID(frame.BatchFile, 32) || frame.Offer == nil) {
		return fileFrame{}, ErrDenied
	}
	if r := frame.BatchReceipt; r != nil {
		if !validID(r.ID, 32) {
			return fileFrame{}, ErrDenied
		}
		switch r.State {
		case fileWaiting, fileAccepted, fileDeclined, fileExpired, fileDone:
		default:
			return fileFrame{}, ErrDenied
		}
	}
	return *frame, nil
}

func (f *deviceFiles) updateFromPeer(peer string, received fileFrame) {
	f.updateFromPeerMode(peer, received, false)
}

func (f *deviceFiles) updateFromPeerMode(peer string, received fileFrame, resumable bool) {
	f.updateFromPeerWire(peer, received, resumable, false, nil)
}

func (f *deviceFiles) updateFromPeerWire(peer string, received fileFrame, resumable, batch bool, authorized func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.maintenance.Load() {
		return
	}
	now := time.Now()
	if j, r := f.out, received.Receipt; j != nil && r != nil && j.Peer == peer && j.ID == r.ID && j.active() && j.resumable == resumable {
		switch r.State {
		case fileAccepted:
			if resumable {
				if r.Offset != nil && filetransfer.VerifiedOffset(*r.Offset, j.Bytes, fileChunkSize) {
					j.observeFileControl(now)
					if *r.Offset > j.offset {
						j.resuming = false
					}
					j.offset = *r.Offset
					j.State = fileSending
				}
			} else if j.State == fileWaiting {
				j.State = fileAccepted
			}
		case fileDone:
			if resumable || j.State == fileSending {
				j.offset = j.Bytes
				f.finishOutgoing(j, fileDone)
			}
		default:
			if terminalFileState(r.State) {
				f.finishOutgoing(j, r.State)
			}
		}
	}
	if batch {
		f.observeBatchLocked(peer, received)
		if received.BatchFile != "" {
			f.acceptBatchFileLocked(peer, received.BatchFile, *received.Offer, authorized)
			return
		}
	}
	j := f.in[peer]
	if received.Offer == nil {
		if j != nil && j.resumable == resumable &&
			(j.State == fileWaiting || j.State == fileAccepted || resumable && j.State == fileReading) {
			f.finishIncoming(j, fileCanceled)
		}
		return
	}
	offer := *received.Offer
	if j != nil && j.ID == offer.ID {
		if j.resumable && resumable && j.acceptedReceive() {
			j.observeFileControl(now)
		}
		return // Consent and terminal results belong to the original metadata.
	}
	if j != nil && j.active() {
		if j.resumable != resumable {
			return
		}
		// A resumable receive remains in READING between chunk requests.
		// Only protect a read currently committing data.
		if j.State == fileReading && (!j.resumable || f.receivingChunk) {
			return
		}
	}
	f.prune()
	if resumable && f.rememberFileReceiptLocked(peer, offer) {
		return
	}
	if j != nil && j.active() {
		f.finishIncoming(j, fileCanceled)
	}
	if len(f.in) < maxIncomingFileOffers || f.in[peer] != nil {
		f.setIncoming(peer, f.newJob(peer, fileWaiting, offer, true, resumable, time.Time{}))
	}
}

func (f *deviceFiles) setIncoming(peer string, job *fileJob) {
	if f.in == nil {
		f.in = make(map[string]*fileJob)
	}
	f.in[peer] = job
}

func (f *deviceFiles) rememberFileReceiptLocked(peer string, offer FileOffer) bool {
	result := f.historyReceipt(peer, offer.ID)
	if result == nil {
		return false
	}
	// Keep the receipt for the next poll even when this PC is the connector.
	j := f.in[peer]
	if j == nil && len(f.in) < maxIncomingFileOffers || j != nil && j.ID != offer.ID && !j.active() {
		f.setIncoming(peer, &fileJob{
			FileTransferJob: FileTransferJob{ID: offer.ID, Peer: peer, Name: offer.Name, Bytes: offer.Bytes, State: result.State},
			resumable:       true, until: time.Now().Add(fileOfferLifetime),
		})
	}
	return true
}

func (f *deviceFiles) historyReceipt(peer, id string) *fileReceipt {
	for _, item := range f.history.items {
		if item.Peer == peer && item.ID == id {
			return &fileReceipt{ID: id, State: item.State}
		}
	}
	return nil
}

func (f *deviceFiles) frame(peer string) fileFrame {
	return f.frameMode(peer, false, "")
}

func (f *deviceFiles) frameMode(peer string, resumable bool, offeredID string) fileFrame {
	return f.fileFrameWire(peer, resumable, false, offeredID, "")
}

func (f *deviceFiles) fileFrameWire(peer string, resumable, batch bool, offeredID, batchID string) (result fileFrame) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prune()
	if batch {
		result.batchMode = true
		defer f.batchFrameLocked(peer, &result, batchID)
	}
	if j := f.out; j != nil && j.Peer == peer && j.active() && j.resumable == resumable {
		offer := j.offer
		result.Offer = &offer
	}
	if resumable && offeredID != "" {
		result.Receipt = f.historyReceipt(peer, offeredID)
		if result.Receipt != nil {
			return result
		}
	}
	if j := f.in[peer]; j != nil && j.resumable == resumable {
		switch j.State {
		case fileAccepted, fileReading:
			if resumable {
				offset := j.offset
				result.Receipt = &fileReceipt{ID: j.ID, State: fileAccepted, Offset: &offset}
			} else if j.State == fileAccepted {
				result.Receipt = &fileReceipt{ID: j.ID, State: j.State}
			}
		default:
			if fileReceiptStateAllowed(j.State, resumable) {
				result.Receipt = &fileReceipt{ID: j.ID, State: j.State}
			}
		}
	}
	return result
}

func (m *Manager) deviceFileHTTP(w http.ResponseWriter, r *http.Request, peer string, authorized func() bool) {
	authorized = m.DataAuthorization(peer, "device-files", true, authorized)
	if !authorized() {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	f := &m.files
	route := deviceFileRouteForPath(r.URL.Path)
	if route.minimumGeneration == 0 || m.generation < route.minimumGeneration {
		http.NotFound(w, r)
		return
	}
	if route.batch && !m.InspectWorkspace(peer, time.Now()).Capabilities.DeviceFileBatch {
		http.NotFound(w, r)
		return
	}
	if route.control {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		frame, err := readFileFrameWire(r.Body, route.resumable, route.batch)
		if err != nil || !authorized() || frame.extended() && (!route.batch || !m.LargeFiles(peer)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.updateFromPeerWire(peer, frame, route.resumable, route.batch, authorized)
		if route.resumable && (frame.Offer != nil || frame.Receipt != nil || r.Header.Get(filePacingHeader) == filePacingFast) && m.yieldFiles() {
			w.Header().Set(filePacingHeader, filePacingYield)
		} else if route.resumable && r.Header.Get(filePacingHeader) == filePacingFast && m.canAccelerateFiles(peer) {
			w.Header().Set(filePacingHeader, filePacingFast)
			if r.Header.Get(fileBoostHeader) == "1" && m.LargeFiles(peer) {
				w.Header().Set(fileBoostHeader, "1")
			}
		}
		var offeredID string
		if frame.Offer != nil {
			offeredID = frame.Offer.ID
		}
		w.Header().Set("Content-Type", "application/json")
		var batchID string
		if frame.Batch != nil {
			batchID = frame.Batch.ID
		}
		reply := f.fileFrameWire(peer, route.resumable, route.batch, offeredID, batchID)
		if reply.extended() && (!route.batch || !m.LargeFiles(peer)) {
			w.WriteHeader(http.StatusConflict)
			return
		}
		_ = json.NewEncoder(w).Encode(reply)
		return
	}
	id := r.Header.Get(deviceFileIDHeader)
	if !validID(id, 32) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if route.resumable {
		m.resumeFileHTTP(w, r, peer, id, authorized)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if !authorized() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		reader, size, ok := f.beginFileSend(peer, id)
		if !ok {
			w.WriteHeader(http.StatusConflict)
			return
		}
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, &fileContextReader{Context: r.Context(), Reader: reader, authorized: authorized})
	case http.MethodPost:
		if r.Header.Get("Content-Type") != "application/octet-stream" ||
			r.ContentLength < 0 || r.ContentLength > LegacyFileBytes {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		j, dir := f.beginFileReceive(peer, id)
		if j == nil {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if !f.receiveFile(r.Context(), j, dir, r.Body, r.ContentLength, authorized) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *Manager) runDeviceFileControl(ctx context.Context, client, chunkClient *http.Client, address, peer string, authorized func() bool) {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	var pacing filePacing
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			delay := time.Second
			caps := m.InspectWorkspace(peer, time.Now()).Capabilities
			if caps.DeviceFiles && authorized() {
				support := m.fileSupport(caps)
				resumable, batch := support.resume, support.batch
				frame := m.files.fileFrameWire(peer, resumable, batch, "", "")
				if resumable && (frame.Offer != nil || frame.Receipt != nil && frame.Receipt.Offset != nil) {
					delay = fileControlInterval
				}
				if m.pollDeviceFiles(ctx, client, chunkClient, "https://"+address, peer, frame, resumable, &pacing, authorized) {
					delay = fileFastControlInterval
				}
				if (support.large || resumable && pacing.quality.degraded) && delay < time.Second {
					delay = pacing.interval(delay)
				}
			} else {
				pacing.missed()
			}
			timer.Reset(delay)
		}
	}
}

func (m *Manager) pollDeviceFiles(ctx context.Context, client, chunkClient *http.Client, origin, peer string, frame fileFrame, resumable bool, pacing *filePacing, authorized func() bool) bool {
	authorized = m.DataAuthorization(peer, "device-files", true, authorized)
	if !authorized() {
		return false
	}
	f := &m.files
	path := deviceFileControlPath
	if resumable {
		path = fileResumeControlPath
	}
	if frame.batchMode {
		path = fileBatchControlPath
	}
	if frame.extended() && (!frame.batchMode || !m.LargeFiles(peer)) {
		return pacing.missed()
	}
	started := time.Now()
	if resumable && f.fileLinkWaiting(peer, started) {
		pacing.missed()
	}
	canAccelerate := resumable && (frame.Offer != nil || frame.Receipt != nil && frame.Receipt.Offset != nil) && m.canAccelerateFiles(peer)
	control, stop := context.WithTimeout(ctx, 4*time.Second)
	data, _ := json.Marshal(frame)
	req, err := http.NewRequestWithContext(control, http.MethodPost, origin+path, bytes.NewReader(data))
	if err != nil {
		stop()
		return pacing.missed()
	}
	req.Header.Set("Content-Type", "application/json")
	if canAccelerate {
		req.Header.Set(filePacingHeader, filePacingFast)
		if m.LargeFiles(peer) {
			req.Header.Set(fileBoostHeader, "1")
		}
	}
	response, err := client.Do(req)
	if err != nil {
		stop()
		if resumable && ctx.Err() == nil {
			f.fileLinkFailed(peer, "")
		}
		return pacing.missed()
	}
	remote, err := readFileFrameWire(response.Body, resumable, frame.batchMode)
	response.Body.Close()
	stop()
	if response.StatusCode != http.StatusOK || err != nil || !authorized() || remote.extended() && (!frame.batchMode || !m.LargeFiles(peer)) {
		return pacing.missed()
	}
	f.updateFromPeerWire(peer, remote, resumable, frame.batchMode, authorized)
	if resumable {
		idle := canAccelerate && response.Header.Get(filePacingHeader) == filePacingFast && m.canAccelerateFiles(peer)
		pressure := m.yieldFiles() || response.Header.Get(filePacingHeader) == filePacingYield
		now := time.Now()
		wasDegraded := pacing.quality.degraded
		fast := pacing.decide(idle, pressure, now.Sub(started), now, m.LargeFiles(peer), response.Header.Get(fileBoostHeader) == "1", frame.Receipt, remote.Receipt)
		// Leave one control round free for input on the first sign of
		// heartbeat pressure. Keep polling and allow slower progress thereafter.
		if pressure && !wasDegraded {
			return false
		}
		m.scheduleResumeChunks(ctx, chunkClient, origin, peer, frame.Receipt, remote.Receipt, fast, pacing.boosted, authorized)
		return fast && (frame.Receipt != nil && frame.Receipt.Offset != nil || remote.Receipt != nil && remote.Receipt.Offset != nil)
	}
	pacing.missed()
	if r := frame.Receipt; r != nil && r.State == fileAccepted {
		m.pullDeviceFile(ctx, client, origin, peer, r.ID, authorized)
	}
	if r := remote.Receipt; r != nil && r.State == fileAccepted && authorized() {
		m.pushDeviceFile(ctx, client, origin, peer, r.ID, authorized)
	}
	return false
}

func (m *Manager) pushDeviceFile(ctx context.Context, client *http.Client, origin, peer, id string, authorized func() bool) {
	reader, size, ok := m.files.beginFileSend(peer, id)
	if !ok {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+deviceFileDataPath, &fileContextReader{Context: ctx, Reader: reader, authorized: authorized})
	if err != nil {
		return
	}
	req.ContentLength = size
	if size == 0 {
		req.Body = http.NoBody
	}
	req.Header.Set(deviceFileIDHeader, id)
	req.Header.Set("Content-Type", "application/octet-stream")
	// Even a successful upload waits for the receiver's job receipt.
	response, err := client.Do(req)
	if err == nil {
		response.Body.Close()
	}
}

func (m *Manager) pullDeviceFile(ctx context.Context, client *http.Client, origin, peer, id string, authorized func() bool) {
	j, dir := m.files.beginFileReceive(peer, id)
	if j == nil {
		return
	}
	dataCtx, stop := context.WithTimeout(ctx, 80*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(dataCtx, http.MethodGet, origin+deviceFileDataPath, nil)
	if err == nil {
		req.Header.Set(deviceFileIDHeader, id)
	}
	var response *http.Response
	if err == nil {
		response, err = client.Do(req)
	}
	if err != nil || response.StatusCode != http.StatusOK {
		if response != nil {
			response.Body.Close()
		}
		// No body was accepted. Use the same cleanup as an invalid upload.
		m.files.receiveFile(dataCtx, j, dir, nil, -1, authorized)
		return
	}
	defer response.Body.Close()
	m.files.receiveFile(dataCtx, j, dir, response.Body, response.ContentLength, authorized)
}
