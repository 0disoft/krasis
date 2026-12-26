package peer

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
	"github.com/0disoft/krasis/internal/transport"
)

func queuePosition(t *testing.T, q *inputFrameQueue, seq uint64, epoch string, a control.InputAction) {
	t.Helper()
	payload, e := transport.EncodeInputPayload(control.InputEnvelope{SessionID: "s", Epoch: epoch, Sequence: seq}, a)
	if e != nil {
		t.Fatal(e)
	}
	var item queuedInputFrame
	q.prepare(queuedSessionFrame{frame: transport.Frame{Kind: transport.MessageInput, Payload: payload}}, &item)
	if !q.push(&item) {
		t.Fatal("queue full")
	}
}
func TestPositionQueueBarriers(t *testing.T) {
	q := newInputFrameQueue()
	replaced := 0
	q.policy = &PositionPolicy{Enabled: true, Rect: control.MonitorRect{Width: 100, Height: 80}, Replaced: func() { replaced++ }}
	move := control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}
	for i, a := range []control.InputAction{
		move, move, {Kind: control.InputKeyDown, Code: 30}, move, {Kind: control.InputKeyUp, Code: 30},
		move, {Kind: control.InputWheel, DeltaY: 120}, move, {Kind: control.InputButtonDown, Code: 1}, move, move,
		{Kind: control.InputButtonUp, Code: 1}, move, move,
	} {
		queuePosition(t, q, uint64(i+1), "one", a)
	}
	queuePosition(t, q, 16, "one", move)
	queuePosition(t, q, 17, "two", move)
	if !q.push(&queuedInputFrame{queuedSessionFrame: queuedSessionFrame{frame: transport.Frame{Kind: transport.MessageHeartbeat}}}) {
		t.Fatal("heartbeat")
	}
	queuePosition(t, q, 18, "two", move)
	if replaced != 2 {
		t.Fatal("crossed barrier", replaced)
	}
	var order []uint64
	for {
		item, ok := q.pop()
		if !ok {
			break
		}
		if item.path.Count() > 0 {
			for i := range item.path.Count() {
				order = append(order, item.path.Envelope(i).Sequence)
			}
		} else {
			order = append(order, item.first.Sequence)
		}
	}
	if !slices.Equal(order, []uint64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 0, 18}) {
		t.Fatal(order)
	}
}

type positionSink struct {
	inputPort
	x     int32
	calls int
}

func (p *positionSink) MovePath(ctx context.Context, path control.PointerPath) error {
	x, _, ok := path.Target(control.MonitorRect{Width: 1920, Height: 1080}, p.x, 0)
	if !ok {
		return control.ErrInvalidInputAction
	}
	p.x = x
	p.calls++
	return nil
}
func TestPositionDispatch(t *testing.T) {
	p := &positionSink{}
	r, e := application.NewSessionRuntime(effectExecutor{}, p)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = r.GrantInbound(t.Context(), control.Event{Kind: control.EventInboundLeaseGranted, SessionID: "s", LeaseID: "l"}, "e", time.Now()); e != nil {
		t.Fatal(e)
	}
	q := newInputFrameQueue()
	q.policy = &PositionPolicy{Enabled: true, Rect: control.MonitorRect{Width: 1920, Height: 1080}}
	for i := range 1000 {
		queuePosition(t, q, uint64(i+1), "e", control.InputAction{Kind: control.InputPointerMove, DeltaX: 1})
	}
	item, ok := q.pop()
	if !ok || q.size != 0 {
		t.Fatal("not folded")
	}
	if e = r.HandlePositionPath(t.Context(), item.path, time.Now, time.Second); e != nil {
		t.Fatal(e)
	}
	if p.x != 1000 || p.calls != 1 || r.Snapshot().InputStream.NextSequence != 1001 {
		t.Fatal("missed movement")
	}
	if e = r.HandlePositionPath(t.Context(), item.path, time.Now, time.Second); e == nil || p.calls != 1 {
		t.Fatal("duplicate accepted")
	}
}

// Model an occupied native worker with identical arrival times in each run.
// Report the oldest blocked input separately from the age of the final target
// represented by each OS call. The latter cannot erase the original stall.
func TestPositionQueueStalls(t *testing.T) {
	for _, rate := range []int{1000, 4000} {
		for _, ms := range []int{50, 100, 200} {
			t.Run(fmt.Sprintf("%dHz-%dms", rate, ms), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					period := time.Second / time.Duration(rate)
					n := rate * ms / 1000
					for _, enabled := range []bool{false, true} {
						var ages, oldest []time.Duration
						q := newPositionQueue(&PositionPolicy{Enabled: enabled, Rect: control.MonitorRect{Width: 1920, Height: 1080}})
						for range 100 {
							start := time.Now()
							for i := range n {
								queuePosition(t, q, uint64(i+1), "e", control.InputAction{Kind: control.InputPointerMove, DeltaX: 1})
								time.Sleep(period)
							}
							queuePosition(t, q, uint64(n+1), "e", control.InputAction{Kind: control.InputKeyDown, Code: 30})
							consumed := 0
							for {
								item, ok := q.pop()
								if !ok {
									t.Fatal("lost key")
								}
								if item.count == 0 {
									if item.first.Sequence != uint64(n+1) || consumed != n || q.size != 0 {
										t.Fatal("event ordering")
									}
									break
								}
								if item.first.Sequence != uint64(consumed+1) {
									t.Fatal("lost position")
								}
								oldest = append(oldest, time.Since(start)-time.Duration(consumed)*period)
								consumed += item.count
								ages = append(ages, time.Since(start)-time.Duration(consumed-1)*period)
								time.Sleep(time.Millisecond)
							}
						}
						slices.Sort(ages)
						slices.Sort(oldest)
						rank := len(ages)*99/100 - 1
						t.Logf("replace=%t placements/stall=%d p99 oldest=%s latest=%s", enabled, len(ages)/100, oldest[rank], ages[rank])
						if !enabled && len(ages) != 100*n {
							t.Fatal("strict movement was merged")
						}
						if enabled && (len(ages) != 100 || ages[rank] != period) {
							t.Fatal("stale target")
						}
					}
				})
			})
		}
	}
}

func TestPositionQueueLongDrag(t *testing.T) {
	q := newPositionQueue(&PositionPolicy{Enabled: true, Rect: control.MonitorRect{Width: 1920, Height: 1080}})
	queuePosition(t, q, 1, "e", control.InputAction{Kind: control.InputButtonDown, Code: 1})
	for i := range 800 {
		queuePosition(t, q, uint64(i+2), "e", control.InputAction{Kind: control.InputPointerMove, DeltaX: int32(1 - 2*(i%2))})
	}
	queuePosition(t, q, 802, "e", control.InputAction{Kind: control.InputButtonUp, Code: 1})
	for seq := range 802 {
		item, ok := q.pop()
		if !ok || item.first.Sequence != uint64(seq+1) || item.path.Count() != 0 || item.count > 1 {
			t.Fatal("drag lost", seq)
		}
	}
}

func TestStrictPositionQueuePreservesEdgeReversal(t *testing.T) {
	for _, observe := range []bool{false, true} {
		var eligible int
		policy := &PositionPolicy{}
		if observe {
			policy.Replaced = func() { eligible++ }
		}
		q := newPositionQueue(policy)
		for i, dx := range []int32{8, -8} {
			queuePosition(t, q, uint64(i+1), "edge", control.InputAction{Kind: control.InputPointerMove, DeltaX: dx})
		}
		x := int32(98)
		for i := range 2 {
			item, ok := q.pop()
			if !ok || item.first.Sequence != uint64(i+1) || item.count != 1 || item.path.Count() != 0 {
				t.Fatal("strict move compacted")
			}
			x = min(99, x+item.move.DeltaX)
		}
		if x != 91 || observe && eligible != 1 {
			t.Fatal(x, eligible)
		}
	}
}

func TestPositionReceiptRetiredDrain(t *testing.T) {
	p := &positionSink{}
	r, err := application.NewSessionRuntime(effectExecutor{}, p)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err = r.GrantInbound(ctx, control.Event{Kind: control.EventInboundLeaseGranted, SessionID: "s", LeaseID: "l"}, "e", time.Now()); err != nil {
		t.Fatal(err)
	}
	for i, want := range []application.InputDisposition{application.InputDispositionApplied, application.InputDispositionRetiredDrained} {
		if i == 1 {
			if _, _, err = r.RevokeLocalReturn(ctx, control.ReturnIntent{SessionID: "s", Epoch: "e"}); err != nil {
				t.Fatal(err)
			}
		}
		var path control.PointerPath
		if !path.Append(control.MonitorRect{Width: 1920, Height: 1080}, control.InputEnvelope{SessionID: "s", Epoch: "e", Sequence: uint64(i + 1)}, control.InputAction{Kind: control.InputPointerMove, DeltaX: 1}) {
			t.Fatal("path")
		}
		if got, err := r.HandlePositionPathResult(ctx, path, time.Now, time.Second); err != nil || got != want || p.calls != 1 {
			t.Fatal(got, err, p.calls)
		}
	}
}
