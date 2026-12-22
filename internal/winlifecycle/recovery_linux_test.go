package winlifecycle

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestRecoverySignalRequiresResumeOrLocalUnlock(t *testing.T) {
	const session dbus.ObjectPath = "/org/freedesktop/login1/session/a"
	for _, tc := range []struct {
		path dbus.ObjectPath
		name string
		body []any
		want bool
	}{
		{loginPath, loginManager + ".PrepareForSleep", []any{false}, true},
		{loginPath, loginManager + ".PrepareForSleep", []any{true}, false},
		{loginPath, loginManager + ".PrepareForSleep", nil, false},
		{session, loginSession + ".Unlock", nil, true},
		{session + "b", loginSession + ".Unlock", nil, false},
		{session, propertiesInterface + ".PropertiesChanged", []any{loginSession, map[string]dbus.Variant{"LockedHint": dbus.MakeVariant(false)}, []string{}}, true},
		{session, propertiesInterface + ".PropertiesChanged", []any{loginSession, map[string]dbus.Variant{"LockedHint": dbus.MakeVariant(true)}, []string{}}, false},
	} {
		if got := recoverySignal(&dbus.Signal{Path: tc.path, Name: tc.name, Body: tc.body}, session); got != tc.want {
			t.Fatal(tc.name, tc.path, got)
		}
	}
}
