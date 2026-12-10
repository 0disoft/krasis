package peerupdate

import (
	"context"
	"net/http"
)

const (
	peerRequestIDHeader = "X-Krasis-Request-ID"
	peerResultHeader    = "X-Krasis-Result"
)

// The two request endpoints share a wire exchange and own their state separately.
type peerRequestExchange struct {
	offer       func(*Manager, string) string
	accept      func(*Manager, string, string, func() bool) string
	validResult func(string) bool
	finish      func(*Manager, string, string, string)
}

func (x peerRequestExchange) serve(m *Manager, w http.ResponseWriter, r *http.Request, peer string, authorized func() bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodPut {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.ContentLength != 0 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodGet {
		id := x.offer(m, peer)
		if id == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set(peerRequestIDHeader, id)
		w.WriteHeader(http.StatusOK)
		return
	}
	id := r.Header.Get(peerRequestIDHeader)
	if !validID(id, 32) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodPost {
		w.Header().Set(peerResultHeader, x.accept(m, peer, id, authorized))
	} else {
		code := r.Header.Get(peerResultHeader)
		if !x.validResult(code) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		x.finish(m, peer, id, code)
	}
	w.WriteHeader(http.StatusOK)
}

func (x peerRequestExchange) post(m *Manager, ctx context.Context, client *http.Client, url, peer string, authorized func() bool) {
	if id := x.offer(m, peer); id != "" {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
		req.Header.Set(peerRequestIDHeader, id)
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			if authorized() {
				switch resp.StatusCode {
				case http.StatusNotFound:
					x.finish(m, peer, id, "unsupported")
				case http.StatusOK:
					x.finish(m, peer, id, resp.Header.Get(peerResultHeader))
				}
			}
		}
	}
}

func (x peerRequestExchange) fetch(m *Manager, ctx context.Context, client *http.Client, url, peer string, authorized func() bool) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !authorized() {
		return
	}
	id := resp.Header.Get(peerRequestIDHeader)
	if !validID(id, 32) {
		return
	}
	code := x.accept(m, peer, id, authorized)
	if !authorized() {
		return
	}
	ack, _ := http.NewRequestWithContext(ctx, http.MethodPut, url, nil)
	ack.Header.Set(peerRequestIDHeader, id)
	ack.Header.Set(peerResultHeader, code)
	if result, err := client.Do(ack); err == nil {
		result.Body.Close()
	}
}
