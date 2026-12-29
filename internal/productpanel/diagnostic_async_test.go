package productpanel

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/localapi"
	"github.com/0disoft/krasis/internal/productlog"
)

func waitDiagnosticWorker(t *testing.T, b *DiagnosticsBridge) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		b.mu.Lock()
		done := !b.working
		b.mu.Unlock()
		if done {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("diagnostic worker did not finish")
}

func TestDiagnosticSaveReturnsWhileLocalDiskIsBlocked(t *testing.T) {
	gate := make(chan struct{})
	entered := make(chan struct{})
	var saves atomic.Int32
	b := collectionBridge(nil, func() error { saves.Add(1); close(entered); <-gate; return nil })
	if v := b.BeginCollect(); v.Code != "saving" || v.Saved {
		t.Fatal(v)
	}
	<-entered
	defer func() { close(gate); waitDiagnosticWorker(t, b) }()
	for i := 0; i < 3; i++ {
		if v := b.Status(); v.Code != "saving" || v.Saved {
			t.Fatal(v)
		}
		if v := b.BeginCollect(); v.Code != "saving" {
			t.Fatal(v)
		}
	}
	if saves.Load() != 1 {
		t.Fatal("overlapping save worker")
	}
}

func TestDiagnosticPollDoesNotHoldBridgeOrRepeatStart(t *testing.T) {
	c := collectionFixture()
	gate, entered := make(chan struct{}), make(chan struct{})
	var starts atomic.Int32
	c.reply = func(r localapi.DiagnosticCollectionRequest) (localapi.DiagnosticCollectionResult, error) {
		if r.Action == "START" {
			starts.Add(1)
			return localapi.DiagnosticCollectionResult{Code: "queued", ID: strings.Repeat("c", 32), LocalPath: "private"}, nil
		}
		close(entered)
		<-gate
		return localapi.DiagnosticCollectionResult{Code: "ok", ID: r.ID, State: "RECEIVED", LocalPath: "A", PeerPath: "B"}, nil
	}
	b := collectionBridge(c, func() error { t.Error("duplicated local export"); return nil })
	b.BeginCollect()
	waitDiagnosticWorker(t, b)
	if v := b.Status(); v.Code != "pending" {
		t.Fatal(v)
	}
	<-entered
	for i := 0; i < 3; i++ {
		if v := b.Status(); v.Code != "pending" {
			t.Fatal(v)
		}
		b.BeginCollect()
	}
	close(gate)
	waitDiagnosticWorker(t, b)
	if v := b.Status(); v.Code != "collected" || !v.Received {
		t.Fatal(v)
	}
	if starts.Load() != 1 {
		t.Fatal("START retried during poll")
	}
}

func TestDiagnosticRestartResumesStatusWithoutStartingAnotherRequest(t *testing.T) {
	c := collectionFixture()
	id, peer := strings.Repeat("c", 32), strings.Repeat("b", 64)
	var polls atomic.Int32
	c.reply = func(r localapi.DiagnosticCollectionRequest) (localapi.DiagnosticCollectionResult, error) {
		if r.Action != "STATUS" || r.ID != id || r.Peer != peer {
			t.Error("restored collection issued START or changed identity")
		}
		polls.Add(1)
		return localapi.DiagnosticCollectionResult{Code: "ok", ID: id, State: "RECEIVED", LocalPath: "A", PeerPath: "B"}, nil
	}
	b := collectionBridge(c, func() error { t.Error("restored poll exported again"); return nil })
	var saved productlog.CollectionReceipt
	b.ConfigureCollectionStorage(func() (*productlog.CollectionReceipt, error) {
		return &productlog.CollectionReceipt{Schema: "krasis.diagnostic-collection/v1", ID: id, Peer: peer, Expires: time.Now().Add(time.Minute), State: "PENDING", Code: "pending", LocalSaved: true}, nil
	}, func(r productlog.CollectionReceipt) error { saved = r; return nil })
	if v := b.BeginCollect(); v.Code != "pending" {
		t.Fatal(v)
	}
	waitDiagnosticWorker(t, b)
	if v := b.Status(); v.Code != "collected" || !v.Received {
		t.Fatal(v)
	}
	if polls.Load() != 1 || saved.ID != id || saved.State != "RECEIVED" {
		t.Fatal(saved, polls.Load())
	}
}

func TestDiagnosticReceiptFailurePreventsStartButKeepsLocalFallback(t *testing.T) {
	c := collectionFixture()
	c.reply = func(localapi.DiagnosticCollectionRequest) (localapi.DiagnosticCollectionResult, error) {
		t.Error("START without persisted intent")
		return localapi.DiagnosticCollectionResult{}, nil
	}
	b := collectionBridge(c, func() error { return nil })
	b.ConfigureCollectionStorage(func() (*productlog.CollectionReceipt, error) { return nil, nil }, func(productlog.CollectionReceipt) error { return errors.New("private") })
	b.BeginCollect()
	waitDiagnosticWorker(t, b)
	if v := b.Status(); v.Code != "state_save_failed" || !v.Saved || v.Received {
		t.Fatal(v)
	}
}

func TestDiagnosticRestartAfterQueuedReceiptWriteFails(t *testing.T) {
	base := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		id, peer := strings.Repeat("c", 32), strings.Repeat("b", 64)
		load := func() (*productlog.CollectionReceipt, error) {
			return productlog.LoadCollectionReceipt(base)
		}
		c := collectionFixture()
		c.reply = func(r localapi.DiagnosticCollectionRequest) (localapi.DiagnosticCollectionResult, error) {
			if r.Action == "START" {
				intent, err := load()
				if err != nil || intent == nil || intent.State != "SAVING" || r.Peer != peer {
					t.Errorf("START before durable intent or wrong peer: %+v %v %+v", intent, err, r)
				}
				path, err := productlog.ExportForRequest(base, id)
				return localapi.DiagnosticCollectionResult{Code: "queued", ID: id, LocalPath: path}, err
			}
			return localapi.DiagnosticCollectionResult{Code: "ok", ID: id, State: "PENDING"}, nil
		}
		newBridge := func() *DiagnosticsBridge {
			b := collectionBridge(c, func() error { t.Error("duplicate local export"); return nil })
			b.ConfigureCollectionStorage(load, func(r productlog.CollectionReceipt) error {
				if r.State == "PENDING" {
					if r.Peer != peer || r.ID != id || !r.LocalSaved || r.PeerSaved {
						t.Errorf("wrong queued receipt: %+v", r)
					}
					return errors.New("receipt write failed")
				}
				return productlog.SaveCollectionReceipt(base, r)
			})
			return b
		}
		b := newBridge()
		b.BeginCollect()
		synctest.Wait()
		v := b.Status()
		synctest.Wait()
		if v.Code != "state_save_failed" || !v.Saved || v.Received || v.Collection == nil || v.Collection.State != "PENDING" {
			t.Fatalf("lost confirmed local save or masked receipt failure: %+v", v)
		}
		if len(c.requests) != 2 || c.requests[0].Action != "START" || c.requests[1].Action != "STATUS" || c.requests[1].ID != id || c.requests[1].Peer != peer {
			t.Fatalf("unexpected requests before restart: %+v", c.requests)
		}

		// Only the intent survived. Without the request ID even an existing
		// local file cannot establish the outcome of this collection.
		restored := newBridge()
		for range 2 {
			got := restored.Status()
			synctest.Wait()
			if got.Code != "outcome_unknown" || got.Collection == nil || got.Collection.State != "UNKNOWN" || got.Saved || got.Received {
				t.Fatalf("unconfirmed result after restart: %+v", got)
			}
			if len(c.requests) != 2 {
				t.Fatalf("restart replayed a request: %+v", c.requests)
			}
		}
	})
}
