package peer

import (
	"container/list"
	"context"
	"errors"
	"runtime/trace"
	"sync"

	"github.com/0disoft/krasis/internal/control"
)

type WriteOperation func(FrameWriter) error

func cursorHeightForWriter(writer FrameWriter, height control.EdgeHeight) control.EdgeHeight {
	if capability, ok := writer.(interface{ SupportsCursorHeight() bool }); ok && capability.SupportsCursorHeight() {
		return height
	}
	return 0
}

// SessionWriteCoordinator serializes runtime decisions with their semantic
// frame writes for one authenticated peer connection.
type SessionWriteCoordinator struct {
	writer    FrameWriter
	heartbeat heartbeatEncoding
	pressure  *inputPressure
	check     *linkCheck
	mu        sync.Mutex
	busy      bool
	waiting   list.List
}

func NewSessionWriteCoordinator(writer FrameWriter) (*SessionWriteCoordinator, error) {
	if writer == nil {
		return nil, errors.New("session frame writer is required")
	}
	c := &SessionWriteCoordinator{writer: writer}
	if capability, ok := writer.(interface{ SupportsInputPressure() bool }); ok && capability.SupportsInputPressure() {
		c.pressure = &inputPressure{}
	}
	if capability, ok := writer.(interface{ SupportsLinkCheck() bool }); ok && capability.SupportsLinkCheck() {
		c.check = &linkCheck{}
	}
	return c, nil
}

type writeClass uint8

const (
	orderedWrite writeClass = iota
	motionWrite
	heartbeatWrite
)

type writeWaiter struct {
	ready  chan struct{}
	motion bool
}

// Only a trailing, unstarted motion may yield, once. All control operations,
// key/button edges and cleanup remain FIFO barriers. Never hold mu across
// a runtime decision, transport write, observer or wait.
func (c *SessionWriteCoordinator) acquire(ctx context.Context, class writeClass) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if !c.busy {
		c.busy = true
		c.mu.Unlock()
		return nil
	}
	w := &writeWaiter{ready: make(chan struct{}), motion: class == motionWrite}
	var entry *list.Element
	if tail := c.waiting.Back(); class == heartbeatWrite && tail != nil && tail.Value.(*writeWaiter).motion {
		tail.Value.(*writeWaiter).motion = false
		entry = c.waiting.InsertBefore(w, tail)
	} else {
		entry = c.waiting.PushBack(w)
	}
	c.mu.Unlock()
	select {
	case <-w.ready:
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		select {
		case <-w.ready:
			// Ownership was handed off concurrently. Pass it on without executing.
			c.releaseLocked()
		default:
			c.waiting.Remove(entry)
		}
		c.mu.Unlock()
		return ctx.Err()
	}
}

func (c *SessionWriteCoordinator) releaseLocked() {
	if next := c.waiting.Front(); next != nil {
		close(c.waiting.Remove(next).(*writeWaiter).ready)
	} else {
		c.busy = false
	}
}

func (c *SessionWriteCoordinator) release() {
	c.mu.Lock()
	c.releaseLocked()
	c.mu.Unlock()
}

func (coordinator *SessionWriteCoordinator) Execute(ctx context.Context, operation WriteOperation) error {
	return coordinator.execute(ctx, orderedWrite, operation)
}

func (coordinator *SessionWriteCoordinator) execute(ctx context.Context, class writeClass, operation WriteOperation) error {
	if coordinator == nil || coordinator.writer == nil {
		return errors.New("session write coordinator is not initialized")
	}
	if ctx == nil || operation == nil {
		return errors.New("session write context and operation are required")
	}
	waitRegion := trace.StartRegion(ctx, "krasis.peer.coordinator_wait")
	err := coordinator.acquire(ctx, class)
	waitRegion.End()
	if err != nil {
		return err
	}
	defer coordinator.release()
	if err := ctx.Err(); err != nil {
		return err
	}
	operationRegion := trace.StartRegion(ctx, "krasis.peer.coordinator_operation")
	defer operationRegion.End()
	return operation(coordinator.writer)
}
