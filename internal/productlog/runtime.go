package productlog

// RuntimeSummary contains process-level counters and approximate worker progress,
// never input contents. Duration maxima are for this sampling interval; GC and
// runnable histograms use upper-bound buckets <=100us,1ms,10ms,100ms,1s,>1s.
// An idle socket can have a large read age without being faulty.
type RuntimeSummary struct {
	// Each pair holds p95 and p99 upper bounds in microseconds.
	// 0 means no samples and -1 denotes a value over 100 ms.
	QueuePercentileCaps     [2]int64 `json:"queuePercentileCaps"`
	DispatchPercentileCaps  [2]int64 `json:"dispatchPercentileCaps"`
	InjectionPercentileCaps [2]int64 `json:"injectionPercentileCaps"`
	// Stage histograms, in microseconds: <=250, 1000, 4000, 8000, 15000, 30000, 100000, >100000.
	QueueTimes                    [8]uint64 `json:"queueTimes"`
	InputDispatchTimes            [8]uint64 `json:"inputDispatchTimes"`
	InjectionTimes                [8]uint64 `json:"injectionTimes"`
	SourceObservationDroppedTotal uint64    `json:"sourceObservationDroppedTotal,omitempty"`

	HookCalls                 uint64          `json:"hookCalls"`
	HookTimingDroppedTotal    uint64          `json:"hookTimingDroppedTotal,omitempty"`
	RawInputs                 uint64          `json:"rawInputs"`
	QueueHighWatermark        uint64          `json:"queueHighWatermark"`
	QueueEnqueued             uint64          `json:"queueEnqueued"`
	QueueDequeued             uint64          `json:"queueDequeued"`
	QueueCoalesced            uint64          `json:"queueCoalesced"`
	QueueStaleDiscards        uint64          `json:"queueStaleDiscards"`
	QueueMaxResidenceMicros   int64           `json:"queueMaxResidenceMicros"`
	FrameReadBytes            uint64          `json:"frameReadBytes"`
	LastReadByteAgeMicros     int64           `json:"lastReadByteAgeMicros"`
	ReadByteObserved          bool            `json:"readByteObserved"`
	HookMaxMicros             int64           `json:"hookMaxMicros"`
	HookActiveMicros          int64           `json:"hookActiveMicros"`
	LastHookAgeMicros         int64           `json:"lastHookAgeMicros"`
	HookObserved              bool            `json:"hookObserved"`
	IntervalMicros            int64           `json:"intervalMicros"`
	HeapBytes                 uint64          `json:"heapBytes"`
	AllocatedBytes            uint64          `json:"allocatedBytes"`
	GCPauses                  [6]uint64       `json:"gcPauses"`
	RunnableDelays            [6]uint64       `json:"runnableDelays"`
	WorkingSetBytes           uint64          `json:"workingSetBytes"`
	WorkingSetKnown           bool            `json:"workingSetKnown"`
	CPUMicros                 uint64          `json:"cpuMicros"`
	CPUKnown                  bool            `json:"cpuKnown"`
	TimerLateMicros           int64           `json:"timerLateMicros"`
	SamplerTimerLateMicros    int64           `json:"samplerTimerLateMicros,omitempty"`
	ReadAgeMicros             int64           `json:"readAgeMicros"`
	DispatchAgeMicros         int64           `json:"dispatchAgeMicros"`
	DispatchKind              string          `json:"dispatchKind"`
	FramesReceived            uint64          `json:"framesReceived"`
	Dispatches                uint64          `json:"dispatches"`
	DispatchMaxMicros         int64           `json:"dispatchMaxMicros"`
	InjectionAgeMicros        int64           `json:"injectionAgeMicros"`
	InjectionMaxMicros        int64           `json:"injectionMaxMicros"`
	Injections                uint64          `json:"injections"`
	HeartbeatSendAgeMicros    int64           `json:"heartbeatSendAgeMicros"`
	HeartbeatReceiveAgeMicros int64           `json:"heartbeatReceiveAgeMicros"`
	HeartbeatSent             bool            `json:"heartbeatSent"`
	HeartbeatReceived         bool            `json:"heartbeatReceived"`
	SlowDispatch              [5]DispatchSpan `json:"slowDispatch,omitzero"`
	SlowDispatchDropped       uint64          `json:"slowDispatchDropped,omitempty"`
}

func init() { allowed["runtime_summary"] = true }
func (s RuntimeSummary) valid() bool {
	for i, span := range s.SlowDispatch {
		if span != (DispatchSpan{}) && (!span.valid() || DispatchKindIndex(span.Kind) != i) {
			return false
		}
	}
	if s.HookMaxMicros < 0 || s.HookActiveMicros < 0 || s.LastHookAgeMicros < 0 || s.QueueMaxResidenceMicros < 0 || s.SamplerTimerLateMicros < 0 {
		return false
	}
	if s.IntervalMicros <= 0 || s.TimerLateMicros < 0 || s.ReadAgeMicros < 0 || s.LastReadByteAgeMicros < 0 || s.DispatchAgeMicros < 0 || s.DispatchMaxMicros < 0 || s.InjectionAgeMicros < 0 || s.InjectionMaxMicros < 0 || s.HeartbeatSendAgeMicros < 0 || s.HeartbeatReceiveAgeMicros < 0 {
		return false
	}
	if !s.WorkingSetKnown && s.WorkingSetBytes != 0 || !s.CPUKnown && s.CPUMicros != 0 {
		return false
	}
	switch s.DispatchKind {
	case "idle", "control", "input", "heartbeat", "disconnect", "unknown":
		return true
	}
	return false
}
func (l *Logger) Runtime(s RuntimeSummary) {
	if s.valid() {
		l.enqueueRecord(record{Code: "runtime_summary", Runtime: &s})
	}
}
