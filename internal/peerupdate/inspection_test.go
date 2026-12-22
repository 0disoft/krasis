package peerupdate

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestInputObservationIsPeerScopedAndExpires(t *testing.T) {
	m := &Manager{}
	m.observePeer("ubuntu", PeerInfo{Protocol: 2, Generation: 579, Platform: "linux", UpdateChannel: "APT", InputState: InputWaitingPermission})
	now := time.Now()
	if state, platform := m.InspectInput("ubuntu", now); state != InputWaitingPermission || platform != "ubuntu" {
		t.Fatalf("fresh input = %q, %q", state, platform)
	}
	for _, check := range []struct {
		peer string
		at   time.Time
	}{{"other", now}, {"ubuntu", now.Add(7 * time.Second)}} {
		if state, platform := m.InspectInput(check.peer, check.at); state != "" || platform != "" {
			t.Fatalf("unconfirmed input = %q, %q", state, platform)
		}
	}
	m.observePeer("ubuntu", PeerInfo{Protocol: 2, Generation: 579, Platform: "linux", UpdateChannel: "APT"})
	if state, _ := m.InspectInput("ubuntu", time.Now()); state != "" {
		t.Fatalf("cleared portal request is still reported: %q", state)
	}
}

func TestPeerInspectionIsFreshScopedAndReadOnly(t *testing.T) {
	peer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	now := time.Now()
	m := &Manager{peers: map[string]peerObservation{peer: {info: PeerInfo{Protocol: 2, Generation: 32, Revision: strings.Repeat("c", 40), Allowed: true}, at: now}}, updateService: updateService{status: Status{State: "READY", Peer: other}}}
	for _, tc := range []struct {
		offset time.Duration
		state  string
	}{{0, "ONLINE"}, {15 * time.Second, "ONLINE"}, {16 * time.Second, "STALE"}, {-time.Second, "STALE"}} {
		v := m.InspectPeer(peer, now.Add(tc.offset))
		if v.State != tc.state {
			t.Fatalf("unexpected freshness: %+v", v)
		}
		if tc.state != "ONLINE" && (v.Generation != 0 || v.Revision != "" || v.Allowed) {
			t.Fatal("stale metadata exposed as current")
		}
	}
	if m.InspectPeer(other, now).State != "UNKNOWN" || m.status.State != "READY" || m.status.Peer != other {
		t.Fatal("inspection changed update state or crossed peers")
	}
}

func TestPermissionExpiryIsAnOptionalAuthenticatedInputState(t *testing.T) {
	m := &Manager{}
	const paired = "paired"
	info := PeerInfo{Protocol: 2, Generation: 590, Platform: "linux", UpdateChannel: "APT", InputState: InputPermissionExpired}
	image, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := readPeerInfo(bytes.NewReader(image))
	if err != nil {
		t.Fatal(err)
	}
	m.observePeer(paired, decoded)
	now := time.Now()
	if state, platform := m.InspectInput(paired, now); state != InputPermissionExpired || platform != "ubuntu" {
		t.Fatalf("fresh Ubuntu notice = %q, %q", state, platform)
	}
	if state, _ := m.InspectInput(paired, now.Add(7*time.Second)); state != "" {
		t.Fatalf("stale timeout = %q", state)
	}
	if state, _ := m.InspectInput("unrelated", now); state != "" {
		t.Fatalf("timeout for unrelated peer = %q", state)
	}
	info.Platform, info.UpdateChannel = "windows", ""
	m.observePeer(paired, info)
	if state, _ := m.InspectInput(paired, time.Now()); state != "" {
		t.Fatalf("timeout asserted by Windows = %q", state)
	}
	info.Platform, info.InputState = "linux", ""
	m.observePeer(paired, info)
	if state, _ := m.InspectInput(paired, time.Now()); state != "" {
		t.Fatalf("peer without a refreshed timeout = %q", state)
	}
}

func TestWorkspaceCapabilitiesAreNotReadinessAndIgnoreUnknownMetadata(t *testing.T) {
	for _, raw := range []string{
		`{"protocol":2,"generation":591,"platform":"linux"}`,
		`{"protocol":2,"generation":592,"platform":"linux","features":"future"}`,
		`{"protocol":2,"generation":592,"platform":"linux","features":{"layout":"VERTICAL","placement":"TOP","imageClipboard":"true","releaseUpdates":"CUSTOM","clipboardAccess":"CUSTOM"}}`,
	} {
		decoded, err := readPeerInfo(strings.NewReader(raw))
		if err != nil || decoded.Features != (PeerCapabilities{}) || decoded.Platform != "linux" {
			t.Fatalf("unknown/old feature changed the authenticated exchange: %+v, %v", decoded, err)
		}
	}
	m := &Manager{}
	info := PeerInfo{Protocol: 2, Generation: 597, Platform: "linux", UpdateChannel: "APT",
		Features:   PeerCapabilities{Layout: "HORIZONTAL", VerticalLayout: true, Placement: "TOP", ImageClipboard: true, ReleaseUpdates: "APT", ClipboardAccess: ClipboardPermissionExpired},
		InputState: InputWaitingPermission}
	data, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := readPeerInfo(bytes.NewReader(data))
	if err != nil || decoded.Features != info.Features {
		t.Fatal(decoded, err)
	}
	var legacy struct {
		Protocol, Generation int
		UpdateChannel        string
	}
	if err := json.Unmarshal(data, &legacy); err != nil || legacy.Protocol != 2 || legacy.Generation != 597 || legacy.UpdateChannel != "APT" {
		t.Fatal("legacy protocol did not ignore the additive field", legacy, err)
	}
	m.observePeer("paired", decoded)
	v := m.InspectWorkspace("paired", time.Now())
	if v.Capabilities != info.Features || v.State != InputWaitingPermission || v.ClipboardReady || v.PeerUpdateAllowed {
		t.Fatalf("capability implied readiness: %+v", v)
	}
	decoded.Clipboard, decoded.Allowed = true, true
	m.observePeer("paired", decoded)
	now := time.Now()
	v = m.InspectWorkspace("paired", now)
	if v.Capabilities != info.Features || !v.ClipboardReady || !v.PeerUpdateAllowed {
		t.Fatalf("fresh state did not change independently: %+v", v)
	}
	if !v.Online || v.LastSeen.IsZero() {
		t.Fatalf("fresh authenticated status did not establish presence: %+v", v)
	}
	if unseen := m.InspectWorkspace("unrelated", now); unseen != (WorkspaceInspection{}) {
		t.Fatalf("unrelated peer inherited an observation: %+v", unseen)
	}
	stale := m.InspectWorkspace("paired", now.Add(8*time.Second))
	if stale != (WorkspaceInspection{LastSeen: v.LastSeen}) {
		t.Fatalf("a stale observation should retain only its time: %+v", stale)
	}
}

func TestInputSwitchReadinessIsAnOptionalPeerHint(t *testing.T) {
	for _, tc := range []struct {
		features string
		ready    bool
	}{
		{`{"verticalLayout":true,"placement":"HORIZONTAL"}`, false},
		{`{"verticalLayout":true,"placement":"HORIZONTAL","inputEdge":"LEFT","inputSwitchReady":true}`, true},
		{`{"verticalLayout":true,"placement":"HORIZONTAL","inputEdge":"UNKNOWN","inputSwitchReady":true}`, false},
	} {
		info, err := readPeerInfo(strings.NewReader(`{"protocol":2,"generation":609,"platform":"windows","features":` + tc.features + `}`))
		if err != nil || info.Features.Placement != "HORIZONTAL" || info.Features.InputSwitchReady != tc.ready {
			t.Fatalf("info = %+v, error = %v, want ready = %v", info, err, tc.ready)
		}
	}
}

func TestWorkspaceAdvertisedLimits(t *testing.T) {
	flags := PeerCapabilities{DeviceFiles: true, DeviceFileResume: true, DeviceFileBatch: true, DeviceFilePacing: true, DeviceFileLarge: true}
	for _, g := range []int{599, 600, 602, 604, FileBatchGeneration, LargeFileGeneration} {
		c := flags
		c.limitFiles(g)
		if c.DeviceFiles != (g >= FileTransferGeneration) || c.DeviceFileResume != (g >= FileResumeGeneration) || c.DeviceFileBatch != (g >= FileBatchGeneration) || c.DeviceFileLarge != (g >= LargeFileGeneration) || c.DeviceFilePacing != (g >= filePacingGeneration) {
			t.Fatal(g, c)
		}
	}
	flags.DeviceFileResume = false
	flags.limitFiles(LargeFileGeneration)
	if flags.DeviceFileBatch || flags.DeviceFileLarge || flags.DeviceFilePacing {
		t.Fatal("missing dependency")
	}
}

func TestReconnectingPeersRequireFreshExplicitSignal(t *testing.T) {
	m := &Manager{}
	m.observePeer("other", PeerInfo{InputState: InputWaitingPermission})
	m.observePeer("peer", PeerInfo{InputState: InputReconnecting})
	now := time.Now()
	if got := m.ReconnectingPeers(now); len(got) != 1 || got["peer"].Seen.IsZero() {
		t.Fatal(got)
	}
	if len(m.ReconnectingPeers(now.Add(7*time.Second))) != 0 {
		t.Fatal("stale hint")
	}
	if state, _ := m.InspectInput("peer", now); state != "" {
		t.Fatal("retry became an input capability")
	}
	m.observePeer("peer", PeerInfo{})
	if len(m.ReconnectingPeers(time.Now())) != 0 {
		t.Fatal("peer stopped retrying")
	}
}

func TestReconnectHintOnBothSidesOfStatusExchange(t *testing.T) {
	sender, receiver := testManager(t), testManager(t)
	peer := strings.Repeat("a", 64)
	sender.PeerInputState = func(string) (string, string) { return InputReconnecting, "" }
	receiver.PeerInputState = func(string) (string, string) { return InputReconnecting, "" }
	data, err := json.Marshal(sender.maintenanceStatusInfo(peer, false))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	reply := httptest.NewRecorder()
	receiver.statusHTTP(reply, req, peer)
	if reply.Code != 200 {
		t.Fatal(reply.Code)
	}
	info, err := readPeerInfo(reply.Body)
	if err != nil {
		t.Fatal(err)
	}
	sender.observePeer(peer, info)
	for _, m := range []*Manager{sender, receiver} {
		if m.ReconnectingPeers(time.Now())[peer].Seen.IsZero() {
			t.Fatal("missing retry signal")
		}
	}
}

func TestRetryEpisodeSurvivesRefreshButNotRestartOrInterruption(t *testing.T) {
	m := &Manager{peers: peerDirectory{}}
	now := time.Now()
	info := PeerInfo{Protocol: 2, Generation: 660, InputState: InputReconnecting, RetrySession: strings.Repeat("a", 32)}
	record := func(v PeerInfo) time.Time {
		now = now.Add(time.Second)
		m.peers.record("peer", v, time.Time{}, false, now)
		return m.ReconnectingPeers(now)["peer"].Since
	}
	first := record(info)
	if first.IsZero() || record(info) != first {
		t.Fatal("ordinary refresh rearmed retry")
	}
	omitted := info
	omitted.RetrySession = ""
	if record(omitted) != first || record(info) != first {
		t.Fatal("omitted optional field reset budget")
	}
	info.RetrySession = strings.Repeat("b", 32)
	next := record(info)
	if !next.After(first) {
		t.Fatal("same-version restart not detected")
	}
	if !record(PeerInfo{InputState: InputWaitingPermission}).IsZero() {
		t.Fatal("permission prompt advertised retry")
	}
	if !record(info).After(next) {
		t.Fatal("missed rapid readiness transition")
	}
	info.Generation++
	if record(info) != now {
		t.Fatal("changed build did not refresh evidence")
	}
}

func TestRetrySessionWireBudget(t *testing.T) {
	info := PeerInfo{Protocol: 2, Generation: 660, InputState: InputReconnecting, RetrySession: strings.Repeat("a", 32)}
	for _, size := range []int{0, 1910} {
		info.Platform = strings.Repeat("p", size)
		var payload bytes.Buffer
		if err := json.NewEncoder(&payload).Encode(info); err != nil {
			t.Fatal(err)
		}
		got, err := readPeerInfo(&payload)
		if err != nil || got.InputState != InputReconnecting || (size == 0 && got.RetrySession != info.RetrySession) || (size != 0 && got.RetrySession != "") {
			t.Fatal(size, err, got.RetrySession)
		}
	}
}
