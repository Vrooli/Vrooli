package flows

import (
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestPlanDPadPathReturnsOneVerifiedMoveAtATime(t *testing.T) {
	snapshot := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Text: "Home", Bounds: [4]int{0, 0, 40, 40}, Focusable: true, Enabled: true, Focused: true},
		{Text: "Apps", Bounds: [4]int{60, 0, 100, 40}, Focusable: true, Enabled: true},
		{Text: "Settings", Bounds: [4]int{120, 0, 160, 40}, Focusable: true, Enabled: true},
	}}
	path, err := PlanDPadPath(snapshot, "Settings")
	if err != nil {
		t.Fatal(err)
	}
	if len(path) != 2 || path[0] != (DPadMove{Key: "KEYCODE_DPAD_RIGHT", ExpectedControl: "Apps"}) || path[1] != (DPadMove{Key: "KEYCODE_DPAD_RIGHT", ExpectedControl: "Settings"}) {
		t.Fatalf("unexpected path: %#v", path)
	}
}

func TestPlanDPadPathUsesCardinalScreenDirectionsAtBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name string
		from [4]int
		to   [4]int
		key  string
	}{
		{name: "right from left edge", from: [4]int{0, 20, 20, 40}, to: [4]int{20, 20, 40, 40}, key: "KEYCODE_DPAD_RIGHT"},
		{name: "left", from: [4]int{40, 20, 60, 40}, to: [4]int{20, 20, 40, 40}, key: "KEYCODE_DPAD_LEFT"},
		{name: "down from top edge", from: [4]int{20, 0, 40, 20}, to: [4]int{20, 20, 40, 40}, key: "KEYCODE_DPAD_DOWN"},
		{name: "up", from: [4]int{20, 40, 40, 60}, to: [4]int{20, 20, 40, 40}, key: "KEYCODE_DPAD_UP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
				{Text: "Start", Bounds: tc.from, Focusable: true, Enabled: true, Focused: true},
				{Text: "Target", Bounds: tc.to, Focusable: true, Enabled: true},
			}}
			path, err := PlanDPadPath(snapshot, "Target")
			if err != nil {
				t.Fatal(err)
			}
			if len(path) != 1 || path[0] != (DPadMove{Key: tc.key, ExpectedControl: "Target"}) {
				t.Fatalf("path=%#v, want one %s move with a target focus assertion", path, tc.key)
			}
		})
	}
}

func TestPlanDPadPathPrefersAndroidFocusBeamOverCloserDiagonal(t *testing.T) {
	snapshot := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Text: "Start", Bounds: [4]int{0, 0, 20, 20}, Focusable: true, Enabled: true, Focused: true},
		{Text: "Aligned", Bounds: [4]int{100, 0, 120, 20}, Focusable: true, Enabled: true},
		{Text: "Diagonal", Bounds: [4]int{25, 25, 45, 45}, Focusable: true, Enabled: true},
	}}
	path, err := PlanDPadPath(snapshot, "Aligned")
	if err != nil {
		t.Fatal(err)
	}
	want := []DPadMove{{Key: "KEYCODE_DPAD_RIGHT", ExpectedControl: "Aligned"}}
	if len(path) != len(want) || path[0] != want[0] {
		t.Fatalf("path=%#v, want Android-style beam route %#v", path, want)
	}
}

func TestPlanDPadPathVerticalBeamBeatsNearerOffBeamUnderDistanceRule(t *testing.T) {
	snapshot := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Text: "Start", Bounds: [4]int{0, 0, 20, 20}, Focusable: true, Enabled: true, Focused: true},
		{Text: "Beam", Bounds: [4]int{0, 50, 20, 70}, Focusable: true, Enabled: true},
		{Text: "CloseOffBeam", Bounds: [4]int{25, 40, 45, 60}, Focusable: true, Enabled: true},
	}}
	path, err := PlanDPadPath(snapshot, "Beam")
	if err != nil {
		t.Fatal(err)
	}
	if len(path) != 1 || path[0] != (DPadMove{Key: "KEYCODE_DPAD_DOWN", ExpectedControl: "Beam"}) {
		t.Fatalf("path=%#v, want Android's vertical beam preference", path)
	}
}

func TestPlanDPadPathVeryFarVerticalBeamLosesToCloserOffBeam(t *testing.T) {
	src := [4]int{0, 0, 20, 20}
	farBeam := [4]int{0, 100, 20, 120}
	nearOffBeam := [4]int{25, 40, 45, 60}
	if !isFocusCandidate(src, farBeam, 'y', 1) || !isFocusCandidate(src, nearOffBeam, 'y', 1) {
		t.Fatal("fixture must contain two downward candidates")
	}
	if !betterFocusCandidate(src, nearOffBeam, farBeam, 'y', 1) {
		t.Fatal("a very far vertical beam must lose to an off-beam candidate whose far edge is closer")
	}
}

func TestPlanDPadPathRejectsInvalidAndOverlappingBounds(t *testing.T) {
	start := strategy.SemanticElement{Text: "Start", Bounds: [4]int{0, 0, 20, 20}, Focusable: true, Enabled: true, Focused: true}
	for _, tc := range []struct {
		name     string
		elements []strategy.SemanticElement
	}{
		{name: "zero width", elements: []strategy.SemanticElement{start, {Text: "Target", Bounds: [4]int{20, 5, 20, 15}, Focusable: true, Enabled: true}}},
		{name: "negative origin", elements: []strategy.SemanticElement{start, {Text: "Target", Bounds: [4]int{-1, 25, 10, 35}, Focusable: true, Enabled: true}}},
		{name: "overlapping start and target", elements: []strategy.SemanticElement{start, {Text: "Target", Bounds: [4]int{10, 0, 30, 20}, Focusable: true, Enabled: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := PlanDPadPath(strategy.SemanticSnapshot{Elements: tc.elements}, "Target"); err == nil {
				t.Fatalf("unsafe spatial path accepted for %s", tc.name)
			}
		})
	}
}

func TestPlanDPadPathRejectsDuplicateTargetAndUnverifiableNoPath(t *testing.T) {
	start := strategy.SemanticElement{Text: "Start", Bounds: [4]int{0, 0, 20, 20}, Focusable: true, Enabled: true, Focused: true}
	duplicateTarget := []strategy.SemanticElement{start,
		{Text: "Target", Bounds: [4]int{30, 0, 50, 20}, Focusable: true, Enabled: true},
		{Text: "Target", Bounds: [4]int{60, 0, 80, 20}, Focusable: true, Enabled: true},
	}
	if _, err := PlanDPadPath(strategy.SemanticSnapshot{Elements: duplicateTarget}, "Target"); err == nil {
		t.Fatal("duplicate target label accepted")
	}
	noPath := []strategy.SemanticElement{start,
		{Text: "Target", Bounds: [4]int{10, 0, 30, 20}, Focusable: true, Enabled: true},
	}
	if _, err := PlanDPadPath(strategy.SemanticSnapshot{Elements: noPath}, "Target"); err == nil {
		t.Fatal("overlapping controls with no verifiable focus transition produced a path")
	}
}

func TestPlanDPadPathRejectsAmbiguousTargetAndTruncatedSnapshot(t *testing.T) {
	selected := true
	snapshot := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "A", Bounds: [4]int{0, 0, 10, 10}, Focusable: true, Enabled: true, Focused: true}, {Text: "Settings", Bounds: [4]int{20, 0, 30, 10}, Focusable: true, Enabled: true}, {Text: "Settings", Bounds: [4]int{40, 0, 50, 10}, Focusable: true, Enabled: true, Selected: &selected}}}
	if _, err := PlanDPadPath(snapshot, "Settings"); err == nil {
		t.Fatal("ambiguous target accepted")
	}
	snapshot.Truncated = true
	if _, err := PlanDPadPath(snapshot, "A"); err == nil {
		t.Fatal("truncated snapshot accepted")
	}
}
