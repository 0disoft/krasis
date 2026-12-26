package wininput

import (
	"errors"
	"fmt"
	"sync"

	"github.com/0disoft/krasis/internal/application"
	"github.com/0disoft/krasis/internal/control"
)

const ReturnIntentQueueCapacity = 1

const defaultReturnRearmDistance int32 = 32

type InputAdapter struct {
	first          *firstPosition
	returns        *returnBoundaryState
	entry          *cursorEntryState
	injection      application.InputPort
	previewMonitor control.MonitorRect
}

// NewInputAdapterWithInjection keeps entry transactions and return tracking
// local. The immutable delegate owns injection and cursor I/O; failures never
// fall back to ordinary SendInput/GetCursorPos/SetCursorPos.
func NewInputAdapterWithInjection(distance, screenWidth int32, port application.InputPort) (*InputAdapter, error) {
	if port == nil {
		return nil, ErrUnsupportedInput
	}
	adapter, err := NewInputAdapterWithReturnRearmDistance(distance, screenWidth)
	if err != nil {
		return nil, err
	}
	adapter.injection = port
	return adapter, nil
}

// SetPreviewMonitor is called before the Windows input adapter starts.
func (adapter *InputAdapter) SetPreviewMonitor(monitor control.MonitorRect) {
	adapter.previewMonitor = monitor
}

type cursorEntryState struct {
	rect         control.MonitorRect
	mu           sync.Mutex
	pending      bool
	enteredKnown bool
	previousX    int32
	previousY    int32
	enteredX     int32
	enteredY     int32
}

type returnBoundaryState struct {
	scroll                  explorerScroll
	mu                      sync.Mutex
	intent                  control.ReturnIntent
	sourceEdge              control.ScreenEdge
	armed                   bool
	returnReady             bool
	rearmDistance           int32
	edgeSpan                control.EdgeSpan
	screenTop, screenHeight int32
	pressed                 control.PressedState
	intents                 chan control.ReturnIntent
}

func newInputAdapter() *InputAdapter {
	adapter, err := newInputAdapterWithReturnRearmDistance(defaultReturnRearmDistance)
	if err != nil {
		panic(err)
	}
	return adapter
}

func NewInputAdapterWithReturnRearmDistance(distance, screenWidth int32) (*InputAdapter, error) {
	if screenWidth <= 1 {
		return nil, fmt.Errorf("%w: return screen width is invalid", ErrUnsupportedInput)
	}
	if distance >= screenWidth {
		return nil, fmt.Errorf("%w: return rearm distance must be smaller than the screen width", ErrUnsupportedInput)
	}
	return newInputAdapterWithReturnRearmDistance(distance)
}

func newInputAdapterWithReturnRearmDistance(distance int32) (*InputAdapter, error) {
	if distance <= cursorEntryInset {
		return nil, fmt.Errorf("%w: return rearm distance must be greater than cursor entry inset", ErrUnsupportedInput)
	}
	return &InputAdapter{
		returns: &returnBoundaryState{
			rearmDistance: distance,
			intents:       make(chan control.ReturnIntent, ReturnIntentQueueCapacity),
		},
		entry: &cursorEntryState{},
	}, nil
}

func (adapter *InputAdapter) CommitEntry() {
	state, err := adapter.cursorEntryState()
	if err != nil {
		return
	}
	state.mu.Lock()
	if adapter.first != nil && state.pending && state.enteredKnown {
		adapter.first.start(state)
	}
	state.clear()
	state.mu.Unlock()
}

func (adapter *InputAdapter) cursorEntryState() (*cursorEntryState, error) {
	if adapter == nil || adapter.entry == nil {
		return nil, errors.New("input adapter cursor entry is not initialized")
	}
	return adapter.entry, nil
}

func (state *cursorEntryState) clear() {
	state.rect = control.MonitorRect{}
	state.pending = false
	state.enteredKnown = false
	state.previousX = 0
	state.previousY = 0
	state.enteredX = 0
	state.enteredY = 0
}

func (adapter *InputAdapter) ArmReturn(intent control.ReturnIntent, sourceEdge control.ScreenEdge) error {
	state, err := adapter.returnState()
	if err != nil {
		return err
	}
	if err := intent.Validate(); err != nil {
		return err
	}
	if !sourceEdge.Valid() {
		return fmt.Errorf("%w: invalid return source edge", ErrUnsupportedInput)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	for {
		select {
		case <-state.intents:
		default:
			state.scroll.cancel()
			state.scroll = explorerScroll{}
			state.intent = intent
			state.sourceEdge = sourceEdge
			state.pressed = control.PressedState{}
			state.armed = true
			state.returnReady = false
			return nil
		}
	}
}

func (adapter *InputAdapter) RearmReturn(intent control.ReturnIntent) {
	state, err := adapter.returnState()
	if err != nil {
		return
	}
	state.mu.Lock()
	if state.intent.SessionID == intent.SessionID && state.intent.Epoch == intent.Epoch {
		state.armed = true
	}
	state.mu.Unlock()
}

func (adapter *InputAdapter) DisarmReturn(intent control.ReturnIntent) {
	state, err := adapter.returnState()
	if err != nil {
		return
	}
	state.mu.Lock()
	if state.intent.SessionID == intent.SessionID && state.intent.Epoch == intent.Epoch {
		state.armed = false
		state.returnReady = false
		state.scroll.cancel()
		state.intent = control.ReturnIntent{}
		state.sourceEdge = ""
		state.pressed = control.PressedState{}
	}
	state.mu.Unlock()
}

func (adapter *InputAdapter) ReturnIntents() <-chan control.ReturnIntent {
	if adapter == nil || adapter.returns == nil {
		return nil
	}
	return adapter.returns.intents
}

func (adapter *InputAdapter) recordReturnInput(token control.PressedToken, pressed bool) error {
	state, err := adapter.returnState()
	if err != nil {
		return err
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.armed {
		return nil
	}
	if pressed {
		_, err = state.pressed.RecordPress(token)
	} else {
		_, err = state.pressed.RecordRelease(token)
	}
	return err
}

func (adapter *InputAdapter) setReturnGeometry(top, height int32) {
	if adapter == nil || adapter.returns == nil {
		return
	}
	state := adapter.returns
	state.mu.Lock()
	state.screenTop, state.screenHeight = top, height
	state.mu.Unlock()
}

// SetReturnEdgeSpan is called before starting a session. The same local
// band governs capture in both the outbound and returning directions.
func (adapter *InputAdapter) SetReturnEdgeSpan(span control.EdgeSpan) {
	if adapter == nil || adapter.returns == nil {
		return
	}
	adapter.returns.mu.Lock()
	defer adapter.returns.mu.Unlock()
	adapter.returns.edgeSpan = span
}

func (adapter *InputAdapter) observeReturnPosition(pointerX, screenLeft, screenWidth int32, pointerY ...int32) error {
	state, err := adapter.returnState()
	if err != nil {
		return err
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.armed || state.pressed.Count() != 0 {
		return nil
	}
	position, start, extent := pointerX, screenLeft, screenWidth
	if state.sourceEdge.Vertical() {
		if len(pointerY) == 0 {
			return nil
		}
		position, start, extent = pointerY[0], state.screenTop, state.screenHeight
	}
	if extent <= state.rearmDistance && state.sourceEdge.Vertical() || extent <= 1 {
		return fmt.Errorf("%w: return screen extent is invalid", ErrUnsupportedInput)
	}
	end := int64(start) + int64(extent) - 1
	if end > int64(^uint32(0)>>1) {
		return fmt.Errorf("%w: return screen coordinates overflow int32", ErrUnsupportedInput)
	}
	if !state.returnReady {
		state.returnReady = returnBoundaryDepartedEntryEdge(
			state.sourceEdge,
			position,
			start,
			int32(end),
			state.rearmDistance,
		)
		return nil
	}
	reached := !state.sourceEdge.Low() && position <= start || state.sourceEdge.Low() && position >= int32(end)
	if !reached {
		return nil
	}
	intent := state.intent
	alongExtent := state.screenHeight
	if state.sourceEdge.Vertical() {
		alongExtent = screenWidth
		intent.Height = control.NormalizeEdgeHeight(pointerX, screenLeft, screenWidth)
	} else if len(pointerY) != 0 {
		intent.Height = control.NormalizeEdgeHeight(pointerY[0], state.screenTop, state.screenHeight)
	}
	if state.edgeSpan != (control.EdgeSpan{}) {
		height, ok := state.edgeSpan.Capture(intent.Height, alongExtent)
		if !ok {
			return nil // Sliding along the edge can still reach the shared band.
		}
		intent.Height = height
	}
	state.armed = false
	select {
	case state.intents <- intent:
	default:
	}
	return nil
}

func returnBoundaryDepartedEntryEdge(
	sourceEdge control.ScreenEdge,
	pointerX int32,
	left int32,
	right int32,
	distance int32,
) bool {
	switch sourceEdge {
	case control.ScreenEdgeRight, control.ScreenEdgeBottom:
		return int64(pointerX) >= int64(left)+int64(distance)
	case control.ScreenEdgeLeft, control.ScreenEdgeTop:
		return int64(pointerX) <= int64(right)-int64(distance)
	default:
		return false
	}
}

func (adapter *InputAdapter) returnState() (*returnBoundaryState, error) {
	if adapter == nil || adapter.returns == nil || adapter.returns.intents == nil {
		return nil, errors.New("input adapter return boundary is not initialized")
	}
	return adapter.returns, nil
}
