package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"react-component-library/internal/components"
)

// StoryMeasurement is what a component test measured of one story.
type StoryMeasurement struct {
	// Drawn is the harness's drawn fingerprint: what the story paints (boxes,
	// colours, type, words), not its DOM, so an attribute nothing paints never
	// distinguishes two stories. Empty when the report states none.
	Drawn string
	// ContextFault describes a failed context check (the story wraps the
	// component in page chrome); empty when it passed or did not apply.
	ContextFault string
	// Console is what the story's declared behavior wrote to the console; nil
	// when no current report measured it.
	Console *ConsoleReading
	// Mount is the story's mount reading from its declared behavior; nil when no
	// current report measured it.
	Mount *MountReading
	// Rows are the story's fixture readings other than the ones at a viewport
	// width: its natural size, with a long word appended, and squeezed. Empty
	// when no current report measured the story.
	Rows []FixtureRow
	// Aliases are the harness's direct tries of the option aliases this story
	// carries: the story re-rendered with the prop at the aliased option and at
	// its target, and what each drew compared. Empty when no current report tried
	// any (a report that predates the probe, or a story that carries no alias).
	Aliases []AliasReading
	// Unrendered says the story never mounted, so it has no fixture readings; its
	// declared-behavior rows already report that.
	Unrendered bool
}

// AliasReading is the harness's try of one declared alias: Prop at Option drew as
// Prop at SameAs. Verdict is its word: pass (held), fail (drew differently), or
// unmeasured (it could not try); Detail says why for the last two.
type AliasReading struct {
	Prop, Option, SameAs string
	Verdict, Reason      string
	Detail               string
}

// FixtureRow is one fixture reading of a story. Kind is "natural", "stress" or
// "squeeze"; Checks answers every check the reading owes, a check the harness
// did not report included, as unmeasured.
type FixtureRow struct {
	Kind   string
	Checks []FixtureRowCheck
}

// FixtureRowCheck is one check of a fixture reading. Verdict is the harness's
// word: pass, warn, fail, na or unmeasured. Detail says what failed and a sample
// of it; Reason is the harness's reason code for the verdict.
type FixtureRowCheck struct {
	ID      string
	Verdict string
	Reason  string
	Detail  string
}

// ConsoleReading lists the console errors, uncaught page errors and failed
// requests a story produced; empty means measured clean.
type ConsoleReading struct {
	Errors []string
}

// MountReading is how long a story took to mount and what it drew.
type MountReading struct {
	MountMS float64
	Commits int
	Nodes   int
}

// storyMeasurements returns the measurements of every story of the version from
// its current report. A version with no current report, or whose report predates
// the harness's measurement, returns nothing: the render key still judges it, but
// no claim about what was drawn can be checked.
func storyMeasurements(scope Scope, libraryID, version string) (map[string]StoryMeasurement, error) {
	if scope.StoryMeasurements == nil || libraryID == "" {
		return nil, nil
	}
	return scope.StoryMeasurements(libraryID, version)
}

// storyDrawnHashes is storyMeasurements reduced to the drawn fingerprints.
func storyDrawnHashes(scope Scope, libraryID, version string) (map[string]string, error) {
	measurements, err := storyMeasurements(scope, libraryID, version)
	if err != nil || len(measurements) == 0 {
		return nil, err
	}
	return drawnHashesOf(measurements), nil
}

// drawnHashesOf reduces measurements to the drawn fingerprint of each story that
// has one.
func drawnHashesOf(measurements map[string]StoryMeasurement) map[string]string {
	hashes := make(map[string]string, len(measurements))
	for id, measurement := range measurements {
		if measurement.Drawn != "" {
			hashes[id] = measurement.Drawn
		}
	}
	return hashes
}

// libraryIDOfVersion reads the library id of the asset a version directory
// belongs to from its manifest.
func libraryIDOfVersion(versionDir string) string {
	data, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(versionDir)), "component.json"))
	if err != nil {
		return ""
	}
	var manifest struct {
		LibraryID string `json:"libraryId"`
	}
	_ = json.Unmarshal(data, &manifest)
	return manifest.LibraryID
}

// domTwinFindings compares what a version's stories drew, by the harness's drawn
// fingerprint (paint, boxes, type and words, not attributes nothing paints). Two
// stories with different args that draw the same thing are padding: they were
// added to put an enum option into some story, not to show something. A story
// that declares `inert` may draw the same as the story it names, and the claim
// is checked: a declaration whose two stories draw differently is a false claim.
//
// A twin is staged by the caller (blocking on an open draft); a contradiction
// is blocking because the author said something the measurement refutes.
func domTwinFindings(root, storyPath, assetID string, contract *components.StoryContract, analysis *components.StoryRenders, hashes map[string]string) (twins, contradicted, declared []Finding) {
	version := filepath.Base(filepath.Dir(storyPath))
	finding := func(code, message, remediation string) Finding {
		return Finding{Code: code, AssetID: assetID, File: repoRel(root, storyPath), Message: fmt.Sprintf("%s: %s", version, message), Remediation: remediation, DocsRef: "docs/concepts/STORY-CONTRACT.md#distinctness"}
	}
	byHash := map[string][]string{}
	for _, story := range contract.Stories {
		if hash := hashes[story.ID]; hash != "" {
			byHash[hash] = append(byHash[hash], story.ID)
		}
	}
	inertOf := map[string]string{}
	for _, story := range contract.Stories {
		if story.Inert != nil {
			inertOf[story.ID] = story.Inert.SameAs
		}
	}
	for _, story := range contract.Stories {
		hash := hashes[story.ID]
		if story.Inert != nil && (hash == "" || hashes[story.Inert.SameAs] == "") {
			// An inert story puts its option into coverage without showing anything of
			// its own, so the claim must be confirmed: with no current measurement of it
			// and the story it names, it is unverified, which blocks an open draft.
			advice := "Run the component tests when capture is cleared to verify both stories draw the same thing."
			if story.Axis != "" {
				left, right := analysis.Render(story.ID), analysis.Render(story.Inert.SameAs)
				changed := append(otherStoryArgs(left, right, story.Axis), left.DifferingInputs(right)...)
				if len(changed) > 0 {
					advice = fmt.Sprintf("Besides %s, these inputs differ from %q: %s. Align unrelated inputs before capture. %s", story.Axis, story.Inert.SameAs, strings.Join(changed, ", "), advice)
				}
			}
			twins = append(twins, finding("catalog.story_inert_unverified",
				fmt.Sprintf("story %q is declared inert (same as %q), but no current component test measured what both draw (%s)", story.ID, story.Inert.SameAs, story.Inert.Reason),
				advice))
			continue
		}
		if hash == "" {
			continue
		}
		if story.Inert != nil {
			other := hashes[story.Inert.SameAs]
			switch {
			case other != hash:
				contradicted = append(contradicted, finding("catalog.story_inert_contradicted",
					fmt.Sprintf("story %q is declared inert (same as %q) but the component test drew something different for it", story.ID, story.Inert.SameAs),
					fmt.Sprintf("Delete `inert` from story %q: the component does draw this condition differently, so it is a real story and needs its own expectation.", story.ID)))
			default:
				declared = append(declared, finding("catalog.story_inert",
					fmt.Sprintf("story %q is declared inert: it draws the same thing as %q (%s)", story.ID, story.Inert.SameAs, story.Inert.Reason), ""))
			}
			continue
		}
		group := byHash[hash]
		if len(group) < 2 {
			continue
		}
		earlier := ""
		for _, id := range group {
			if id == story.ID {
				break
			}
			if inertOf[id] == "" {
				earlier = id
				break
			}
		}
		if earlier == "" {
			continue
		}
		twins = append(twins, finding("catalog.story_dom_twin",
			fmt.Sprintf("story %q draws the same thing as story %q", story.ID, earlier),
			fmt.Sprintf("Delete story %q if the component draws its condition like %q (a story must show something the default does not), or declare `inert: {sameAs: %q, reason}` if it exists only to record an enum option or state the component draws identically.", story.ID, earlier, earlier)))
	}
	sort.SliceStable(twins, func(i, j int) bool { return twins[i].Message < twins[j].Message })
	return twins, contradicted, declared
}
