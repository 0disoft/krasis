//go:build linux || windows

package peerupdate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

func deviceFileTestManager(t *testing.T) *Manager {
	t.Helper()
	m := testManager(t)
	m.generation = FileTransferGeneration
	return m
}

func deviceFileTestOffer(content []byte) FileOffer {
	hash := sha256.Sum256(content)
	return FileOffer{ID: randomID(), Name: "자료.txt", Bytes: int64(len(content)), SHA256: hex.EncodeToString(hash[:])}
}

func deviceFileTestRequest(method string, offer FileOffer, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, deviceFileDataPath, body)
	req.ContentLength = offer.Bytes
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set(deviceFileIDHeader, offer.ID)
	return req
}

func TestDeviceFileRejectsBeforeReadAndBindsConsentToPeer(t *testing.T) {
	m := deviceFileTestManager(t)
	peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	offer := deviceFileTestOffer([]byte("approved"))
	m.files.updateFromPeer(peer, fileFrame{Offer: &offer})
	authorized := func() bool { return true }
	for _, fp := range []string{peer, other} {
		w := httptest.NewRecorder()
		m.handler(fp, authorized).ServeHTTP(w, deviceFileTestRequest(http.MethodPost, offer, panicReader{}))
		if w.Code != http.StatusConflict {
			t.Fatal("read without consent", w.Code)
		}
	}
	if got := m.DecideFile(other, offer.ID, "ACCEPT", t.TempDir(), authorized); got != "stale_offer" {
		t.Fatal("consent crossed peer identity", got)
	}
	if got := m.DecideFile(peer, offer.ID, "ACCEPT", t.TempDir(), authorized); got != "ok" {
		t.Fatal("accept", got)
	}
	w := httptest.NewRecorder()
	m.handler(peer, func() bool { return false }).ServeHTTP(w, deviceFileTestRequest(http.MethodPost, offer, panicReader{}))
	if w.Code != http.StatusForbidden {
		t.Fatal("revoked peer received access to the body handler", w.Code)
	}
}

func TestDeviceFileCommitsOnceWithoutReplacingExistingFiles(t *testing.T) {
	for _, tc := range []struct {
		name          string
		body          string
		preexisting   bool
		wantStatus    int
		wantSavedData string
	}{
		{"saved", "valid", false, http.StatusOK, "valid"},
		{"digest_mismatch", "wrong", false, http.StatusUnprocessableEntity, ""},
		{"short_body", "bad", false, http.StatusUnprocessableEntity, ""},
		{"long_body", "valide", false, http.StatusUnprocessableEntity, ""},
		{"collision", "valid", true, http.StatusUnprocessableEntity, "original"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := deviceFileTestManager(t)
			peer := strings.Repeat("a", 64)
			offer := deviceFileTestOffer([]byte("valid"))
			m.files.updateFromPeer(peer, fileFrame{Offer: &offer})
			base := t.TempDir()
			authorized := func() bool { return true }
			if got := m.DecideFile(peer, offer.ID, "ACCEPT", base, authorized); got != "ok" {
				t.Fatal(got)
			}
			dir := filepath.Join(base, receivedDirectory)
			path := filepath.Join(dir, offer.Name)
			if tc.preexisting {
				if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			h := m.handler(peer, authorized)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, deviceFileTestRequest(http.MethodPost, offer, strings.NewReader(tc.body)))
			if w.Code != tc.wantStatus {
				t.Fatalf("upload status %d, wanted %d", w.Code, tc.wantStatus)
			}
			w = httptest.NewRecorder()
			h.ServeHTTP(w, deviceFileTestRequest(http.MethodPost, offer, panicReader{}))
			if w.Code != http.StatusConflict {
				t.Fatal("replayed data accepted", w.Code)
			}
			if b, err := os.ReadFile(path); tc.wantSavedData == "" && !errors.Is(err, os.ErrNotExist) ||
				tc.wantSavedData != "" && (err != nil || string(b) != tc.wantSavedData) {
				t.Fatalf("saved %q, err=%v", b, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != map[bool]int{false: 0, true: 1}[tc.wantSavedData != ""] {
				t.Fatal("temporary file left behind", entries, err)
			}
		})
	}
}

func TestReceivingDeviceFileDoesNotHoldTheManagementLane(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := deviceFileTestManager(t)
		peer := strings.Repeat("a", 64)
		offer := deviceFileTestOffer([]byte("fixture"))
		m.files.updateFromPeer(peer, fileFrame{Offer: &offer})
		authorized := func() bool { return true }
		if got := m.DecideFile(peer, offer.ID, "ACCEPT", t.TempDir(), authorized); got != "ok" {
			t.Fatal(got)
		}
		h := m.handler(peer, authorized)
		r, w := io.Pipe()
		defer r.Close()
		defer w.Close()
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.ServeHTTP(httptest.NewRecorder(), deviceFileTestRequest(http.MethodPost, offer, r))
		}()
		synctest.Wait()
		if state := m.FileTransfers().Incoming[0].State; state != fileReading {
			t.Fatal("request did not reach streaming state", state)
		}
		control := httptest.NewRequest(http.MethodPost, "/v2/status", strings.NewReader(`{"protocol":2,"generation":600}`))
		control.Header.Set("Content-Type", "application/json")
		result := httptest.NewRecorder()
		h.ServeHTTP(result, control)
		if result.Code != http.StatusOK {
			t.Fatal("stream blocked management status", result.Code)
		}
		w.Close()
		<-done
	})
}

func TestDeviceFileRejectsInvalidNamesAndWireFrames(t *testing.T) {
	for _, name := range []string{"", "../escape", "nested/name", "a:b", "NUL.txt", "end.", "silent\u202e.txt"} {
		if validDeviceFileName(name) {
			t.Fatalf("invalid name admitted: %q", name)
		}
	}
	for _, frame := range []string{"null", "{} {}", `{"unknown":1}`, "{}" + strings.Repeat(" ", deviceFileFrameLimit)} {
		if _, err := readFileFrame(bytes.NewBufferString(frame)); err == nil {
			t.Fatal("invalid frame admitted")
		}
	}
}
