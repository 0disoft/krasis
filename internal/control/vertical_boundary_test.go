package control

import "testing"

func TestVerticalBoundaryUsesNormalMotionAndPreservesRearmAndHeldInput(t *testing.T) {
	for _, edge := range []ScreenEdge{ScreenEdgeTop, ScreenEdgeBottom} {
		t.Run(string(edge), func(t *testing.T) {
			d, err := NewBoundaryDetector(BoundaryConfig{Edge: edge, ScreenTop: -75, ScreenHeight: 900, RearmDistance: 32, AvoidCorners: true})
			if err != nil {
				t.Fatal(err)
			}
			at, direction := int32(-75), int32(-1)
			if edge == ScreenEdgeBottom {
				at, direction = 824, 1
			}
			outward := InputAction{Kind: InputPointerMove, DeltaY: direction}
			atAnchor := NormalizeEdgeHeight(500, -100, 1200)
			sample := func(a InputAction, y int32, h EdgeHeight, want bool) {
				t.Helper()
				got, fired, err := d.observe(a, y, h)
				if err != nil || fired != want || fired && (got.Edge != edge || got.X != at) {
					t.Fatalf("sample at %d: %+v, fired=%t, want=%t, err=%v", y, got, fired, want, err)
				}
			}
			sample(InputAction{Kind: InputPointerMove, DeltaX: 99}, at, atAnchor, false)
			sample(outward, at, 1, false)
			for _, held := range []struct {
				down, up InputActionKind
				code     uint32
			}{
				{InputKeyDown, InputKeyUp, 30}, {InputButtonDown, InputButtonUp, 1},
			} {
				sample(InputAction{Kind: held.down, Code: held.code}, at, 0, false)
				sample(outward, at, atAnchor, false)
				sample(InputAction{Kind: held.up, Code: held.code}, at, 0, false)
			}
			sample(outward, at, atAnchor, true)
			sample(outward, at, atAnchor, false)
			inward := InputAction{Kind: InputPointerMove, DeltaY: -direction}
			sample(inward, at-direction*31, atAnchor, false)
			sample(outward, at, atAnchor, false)
			sample(inward, at-direction*32, atAnchor, false)
			sample(outward, at, atAnchor, true)
		})
	}
}
