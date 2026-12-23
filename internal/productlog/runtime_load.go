package productlog

import "encoding/json"

// One partial interval on either side of a 30 second lookback.
const LoadLimit = 32

type LoadWindows []LoadWindow

// Host readings are asynchronous. The timestamp identifies their actual
// observation, including repeated readings when sampling is delayed.
type HostLoad struct {
	AtMicros      int64  `json:"atMicros"`
	CPUPercent    uint8  `json:"cpuPercent"`
	MemoryPercent uint8  `json:"memoryUsedPercent"`
	DiskMicros    uint64 `json:"diskMeanMicros"`
	CPUKnown      bool   `json:"cpuKnown"`
	MemoryKnown   bool   `json:"memoryKnown"`
	DiskKnown     bool   `json:"diskKnown"`
}

type LoadWindow struct {
	Begin     int64    `json:"beginMicros"`
	End       int64    `json:"endMicros"`
	Host      HostLoad `json:"host,omitzero"`
	Tick      int64    `json:"tickLateMaxUs"`
	Gate      int64    `json:"sendWaitMaxUs"`
	Write     int64    `json:"writeMaxUs"`
	Receive   int64    `json:"receiveMaxUs"`
	Sent      uint64   `json:"sent"`
	Received  uint64   `json:"received"`
	Depth     int64    `json:"queuePeak"`
	Residence int64    `json:"queueWaitMaxUs"`
	Injection int64    `json:"injectionMaxUs"`
	Dispatch  int64    `json:"inputDispatchMaxUs"`
	GC        uint8    `json:"gcPeakBucket"`
	Scheduler uint8    `json:"runnablePeakBucket"`
}

func (windows LoadWindows) valid(trigger int64) bool {
	if len(windows) > LoadLimit {
		return false
	}
	var previous int64
	for _, w := range windows {
		h := w.Host
		if w.Begin < 1 || w.Begin < previous || w.End <= w.Begin || w.End > trigger || w.End <= trigger-30_000_000 ||
			w.Depth < 0 || w.Depth > 64 || w.GC > 6 || w.Scheduler > 6 ||
			min(w.Tick, w.Gate, w.Write, w.Receive, w.Residence, w.Dispatch, w.Injection) < 0 ||
			h.AtMicros < 0 || h.AtMicros > w.End || h.AtMicros == 0 && h != (HostLoad{}) ||
			h.CPUPercent > 100 || h.MemoryPercent > 100 || !h.CPUKnown && h.CPUPercent != 0 ||
			!h.MemoryKnown && h.MemoryPercent != 0 || !h.DiskKnown && h.DiskMicros != 0 {
			return false
		}
		previous = w.End
	}
	return true
}

func (target *LoadWindows) UnmarshalJSON(data []byte) error {
	values, err := decodeSupportArray(data, LoadLimit, func(d *json.Decoder) (LoadWindow, error) {
		var w LoadWindow
		err := d.Decode(&w)
		return w, err
	})
	if err == nil {
		*target = values
	}
	return err
}
