//go:build linux

package workspacehost

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	packageKit                = "org.freedesktop.PackageKit"
	packageTransaction        = packageKit + ".Transaction"
	pkOnlyTrusted      uint64 = 1 << 1
	pkSimulate         uint64 = 1 << 2
	pkUpdating         uint32 = 11
)

var errPackageTransaction = errors.New("PackageKit transaction failed")

type packageEvent struct {
	Info    uint32
	ID      string
	Summary string
}

func packageKitTransaction(ctx context.Context, bus *dbus.Conn, method string, interactive bool, args ...any) ([]packageEvent, error) {
	return observedPackageKitTransaction(ctx, bus, method, interactive, nil, args...)
}

func observedPackageKitTransaction(ctx context.Context, bus *dbus.Conn, method string, interactive bool, approval func(bool), args ...any) ([]packageEvent, error) {
	var owner string
	if err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.StartServiceByName", 0, packageKit, uint32(0)).Err; err != nil {
		return nil, err
	}
	if err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, packageKit).Store(&owner); err != nil {
		return nil, err
	}
	var path dbus.ObjectPath
	if err := bus.Object(owner, "/org/freedesktop/PackageKit").CallWithContext(ctx, packageKit+".CreateTransaction", 0).Store(&path); err != nil {
		return nil, err
	}
	transaction := bus.Object(owner, path)
	match := []dbus.MatchOption{dbus.WithMatchSender(owner), dbus.WithMatchObjectPath(path)}
	if approval == nil {
		match = append(match, dbus.WithMatchInterface(packageTransaction))
	}
	signals := make(chan *dbus.Signal, 64)
	bus.Signal(signals)
	defer bus.RemoveSignal(signals)
	if err := bus.AddMatchSignalContext(ctx, match...); err != nil {
		return nil, err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = bus.RemoveMatchSignalContext(cleanup, match...)
	}()
	if err := transaction.CallWithContext(ctx, packageTransaction+".SetHints", 0, []string{"interactive=" + strconv.FormatBool(interactive)}).Err; err != nil {
		return nil, err
	}
	return runObservedPackageKitTransaction(ctx, transaction, signals, method, approval, args...)
}

func runPackageKitTransaction(ctx context.Context, transaction dbus.BusObject, signals <-chan *dbus.Signal, method string, args ...any) ([]packageEvent, error) {
	return runObservedPackageKitTransaction(ctx, transaction, signals, method, nil, args...)
}

func runObservedPackageKitTransaction(ctx context.Context, transaction dbus.BusObject, signals <-chan *dbus.Signal, method string, approval func(bool), args ...any) ([]packageEvent, error) {
	if approval != nil {
		defer approval(false)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	finished := false
	defer func() {
		if finished {
			return
		}
		// A lost start reply does not cancel work already accepted by PackageKit.
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = transaction.CallWithContext(cleanup, packageTransaction+".Cancel", 0).Err
	}()
	if err := transaction.CallWithContext(ctx, packageTransaction+"."+method, 0, args...).Err; err != nil {
		return nil, err
	}
	var packages []packageEvent
	failed := false
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case event, ok := <-signals:
			if !ok {
				return nil, errPackageTransaction
			}
			if event.Sender != transaction.Destination() || event.Path != transaction.Path() {
				continue
			}
			switch event.Name {
			case "org.freedesktop.DBus.Properties.PropertiesChanged":
				if approval != nil && len(event.Body) == 3 && event.Body[0] == packageTransaction {
					properties, _ := event.Body[1].(map[string]dbus.Variant)
					if status, ok := properties["Status"].Value().(uint32); ok {
						const waitingForAuth uint32 = 31 // PK_STATUS_ENUM_WAITING_FOR_AUTH
						approval(status == waitingForAuth)
					}
				}
			case packageTransaction + ".Package":
				var p packageEvent
				if dbus.Store(event.Body, &p.Info, &p.ID, &p.Summary) != nil {
					return nil, errPackageTransaction
				}
				packages = append(packages, p)
			case packageTransaction + ".Packages":
				var batch []packageEvent
				if dbus.Store(event.Body, &batch) != nil {
					return nil, errPackageTransaction
				}
				packages = append(packages, batch...)
			case packageTransaction + ".ErrorCode":
				failed = true
			case packageTransaction + ".Finished":
				if len(event.Body) != 2 {
					return nil, errPackageTransaction
				}
				finished = true
				if failed || event.Body[0] != uint32(1) {
					return nil, errPackageTransaction
				}
				return packages, nil
			}
		}
	}
}

// PackageKit reports APT origin and suite in the fourth field. Keep this
// explicit action limited to the product's installed, signed preview channel.
const krasisAPTOrigin = "krasisubuntupreview-ubuntu-preview-"

func packageGeneration(version string) int {
	base, version, ok := strings.Cut(version, "~preview.g")
	if !ok {
		return 0
	}
	switch base {
	case "0.9.4", "1.0.0", "1.1.0", "1.2.0", "1.3.0", "1.4.0",
		"2.0.0", "2.1.0", "2.2.0", "2.3.0", "2.4.0", "2.5.0", "2.6.0", "2.7.0", "2.8.0", "2.9.0":
	default:
		return 0
	}
	g, r, ok := strings.Cut(version, "-")
	gen, err := strconv.Atoi(g)
	rev, revErr := strconv.Atoi(r)
	if !ok || err != nil || revErr != nil || gen < 1 || base != "0.9.4" && gen <= 678 || gen > 1000000 || rev < 1 || rev > 99 || strconv.Itoa(gen) != g || strconv.Itoa(rev) != r {
		return 0
	}
	return gen
}

func krasisAPTCandidate(packages []packageEvent, current int) (string, int, error) {
	var id string
	var generation int
	for _, p := range packages {
		fields := strings.Split(p.ID, ";")
		if len(fields) != 4 || fields[0] != "krasis-workspace" || fields[2] != "amd64" || fields[3] != krasisAPTOrigin {
			continue
		}
		n := packageGeneration(fields[1])
		if n == 0 {
			return "", 0, errPackageTransaction
		}
		// GetUpdates only lists upgrades over the version installed by APT.
		// Higher Debian revisions may retain the same Krasis generation.
		if n < current {
			continue
		}
		if id != "" && id != p.ID {
			return "", 0, errPackageTransaction
		}
		id, generation = p.ID, n
	}
	return id, generation, nil
}

func krasisOnlyUpgrade(packages []packageEvent, id string) bool {
	upgrade := false
	for _, p := range packages {
		switch p.Info {
		case pkUpdating:
			if p.ID != id {
				return false
			}
			upgrade = true
		case 12, 13, 14, 15, 19, 20: // install, remove, cleanup, obsolete, reinstall, downgrade
			return false
		}
	}
	return upgrade
}
