package productcli

import (
	"strings"
	"testing"
)

func TestMigrationArguments(t *testing.T) {
	op, plan := strings.Repeat("a", 32), strings.Repeat("b", 64)
	for _, args := range [][]string{{"check"}, {"layout-preview", "1"}, {"pair-status"}, {"status"}, {"status", op}, {"stage", "0", op, plan}, {"rollback", "2", op}} {
		if _, err := parseMigration(args); err != nil {
			t.Fatal(args, err)
		}
	}
	for _, args := range [][]string{nil, {"layout-preview", "0"}, {"layout-preview", "01"}, {"layout-preview", "1", op}, {"activate"}, {"pair-status", op}, {"stage", "00", op, plan}, {"rollback", "0", op}, {"stage", "1", op}, {"stage", "1", "", plan}, {"status", plan}} {
		if _, err := parseMigration(args); err == nil {
			t.Fatal(args)
		}
	}
}
