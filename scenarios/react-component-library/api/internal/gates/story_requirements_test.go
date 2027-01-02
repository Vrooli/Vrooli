package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"react-component-library/internal/components"
)

// surfaceOf derives the prop surface of a one-component version with the
// TypeScript compiler. The source must export a component named Probe.
func surfaceOf(t *testing.T, source string) components.PropSurface {
	t.Helper()
	root := t.TempDir()
	versionDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Probe", "versions", "1.0.0")
	if err := os.MkdirAll(versionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "Probe.tsx"), []byte(`import * as React from "react";`+"\n"+source), 0o600); err != nil {
		t.Fatal(err)
	}
	surfaces, err := derivePropSurfaces(Scope{Root: root}, []storyVersion{{AssetID: "components.probe", VersionDir: versionDir}})
	if err != nil {
		t.Fatal(err)
	}
	return surfaces[versionDir]
}

func requirementStates(requirements []storyRequirement) map[string]storyRequirement {
	byKey := map[string]storyRequirement{}
	for _, requirement := range requirements {
		byKey[fmt.Sprintf("%d:%s", requirement.Kind, requirement.State)] = requirement
	}
	return byKey
}

func requirementKey(kind requirementKind, state string) string {
	return fmt.Sprintf("%d:%s", kind, state)
}

func derive(t *testing.T, source string) map[string]storyRequirement {
	t.Helper()
	return requirementStates(deriveStoryRequirements(surfaceOf(t, source), nil))
}

func TestDeriveStoryRequirementsNamesTheTriggeringProp(t *testing.T) {
	source := `type CardProps = {
		status?: "ready" | "error";
		children?: React.ReactNode;
		disabled?: boolean;
		items?: string[];
		loading?: boolean;
		errorMessage?: string;
	}
	export function Probe({ items, children, errorMessage }: CardProps) { return <div>{children}{errorMessage}{items?.map((item) => <i key={item}>{item}</i>)}</div>; }`
	required := derive(t, source)
	for key, wantProp := range map[string]string{
		requirementKey(requireAnatomy, "anatomy"): "",
		requirementKey(requireAxis, "status"):     "status",
		requirementKey(requireState, "empty"):     "children",
		requirementKey(requireState, "overflow"):  "children",
		requirementKey(requireState, "loading"):   "loading",
		requirementKey(requireState, "error"):     "status",
		requirementKey(requireState, "disabled"):  "disabled",
		requirementKey(requireState, "one"):       "items",
		requirementKey(requireState, "many"):      "items",
	} {
		requirement, found := required[key]
		if !found {
			t.Errorf("requirement %q missing: %#v", key, required)
			continue
		}
		if wantProp != "" && !strings.Contains(requirement.triggerText(), `"`+wantProp+`"`) {
			t.Errorf("requirement %q names %q, want prop %q", key, requirement.triggerText(), wantProp)
		}
	}
	if got := required[requirementKey(requireState, "error")].triggerText(); !strings.Contains(got, `"errorMessage"`) {
		t.Errorf("error requirement %q should also name errorMessage", got)
	}
}

func TestDeriveStoryRequirementsIgnoresSourceWordsThatAreNotProps(t *testing.T) {
	// "loading", "query" and "request" appear in the source but no prop makes the
	// component loadable, so no loading or error story is required.
	source := `type BadgeProps = { tone?: "quiet" | "loud"; };
	export function Probe(props: BadgeProps) { const query = "request"; return <b data-tone={props.tone}>{"loading" + query}</b>; }`
	required := derive(t, source)
	for _, state := range []string{components.StoryStateLoading, components.StoryStateError, components.StoryStateEmpty, components.StoryStateDisabled} {
		if _, found := required[requirementKey(requireState, state)]; found {
			t.Errorf("state %q required without a triggering prop", state)
		}
	}
}

func TestDeriveStoryRequirementsReadsLoadingAndErrorFromEnumOptions(t *testing.T) {
	required := derive(t, `type PanelProps = { status?: "idle" | "pending" | "error"; };
	export function Probe({ status }: PanelProps) { return <p>{status}</p>; }`)
	loading := required[requirementKey(requireState, "loading")]
	if len(loading.Triggers) != 1 || loading.Triggers[0].Option != "pending" {
		t.Fatalf("loading requirement = %#v, want the pending option of status", loading)
	}
	if _, found := required[requirementKey(requireState, "error")]; !found {
		t.Fatalf("error option of status did not require an error state: %#v", required)
	}
}

func TestDeriveStoryRequirementsReadsOnlyPropsThatReachTextAsContent(t *testing.T) {
	// What decides content is where the compiler sees the prop go, not its name:
	// label reaches a child, pendingLabel and icon are rendered through a local
	// alias and a ReactNode, while aria-label, alt, src, href and testId only ever
	// become attributes. `value` is content because it is a form value.
	source := `type RowProps = {
		testId?: string; href?: string; src?: string; alt?: string; value?: string;
		itemId?: string; sortKey?: string; avatarUrl?: string; inputClassName?: string;
		"aria-label"?: string; groupTestId?: string; mode?: string;
		label?: string; pendingLabel?: string; icon?: React.ReactNode; tooltip?: string;
	}
	export function Probe({ testId, href, src, alt, value, itemId, label, pendingLabel, icon, tooltip, mode, ...rest }: RowProps) {
		const shown = pendingLabel ?? "Saving";
		return <a data-testid={testId} href={href} title={tooltip} id={itemId} data-mode={mode} {...rest}><img src={src} alt={alt} /><input defaultValue={value} />{icon}<span>{label}</span><em>{shown}</em></a>;
	}`
	required := derive(t, source)
	triggers := required[requirementKey(requireState, "empty")].Triggers
	var props []string
	for _, trigger := range triggers {
		props = append(props, trigger.Prop)
	}
	if got := strings.Join(props, ","); got != "icon,label,pendingLabel,value" {
		t.Fatalf("content props = %s, want icon,label,pendingLabel,value", got)
	}
}

func TestDeriveStoryRequirementsRequiresNoContentStatesForIdentifierOnlyProps(t *testing.T) {
	required := derive(t, `type LinkProps = { href: string; testId?: string; isDisabled?: boolean; };
	export function Probe({ href, testId, isDisabled }: LinkProps) { return <a href={href} data-testid={testId} aria-disabled={isDisabled}>go</a>; }`)
	if _, found := required[requirementKey(requireState, "empty")]; found {
		t.Error("href and testId are not content")
	}
	if _, found := required[requirementKey(requireState, "disabled")]; !found {
		t.Error("an isDisabled boolean should require the disabled state")
	}
}

func TestDeriveStoryRequirementsRequiresListStatesOnlyForArraysPlacedInTheRender(t *testing.T) {
	source := `type ListProps = { rows: string[]; hidden: string[]; length: string[]; };
	export function Probe({ rows, hidden, length }: ListProps) {
		const visible = rows.filter((row) => row !== "").slice(0, 3);
		return <ul>{visible.map((row) => <li key={row}>{row}</li>)}{hidden.length > 0 ? null : length.at(0) && null}</ul>;
	}`
	required := derive(t, source)
	triggers := required[requirementKey(requireState, "many")].Triggers
	if len(triggers) == 0 || triggers[0].Prop != "rows" {
		t.Fatalf("many requirement triggers = %#v, want rows reached through the filtered alias", triggers)
	}
	for _, trigger := range triggers {
		if trigger.Prop == "hidden" {
			t.Errorf("an array read only for its length is not a list: %#v", triggers)
		}
	}
}

func coverageEvidence(t *testing.T, stories string) storyEvidence {
	t.Helper()
	contract, diagnostics := components.ParseStoryContract([]byte(storyContractJSON("", stories)))
	if errors := components.StoryContractErrors(diagnostics); len(errors) != 0 {
		t.Fatalf("invalid contract: %v", errors)
	}
	renders, err := components.AnalyzeStoryRenders(contract, components.RenderBasis{})
	if err != nil {
		t.Fatal(err)
	}
	return storyEvidence{stories: contract.Stories, renders: renders}
}

// A state claimed through an input other than args (an interaction, API state, a
// different specimen) counts only when the measured drawing differs from the anatomy's.
func TestStoryRequirementClaimedOutsideArgsNeedsAMeasuredDifferentDrawing(t *testing.T) {
	loading := derive(t, panelSource)[requirementKey(requireState, "loading")]
	stories := `
		{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
		{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"label":"x"},"interactions":[{"kind":"click","target":{"role":"button","name":"Save"}}]}`
	for name, test := range map[string]struct {
		hashes  map[string]string
		trusted bool
		want    bool
	}{
		"no report: unverified":                  {nil, false, false},
		"no report, trusting the claim":          {nil, true, true},
		"measured identical to the anatomy":      {map[string]string{"default": "a", "loading": "a"}, false, false},
		"measured identical, even when trusting": {map[string]string{"default": "a", "loading": "a"}, true, false},
		"measured different":                     {map[string]string{"default": "a", "loading": "b"}, false, true},
		"only one story measured":                {map[string]string{"default": "a"}, false, false},
	} {
		evidence := coverageEvidence(t, stories)
		evidence.drawnHashes, evidence.trustUnmeasured = test.hashes, test.trusted
		if got := len(loading.candidates(evidence)) > 0; got != test.want {
			t.Errorf("%s: met = %v, want %v", name, got, test.want)
		}
	}
}

const panelSource = `type PanelProps = { label?: string; loading?: boolean; status?: "idle" | "pending"; };
export function Probe({ label, loading, status }: PanelProps) { return <p data-loading={loading} data-status={status}>{label}</p>; }`

func TestStoryRequirementIsSatisfiedByAStoryWhoseRenderBacksTheClaim(t *testing.T) {
	loading := derive(t, panelSource)[requirementKey(requireState, "loading")]
	for name, test := range map[string]struct {
		stories string
		want    bool
	}{
		"args differ on the trigger prop": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"loading","name":"Loading","role":"boundary","args":{"label":"x","loading":true}}`, true},
		"specimen differs and asserts what it renders, unmeasured": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"label":"x"},"composition":{"specimen":{"module":"./story.tsx","export":"Loading"}},"expect":[{"kind":"text","value":"Loading"}]}`, false},
		"specimen differs but asserts nothing about content": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"label":"x"},"composition":{"specimen":{"module":"./story.tsx","export":"Loading"}},"expect":[{"kind":"role","role":"status"}]}`, false},
		"geometry alone only produces overflow": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"label":"x"},"geometry":{"width":"640px"}}`, false},
		"an unmeasured interaction is only a claim": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"label":"x"},"interactions":[{"kind":"click","target":{"role":"button","name":"Save"}}]}`, false},
		"names the state but differs only on an unrelated prop": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"label":"y"}}`, false},
		"the anatomy story cannot claim a state": {`
			{"id":"default","name":"Default","role":"anatomy","states":["loading","error","empty"],"args":{"label":"x","loading":true}}`, false},
		"an enum option set in args needs no naming": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"waiting","name":"Waiting","role":"boundary","args":{"label":"x","status":"pending"}}`, true},
		"covers alone is a claim": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"status","name":"Status","role":"axis","axis":"status","args":{},"covers":{"status":["idle","pending"]},"composition":{"specimen":{"module":"./story.tsx","export":"Matrix"}}}`, false},
		"a render duplicate never counts": {`
			{"id":"default","name":"Default","role":"anatomy","args":{"label":"x"}},
			{"id":"loading","name":"Loading","role":"boundary","states":["loading"],"args":{"label":"x"}}`, false},
	} {
		evidence := coverageEvidence(t, test.stories)
		if got := len(loading.candidates(evidence)) > 0; got != test.want {
			t.Errorf("%s: met = %v, want %v", name, got, test.want)
		}
	}
}

func TestStoryRequirementNamesStateByStatesOrIDWord(t *testing.T) {
	for _, story := range []components.StoryDefinition{
		{ID: "error"},
		{ID: "request-error"},
		{ID: "failed", States: []string{"error"}},
	} {
		if !storyNamesState(story, components.StoryStateError) {
			t.Errorf("story %+v should name the error state", story)
		}
	}
	if storyNamesState(components.StoryDefinition{ID: "terror-alert", Name: "Error"}, components.StoryStateError) {
		t.Error("a name or partial id word must not name a state")
	}
}

func TestDeriveStoryRequirementsRequiresDisabledForAComponentThatInheritsTheAttribute(t *testing.T) {
	inherited := derive(t, `export function Probe(props: React.ButtonHTMLAttributes<HTMLButtonElement>) { return <button {...props} />; }`)
	if _, found := inherited[requirementKey(requireState, components.StoryStateDisabled)]; !found {
		t.Errorf("a button that takes the disabled attribute needs a disabled story: %v", inherited)
	}
	// An element whose attributes have no disabled has no disabled state.
	if plain := derive(t, `export function Probe(props: React.HTMLAttributes<HTMLDivElement>) { return <div {...props} />; }`); len(plain) != 1 {
		t.Errorf("a div wrapper requires only its anatomy: %v", plain)
	}
	// A declared disabled prop yields one requirement, not two.
	declared := deriveStoryRequirements(surfaceOf(t, `type P = React.ButtonHTMLAttributes<HTMLButtonElement> & { disabled?: boolean };
	export function Probe(props: P) { return <button {...props} />; }`), nil)
	disabled := 0
	for _, requirement := range declared {
		if requirement.State == components.StoryStateDisabled {
			disabled++
		}
	}
	if disabled != 1 {
		t.Errorf("disabled required %d times, want once", disabled)
	}
}
