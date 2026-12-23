package productlog

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestLoadTrailBoundedLocalAndRemoteExport(t *testing.T) {
	const at = "2026-12-12T01:00:00Z"
	s := GCTrail{Schema: 1, TriggerMicros: 30_000_001, TriggerObservedAt: at, Fault: "fault_input_queue_timeout", LoadSignal: "input_backlog"}
	for i := int64(1); i <= GCTraceLimit; i++ {
		s.Samples = append(s.Samples, GCWindow{BeginMicros: i, EndMicros: i + 1, Known: GCKnownMask})
	}
	for i := int64(1); i <= 30; i++ {
		s.Load = append(s.Load, LoadWindow{Begin: (i-1)*1_000_000 + 1, End: i*1_000_000 + 1, Depth: 64, Residence: 100000, Host: HostLoad{AtMicros: i * 1_000_000, CPUKnown: true, CPUPercent: 96}})
	}
	if !s.valid() {
		t.Fatal("valid trail rejected")
	}
	l := &Logger{queue: make(chan record, 1)}
	l.Connection(strings.Repeat("a", 64))
	s.TriggerConnection = l.ConnectionSnapshot()
	l.Connection(strings.Repeat("b", 64))
	l.GCTrail(s)
	r := <-l.queue
	if r.Connection != s.TriggerConnection {
		t.Fatal("trail borrowed reconnect digest")
	}
	r.Time = at
	s.Load[0].Depth = 2
	if r.GCTrail.Load[0].Depth != 64 {
		t.Fatal("mutable windows escaped")
	}
	raw, err := json.Marshal(r)
	if err != nil || len(raw) >= maxLogRecordBytes {
		t.Fatal(err, len(raw))
	}
	raw = bytes.Replace(raw, []byte(`"queuePeak":64`), []byte(`"PRIVATE":"private-path","queuePeak":64`), 1)
	local := sanitizeLog("agent.jsonl", bytes.NewReader(append(raw, '\n')))
	if local.Incomplete || len(local.Events) != 1 || len(local.Events[0].GCTrail.Load) != 30 {
		t.Fatal("lost local load history")
	}
	data := append([]byte(`{"schema":"krasis.support/v1","created":"2026-12-12T01:00:00Z","logs":[{"source":"agent.jsonl","events":[`), raw...)
	data = append(data, `]}]}`...)
	got, err := SanitizeSupport(data)
	if err != nil || !bytes.Contains(got, []byte("input_backlog")) || !bytes.Contains(got, []byte("cpuPercent")) || bytes.Contains(got, []byte("private-path")) {
		t.Fatal("remote projection lost metrics or leaked raw data", err)
	}
	s.LoadSignal = "private-path"
	if s.valid() {
		t.Fatal("unknown signal admitted")
	}
	s.LoadSignal = "unknown"
	s.Load[0].Host.CPUKnown = false
	if s.valid() {
		t.Fatal("unknown CPU became measured")
	}
	var w LoadWindows
	if json.Unmarshal([]byte("["+string(bytes.Repeat([]byte("{},"), LoadLimit))+"{}]"), &w) == nil {
		t.Fatal("oversized history accepted")
	}
}
