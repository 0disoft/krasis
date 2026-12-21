package labcli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/0disoft/krasis/internal/control"
	v1 "github.com/0disoft/krasis/internal/workspacev1"
)

func TestSplitEdit(t *testing.T) {
	id := func(k string) string { return v1.SeedID("test", k) }
	screen := v1.Screen{Physical: id("monitor"), Stamp: 1, ScaleMilli: 1000, Rect: control.MonitorRect{Width: 1920, Height: 1080}}
	plan := v1.Split{Revision: 2, Source: id("hub"), Screen: screen}
	for i, key := range []string{"b", "c"} {
		route := v1.Route{From: v1.Port{Display: id("origin"), Edge: control.ScreenEdgeRight, Span: control.EdgeSpan{Start: 2 + int32(i)*48, End: 49 + int32(i)*48}}, To: v1.Port{Display: id(key + "-screen"), Edge: control.ScreenEdgeLeft, Span: control.EdgeSpan{Start: 2, End: 98}}, Rearm: 64}
		plan.Segments = append(plan.Segments, v1.Segment{Target: id(key), PairDigest: id(key) + id(key), Route: route, Screen: screen})
	}
	file := filepath.Join(t.TempDir(), "draft.json")
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := Run(t.Context(), []string{"split-edit", file, "1", "2", "50"}, &out, &stderr, nil); code != exitUsage || out.Len() != 0 {
		t.Fatal("overlap accepted")
	}
	if code := Run(t.Context(), []string{"split-edit", file, "1", "3", "48"}, &out, &stderr, nil); code != exitSuccess {
		t.Fatal(code, stderr.String())
	}
	var result v1.Split
	if json.Unmarshal(out.Bytes(), &result) != nil || result.Revision != 3 || result.Segments[0].Route.From.Span.End != 48 {
		t.Fatal("bad draft")
	}
	if original, e := os.ReadFile(file); e != nil || !bytes.Equal(original, raw) {
		t.Fatal("edited source in place")
	}
}
