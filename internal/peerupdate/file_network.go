package peerupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"
)

const (
	deviceFileControlPath = "/v1/device-file"
	deviceFileDataPath    = "/v1/device-file/data"
	deviceFileFrameLimit  = 4096
	deviceFileIDHeader    = "X-Krasis-File-ID"
)

type fileReceipt struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

type fileFrame struct {
	Offer   *FileOffer   `json:"offer,omitempty"`
	Receipt *fileReceipt `json:"receipt,omitempty"`
}

func readFileFrame(body io.Reader) (fileFrame, error) {
	var frame *fileFrame
	lr := &io.LimitedReader{R: body, N: deviceFileFrameLimit + 1}
	d := json.NewDecoder(lr)
	d.DisallowUnknownFields()
	if err := d.Decode(&frame); err != nil || frame == nil || d.Decode(new(any)) != io.EOF || lr.N == 0 {
		return fileFrame{}, ErrDenied
	}
	if frame.Offer != nil && !frame.Offer.valid() {
		return fileFrame{}, ErrDenied
	}
	if receipt := frame.Receipt; receipt != nil {
		if !validID(receipt.ID, 32) {
			return fileFrame{}, ErrDenied
		}
		switch receipt.State {
		case fileAccepted, fileDone, fileDeclined, fileFailed, fileExpired:
		default:
			return fileFrame{}, ErrDenied
		}
	}
	return *frame, nil
}

func (f *deviceFiles) updateFromPeer(peer string, received fileFrame) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	if j, r := f.out, received.Receipt; j != nil && r != nil && j.Peer == peer && j.ID == r.ID && j.active() {
		switch r.State {
		case fileAccepted:
			if j.State == fileWaiting {
				j.State = fileAccepted
			}
		case fileDone:
			if j.State == fileSending {
				j.finish(fileDone)
			}
		case fileDeclined, fileFailed, fileExpired:
			j.finish(r.State)
		}
	}
	j := f.in[peer]
	if received.Offer == nil {
		if j != nil && (j.State == fileWaiting || j.State == fileAccepted) {
			f.finishIncoming(j, fileCanceled)
		}
		return
	}
	offer := *received.Offer
	if j != nil && j.ID == offer.ID {
		return // Consent and terminal results belong to the original metadata.
	}
	if j != nil && j.State == fileReading {
		return
	}
	if j != nil && j.active() {
		f.finishIncoming(j, fileCanceled)
	}
	f.prune()
	if f.in == nil {
		f.in = make(map[string]*fileJob)
	}
	if len(f.in) < maxIncomingFileOffers || f.in[peer] != nil {
		f.in[peer] = f.newJob(peer, fileWaiting, offer, true)
	}
}

func (f *deviceFiles) frame(peer string) fileFrame {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prune()
	var result fileFrame
	if j := f.out; j != nil && j.Peer == peer && j.active() {
		offer := j.offer
		result.Offer = &offer
	}
	if j := f.in[peer]; j != nil {
		switch j.State {
		case fileAccepted, fileDone, fileDeclined, fileFailed, fileExpired:
			result.Receipt = &fileReceipt{ID: j.ID, State: j.State}
		}
	}
	return result
}

func (m *Manager) deviceFileHTTP(w http.ResponseWriter, r *http.Request, peer string, authorized func() bool) {
	f := &m.files
	if m.generation < FileTransferGeneration {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == deviceFileControlPath {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		frame, err := readFileFrame(r.Body)
		if err != nil || !authorized() {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.updateFromPeer(peer, frame)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(f.frame(peer))
		return
	}
	id := r.Header.Get(deviceFileIDHeader)
	if !validID(id, 32) {
		w.WriteHeader(http.StatusBadRequest)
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
			r.ContentLength < 0 || r.ContentLength > MaxDeviceFileBytes {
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

func (m *Manager) runDeviceFileControl(ctx context.Context, client *http.Client, address, peer string, authorized func() bool) {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if authorized() && m.InspectWorkspace(peer, time.Now()).Capabilities.DeviceFiles {
				m.pollDeviceFiles(ctx, client, "https://"+address, peer, authorized)
			}
		}
	}
}

func (m *Manager) pollDeviceFiles(ctx context.Context, client *http.Client, origin, peer string, authorized func() bool) {
	f := &m.files
	frame := f.frame(peer)
	control, stop := context.WithTimeout(ctx, 4*time.Second)
	data, _ := json.Marshal(frame)
	req, err := http.NewRequestWithContext(control, http.MethodPost, origin+deviceFileControlPath, bytes.NewReader(data))
	if err != nil {
		stop()
		return
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		stop()
		return
	}
	remote, err := readFileFrame(response.Body)
	response.Body.Close()
	stop()
	if response.StatusCode != http.StatusOK || err != nil || !authorized() {
		return
	}
	f.updateFromPeer(peer, remote)
	if r := frame.Receipt; r != nil && r.State == fileAccepted {
		m.pullDeviceFile(ctx, client, origin, peer, r.ID, authorized)
	}
	if r := remote.Receipt; r != nil && r.State == fileAccepted && authorized() {
		m.pushDeviceFile(ctx, client, origin, peer, r.ID, authorized)
	}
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
