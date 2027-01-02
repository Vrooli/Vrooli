package navigationmemory

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestFingerprintFailsClosedWithoutStableNonEditableAnchors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		elements []strategy.SemanticElement
	}{
		{name: "empty"},
		{name: "editable only", elements: []strategy.SemanticElement{{Class: "android.widget.EditText", Editable: true, Text: "private text"}}},
		{name: "unlabeled traits only", elements: []strategy.SemanticElement{{Clickable: true, Focusable: true, Enabled: true}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Empty(t, Fingerprint(strategy.SemanticSnapshot{Elements: tc.elements}), "screens without stable anchors must be cache misses")
		})
	}
}

func TestFingerprintRetainsSelectionButIgnoresBoundsAndFocus(t *testing.T) {
	selected, unselected := true, false
	base := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{ResourceID: "settings", Class: "Button", Text: "Settings", Clickable: true, Enabled: true, Selected: &selected, Bounds: [4]int{0, 0, 10, 10}}}}
	shifted := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{ResourceID: "settings", Class: "Button", Text: "Settings", Clickable: true, Enabled: true, Selected: &selected, Focused: true, Bounds: [4]int{5, 5, 20, 20}}}}
	changedSelection := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{ResourceID: "settings", Class: "Button", Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected}}}
	require.Equal(t, Fingerprint(base), Fingerprint(shifted), "layout motion and volatile focus should not fragment known screens")
	require.NotEqual(t, Fingerprint(base), Fingerprint(changedSelection), "selection changes must produce a distinct screen fingerprint")
}

func TestGraphDoesNotRouteFromAnchorlessScreen(t *testing.T) {
	graph := New([]Transition{{From: "old-anchorless-fingerprint", Action: "click", Target: "Settings", To: "target", Evidence: "confirmed-run", Confirmed: true}})
	start := Fingerprint(strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Clickable: true, Enabled: true}}})
	path, found := graph.Route(start, map[string]bool{"target": true})
	require.Empty(t, start)
	require.False(t, found)
	require.Empty(t, path)
}

func TestComparisonFingerprintIgnoresSourceAndStructuralRepresentation(t *testing.T) {
	selected, unchecked := true, false
	standard := strategy.SemanticSnapshot{
		Source: "uiautomator_dump",
		Elements: []strategy.SemanticElement{
			{ResourceID: "launcher:id/settings", Class: "android.widget.Button", Text: "  Settings\n", Clickable: true, Enabled: true, Selected: &unchecked, Bounds: [4]int{0, 0, 20, 20}},
			{Class: "android.widget.FrameLayout", Bounds: [4]int{0, 0, 30, 30}},
			{Text: "Home", Class: "android.widget.TextView", Focused: true, Selected: &selected},
		},
	}
	compressed := strategy.SemanticSnapshot{
		Source: "uiautomator_dump_compressed",
		Elements: []strategy.SemanticElement{
			{ResourceID: "launcher:id/settings", Class: "android.widget.Button", Text: "Settings", Clickable: true, Enabled: true, Selected: &unchecked, Bounds: [4]int{20, 0, 40, 20}, Focused: true},
			{Text: "Home", Class: "android.widget.TextView", Selected: &selected, Bounds: [4]int{0, 0, 40, 20}},
		},
	}
	require.Equal(t, ComparisonFingerprint(standard), ComparisonFingerprint(compressed), "source label, class-only wrappers, bounds, and focus churn must not split the comparison key")
	require.NotEqual(t, Fingerprint(standard), Fingerprint(compressed), "the navigation replay fingerprint must remain stricter than the measurement key")
}

func TestComparisonFingerprintRetainsVisibleStateAndRedactsEditableNodes(t *testing.T) {
	selected, unselected := true, false
	base := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{ResourceID: "launcher:id/settings", Text: "Settings", Clickable: true, Enabled: true, Selected: &selected},
		{ResourceID: "login:id/password", Text: "not persisted", Editable: true},
	}}
	changedLabel := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{ResourceID: "launcher:id/settings", Text: "Display", Clickable: true, Enabled: true, Selected: &selected},
		{ResourceID: "login:id/password", Text: "different secret", Editable: true},
	}}
	changedSelection := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{ResourceID: "launcher:id/settings", Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected},
		{ResourceID: "login:id/password", Text: "another secret", Editable: true},
	}}
	changedClass := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{ResourceID: "launcher:id/settings", Text: "Settings", Class: "android.widget.TextView", Clickable: true, Enabled: true, Selected: &selected},
		{ResourceID: "login:id/password", Text: "different secret", Editable: true},
	}}
	require.NotEmpty(t, ComparisonFingerprint(base))
	require.NotEqual(t, ComparisonFingerprint(base), ComparisonFingerprint(changedLabel), "visible screen labels must distinguish task states")
	require.NotEqual(t, ComparisonFingerprint(base), ComparisonFingerprint(changedSelection), "selection state must distinguish task states")
	require.Equal(t, ComparisonFingerprint(base), ComparisonFingerprint(changedClass), "class-only representation changes must not split the cross-source measurement key")
	require.NotContains(t, ComparisonFingerprint(base), "not persisted", "only the digest is returned")
	require.Empty(t, ComparisonFingerprint(strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "secret", Editable: true}}}))
}

func TestComparisonAnchorSummaryPairsSerializationDuplicatesAndRedactsDeltas(t *testing.T) {
	selected, unselected := true, false
	standard := strategy.SemanticSnapshot{Source: "uiautomator_dump", Elements: []strategy.SemanticElement{
		{Text: "Settings", Class: "android.widget.FrameLayout", Clickable: true, Enabled: true, Selected: &selected, Bounds: [4]int{0, 0, 20, 20}},
		{Text: "Settings", Class: "android.widget.Button", Clickable: true, Enabled: true, Selected: &selected, Bounds: [4]int{0, 0, 20, 20}},
		{Text: "Display", Class: "android.widget.TextView", Enabled: true},
		{Text: "Secret Wi-Fi", Class: "android.widget.EditText", Editable: true},
	}}
	compressed := strategy.SemanticSnapshot{Source: "uiautomator_dump_compressed", Elements: []strategy.SemanticElement{
		{Text: "Display", Class: "android.widget.TextView", Enabled: true},
		{Text: "Settings", Class: "android.widget.Button", Clickable: true, Enabled: true, Selected: &selected, Bounds: [4]int{0, 0, 20, 20}},
	}}
	key := []byte("0123456789abcdef0123456789abcdef")
	left := SummarizeComparisonAnchors(standard, key)
	right := SummarizeComparisonAnchors(compressed, key)
	if plain := SummarizeComparisonAnchors(standard, nil); plain.Fingerprint == left.Fingerprint {
		t.Fatal("keyed full-state fingerprint must not expose the unkeyed digest")
	}
	require.Equal(t, left.Fingerprint, right.Fingerprint, "duplicate labeled wrappers and source metadata are serialization-only")
	require.Equal(t, 2, left.Counts.Total)
	require.Equal(t, 2, right.Counts.Total)
	require.Equal(t, left.KeyID, right.KeyID)
	require.Equal(t, left.AnchorMACs, right.AnchorMACs)
	require.NotContains(t, fmt.Sprint(left), "Settings")
	require.NotContains(t, fmt.Sprint(left), "Secret Wi-Fi")

	changedVisibleText := compressed
	changedVisibleText.Elements = append([]strategy.SemanticElement(nil), compressed.Elements...)
	changedVisibleText.Elements[0].Text = "Display & brightness"
	changed := SummarizeComparisonAnchors(changedVisibleText, key)
	require.NotEqual(t, left.Fingerprint, changed.Fingerprint, "visible text changes must stay excluded from timing pairs")
	removed, added, shared := ComparisonAnchorHashDelta(left.AnchorMACs, changed.AnchorMACs)
	require.Equal(t, 1, removed)
	require.Equal(t, 1, added)
	require.Equal(t, 1, shared)
	require.NotContains(t, fmt.Sprint(removed, added, changed.AnchorMACs), "Display & brightness")

	changedSelection := compressed
	changedSelection.Elements = append([]strategy.SemanticElement(nil), compressed.Elements...)
	changedSelection.Elements[1].Selected = &unselected
	require.NotEqual(t, left.Fingerprint, ComparisonFingerprint(changedSelection), "selected state changes must remain distinct")
	changedBounds := compressed
	changedBounds.Elements = append([]strategy.SemanticElement(nil), compressed.Elements...)
	changedBounds.Elements[1].Bounds = [4]int{30, 0, 50, 20}
	require.Equal(t, left.Fingerprint, SummarizeComparisonAnchors(changedBounds, key).Fingerprint, "layout bounds are not part of semantic equality")
}

func TestComparisonAnchorSummaryDropsOnlyNonActionableResourceIDOnlyAnchors(t *testing.T) {
	selected, unselected := true, false
	checked, unchecked := true, false
	standard := strategy.SemanticSnapshot{Source: "uiautomator_dump", Elements: []strategy.SemanticElement{
		{ResourceID: "launcher:id/settings", Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected},
		{ResourceID: "launcher:id/home", Description: "Home", Focusable: true, Enabled: true, Selected: &selected},
		{ResourceID: "launcher:id/state_only", Selected: &unselected},
		{ResourceID: "launcher:id/check_only", Checked: &checked},
	}}
	for i := 0; i < 11; i++ {
		standard.Elements = append(standard.Elements, strategy.SemanticElement{ResourceID: fmt.Sprintf("launcher:id/container_%d", i), Enabled: true})
	}
	compressed := strategy.SemanticSnapshot{Source: "uiautomator_dump_compressed", Elements: []strategy.SemanticElement{
		{ResourceID: "launcher:id/home", Description: "Home", Focusable: true, Enabled: true, Selected: &selected},
		{ResourceID: "launcher:id/settings", Text: "Settings", Clickable: true, Enabled: true, Selected: &unselected},
		{ResourceID: "launcher:id/state_only", Selected: &unselected},
		{ResourceID: "launcher:id/check_only", Checked: &checked},
	}}
	key := []byte("0123456789abcdef0123456789abcdef")
	standardSummary := SummarizeComparisonAnchors(standard, key)
	compressedSummary := SummarizeComparisonAnchors(compressed, key)
	require.Equal(t, standardSummary.Fingerprint, compressedSummary.Fingerprint, "resource-ID-only non-actionable wrappers omitted by compressed UIAutomator should not split measurement pairing")
	require.Equal(t, standardSummary.AnchorMACs, compressedSummary.AnchorMACs)
	require.Equal(t, 4, standardSummary.Counts.Total)
	require.Equal(t, 4, standardSummary.Counts.ResourceID)
	require.Equal(t, 2, standardSummary.Counts.Actionable)
	require.NotEqual(t, Fingerprint(standard), Fingerprint(compressed), "navigation replay identity must continue to retain the structural resource IDs")

	changedActionID := compressed
	changedActionID.Elements = append([]strategy.SemanticElement(nil), compressed.Elements...)
	changedActionID.Elements[0].ResourceID = "launcher:id/home_alt"
	require.NotEqual(t, compressedSummary.Fingerprint, SummarizeComparisonAnchors(changedActionID, key).Fingerprint, "actionable resource IDs remain part of comparison identity")

	changedSelection := compressed
	changedSelection.Elements = append([]strategy.SemanticElement(nil), compressed.Elements...)
	changedSelection.Elements[2].Selected = &selected
	require.NotEqual(t, compressedSummary.Fingerprint, SummarizeComparisonAnchors(changedSelection, key).Fingerprint, "selected state remains in comparison identity")

	changedChecked := compressed
	changedChecked.Elements = append([]strategy.SemanticElement(nil), compressed.Elements...)
	changedChecked.Elements[3].Checked = &unchecked
	checkedSummary := SummarizeComparisonAnchors(changedChecked, key)
	require.NotEqual(t, compressedSummary.Fingerprint, checkedSummary.Fingerprint, "checked state remains in comparison identity")
}

func TestGraphRouteIsDeterministicAcrossTransitionOrder(t *testing.T) {
	const start = "screen-start"
	const viaAlpha = "screen-alpha"
	const viaZulu = "screen-zulu"
	const goal = "screen-goal"
	edges := []Transition{
		{From: start, Action: "click", Target: "Zulu", To: viaZulu, Evidence: "zulu-start", Confirmed: true},
		{From: viaZulu, Action: "click", Target: "Continue", To: goal, Evidence: "zulu-end", Confirmed: true},
		{From: start, Action: "click", Target: "Alpha", To: viaAlpha, Evidence: "alpha-start", Confirmed: true},
		{From: viaAlpha, Action: "click", Target: "Continue", To: goal, Evidence: "alpha-end", Confirmed: true},
	}
	want := []Transition{edges[2], edges[3]}
	for _, candidate := range [][]Transition{edges, {edges[3], edges[1], edges[2], edges[0]}} {
		path, found := New(candidate).Route(start, map[string]bool{goal: true})
		require.True(t, found)
		require.Equal(t, want, path, "equal-length paths should use stable action/target ordering independent of insertion order")
	}
}

func TestGraphExcludesAmbiguousActionDestinationAndKeepsUnambiguousRoute(t *testing.T) {
	const start = "screen-start"
	const desired = "screen-desired"
	const unexpected = "screen-unexpected"
	const safeMiddle = "screen-safe-middle"
	directAmbiguous := Transition{From: start, Action: "click", Target: "Settings", To: desired, Evidence: "run-settings-goal", Confirmed: true}
	divergent := Transition{From: start, Action: " TAP ", Target: "  settings  ", To: unexpected, Evidence: "run-settings-other", Confirmed: true}
	safeFirst := Transition{From: start, Action: "home", Target: "Home", To: safeMiddle, Evidence: "run-home", Confirmed: true}
	safeSecond := Transition{From: safeMiddle, Action: "click", Target: "Settings", To: desired, Evidence: "run-safe-settings", Confirmed: true}

	for _, candidate := range [][]Transition{
		{directAmbiguous, divergent, safeFirst, safeSecond},
		{safeSecond, divergent, safeFirst, directAmbiguous},
	} {
		path, found := New(candidate).Route(start, map[string]bool{desired: true})
		require.True(t, found, "the independent unambiguous route remains available")
		require.Equal(t, []Transition{safeFirst, safeSecond}, path, "the conflicting Settings action must never win by insertion order")
	}
	path, found := New([]Transition{directAmbiguous, divergent}).Route(start, map[string]bool{desired: true})
	require.False(t, found, "a replay action with two observed destinations must be excluded")
	require.Empty(t, path)
}
