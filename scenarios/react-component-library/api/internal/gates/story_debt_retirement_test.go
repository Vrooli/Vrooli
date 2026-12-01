package gates

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"react-component-library/internal/components"
)

func debtEntry(asset, key, version string) string {
	return fmt.Sprintf(`{"code":"catalog.story_coverage_missing","asset":%q,"key":%q,"version":%q,"reason":"missing in the fixture","owner":"unassigned"}`, asset, key, version)
}

// A release pays the debt entries bound to the version it supersedes, and the
// step that writes the release retires them: the list and its ceiling stay exact
// without anyone running a tool, and another asset's entries (stale or not) are
// none of this release's business.
func TestReleaseRetiresTheDebtItPaysAndOnlyThat(t *testing.T) {
	root := t.TempDir()
	writeBaseStyles(t, root)
	lazy := func(name string) map[string]string {
		return map[string]string{name + ".tsx": lazyPanelSource, "story.json": storyContractJSON("", anatomyStory)}
	}
	writeStoryVersion(t, root, "Panel", "1.0.0", `"latest":"1.0.0"`, lazy("Panel"))
	writeStoryVersion(t, root, "Other", "1.0.0", `"latest":"1.0.0"`, lazy("Other"))
	writeDebt(t, root, strings.Join([]string{
		debtEntry("components.panel", "axis:tone", "1.0.0"),
		debtEntry("components.panel", "state:one", "1.0.0"),
		debtEntry("components.other", "axis:tone", "1.0.0"),
		debtEntry("components.other", "state:gone", "1.0.0"),
	}, ","))

	// Panel is released as 1.0.1: everything measured on 1.0.0 is history.
	writeStoryVersion(t, root, "Panel", "1.0.1", `"latest":"1.0.1"`, lazy("Panel"))
	before, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(findingMessages(before.InformationalFindings), "components.panel@1.0.0 no longer matches") {
		t.Fatalf("without the retirement the superseded entries are stale: %s", findingMessages(before.InformationalFindings))
	}

	retire := NewReleaseDebtRetirer(root)
	if err := retire(context.Background(), components.Component{CatalogID: "components.panel", LibraryID: "react-component-library:Panel"}); err != nil {
		t.Fatal(err)
	}
	debt, err := loadStoryGateDebt(root)
	if err != nil {
		t.Fatal(err)
	}
	for id, entry := range debt.entries {
		if entry.Asset == "components.panel" {
			t.Errorf("the published asset's paid entry %s must leave with the release", id)
		}
	}
	if !debt.covers("catalog.story_coverage_missing", "components.other", "axis:tone", "1.0.0") || !debt.covers("catalog.story_coverage_missing", "components.other", "state:gone", "1.0.0") {
		t.Fatalf("another asset's entries are not this release's to retire: %+v", debt.entries)
	}
	ceiling, err := StoryGateDebtCeiling(root)
	if err != nil || ceiling != len(debt.entries) {
		t.Fatalf("the ceiling must drop with the entries: ceiling %d, entries %d, err %v", ceiling, len(debt.entries), err)
	}
	after, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(findingMessages(after.InformationalFindings), "components.panel@1.0.0 no longer matches") {
		t.Fatalf("a published asset leaves no stale entry behind: %s", findingMessages(after.InformationalFindings))
	}

	// Retiring again, or for an asset with no entries, removes nothing and keeps
	// the ceiling exact.
	if err := retire(context.Background(), components.Component{CatalogID: "components.panel"}); err != nil {
		t.Fatal(err)
	}
	if err := NewReleaseDebtRetirer(root)(context.Background(), components.Component{}); err != nil {
		t.Fatal(err)
	}
	if again, _ := loadStoryGateDebt(root); len(again.entries) != 2 {
		t.Fatalf("retiring is idempotent: %+v", again.entries)
	}
}

// A paid entry on the version that stays latest is retired too: the asset's own
// release is not required for a fixed finding to leave the list.
func TestRetireStoryGateDebtScopedToAnAssetKeepsLiveEntries(t *testing.T) {
	root := t.TempDir()
	writeBaseStyles(t, root)
	writeStoryVersion(t, root, "Panel", "1.0.0", `"latest":"1.0.0"`, map[string]string{"Panel.tsx": lazyPanelSource, "story.json": storyContractJSON("", anatomyStory)})
	writeDebt(t, root, debtEntry("components.panel", "axis:tone", "1.0.0")+","+debtEntry("components.panel", "state:gone", "1.0.0"))
	removed, err := RetireStoryGateDebt(root, "components.panel")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || !strings.Contains(removed[0], `"state:gone"`) {
		t.Fatalf("only the paid entry leaves: %v", removed)
	}
	ceiling, err := StoryGateDebtCeiling(root)
	if err != nil || ceiling != 1 {
		t.Fatalf("ceiling %d err %v, want 1", ceiling, err)
	}
}
