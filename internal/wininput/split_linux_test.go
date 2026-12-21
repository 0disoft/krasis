package wininput

import (
	"github.com/godbus/dbus/v5"
	"testing"
)

func TestSplitMutterGeometry(t *testing.T) {
	key := outputKey{Connector: "eDP-1"}
	mode := outputMode{W: 1920, H: 1080, Props: map[string]dbus.Variant{"is-current": dbus.MakeVariant(true)}}
	monitors := []outputState{{Key: key, Modes: []outputMode{mode}}}
	logical := []logicalOutput{{X: -720, Y: 10, Scale: 1.5, Transform: 1, Outputs: []outputKey{key}}}
	screens, err := splitLogicalScreens(5, monitors, logical, 1)
	if err != nil || len(screens) != 1 || screens[0].Rotation != 90 || screens[0].ScaleMilli != 1500 || screens[0].Rect.Width != 720 || screens[0].Rect.Height != 1280 || screens[0].Rect.Left != -720 {
		t.Fatal(screens, err)
	}
	physical, err := splitLogicalScreens(6, monitors, logical, 2)
	if err != nil || physical[0].Rect.Width != 1080 || physical[0].Stamp == screens[0].Stamp {
		t.Fatal(physical, err)
	}
	logical[0].Outputs = append(logical[0].Outputs, key)
	if _, err = splitLogicalScreens(7, monitors, logical, 1); err == nil {
		t.Fatal("mirror")
	}
}
