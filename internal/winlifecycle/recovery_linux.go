package winlifecycle

import (
	"context"
	"github.com/godbus/dbus/v5"
	"os"
)

func watchRecovery(ctx context.Context, wake func()) {
	bus, err := connectLoginBus(ctx)
	if err != nil {
		return
	}
	defer bus.close()
	if bus.match(ctx, dbus.WithMatchSender(loginName), dbus.WithMatchObjectPath(loginPath), dbus.WithMatchInterface(loginManager), dbus.WithMatchMember("PrepareForSleep")) != nil {
		return
	}
	// Restrict unlock and LockedHint notifications to this desktop session.
	var session dbus.ObjectPath
	method, arg := loginManager+".GetSessionByPID", any(uint32(os.Getpid()))
	if id := os.Getenv("XDG_SESSION_ID"); id != "" {
		method, arg = loginManager+".GetSession", id
	}
	bounded, cancel := context.WithTimeout(ctx, linuxCallBudget)
	body, err := bus.call(bounded, loginName, loginPath, method, arg)
	cancel()
	if err == nil && dbus.Store(body, &session) == nil && session.IsValid() {
		_ = bus.match(ctx, dbus.WithMatchSender(loginName), dbus.WithMatchObjectPath(session), dbus.WithMatchInterface(loginSession), dbus.WithMatchMember("Unlock"))
		_ = bus.match(ctx, dbus.WithMatchSender(loginName), dbus.WithMatchObjectPath(session), dbus.WithMatchInterface(propertiesInterface), dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchArg(0, loginSession))
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-bus.done():
			return
		case s, ok := <-bus.signals():
			if !ok {
				return
			}
			if recoverySignal(s, session) {
				wake()
			}
		}
	}
}

func recoverySignal(s *dbus.Signal, session dbus.ObjectPath) bool {
	if s == nil {
		return false
	}
	if s.Path == loginPath && s.Name == loginManager+".PrepareForSleep" {
		return len(s.Body) == 1 && s.Body[0] == false
	}
	if session == "" || s.Path != session {
		return false
	}
	if s.Name == loginSession+".Unlock" {
		return true
	}
	if s.Name != propertiesInterface+".PropertiesChanged" || len(s.Body) != 3 || s.Body[0] != loginSession {
		return false
	}
	changed, _ := s.Body[1].(map[string]dbus.Variant)
	return changed["LockedHint"].Value() == false
}
