package transport

import (
	"bytes"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/control"
)

func creditFrame(t *testing.T, r InputV4Result, applied bool) Frame {
	t.Helper()
	f, err := r.settled(applied).Frame()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestMotionCreditsExactOnce(t *testing.T) {
	tx := rangeStream()
	now := time.Now()
	c := newMotionCredits()
	one := motionSample(t, &tx, 1, delta(1, 1)).data
	group := packMotion([]motionPacket{motionSample(t, &tx, 2, delta(3, 1)), motionSample(t, &tx, 3, delta(-1, 1))})
	for _, data := range [][]byte{one, group} {
		if err := c.record(data, now, false); err != nil {
			t.Fatal(err)
		}
	}
	r := motionResult(one)
	r.Last = 2
	if c.accept(creditFrame(t, r, true), now) == nil {
		t.Fatal("partial batch")
	}
	if c.accept(creditFrame(t, motionResult(group), true), now) == nil {
		t.Fatal("skipped head")
	}
	r.Last = 3
	good := creditFrame(t, r, true)
	for i := range good.Payload {
		bad := Frame{Kind: MessageControl, Payload: bytes.Clone(good.Payload)}
		bad.Payload[i] ^= 1
		if c.accept(bad, now) == nil || c.size != 2 || c.samples != 0 {
			t.Fatal("accepted altered credit", i)
		}
	}
	if c.accept(good, now) != nil || c.size != 0 || c.samples != 1 {
		t.Fatal("prefix not settled")
	}
	if c.accept(good, now) == nil || c.samples != 1 {
		t.Fatal("duplicate")
	}
	for i := 4; i <= 5; i++ {
		data := motionSample(t, &tx, i, delta(1, 0)).data
		if c.record(data, now, false) != nil {
			t.Fatal("record")
		}
		r := motionResult(data)
		if i == 5 && c.accept(creditFrame(t, r, true), now) == nil {
			t.Fatal("credited retired entry")
		}
		if c.accept(creditFrame(t, r, false), now) != nil || c.samples != 1 {
			t.Fatal("retired drain earned credit")
		}
	}
}

func TestMotionCreditWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tx := rangeStream()
		c := newMotionCredits()
		w := motionWriter{queue: make(chan motionPacket, motionWindow), stop: make(chan struct{}), done: make(chan struct{}), credits: c}
		interrupted := make(chan struct{})
		w.interrupt = func() error { close(interrupted); return nil }
		sent := make(chan InputV4Result, motionSlots)
		go w.run(func(data []byte) error { sent <- motionResult(data); return nil })
		offer := func(seq int) {
			if err := w.offer(t.Context(), motionSample(t, &tx, seq, delta(1, 1)).data, false); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= shadowReceipts; i++ {
			offer(i)
			r := <-sent
			if c.accept(creditFrame(t, r, true), time.Now()) != nil {
				t.Fatal("shadow", i)
			}
		}
		var r InputV4Result
		for i := 1; i <= steadySlots; i++ {
			offer(shadowReceipts + i)
			m := <-sent
			if i == 1 {
				r = m
			} else if !r.extend(m) {
				t.Fatal("span")
			}
		}
		for i := 1; i <= motionWindow; i++ {
			offer(shadowReceipts + steadySlots + i)
		}
		synctest.Wait()
		if len(sent) != 0 || len(w.queue) != motionWindow {
			t.Fatal("drained before receipt")
		}
		if c.accept(creditFrame(t, r, true), time.Now()) != nil {
			t.Fatal("backlog receipt")
		}
		batch := <-sent
		if batch.First != r.Last+1 || batch.Last != r.Last+motionWindow {
			t.Fatal("lost pending path", batch)
		}
		for i := 1; i <= busySlots; i++ {
			offer(shadowReceipts + steadySlots + motionWindow + i)
			synctest.Wait()
		}
		if len(sent) != busySlots-1 || len(w.queue) != 1 {
			t.Fatal("busy window", len(sent), len(w.queue))
		}
		time.Sleep(FrameWriteTimeout)
		<-interrupted
		<-w.done
		if c.accept(creditFrame(t, batch, true), time.Now()) == nil {
			t.Fatal("late receipt")
		}
	})
}

func TestMotionCreditQuietRecovery(t *testing.T) {
	tx := rangeStream()
	c := newMotionCredits()
	now := time.Now()
	for i := 1; i <= shadowReceipts+1; i++ {
		data := motionSample(t, &tx, i, delta(1, 1)).data
		if err := c.record(data, now, false); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			continue
		}
		r := motionResult(data)
		if i == 2 {
			r.First = 1
		}
		if err := c.accept(creditFrame(t, r, true), now); err != nil {
			t.Fatal(err)
		}
		if c.target != busySlots {
			t.Fatal("grew early")
		}
	}
	if c.samples != shadowReceipts {
		t.Fatal("missing shadow sample")
	}
	data := motionSample(t, &tx, shadowReceipts+2, delta(1, 1)).data
	if err := c.record(data, now, false); err != nil {
		t.Fatal(err)
	}
	if err := c.accept(creditFrame(t, motionResult(data), true), now); err != nil || c.target != steadySlots {
		t.Fatal(err, c.target)
	}
}

func TestMotionCreditReceiptBoundaries(t *testing.T) {
	tx := rangeStream()
	data := packMotion([]motionPacket{motionSample(t, &tx, 1, delta(100, 1)), motionSample(t, &tx, 2, delta(-7, 1))})
	rect := control.MonitorRect{Width: 100, Height: 80}
	for _, scenario := range []string{"accepted", "retired", "partial", "epoch", "missing"} {
		first := control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: 1}
		c := PeerConnection{receipts: make(chan receivedMotion, 1)}
		if scenario != "missing" {
			c.receipts <- receivedMotion{motionResult(data), first}
		}
		if scenario == "epoch" {
			first.Epoch = "other"
		}
		var p control.PointerPath
		if !p.Append(rect, first, delta(100, 1)) {
			t.Fatal("first")
		}
		if scenario != "partial" && !p.Append(rect, p.Envelope(1), delta(-7, 1)) {
			t.Fatal("second")
		}
		r, err := c.motionReceipt(p, scenario != "retired")
		switch scenario {
		case "accepted":
			if err != nil || r.Credit != 2 || r.Outcome != InputReplaced {
				t.Fatal(r, err)
			}
		case "retired":
			if err != nil || r.Credit != 0 || r.Outcome != InputCancel {
				t.Fatal(r, err)
			}
		default:
			if err == nil {
				t.Fatal(scenario)
			}
		}
	}
}
