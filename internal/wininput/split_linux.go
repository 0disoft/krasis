package wininput

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
	"github.com/godbus/dbus/v5"
)

type outputKey struct{ Connector, Vendor, Model, Serial string }
type outputMode struct {
	Name           string
	W, H           int32
	Refresh, Scale float64
	Scales         []float64
	Props          map[string]dbus.Variant
}
type outputState struct {
	Key   outputKey
	Modes []outputMode
	Props map[string]dbus.Variant
}
type logicalOutput struct {
	X, Y      int32
	Scale     float64
	Transform uint32
	Primary   bool
	Outputs   []outputKey
	Props     map[string]dbus.Variant
}

// SplitScreens reads Mutter's logical coordinates without opening an
// input session. Hardware identifiers stay local and are hashed together.
func (*Platform) SplitScreens(ctx context.Context) ([]v1.Screen, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	bus, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	defer bus.Close()
	object := bus.Object("org.gnome.Mutter.DisplayConfig", "/org/gnome/Mutter/DisplayConfig")
	var serial uint32
	var outputs []outputState
	var logical []logicalOutput
	var props map[string]dbus.Variant
	if err = object.CallWithContext(ctx, "org.gnome.Mutter.DisplayConfig.GetCurrentState", 0).Store(&serial, &outputs, &logical, &props); err != nil {
		return nil, err
	}
	mode, _ := props["layout-mode"].Value().(uint32)
	return splitLogicalScreens(serial, outputs, logical, mode)
}

func splitLogicalScreens(serial uint32, outputs []outputState, logical []logicalOutput, mode uint32) ([]v1.Screen, error) {
	if len(logical) == 0 || len(logical) > 16 || mode != 1 && mode != 2 {
		return nil, ErrDisplayGeometryChanged
	}
	active := map[outputKey]outputMode{}
	for _, o := range outputs {
		for _, m := range o.Modes {
			if m.Props["is-current"].Value() == true {
				if _, ok := active[o.Key]; ok {
					return nil, ErrDisplayGeometryChanged
				}
				active[o.Key] = m
			}
		}
	}
	screens := make([]v1.Screen, 0, len(logical))
	for _, l := range logical {
		if len(l.Outputs) != 1 || l.Transform > 3 || !(l.Scale > 0 && l.Scale <= 16) {
			return nil, ErrDisplayGeometryChanged
		}
		key := l.Outputs[0]
		m, ok := active[key]
		if !ok || key.Connector == "" {
			return nil, ErrDisplayGeometryChanged
		}
		delete(active, key)
		w, h := m.W, m.H
		if l.Transform%2 == 1 {
			w, h = h, w
		}
		if mode == 1 {
			w = int32(math.Round(float64(w) / l.Scale))
			h = int32(math.Round(float64(h) / l.Scale))
		}
		identity, _ := json.Marshal(key)
		s := v1.Screen{Physical: v1.SeedID("mutter", string(identity)), Stamp: uint64(serial) + 1, Rect: control.MonitorRect{Left: l.X, Top: l.Y, Width: w, Height: h}, ScaleMilli: uint32(math.Round(l.Scale * 1000)), Rotation: uint16(l.Transform * 90)}
		if !s.Valid() {
			return nil, ErrDisplayGeometryChanged
		}
		screens = append(screens, s)
	}
	return screens, nil
}
