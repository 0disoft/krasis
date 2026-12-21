package peerupdate

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/0disoft/krasis/internal/clipboardshelf/payload"
)

const ShelfGeneration = 627
const shelfPath = "/v1/shelf-item"
const shelfHeader = "X-Krasis-Shelf-ID"
const shelfTTL = 2 * time.Minute

type ShelfOffer struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Size int    `json:"size"`
}
type ShelfPending struct {
	Peer string `json:"peer"`
	ShelfOffer
}

func (o ShelfOffer) valid() bool {
	return validID(o.ID, 32) && o.Size > 0 && (o.Kind == "text" && o.Size <= payload.MaxTextBytes || o.Kind == "png" && o.Size <= payload.MaxPNGBytes)
}
func (o ShelfOffer) check(data []byte) bool {
	if !o.valid() || len(data) != o.Size {
		return false
	}
	if o.Kind == "text" {
		return payload.ValidText(string(data))
	}
	return payload.ValidPNG(data)
}

type shelfSend struct {
	scope   string
	sending bool // Protected by Manager.mu across management connections.
	ShelfPending
	data  []byte
	timer *time.Timer
	until time.Time
}
type shelfRequest struct {
	scope string
	ShelfPending
	done chan []byte
}
type shelfState struct {
	send      *shelfSend
	request   *shelfRequest
	dismissed map[string]string
}

func (m *Manager) shelfInfoLocked(peer string, info *PeerInfo) {
	if m.generation < ShelfGeneration || m.peers[peer].info.Generation < ShelfGeneration {
		return
	}
	if s := m.shelf.send; s != nil && s.Peer == peer && time.Now().Before(s.until) {
		offer := s.ShelfOffer
		info.Shelf = &offer
	}
	if r := m.shelf.request; r != nil && r.Peer == peer {
		info.ShelfWant = r.ID
	}
}

func (m *Manager) clearShelfLocked(s *shelfSend) {
	if m.shelf.send == s && s != nil {
		s.timer.Stop()
		m.shelf.send = nil
	}
}

// QueueShelf takes ownership of one validated snapshot. It never changes
// continuous clipboard consent or the local clipboard selection.
func (m *Manager) QueueShelf(peer, kind string, data []byte) bool {
	offer := ShelfOffer{randomID(), kind, len(data)}
	if !validID(peer, 64) || !offer.check(data) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.generation < ShelfGeneration || m.peers[peer].info.Generation < ShelfGeneration || !m.peers.workspace(peer, time.Now()).Online {
		return false
	}
	scope := m.dataScope(peer, kind, true)
	if scope == "" {
		return false
	}
	s := &shelfSend{scope: scope, ShelfPending: ShelfPending{peer, offer}, data: data, until: time.Now().Add(shelfTTL)}
	m.clearShelfLocked(m.shelf.send)
	m.shelf.send = s
	s.timer = time.AfterFunc(shelfTTL, func() { m.mu.Lock(); defer m.mu.Unlock(); m.clearShelfLocked(s) })
	return true
}

func (m *Manager) pendingShelfLocked(peer string) *ShelfOffer {
	v := m.peers[peer]
	if m.closed || m.generation < ShelfGeneration || v.info.Generation < ShelfGeneration || v.info.Shelf == nil || !v.info.Shelf.valid() || m.shelf.dismissed[peer] == v.info.Shelf.ID || !m.peers.workspace(peer, time.Now()).Online {
		return nil
	}
	return v.info.Shelf
}
func (m *Manager) ShelfOffers() []ShelfPending {
	m.mu.Lock()
	defer m.mu.Unlock()
	var results []ShelfPending
	for peer := range m.peers {
		if o := m.pendingShelfLocked(peer); o != nil {
			results = append(results, ShelfPending{peer, *o})
		}
	}
	return results
}
func (m *Manager) DecideShelf(ctx context.Context, peer, id string, accept bool) (ClipboardValue, bool) {
	m.mu.Lock()
	offer := m.pendingShelfLocked(peer)
	if ctx.Err() != nil || offer == nil || offer.ID != id || m.shelf.request != nil {
		m.mu.Unlock()
		return ClipboardValue{}, false
	}
	if m.shelf.dismissed == nil {
		m.shelf.dismissed = map[string]string{}
	}
	if !accept {
		m.shelf.dismissed[peer] = id
		m.mu.Unlock()
		return ClipboardValue{}, true
	}
	scope := m.dataScope(peer, offer.Kind, false)
	if scope == "" {
		m.mu.Unlock()
		return ClipboardValue{}, false
	}
	r := &shelfRequest{scope: scope, ShelfPending: ShelfPending{peer, *offer}, done: make(chan []byte, 1)}
	m.shelf.request = r
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.shelf.request = nil; m.mu.Unlock() }()
	select {
	case <-ctx.Done():
		return ClipboardValue{}, false
	case data := <-r.done:
		if len(data) == 0 || ctx.Err() != nil || scope != m.dataScope(peer, r.Kind, false) {
			return ClipboardValue{}, false
		}
		if r.Kind == "text" {
			return ClipboardValue{Text: string(data)}, true
		}
		return ClipboardValue{Format: "png", Data: data}, true
	}
}

func (m *Manager) receiveShelf(peer, id string, body io.Reader, size int64, authorized func() bool) bool {
	m.mu.Lock()
	r := m.shelf.request
	m.mu.Unlock()
	if r == nil || r.Peer != peer || r.ID != id || int64(r.Size) != size || r.scope != m.dataScope(peer, r.Kind, false) {
		return false
	}
	authorized = m.DataAuthorization(peer, r.Kind, false, authorized)
	if !authorized() {
		return false
	}
	data, err := readClipboardBody(body, r.Size)
	if err != nil || !r.check(data) || !authorized() {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.shelf.request != r || m.shelf.dismissed[peer] == id {
		return false
	}
	m.shelf.dismissed[peer] = id
	r.done <- data
	return true
}

// Release the claim on every exit. An interrupted response may retry only
// while the original offer is still current and within its original lifetime.
func (m *Manager) finishShelfSend(s *shelfSend, sent bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.sending = false
	if sent {
		m.clearShelfLocked(s)
	}
}

func (m *Manager) shelfHTTP(w http.ResponseWriter, r *http.Request, peer string, authorized func() bool) {
	id := r.Header.Get(shelfHeader)
	if r.Method == http.MethodPost && r.Header.Get("Content-Type") == "application/octet-stream" && m.receiveShelf(peer, id, r.Body, r.ContentLength, authorized) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodGet && r.ContentLength == 0 {
		m.mu.Lock()
		s := m.shelf.send
		if s != nil && !s.sending && s.Peer == peer && s.ID == id && time.Now().Before(s.until) && !m.closed {
			s.sending = true
			m.mu.Unlock()
			sent := false
			defer func() { m.finishShelfSend(s, sent) }()
			if authorized() && s.scope == m.dataScope(peer, s.Kind, true) {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Length", strconv.Itoa(s.Size))
				n, err := w.Write(s.data)
				sent = err == nil && n == s.Size
				return
			}
		} else {
			m.mu.Unlock()
		}
	}
	w.WriteHeader(http.StatusForbidden)
}

// Only a matching local acceptance or a request for our selected item starts
// a transfer. The connector never polls a payload endpoint while idle.
func (m *Manager) exchangeShelf(ctx context.Context, client *http.Client, address, peer string, authorized func() bool) {
	m.mu.Lock()
	r, s := m.shelf.request, m.shelf.send
	if r != nil && r.Peer != peer {
		r = nil
	}
	if r != nil || s == nil || s.sending || s.Peer != peer || m.peers[peer].info.ShelfWant != s.ID || !time.Now().Before(s.until) {
		s = nil
	} else {
		s.sending = true
	}
	m.mu.Unlock()
	sent := false
	if s != nil {
		defer func() { m.finishShelfSend(s, sent) }()
	}
	if r != nil {
		if r.scope != m.dataScope(peer, r.Kind, false) {
			return
		}
		authorized = m.DataAuthorization(peer, r.Kind, false, authorized)
	} else if s != nil {
		if s.scope != m.dataScope(peer, s.Kind, true) {
			return
		}
		authorized = m.DataAuthorization(peer, s.Kind, true, authorized)
	}
	if r == nil && s == nil || !authorized() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	method, id := http.MethodGet, ""
	var body io.Reader
	if r != nil {
		id = r.ID
	} else {
		id = s.ID
		method = http.MethodPost
		body = bytes.NewReader(s.data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+address+shelfPath, body)
	if err != nil {
		return
	}
	req.Header.Set(shelfHeader, id)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if !authorized() {
		return
	}
	if r != nil {
		if resp.StatusCode == http.StatusOK && resp.Header.Get("Content-Type") == "application/octet-stream" {
			m.receiveShelf(peer, id, resp.Body, resp.ContentLength, authorized)
		}
	} else {
		sent = resp.StatusCode == http.StatusNoContent
	}
}
