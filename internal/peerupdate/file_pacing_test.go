package peerupdate

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestFilePacingRequiresConsecutiveHealthyReplies(t *testing.T) {
	var p filePacing
	for _, tc := range []struct {
		ready   bool
		elapsed time.Duration
		fast    bool
	}{
		{true, time.Millisecond, false}, {true, fileHealthyRTT, false}, {true, time.Millisecond, true},
		{true, fileHealthyRTT + time.Millisecond, false}, {true, time.Millisecond, false},
		{true, time.Millisecond, false}, {true, time.Millisecond, true},
		{false, time.Millisecond, false}, {true, time.Millisecond, false},
	} {
		if got := p.observe(tc.ready, tc.elapsed); got != tc.fast {
			t.Fatalf("ready=%v, RTT=%s: fast=%v, want %v", tc.ready, tc.elapsed, got, tc.fast)
		}
	}
}

func TestFileControlEchoesFastOnlyForAnIdleCompatiblePair(t *testing.T) {
	peer := strings.Repeat("a", 64)
	for _, tc := range []struct {
		localGeneration                           int
		peerSupports, idle, requestFast, wantFast bool
	}{
		{604, true, true, true, true},
		{604, true, false, true, false},
		{604, false, true, true, false},
		{602, true, true, true, false},
		{604, true, true, false, false},
	} {
		m := Manager{generation: tc.localGeneration, FileInputIdle: func() bool { return tc.idle }, peers: map[string]peerObservation{
			peer: {at: time.Now(), info: PeerInfo{Features: PeerCapabilities{DeviceFiles: true, DeviceFileResume: true, DeviceFilePacing: tc.peerSupports}}},
		}}
		req := httptest.NewRequest(http.MethodPost, fileResumeControlPath, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		if tc.requestFast {
			req.Header.Set(filePacingHeader, filePacingFast)
		}
		w := httptest.NewRecorder()
		m.deviceFileHTTP(w, req, peer, func() bool { return true })
		if w.Code != http.StatusOK || (w.Header().Get(filePacingHeader) == filePacingFast) != tc.wantFast {
			t.Fatalf("%+v: got %d %v", tc, w.Code, w.Header())
		}
	}
}

func TestFileLinkStatusPreservesVerifiedBytesAcrossSilenceAndResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		j := fileJob{FileTransferJob: FileTransferJob{State: fileReading, Bytes: 2 * fileChunkSize},
			resumable: true, offset: fileChunkSize, lastControl: time.Now()}
		check := func(want string) {
			t.Helper()
			v := j.view(true, true, time.Now())
			if v.Link != want || v.Verified == nil || *v.Verified != fileChunkSize || v.State != fileReading {
				t.Fatalf("snapshot is %+v, expected %s at %d", v, want, fileChunkSize)
			}
		}
		check("")
		time.Sleep(fileLinkTimeout)
		check(fileWaitingLink)
		j.observeFileControl(time.Now())
		check(fileResuming)
		j.linkFailed = true
		check(fileWaitingLink)
		v := j.view(true, false, time.Now())
		if v.Link != "" {
			t.Fatalf("compatibility output exposed link state: %+v", v)
		}
	})
}

func TestPacingBacksOffAfterCheckpointRollback(t *testing.T) {
	now := time.Now()
	var p filePacing
	offset := int64(100)
	ack := &fileReceipt{ID: "one", Offset: &offset}
	p.track(true, time.Millisecond, now, nil, ack)
	offset = 50
	p.track(true, time.Millisecond, now.Add(time.Millisecond), nil, ack)
	if !p.slow || p.interval(fileFastControlInterval) != time.Second {
		t.Fatal("fast retry after rollback")
	}
	offset = 75
	p.track(true, time.Millisecond, now.Add(2*time.Millisecond), nil, ack)
	if p.slow {
		t.Fatal("progress did not recover")
	}
}

func TestVerifiedThroughputWithdrawsBoost(t *testing.T) {
	var p filePacing
	now := time.Now()
	offset := int64(0)
	ack := &fileReceipt{ID: "one", Offset: &offset}
	p.track(true, time.Millisecond, now, nil, ack)
	offset += 1024
	p.track(true, time.Millisecond, now.Add(time.Second), nil, ack)
	if !p.congested {
		t.Fatal("slow progress")
	}
	offset += 512 << 10
	p.track(true, time.Millisecond, now.Add(2*time.Second), nil, ack)
	if p.congested {
		t.Fatal("recovered rate")
	}
}

func TestPacingRateThreshold(t *testing.T) {
	now := time.Now()
	for _, bytes := range []int64{65535, 65536, 65537} {
		var p filePacing
		offset := int64(0)
		ack := &fileReceipt{ID: "one", Offset: &offset}
		p.track(true, time.Millisecond, now, nil, ack)
		offset = bytes
		p.track(true, time.Millisecond, now.Add(250*time.Millisecond), nil, ack)
		if p.congested != (bytes < 65536) {
			t.Fatal(bytes, p.congested)
		}
	}
}

func BenchmarkPacingSample(b *testing.B) {
	now := time.Now()
	var p filePacing
	offset := int64(0)
	ack := &fileReceipt{ID: "one", Offset: &offset}
	b.ReportAllocs()
	for b.Loop() {
		offset += 65536
		now = now.Add(250 * time.Millisecond)
		p.track(true, time.Millisecond, now, nil, ack)
	}
}

func TestFilePacingCooldownAndInputOverride(t *testing.T) {
	var p filePacing
	now := time.Now()
	offset := int64(0)
	r := &fileReceipt{ID: "first", Offset: &offset}
	sample := func(idle bool, rtt time.Duration, dt time.Duration) bool {
		now = now.Add(dt)
		offset += fileChunkSize
		return p.decide(idle, false, rtt, now, true, true, r, nil)
	}
	for range 10 {
		sample(true, time.Millisecond, 125*time.Millisecond)
	}
	if !p.boosted || p.interval(fileFastControlInterval) != fileFastControlInterval/2 {
		t.Fatal("idle flow never accelerated")
	}
	if sample(false, time.Millisecond, time.Second) || p.boosted || p.interval(fileControlInterval) != 500*time.Millisecond {
		t.Fatal("active input must withdraw the boost")
	}
	if sample(true, 200*time.Millisecond, time.Second) || p.interval(fileControlInterval) != time.Second {
		t.Fatal("slow response did not back off")
	}
	for range 5 {
		if sample(true, time.Millisecond, 500*time.Millisecond) {
			t.Fatal("boost returned too early")
		}
	}
	for range 10 {
		sample(true, time.Millisecond, 125*time.Millisecond)
	}
	if !p.boosted {
		t.Fatal("healthy advances must eventually restore the boost")
	}
}

func TestFilePacingJitterRequiresSteadyRecovery(t *testing.T) {
	var p filePacing
	sample := func(ms int, pressure bool) bool {
		return p.decide(true, pressure, time.Duration(ms)*time.Millisecond, time.Now(), false, false, nil, nil)
	}
	sample(10, false)
	sample(100, false)
	if p.quality.degraded {
		t.Fatal("single moderate swing")
	}
	sample(10, false)
	if !p.quality.degraded || p.interval(fileControlInterval) != time.Second {
		t.Fatal("jitter did not reduce pacing")
	}
	sample(10, false)
	sample(10, false)
	p.missed()
	for range 2 {
		if sample(10, false) || !p.quality.degraded {
			t.Fatal("missing sample counted toward recovery")
		}
	}
	sample(10, false)
	if p.quality.degraded {
		t.Fatal("normal pacing not restored")
	}
	sample(10, false)
	if !sample(10, false) {
		t.Fatal("fast pacing never returned")
	}
	if sample(10, true) || !p.quality.degraded || p.boosted {
		t.Fatal("heartbeat delay ignored")
	}
}

func TestFilePacingHeartbeatOverridesFastRequest(t *testing.T) {
	peer := strings.Repeat("a", 64)
	m := Manager{generation: 661, FileInputIdle: func() bool { return true }, YieldFileTraffic: func() bool { return true },
		peers: peerDirectory{peer: {at: time.Now(), info: PeerInfo{Generation: 661, Features: PeerCapabilities{DeviceFiles: true, DeviceFileResume: true, DeviceFilePacing: true}}}}}
	req := httptest.NewRequest(http.MethodPost, fileResumeControlPath, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(filePacingHeader, filePacingFast)
	req.Header.Set(fileBoostHeader, "1")
	w := httptest.NewRecorder()
	m.deviceFileHTTP(w, req, peer, func() bool { return true })
	if w.Code != http.StatusOK || w.Header().Get(filePacingHeader) != filePacingYield || w.Header().Get(fileBoostHeader) != "" || m.canAccelerateFiles(peer) {
		t.Fatal(w.Code, w.Header())
	}
}

func TestFilePacingRemoteHeartbeatDefersOneChunkThenProgresses(t *testing.T) {
	sender := openFileAgentGeneration(t, t.TempDir(), 661)
	receiver := openFileAgentGeneration(t, t.TempDir(), 661)
	from, to := strings.Repeat("e", 64), strings.Repeat("f", 64)
	allowed := func() bool { return true }
	receiver.YieldFileTraffic = func() bool { return true }
	sender.observePeer(to, PeerInfo{Protocol: 2, Generation: 661, Features: PeerCapabilities{DeviceFiles: true, DeviceFileResume: true}})
	source := queueSources(t, "priority.txt")[0]
	if code := sender.OfferFile(t.Context(), to, source, allowed); code != "ok" {
		t.Fatal(code)
	}
	offer := sender.files.frameMode(to, true, "").Offer
	receiver.files.updateFromPeerMode(from, fileFrame{Offer: offer}, true)
	if code := receiver.DecideFile(from, offer.ID, "ACCEPT", t.TempDir(), allowed); code != "ok" {
		t.Fatal(code)
	}
	chunks := make(chan struct{}, 4)
	handler := receiver.handler(from, allowed)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == fileResumeDataPath {
			chunks <- struct{}{}
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	var p filePacing
	for _, want := range []int{0, 1} {
		sender.pollDeviceFiles(t.Context(), server.Client(), server.Client(), server.URL, to, sender.files.frameMode(to, true, ""), true, &p, allowed)
		sender.workers.Wait()
		if len(chunks) != want || !p.quality.degraded || p.interval(fileControlInterval) != time.Second {
			t.Fatal(want, len(chunks), p.quality)
		}
	}
}
