package appsettings

import (
	"fmt"
	"strings"
	"testing"
)

func TestWorkspaceRouteIsolation(t *testing.T) {
	root := t.TempDir()
	fp, site := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, mode := range []WorkspaceMode{WorkspaceHome, WorkspaceStudy} {
		if _, err := SetWorkspaceTargets(root, mode, WorkspaceTargets{InputPeer: fp}); err != nil {
			t.Fatal(err)
		}
	}
	selectMode := func(mode WorkspaceMode) {
		if _, err := SelectWorkspaceProfile(root, mode); err != nil {
			t.Fatal(err)
		}
	}
	selectMode(WorkspaceHome)
	_, save := WorkspaceRoute(root, fp, site)
	if save == nil {
		t.Fatal("missing route writer")
	}
	save("192.168.1.2:4242")
	if got, _ := WorkspaceRoute(root, fp, fp); got != "" {
		t.Fatal(got)
	}
	if got, writer := WorkspaceRoute(root, site, site); got != "" || writer != nil {
		t.Fatal("nonmember route")
	}
	selectMode(WorkspaceStudy)
	if got, _ := WorkspaceRoute(root, fp, site); got != "" {
		t.Fatal(got)
	}
	save("192.168.1.3:4242")
	selectMode(WorkspaceHome)
	if got, _ := WorkspaceRoute(root, fp, site); got != "192.168.1.2:4242" {
		t.Fatal(got)
	}
	for i := range routeLimit {
		_, add := WorkspaceRoute(root, fp, fmt.Sprintf("%064x", i))
		add("192.168.1.4:4242")
	}
	if routes, err := readRoutes(root); err != nil || len(routes) != routeLimit {
		t.Fatal(len(routes), err)
	}
	if got, _ := WorkspaceRoute(root, fp, site); got != "" {
		t.Fatal("old route retained")
	}
}
