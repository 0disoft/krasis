package handoff

import (
	"fmt"
	"testing"
	"time"
)

func TestSlowServiceACKRequestsTraceBeforeHandoffEnds(t *testing.T) {
	for _, test := range []struct {
		micros  uint32
		native  bool
		matched bool
		want    int
	}{
		{70813, true, true, 1},
		{50000, true, true, 1},
		{49999, true, true, 0},
		{70813, false, true, 0},
		{70813, true, false, 0},
	} {
		t.Run(fmt.Sprintf("%d/native=%t/matched=%t", test.micros, test.native, test.matched), func(t *testing.T) {
			c, ctx, out := collected(t)
			requests := 0
			c.ObserveSlowServiceACK(func() { requests++ })
			handoff := Begin(ctx, "receiver", "s", "e", time.Now())
			Backend(handoff, "installed")
			input, done := Input(ctx, "receiver")
			if !WantWorkerApply(input) {
				t.Fatal("missing selected ACK probe")
			}
			Record(input, ClientResponse, 78*time.Millisecond)
			profile := ACKReadProfile{Measured: 7, Progress: ACKReadComplete, Micros: [3]uint32{77394}}
			if test.matched {
				profile.Progress = ACKReadMatched
				profile.ServiceIPC = &NativeIPCProfile{Micros: [6]uint32{0, 394, 6440, 8, test.micros, 10}}
				profile.ServiceNativeWrite = test.native
			}
			RecordACKRead(input, &profile)
			RecordACKRead(input, &profile)
			if requests != test.want || len(*out) != 0 {
				t.Fatalf("trace requests before handoff ended = %d, want %d; summaries = %d", requests, test.want, len(*out))
			}
			done(nil)
			Finish(handoff, "ok")
		})
	}
}

func TestServiceIPCRequiresMatchedACKAndOwnsItsSnapshot(t *testing.T) {
	service := &NativeIPCProfile{Micros: [6]uint32{0, 10, 20, 30, 40, 50}}
	profile := ACKReadProfile{Measured: 7, Progress: ACKReadMatched, ServiceIPC: service, ServiceNativeWrite: true}
	if !profile.Valid() {
		t.Fatal("valid service exchange rejected")
	}
	profile.Progress = ACKReadComplete
	if profile.Valid() {
		t.Fatal("unmatched response supplied service timing")
	}
	profile.Progress = ACKReadMatched
	profile.ServiceIPC = nil
	if profile.Valid() {
		t.Fatal("native write flag accepted without its exchange")
	}
	for _, invalid := range []NativeIPCProfile{
		{Micros: [6]uint32{1}},
		{ParentMeasured: true},
		{Micros: [6]uint32{0, uint32(Window.Microseconds()) + 1}},
	} {
		profile.ServiceIPC = &invalid
		if profile.Valid() {
			t.Fatal("invalid outer exchange accepted", invalid)
		}
	}
	profile.ServiceIPC = service
	_, ctx, out := collected(t)
	p := Begin(ctx, "receiver", "s", "e", time.Now())
	Backend(p, "installed")
	i, done := Input(ctx, "receiver")
	WantWorkerApply(i)
	Record(i, ClientResponse, time.Second)
	RecordACKRead(i, &profile)
	service.Micros[3] = 999
	done(nil)
	Finish(p, "ok")
	if len(*out) != 1 || (*out)[0].First.ACKRead == nil || (*out)[0].First.ACKRead.ServiceIPC == nil || (*out)[0].First.ACKRead.ServiceIPC.Micros[3] != 30 {
		t.Fatal("caller mutation changed captured service timing")
	}
}

func TestACKReadValidationRequiresObservedStagesAndParentBound(t *testing.T) {
	for _, p := range []ACKReadProfile{
		{Measured: 1, Progress: ACKReadNoData},
		{Measured: 3, Progress: ACKReadData},
		{Measured: 7, Progress: ACKReadHeader},
		{Measured: 7, Progress: ACKReadComplete},
		{Measured: 7, Progress: ACKReadMatched},
	} {
		if !p.Valid() {
			t.Fatal("valid zero spans rejected", p)
		}
	}
	for _, p := range []ACKReadProfile{
		{}, {Measured: 8}, {Measured: 7, Progress: 5}, {Measured: 3, Progress: ACKReadMatched},
		{Measured: 1, Micros: [3]uint32{0, 1, 0}}, {Measured: 1, Saturated: 2},
		{Measured: 1, Saturated: 1}, {Measured: 1, Micros: [3]uint32{uint32(Window.Microseconds()) + 1, 0, 0}},
	} {
		if p.Valid() {
			t.Fatal("invalid read metadata accepted", p)
		}
	}
	p := ACKReadProfile{Progress: ACKReadComplete}
	p.Record(0, 2*time.Millisecond)
	p.Record(1, time.Millisecond)
	p.Record(2, time.Millisecond)
	v := Vector{Measured: 1 << ClientResponse}
	v.Micros[ClientResponse] = 3999
	if p.validForResponse(v) {
		t.Fatal("read spans exceeded containing response")
	}
	v.Micros[ClientResponse] = 4000
	if !p.validForResponse(v) {
		t.Fatal("disjoint spans rejected")
	}
	p.Record(0, time.Hour)
	if p.Micros[0] != 2000 {
		t.Fatal("later timing overwrote original")
	}
	var saturated ACKReadProfile
	saturated.Record(0, Window+time.Second)
	if !saturated.Valid() || saturated.Saturated != 1 {
		t.Fatal("saturation/presence lost")
	}
}

func TestACKReadSharesProbeAndCannotOverwriteOrLeakToFirstInput(t *testing.T) {
	c, ctx, out := collected(t)
	p := Begin(ctx, "receiver", "s", "e", time.Now())
	Backend(p, "installed")
	x, done := Entry(p)
	Record(x, ClientResponse, 2*time.Second)
	profile := ACKReadProfile{Micros: [3]uint32{1935000, 0, 1000}, Measured: 7, Progress: ACKReadHeader}
	RecordACKRead(x, &profile)
	if x.Value(sampleKey{}).(*sample).vector.ACKRead != nil {
		t.Fatal("unselected sample recorded read metadata")
	}
	if !WantWorkerApply(x) {
		t.Fatal("entry probe missing")
	}
	RecordACKRead(x, &profile)
	profile.Micros[0] = 1000
	RecordACKRead(x, &profile)
	done(nil)
	i, finish := Input(ctx, "receiver")
	finish(nil)
	RecordACKRead(i, &profile)
	Finish(p, "ok")
	s := (*out)[0]
	if !s.Valid() || s.Entry == nil || s.Entry.ACKRead == nil || s.Entry.ACKRead.Micros[0] != 1935000 || s.First.ACKRead != nil || s.Frames != 0 || c.workerApplyProbes != 1 {
		t.Fatal("read timing/probe escaped its original sample", s)
	}
}
