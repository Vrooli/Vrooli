package gates

import "testing"

// The five-stage pipeline asks whether evidence exists, not whether it shows a
// component. These tests pin the one measurement that separates the two.
func TestMountFindingsRejectABlankRenderAndAcceptARenderedStory(t *testing.T) {
	t.Parallel()
	asset := assetDoc{}
	asset.Asset.Kind = "component"

	// The reading the harness emitted for react-component-library:Toast 1.0.10,
	// whose specimen returns null: five stages green, nothing on the page.
	blank := mountFindings("/repo", "overlays.toast", "default", "", MountReading{MountMS: 2110.6}, asset)
	if len(blank) != 1 || blank[0].Code != "catalog.story_rendered" {
		t.Fatalf("a blank render must be one story_rendered finding, got %+v", blank)
	}
	// The reading for react-component-library:Banner 1.0.13, story "single".
	if rendered := mountFindings("/repo", "overlays.banner", "single", "", MountReading{MountMS: 2.8, Commits: 4, Nodes: 18}, asset); len(rendered) != 0 {
		t.Fatalf("a rendered story within budget must pass, got %+v", rendered)
	}
}

func TestMountFindingsHoldAStoryToItsKindsBudgetOrItsDeclaredOne(t *testing.T) {
	t.Parallel()
	slow := MountReading{MountMS: 20, Commits: 1, Nodes: 5}
	primitive := assetDoc{}
	primitive.Asset.Kind = "primitive"
	if findings := mountFindings("/repo", "p.a", "default", "", slow, primitive); len(findings) != 1 || findings[0].Code != "catalog.performance_budget" {
		t.Fatalf("20ms exceeds the primitive default budget: %+v", findings)
	}
	component := assetDoc{}
	component.Asset.Kind = "component"
	if findings := mountFindings("/repo", "c.a", "default", "", slow, component); len(findings) != 1 {
		t.Fatalf("20ms exceeds the component default budget: %+v", findings)
	}
	component.Budgets.MountMS = 40
	if findings := mountFindings("/repo", "c.a", "default", "", slow, component); len(findings) != 0 {
		t.Fatalf("an explicit budget replaces the default: %+v", findings)
	}
}

// A review sheet is a roll-up over other subjects and carries zero measurements by
// construction. Reading it as an empty render would fail every asset that has one.
func TestAggregateSubjectsAreExemptFromThePopulationCheck(t *testing.T) {
	t.Parallel()

	if !isAggregateSubject("review-sheet:single,stacked,chrome-match") {
		t.Fatal("review sheets must be recognised as aggregates")
	}
	for _, subject := range []string{"default", "single", "stacked", "chrome-match", ""} {
		if isAggregateSubject(subject) {
			t.Fatalf("subject %q is a rendered specimen, not an aggregate", subject)
		}
	}
}
