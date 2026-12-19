package appsettings

import (
	"testing"
	"time"
)

func TestUpdateHistoryAcrossReplacement(t *testing.T) {
	base := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	lock, err := LockPreferences(base)
	check(err)
	defer lock.Close()
	for i := 600; i < 640; i++ {
		check(StartUpdate(base, i, i+1, "MANUAL", "IDLE"))
	}
	now := time.Now()
	check(UpdateRestarted(base, 640, now))
	check(UpdatePermission(base, 640, false, false, "REUSED"))
	check(UpdatePermission(base, 640, false, true, "READY"))
	check(UpdateResult(base, 640, "RECONNECTED", true, now.Add(time.Second)))
	check(UpdateResult(base, 640, "SUPERSEDED", true, now.Add(time.Minute)))
	check(UpdatePermission(base, 640, false, false, "EXPIRED"))
	rows, err := UpdateHistory(base)
	check(err)
	if len(rows) != 20 || rows[19].From != 620 {
		t.Fatalf("retention: %+v", rows)
	}
	e := rows[0]
	if e.Check != "MANUAL" || e.Install != "IDLE" || e.Capture != "REUSED" || e.Receiver != "READY" || e.Result != "RECONNECTED" || e.Finished-e.Restarted != 1000 {
		t.Fatalf("receipt: %+v", e)
	}
}

func TestUpdateHistoryUnconfirmedAndInvalid(t *testing.T) {
	base := t.TempDir()
	if err := UpdateRestarted(base, 640, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := StartUpdate(base, 640, 641, "AUTO", "UNKNOWN_SOURCE"); err == nil {
		t.Fatal("invalid source persisted")
	}
	rows, err := UpdateHistory(base)
	if err != nil || len(rows) != 1 || rows[0].Check != "UNKNOWN" || rows[0].From != 0 || rows[0].Install != "UNKNOWN" {
		t.Fatal(rows, err)
	}
	if err := write(base, updateHistoryName, []string{"bad"}); err != nil {
		t.Fatal(err)
	}
	if err := StartUpdate(base, 640, 641, "AUTO", "IDLE"); err == nil {
		t.Fatal("overwrote invalid history")
	}
}
func TestPackagePollDoesNotOverwriteExplicitIntent(t *testing.T) {
	base := t.TempDir()
	for _, mode := range []string{"NOW", "PACKAGE", "PACKAGE"} {
		if err := StartUpdate(base, 640, 641, "MANUAL", mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := UpdatePermission(base, 640, true, false, "INELIGIBLE"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateRestarted(base, 641, time.Now()); err != nil {
		t.Fatal(err)
	}
	rows, err := UpdateHistory(base)
	if err != nil || len(rows) != 1 || rows[0].Install != "NOW" || rows[0].Capture != "INELIGIBLE" {
		t.Fatal(rows, err)
	}
}
