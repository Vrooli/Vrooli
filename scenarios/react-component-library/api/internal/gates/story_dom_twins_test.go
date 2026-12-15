package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// measurementsOf is the report a test environment states: the given drawn hashes.
func measurementsOf(hashes map[string]string) map[string]StoryMeasurement {
	if len(hashes) == 0 {
		return nil
	}
	measured := make(map[string]StoryMeasurement, len(hashes))
	for id, hash := range hashes {
		measured[id] = StoryMeasurement{Drawn: hash}
	}
	return measured
}

// distinctnessWithHashes runs story-distinctness over a Card whose current
// report measured the given per-story drawn hashes (nil: no current report).
func distinctnessWithHashes(t *testing.T, stories string, hashes map[string]string) Result {
	return distinctnessAt(t, "1.0.0", `"latest":"1.0.0"`, stories, hashes)
}

// distinctnessAt is distinctnessWithHashes for a version laid out under the given
// release pointers (an open draft is "1.0.1-draft.1" with a draft pointer).
func distinctnessAt(t *testing.T, version, pointers, stories string, hashes map[string]string) Result {
	t.Helper()
	root := t.TempDir()
	storyPath := writeStoryVersion(t, root, "Card", version, pointers, map[string]string{"story.json": storyContractJSON("", stories)})
	manifest := `{"libraryId":"react-component-library:Card","catalogId":"components.card","assetKind":"component",` + pointers + `}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(storyPath))), "component.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := ValidateStoryDistinctness(Scope{Root: root, StoryMeasurements: func(libraryID, asked string) (map[string]StoryMeasurement, error) {
		if libraryID != "react-component-library:Card" || asked != version {
			t.Fatalf("hashes asked for %s@%s, want the Card's own version %s", libraryID, asked, version)
		}
		return measurementsOf(hashes), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

const domTwinStories = `
	{"id":"default","name":"Default","role":"anatomy","args":{"tone":"quiet"},"expect":[{"kind":"role","role":"region"}]},
	{"id":"loud","name":"Loud","role":"axis","axis":"tone","covers":{"tone":["loud"]},"args":{"tone":"loud"},"expect":[{"kind":"role","role":"region"}]}`

func TestStoryDistinctnessFlagsStoriesThatDrawTheSameThing(t *testing.T) {
	result := distinctnessWithHashes(t, domTwinStories, map[string]string{"default": "aaaa", "loud": "aaaa"})
	if len(result.Findings) != 0 {
		t.Fatalf("a twin is routed, not blocking: %+v", result.Findings)
	}
	if got := findingMessages(result.InformationalFindings); !strings.Contains(got, `story "loud" draws the same thing as story "default"`) {
		t.Fatalf("the twin must be named with the story it repeats: %q", got)
	}
	distinct := distinctnessWithHashes(t, domTwinStories, map[string]string{"default": "aaaa", "loud": "bbbb"})
	if len(distinct.Findings)+len(distinct.InformationalFindings) != 0 {
		t.Fatalf("stories that draw different things are not twins: %+v", distinct)
	}
}

func TestStoryDistinctnessChecksInertDeclarationsAgainstTheMeasuredDrawing(t *testing.T) {
	inert := strings.Replace(domTwinStories, `"role":"axis","axis":"tone"`, `"role":"axis","axis":"tone","inert":{"sameAs":"default","reason":"loud only changes a CSS variable this fixture does not draw"}`, 1)
	held := distinctnessWithHashes(t, inert, map[string]string{"default": "aaaa", "loud": "aaaa"})
	if len(held.Findings) != 0 || strings.Contains(findingMessages(held.InformationalFindings), "draws the same thing as story") {
		t.Fatalf("a true inert declaration is not padding: %+v", held)
	}
	if !strings.Contains(findingMessages(held.InformationalFindings), "declared inert") {
		t.Fatalf("a held declaration is reported with its reason: %+v", held.InformationalFindings)
	}
	refuted := distinctnessWithHashes(t, inert, map[string]string{"default": "aaaa", "loud": "bbbb"})
	if !strings.Contains(findingMessages(refuted.Findings), `story "loud" is declared inert`) {
		t.Fatalf("a declaration the measurement refutes blocks: %+v", refuted.Findings)
	}
}

func TestStoryDistinctnessJudgesNothingWithoutACurrentReport(t *testing.T) {
	result := distinctnessWithHashes(t, domTwinStories, nil)
	if len(result.Findings)+len(result.InformationalFindings) != 0 {
		t.Fatalf("no current report means no claim about the drawing to check: %+v", result)
	}
}

// An inert story puts its option into enum coverage without showing anything of
// its own. With no measurement to confirm it, it must not pass an open draft: the
// cheapest padding would otherwise be to declare every enum story inert.
func TestStoryDistinctnessDoesNotLetAnUnmeasuredInertDeclarationPassAnOpenDraft(t *testing.T) {
	inert := strings.Replace(domTwinStories, `"role":"axis","axis":"tone"`, `"role":"axis","axis":"tone","inert":{"sameAs":"default","reason":"loud only changes a CSS variable this fixture does not draw"}`, 1)
	draft := distinctnessAt(t, "1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`, inert, nil)
	if !hasCode(draft.Findings, "catalog.story_inert_unverified") {
		t.Fatalf("an unmeasured inert declaration on an open draft blocks: %+v", draft)
	}
	released := distinctnessWithHashes(t, inert, nil)
	if len(released.Findings) != 0 || !hasCode(released.InformationalFindings, "catalog.story_inert_unverified") {
		t.Fatalf("on a released version it is reported, never refuted and never blocking: %+v", released)
	}
	partial := distinctnessAt(t, "1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`, inert, map[string]string{"loud": "aaaa"})
	if !hasCode(partial.Findings, "catalog.story_inert_unverified") {
		t.Fatalf("a claim whose named story was not measured is unverified too: %+v", partial)
	}
}

func TestStoryDistinctnessBlocksTwinsOnAnOpenDraftOnly(t *testing.T) {
	twins := map[string]string{"default": "aaaa", "loud": "aaaa"}
	draft := distinctnessAt(t, "1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`, domTwinStories, twins)
	if !strings.Contains(findingMessages(draft.Findings), `story "loud" draws the same thing`) {
		t.Fatalf("padding on an open draft can still be deleted, so it blocks: %+v", draft)
	}
	released := distinctnessWithHashes(t, domTwinStories, twins)
	if len(released.Findings) != 0 || !strings.Contains(findingMessages(released.InformationalFindings), "draws the same thing") {
		t.Fatalf("a released version's twin is routed, not blocking: %+v", released)
	}
}

func TestInertComparisonIdentifiesUnrelatedInputsBeforeCapture(t *testing.T) {
	stories := strings.Replace(domTwinStories, `"role":"axis","axis":"tone"`, `"role":"axis","axis":"tone","inert":{"sameAs":"default","reason":"tone only changes an unused CSS variable here"}`, 1)
	stories = strings.Replace(stories, `"args":{"tone":"quiet"}`, `"args":{"tone":"quiet","items":[{"status":"Needs review"}]}`, 1)
	stories = strings.Replace(stories, `"args":{"tone":"loud"}`, `"args":{"tone":"loud","items":[{}],"query":"new"}`, 1)
	result := distinctnessAt(t, "1.0.1-draft.1", `"latest":"1.0.0","draft":"1.0.1-draft.1"`, stories, nil)
	for _, finding := range result.Findings {
		if finding.Code == "catalog.story_inert_unverified" && strings.Contains(finding.Remediation, `Besides tone, these inputs differ from "default": items, query.`) {
			return
		}
	}
	t.Fatalf("missing comparison guidance: %+v", result.Findings)
}
