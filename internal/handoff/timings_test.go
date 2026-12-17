package handoff

import "testing"

func TestTimingWindowBoundedAndMeasured(t *testing.T) {
	var w TimingWindow
	s := Summary{Role: "source", End: "ok", Exchange: &ExchangeProfile{Schema: 1, Measured: 1}}
	for n := 1; n <= 256; n++ {
		s.Exchange.Micros[0] = uint32(n)
		w.Observe(s)
	}
	s.Incomplete = true
	w.Observe(s)
	s.Incomplete = false
	s.Exchange.Measured = 0
	w.Observe(s)
	if got := w.Report(); got != (TimingReport{128, 192, 250, 255}) {
		t.Fatal(got)
	}
}
