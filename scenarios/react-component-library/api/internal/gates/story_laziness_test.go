package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// lazyPanelSource has one prop for every state the gate derives, so each test
// states exactly which requirements a set of stories does or does not meet.
const lazyPanelSource = `type PanelProps = { title: string; items: string[]; loading?: boolean; errorMessage?: string; disabled?: boolean; tone?: "quiet" | "loud"; };
export function Panel({ title, items, loading, errorMessage, disabled, tone }: PanelProps) {
  return <section data-loading={loading} aria-disabled={disabled} data-tone={tone}><h2>{title}</h2><em>{errorMessage}</em><ul>{items.map((item) => <li key={item}>{item}</li>)}</ul></section>;
}`

const (
	anatomyStory = `{"id":"default","name":"Default","role":"anatomy","args":{"title":"Plans","items":["a","b","c"],"tone":"quiet"}}`
	longTitle    = "A title that keeps going well past the width of any reasonable container so that it has to wrap or be truncated"
)

// unmetRequirements returns the requirement keys that story coverage reports
// missing for the stories, sorted.
func unmetRequirements(t *testing.T, header, stories string) []string {
	t.Helper()
	root := t.TempDir()
	writeStoryAsset(t, root, "Panel", map[string]string{
		"Panel.tsx":  lazyPanelSource,
		"story.json": storyContractJSON(header, stories),
	})
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var unmet []string
	for _, finding := range result.Findings {
		if finding.Code != "catalog.story_coverage_missing" {
			continue
		}
		switch {
		case strings.Contains(finding.Message, `axis story covers prop "`):
			unmet = append(unmet, "axis:"+between(finding.Message, `covers prop "`, `"`))
		default:
			unmet = append(unmet, "state:"+between(finding.Message, `renders the "`, `"`))
		}
	}
	sort.Strings(unmet)
	return unmet
}

func between(text, start, end string) string {
	_, rest, _ := strings.Cut(text, start)
	value, _, _ := strings.Cut(rest, end)
	return value
}

func TestStoryCoverageAcceptsOneStoryPerStateThatRendersIt(t *testing.T) {
	stories := strings.Join([]string{
		anatomyStory,
		`{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"title":"Plans","items":["a","b","c"],"tone":"loud"},"covers":{"tone":["loud"]}}`,
		`{"id":"empty","name":"Empty","role":"boundary","states":["empty"],"args":{"title":"","items":[]}}`,
		`{"id":"one","name":"One","role":"boundary","states":["one"],"args":{"title":"Plans","items":["a"]}}`,
		`{"id":"many","name":"Many","role":"boundary","states":["many"],"args":{"title":"Plans","items":["a","b","c","d","e"]}}`,
		`{"id":"overflow","name":"Overflow","role":"boundary","states":["overflow"],"args":{"title":"` + longTitle + `","items":["a","b"]}}`,
		`{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"title":"Plans","items":["a","b","c"],"loading":true}}`,
		`{"id":"error","name":"Error","role":"boundary","states":["error"],"args":{"title":"Plans","items":["a","b","c"],"errorMessage":"Could not load"}}`,
		`{"id":"disabled","name":"Disabled","role":"boundary","states":["disabled"],"args":{"title":"Plans","items":["a","b","c"],"disabled":true}}`,
	}, ",")
	if unmet := unmetRequirements(t, "", stories); len(unmet) != 0 {
		t.Fatalf("honest stories left %v unmet", unmet)
	}
}

func TestStoryCoverageOneStoryCannotStandForEveryState(t *testing.T) {
	// A single story names all seven states and differs from the anatomy on each
	// trigger prop with a token value (a different title, one item, loading true).
	stories := anatomyStory + `,{"id":"everything","name":"Everything","role":"boundary","states":["empty","one","many","overflow","loading","error","disabled"],"args":{"title":"Other","items":["x"],"loading":true,"errorMessage":"e","disabled":true}}`
	unmet := unmetRequirements(t, "", stories)
	// "everything" renders loading, error and disabled and one item, but one story
	// counts toward one state, and Other/x are neither empty nor overflowing nor many.
	if got := strings.Join(unmet, ","); !strings.Contains(got, "state:empty") || !strings.Contains(got, "state:many") || !strings.Contains(got, "state:overflow") {
		t.Fatalf("token values must not satisfy empty, many and overflow: %v", unmet)
	}
	met := 0
	for _, state := range []string{"loading", "error", "disabled", "one"} {
		if !strings.Contains(strings.Join(unmet, ","), "state:"+state) {
			met++
		}
	}
	if met != 1 {
		t.Fatalf("one story must count toward exactly one state, but %d of loading/error/disabled/one are met: %v", met, unmet)
	}
}

func TestStoryCoverageNonArgDifferencesOnlyProduceTheStatesTheyCan(t *testing.T) {
	// Same args as the anatomy, different geometry: only overflow can be produced
	// by width, and only when the story names it.
	for state, wantMet := range map[string]bool{"overflow": true, "loading": false, "empty": false, "many": false} {
		stories := anatomyStory + fmt.Sprintf(`,{"id":%q,"name":"S","role":"boundary","states":[%q],"args":{"title":"Plans","items":["a","b","c"],"tone":"quiet"},"geometry":{"width":"640px"}}`, state, state)
		unmet := strings.Join(unmetRequirements(t, "", stories), ",")
		if met := !strings.Contains(unmet, "state:"+state); met != wantMet {
			t.Errorf("geometry-only story naming %q: met = %v, want %v (unmet: %s)", state, met, wantMet, unmet)
		}
	}
}

func TestStoryCoverageAxisStoryMustRenderTheOptionItCovers(t *testing.T) {
	for name, test := range map[string]struct {
		story   string
		wantMet bool
	}{
		"renders the option":                      {`{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"title":"Plans","items":["a","b","c"],"tone":"loud"},"covers":{"tone":["loud"]}}`, true},
		"never sets the axis prop":                {`{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"title":"Other","items":["a","b","c"]},"covers":{"tone":["quiet","loud"]}}`, false},
		"covers options it does not render":       {`{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"title":"Plans","items":["a","b","c"],"tone":"loud"},"covers":{"tone":["quiet","loud"]}}`, false},
		"matrix needs a specimen that renders it": {`{"id":"tone","name":"Tone","role":"axis","axis":"tone","args":{"title":"Plans","items":["a","b","c"]},"covers":{"tone":["quiet","loud"]},"composition":{"specimen":{"module":"./story.tsx","export":"ToneMatrix"}}}`, true},
	} {
		unmet := strings.Join(unmetRequirements(t, "", anatomyStory+","+test.story), ",")
		if met := !strings.Contains(unmet, "axis:tone"); met != test.wantMet {
			t.Errorf("%s: axis met = %v, want %v (unmet: %s)", name, met, test.wantMet, unmet)
		}
	}
}

func waiverCodes(t *testing.T, notApplicable, stories string) (blocking, informational map[string]string) {
	t.Helper()
	root := t.TempDir()
	writeStoryAsset(t, root, "Panel", map[string]string{
		"Panel.tsx":  lazyPanelSource,
		"story.json": storyContractJSON(`,"notApplicable":{`+notApplicable+`}`, stories),
	})
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	blocking, informational = map[string]string{}, map[string]string{}
	for _, finding := range result.Findings {
		blocking[finding.Code] += finding.Message + "\n"
	}
	for _, finding := range result.InformationalFindings {
		informational[finding.Code] += finding.Message + "\n"
	}
	return blocking, informational
}

func TestStoryCoverageWaiversMustBeSpecificAndTrue(t *testing.T) {
	const errorReason = "The panel never produces an error itself, so its errorMessage is only ever set by the caller."
	// Honest, specific waiver of a state inferred from a name: allowed, and reported with its text.
	blocking, informational := waiverCodes(t, `"error":"`+errorReason+`"`, anatomyStory)
	for _, code := range []string{"catalog.story_waiver_vague", "catalog.story_waiver_duplicated", "catalog.story_waiver_reachable"} {
		if blocking[code] != "" {
			t.Errorf("honest waiver reported %s: %s", code, blocking[code])
		}
	}
	if !strings.Contains(informational["catalog.story_waiver"], errorReason) {
		t.Errorf("every waiver is reported with its text: %v", informational)
	}

	// A declared flag makes its state reachable by construction, whatever the waiver says.
	blocking, _ = waiverCodes(t, `"loading":"The panel renders synchronously, so its loading flag never turns on."`, anatomyStory)
	if !strings.Contains(blocking["catalog.story_waiver_reachable"], `boolean loading flag`) {
		t.Errorf("a component that declares loading can be loading, so the waiver is false: %v", blocking)
	}
	blocking, _ = waiverCodes(t, `"disabled":"A panel is never disabled, so the disabled state is moot here."`, anatomyStory)
	if blocking["catalog.story_waiver_reachable"] == "" {
		t.Errorf("a declared disabled flag cannot be waived by calling the state moot: %v", blocking)
	}

	// Vague: names neither the state nor a prop.
	blocking, _ = waiverCodes(t, `"error":"This does not apply to the panel in any case."`, anatomyStory)
	if !strings.Contains(blocking["catalog.story_waiver_vague"], `"error"`) {
		t.Errorf("a reason that names nothing must be vague: %v", blocking)
	}

	// Duplicated: one sentence for several states, even if it names one of them.
	same := "The panel never changes because error and disabled cannot happen."
	blocking, _ = waiverCodes(t, `"error":"`+same+`","disabled":"`+same+`"`, anatomyStory)
	if !strings.Contains(blocking["catalog.story_waiver_duplicated"], `"error"`) || !strings.Contains(blocking["catalog.story_waiver_duplicated"], `"disabled"`) {
		t.Errorf("one reason for two states must be flagged on both: %v", blocking)
	}

	// Reachable: an array the component renders can always be empty, one or many.
	blocking, _ = waiverCodes(t, `"empty":"The items list is always populated with at least one entry."`, anatomyStory)
	if blocking["catalog.story_waiver_reachable"] == "" {
		t.Errorf("an array's empty state cannot be waived: %v", blocking)
	}

	// Contradicted by what a story renders, even though the story never names the state.
	_, informational = waiverCodes(t, `"loading":"The panel renders synchronously, so its loading flag never turns on."`, anatomyStory+`,{"id":"busy","name":"Busy","role":"boundary","args":{"title":"Plans","items":["a","b","c"],"loading":true}}`)
	if !strings.Contains(informational["catalog.story_waiver_contradicted"], `"busy"`) {
		t.Errorf("a story that renders the waived state contradicts the waiver: %v", informational)
	}
}

func TestStoryCoverageFlagsArgsThatReachNoProp(t *testing.T) {
	root := t.TempDir()
	source := `import * as React from "react";
type CardProps = React.HTMLAttributes<HTMLElement> & { title: string; tone?: "quiet" | "loud" };
export function Card({ title, tone, ...rest }: CardProps) { return <section {...rest} data-tone={tone}><h2>{title}</h2></section>; }`
	stories := `{"id":"default","name":"Default","role":"anatomy","args":{"title":"Plans"}},
		{"id":"copy","name":"Copy","role":"boundary","args":{"title":"Plans","label":"never read","zzz":1}},
		{"id":"native","name":"Native","role":"boundary","args":{"title":"Plans","aria-label":"inherited","data-testid":"any","id":"x"}},
		{"id":"through-specimen","name":"Through specimen","role":"boundary","args":{"anything":"goes"},"composition":{"specimen":{"module":"./story.tsx","export":"Wrapped"}}}`
	writeStoryAsset(t, root, "Card", map[string]string{"Card.tsx": source, "story.json": storyContractJSON("", stories)})
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var unknown []string
	for _, finding := range result.Findings {
		if finding.Code == "catalog.story_arg_unknown" {
			unknown = append(unknown, between(finding.Message, `sets arg "`, `"`))
		}
	}
	sort.Strings(unknown)
	if got := strings.Join(unknown, ","); got != "label,zzz" {
		t.Fatalf("unknown args = %q, want label,zzz (inherited DOM props, data-* and specimen args are not judged)", got)
	}
}

func TestStoryCoverageRoutesDebtAndReportsStaleEntries(t *testing.T) {
	root := t.TempDir()
	writeStoryAsset(t, root, "Panel", map[string]string{
		"Panel.tsx":  lazyPanelSource,
		"story.json": storyContractJSON("", anatomyStory),
	})
	routed := func(entries string) (blocking, informational string) {
		writeDebt(t, root, entries)
		result, err := ValidateStoryCoverage(Scope{Root: root})
		if err != nil {
			t.Fatal(err)
		}
		return findingMessages(result.Findings), findingMessages(result.InformationalFindings)
	}
	blocking, _ := routed("")
	if !strings.Contains(blocking, `"tone"`) || !strings.Contains(blocking, `"empty"`) {
		t.Fatalf("with no debt the missing axis and empty state block: %q", blocking)
	}
	entries := panelDebt("1.0.0", "axis:tone", "state:empty", "state:overflow", "state:one", "state:many", "state:loading", "state:error", "state:disabled", "state:gone")
	blocking, informational := routed(entries)
	if blocking != "" {
		t.Fatalf("every listed requirement is routed, nothing blocks: %q", blocking)
	}
	if !strings.Contains(informational, "routed debt: ") || !strings.Contains(informational, `debt entry catalog.story_coverage_missing "state:gone" for components.panel@1.0.0`) {
		t.Fatalf("routed findings keep their text and a debt entry matching nothing is reported stale: %q", informational)
	}
}

func TestStoryGrammarFlagsStoriesThatAssertOnlyWhatTheAnatomyAsserts(t *testing.T) {
	root := t.TempDir()
	writeStoryGateAsset(t, root)
	stories := `{"id":"default","name":"Default","role":"anatomy","args":{"title":"Plans"},"expect":[{"kind":"text","value":"Plans"}]},
		{"id":"empty","name":"Empty","role":"boundary","states":["empty"],"args":{"title":""},"expect":[{"kind":"text","value":"Plans"}]},
		{"id":"long","name":"Long","role":"boundary","args":{"title":"` + strings.Repeat("long ", 20) + `"},"expect":[{"kind":"text","value":"Plans"},{"kind":"layout","noOverflow":true}]},
		{"id":"blank","name":"Blank","role":"boundary","rendersNothing":true,"args":{"title":""}}`
	writeStoryAsset(t, root, "Card", map[string]string{"Card.tsx": lazyPanelSource, "story.json": storyContractJSON("", stories)})
	result, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	var inherited []string
	for _, finding := range append(append([]Finding{}, result.Findings...), result.InformationalFindings...) {
		if finding.Code == "catalog.story_expectation_inherited" {
			inherited = append(inherited, between(finding.Message, `story "`, `"`))
		}
	}
	if len(inherited) != 1 || inherited[0] != "empty" {
		t.Fatalf("inherited = %v, want only the empty story (it adds an assertion nothing in the anatomy makes: long; blank asserts nothing by design)", inherited)
	}
}

func TestStoryCoverageAnInertStoryShowsNoStateOfItsOwn(t *testing.T) {
	loading := `{"id":"loading","name":"Loading","role":"boundary","args":{"title":"Plans","items":["a","b","c"],"loading":true}`
	honest := unmetRequirements(t, "", anatomyStory+","+loading+`}`)
	if strings.Contains(strings.Join(honest, ","), "state:loading") {
		t.Fatalf("a story whose args set loading to true meets loading: %v", honest)
	}
	inert := unmetRequirements(t, "", anatomyStory+","+loading+`,"inert":{"sameAs":"default","reason":"the loading flag only sets a data attribute here"}}`)
	if !strings.Contains(strings.Join(inert, ","), "state:loading") {
		t.Fatalf("a story declared to draw the same as the default cannot stand for loading: %v", inert)
	}
}

// The ceiling is data (library/story-gate-debt.max), written by every tool that
// writes the list: a publish that pays an entry lowers it with the entry. It
// guards growth and drift together, so a list longer than the ceiling is new
// work joining the debt, and a list shorter than it is a hand edit that left
// slack for the debt to grow back into. Raise it only for a new rule's one-time
// snapshot.
func TestStoryGateDebtOnlyShrinks(t *testing.T) {
	root := liveRoot(t)
	debt, err := loadStoryGateDebt(root)
	if err != nil {
		t.Fatal(err)
	}
	ceiling, err := StoryGateDebtCeiling(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(debt.entries); got > ceiling {
		t.Fatalf("story-gate-debt.json has %d entries, ceiling %d: new work must meet the gates, not join the debt list", got, ceiling)
	} else if got < ceiling {
		t.Fatalf("story-gate-debt.json has %d entries but story-gate-debt.max says %d: entries leave through `go run ./cmd/prune-story-debt` or a publish, which lower the ceiling with them", got, ceiling)
	}
}

// Every entry must be a live finding on the version it names: a paid entry, an
// entry for a version that is no longer latest, or one for an asset the gates no
// longer measure is stale, and stale is red so the list can only shrink by deletion.
func TestStoryGateDebtEntriesAllMatchALiveFinding(t *testing.T) {
	root := liveRoot(t)
	debt, err := loadStoryGateDebt(root)
	if err != nil {
		t.Fatal(err)
	}
	var stale []string
	results, err := runDebtGates(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		for _, finding := range result.InformationalFindings {
			if finding.Code == "catalog.story_gate_debt_stale" {
				stale = append(stale, finding.Message)
			}
		}
	}
	for _, entry := range debt.entries {
		if storyFindingStages[entry.Code].Gate == "" {
			t.Errorf("debt entry %+v names a code with no gate", entry)
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		t.Fatalf("%d debt entries match no live finding; run `go run ./cmd/prune-story-debt` from the api directory:\n%s", len(stale), strings.Join(stale, "\n"))
	}
}

func TestStoryFindingStagesNameRegisteredGates(t *testing.T) {
	for code, stage := range storyFindingStages {
		if _, registered := Lookup(stage.Gate); !registered {
			t.Errorf("%s is staged for gate %q, which is not registered", code, stage.Gate)
		}
	}
}

func TestStoryGateDebtRejectsIncompleteDuplicateAndUnstagedEntries(t *testing.T) {
	const complete = `{"code":"catalog.story_coverage_missing","asset":"components.panel","key":"axis:tone","version":"1.0.0","reason":"no axis story","owner":"unassigned"}`
	for name, entries := range map[string]string{
		"no reason":        strings.Replace(complete, `"reason":"no axis story",`, "", 1),
		"no owner":         strings.Replace(complete, `,"owner":"unassigned"`, "", 1),
		"no version":       strings.Replace(complete, `"version":"1.0.0",`, "", 1),
		"duplicate":        complete + "," + complete,
		"an unstaged code": strings.Replace(complete, "catalog.story_coverage_missing", "catalog.story_dom_twin", 1),
	} {
		root := t.TempDir()
		writeDebt(t, root, entries)
		if _, err := loadStoryGateDebt(root); err == nil {
			t.Errorf("%s: the debt list must refuse the entry", name)
		}
	}
	root := t.TempDir()
	writeDebt(t, root, complete)
	if _, err := loadStoryGateDebt(root); err != nil {
		t.Fatalf("a complete entry loads: %v", err)
	}
}

// Debt is the worklist of a release, not of the asset: when the asset publishes,
// the entries for the old version fall due and the new release meets the gates.
func TestStoryGateDebtIsBoundToTheReleasedVersionItWasMeasuredOn(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{"Panel.tsx": lazyPanelSource, "story.json": storyContractJSON("", anatomyStory)}
	writeStoryVersion(t, root, "Panel", "1.0.1", `"latest":"1.0.1"`, files)
	writeDebt(t, root, panelDebt("1.0.0", "axis:tone", "state:empty", "state:overflow", "state:one", "state:many", "state:loading", "state:error", "state:disabled"))
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) == 0 {
		t.Fatal("1.0.1 cannot borrow the debt measured on 1.0.0: its findings block")
	}
	if !strings.Contains(findingMessages(result.InformationalFindings), `debt entry catalog.story_coverage_missing "axis:tone" for components.panel@1.0.0 no longer matches`) {
		t.Fatalf("the entries for the superseded version are reported stale: %s", findingMessages(result.InformationalFindings))
	}
}

func writeDebt(t *testing.T, root, entries string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(storyGateDebtRelativePath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schemaVersion":1,"entries":[`+entries+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

// panelDebt lists coverage debt entries for components.panel@version.
func panelDebt(version string, keys ...string) string {
	entries := make([]string, len(keys))
	for i, key := range keys {
		entries[i] = fmt.Sprintf(`{"code":"catalog.story_coverage_missing","asset":"components.panel","key":%q,"version":%q,"reason":"missing in the fixture","owner":"unassigned"}`, key, version)
	}
	return strings.Join(entries, ",")
}
func TestStoryGateDebtNeverCoversAnOpenDraft(t *testing.T) {
	root := t.TempDir()
	// The released 1.0.0 and its open draft 1.0.1-draft.1 carry the same lazy contract.
	files := map[string]string{"Panel.tsx": lazyPanelSource, "story.json": storyContractJSON("", anatomyStory)}
	pointers := `"latest":"1.0.0","draft":"1.0.1-draft.1"`
	writeStoryVersion(t, root, "Panel", "1.0.0", pointers, files)
	writeStoryVersion(t, root, "Panel", "1.0.1-draft.1", pointers, files)
	writeDebt(t, root, panelDebt("1.0.0", "axis:tone", "state:empty", "state:overflow", "state:one", "state:many", "state:loading", "state:error", "state:disabled"))
	result, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range result.Findings {
		if !strings.Contains(finding.File, "1.0.1-draft.1") {
			t.Fatalf("a released version's finding is routed debt, not blocking: %s", finding.Message)
		}
	}
	for _, finding := range result.InformationalFindings {
		if strings.Contains(finding.File, "1.0.1-draft.1") && strings.HasPrefix(finding.Message, "routed debt") {
			t.Fatalf("an open draft must meet the gate, never borrow a debt entry: %s", finding.Message)
		}
	}
	if len(result.Findings) == 0 {
		t.Fatal("the open draft's unmet requirements must block")
	}
}

func TestPruneStoryGateDebtRemovesOnlyEntriesNoGateMatches(t *testing.T) {
	root := t.TempDir()
	writeBaseStyles(t, root)
	files := map[string]string{"Panel.tsx": lazyPanelSource, "story.json": storyContractJSON("", anatomyStory)}
	writeStoryVersion(t, root, "Panel", "1.0.0", `"latest":"1.0.0"`, files)
	writeDebt(t, root, panelDebt("1.0.0", "axis:tone", "state:gone")+","+panelDebt("0.9.0", "axis:tone"))
	removed, err := PruneStoryGateDebt(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 || !strings.Contains(strings.Join(removed, "\n"), `"state:gone" components.panel@1.0.0`) || !strings.Contains(strings.Join(removed, "\n"), "components.panel@0.9.0") {
		t.Fatalf("removed = %v, want the paid state and the superseded version", removed)
	}
	debt, err := loadStoryGateDebt(root)
	if err != nil {
		t.Fatalf("the pruned list still loads: %v", err)
	}
	if len(debt.entries) != 1 || !debt.covers("catalog.story_coverage_missing", "components.panel", "axis:tone", "1.0.0") {
		t.Fatalf("only the live entry remains: %+v", debt.entries)
	}
	if again, err := PruneStoryGateDebt(root); err != nil || again != nil {
		t.Fatalf("pruning twice removes nothing more: %v %v", again, err)
	}
}
