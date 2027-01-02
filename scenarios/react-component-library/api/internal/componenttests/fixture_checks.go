package componenttests

// Fixture checks are the visual measurements the preview harness takes of one
// rendered story (rcl-fixture-checks/v2). The harness owns every rule and
// threshold; this file only validates what it reported, persists it as
// evidence, and maps it to one result per story in StageFixture.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"react-component-library/internal/components"
)

// FixtureChecksSchema is the only schema this runner understands. V1 reports
// are intentionally rejected: they do not state what kind of reading they are.
const FixtureChecksSchema = "rcl-fixture-checks/v2"

type FixtureReadingKind string

const (
	FixtureReadingNatural FixtureReadingKind = "natural"
	FixtureReadingWidth   FixtureReadingKind = "width"
	FixtureReadingStress  FixtureReadingKind = "stress"
	FixtureReadingSqueeze FixtureReadingKind = "squeeze"
	FixtureReadingAlias   FixtureReadingKind = "alias"
	FixtureReadingRTL     FixtureReadingKind = "rtl"
	FixtureReadingReduce  FixtureReadingKind = "reduce"
)

// maxFixtureChecksBytes bounds what one story may add to a persisted report.
// The harness keeps its payload near 1 KiB; this is a ceiling, not a target.
const maxFixtureChecksBytes = 4096

// widthCheckIDs are the checks a re-measurement of a fixture answers: the two
// that depend on the width (a reading at a viewport width) or on the text (the
// stress reading). Contrast, touch size and the rest are properties of the
// fixture itself and are read once, at its natural size.
var widthCheckIDs = []string{"clip", "contain"}

// squeezeCheckIDs are the checks the squeezed reading answers: whether the
// subject's words stay whole when its row gives its items less than they ask
// for (see readUnderSqueeze in fixture-checks.js).
var squeezeCheckIDs = []string{"words"}

type FixtureCheckVerdict string

const (
	FixtureCheckPass       FixtureCheckVerdict = "pass"
	FixtureCheckWarn       FixtureCheckVerdict = "warn"
	FixtureCheckFail       FixtureCheckVerdict = "fail"
	FixtureCheckNA         FixtureCheckVerdict = "na"
	FixtureCheckUnmeasured FixtureCheckVerdict = "unmeasured"
)

// FixtureChecks mirrors the harness object exactly so the stored evidence is
// the measurement itself, not a Go reinterpretation of it.
type FixtureChecks struct {
	Schema     string             `json:"schema"`
	Reading    FixtureReadingKind `json:"reading"`
	Subject    *FixtureSubject    `json:"subject"`
	Typography *FixtureTypography `json:"typography"`
	Checks     []FixtureCheck     `json:"checks"`
	// Verdict is the reading's one verdict, rolled up from Checks by Rollup and
	// stamped by Go when a reading is decoded: whatever a harness states here
	// is discarded. Empty only on reports stored before it existed, which a
	// reader must show as not known, never guess from the checks.
	Verdict FixtureCheckVerdict `json:"verdict,omitempty"`
	// Environment is the condition set the harness measured under. It is
	// absent on reports from a harness that did not state it.
	Environment *FixtureEnvironment `json:"environment,omitempty"`
}

// FixtureEnvironment names the theme, writing direction, motion mode and text
// scale of a reading, so two readings of one story are never confused. Width is
// the viewport width the reading was taken at; it is absent for a reading at
// the fixture's natural size.
type FixtureEnvironment struct {
	Theme     string  `json:"theme"`
	Dir       string  `json:"dir"`
	Motion    string  `json:"motion"`
	TextScale float64 `json:"textScale"`
	Width     int     `json:"width,omitempty"`
	// Alias carries the option claim for an alias reading.
	Alias *FixtureAlias `json:"alias,omitempty"`
}

// FixtureAlias names the claim an alias reading tried: Prop set to Option draws
// as Prop set to SameAs.
type FixtureAlias struct {
	Prop   string `json:"prop"`
	Option string `json:"option"`
	SameAs string `json:"sameAs"`
}

func (a FixtureAlias) complete() bool { return a.Prop != "" && a.Option != "" && a.SameAs != "" }

// Stress reports whether this is the stress reading.
func (c FixtureChecks) Stress() bool { return c.Reading == FixtureReadingStress }

// Squeeze reports whether this is the squeezed reading.
func (c FixtureChecks) Squeeze() bool { return c.Reading == FixtureReadingSqueeze }

// Alias is the option alias this reading tried, or nil when it is not an alias
// reading.
func (c FixtureChecks) Alias() *FixtureAlias {
	if c.Environment == nil {
		return nil
	}
	return c.Environment.Alias
}

// natural reports whether this is the story's reading at its natural size, not
// a re-measurement of it (at a width, stressed, squeezed or of an alias).
func (c FixtureChecks) natural() bool {
	return c.Reading == FixtureReadingNatural
}

// restatesOnly reports whether the reading is a re-measurement of exactly the
// kind `kind` names: a reading that states two kinds is neither.
func (c FixtureChecks) restatesOnly(kind string) bool {
	return string(c.Reading) == kind
}

// renderFingerprints are the two hashes the natural-size reading carries on its
// render check (empty when it states none: nothing rendered, a reading that is
// not the natural one, or a harness that does not state them).
type renderFingerprints struct {
	DOMHash   string `json:"domHash"`
	DrawnHash string `json:"drawnHash"`
}

func (c FixtureChecks) fingerprints() renderFingerprints {
	if !c.natural() {
		return renderFingerprints{}
	}
	for _, check := range c.Checks {
		if check.ID != "render" {
			continue
		}
		var value renderFingerprints
		_ = json.Unmarshal(check.Value, &value)
		return value
	}
	return renderFingerprints{}
}

// DOMHash is the structural fingerprint of the rendered subject (tags,
// attributes, text, field values; ids renumbered). It is evidence: equal hashes
// mean identical DOM, but a difference may be nothing anyone sees (a data
// attribute, an aria-live region), so it is not the equivalence for twin or
// `inert` judgments; use DrawnHash for those.
func (c FixtureChecks) DOMHash() string { return c.fingerprints().DOMHash }

// DrawnHash is the fingerprint of what the subject draws: the box, paint and
// text style of every painted node relative to the subject, with the words and
// field values they show. Two stories of one version with the same non-empty
// hash look the same; attribute-only differences never change it.
func (c FixtureChecks) DrawnHash() string { return c.fingerprints().DrawnHash }

// ContextFault describes how the natural-size reading failed the context check
// (the story wraps the component in page chrome, or none of what it paints is the
// component's own), or "" when it passed, did not apply, or is not that reading.
func (c FixtureChecks) ContextFault() string {
	if !c.natural() {
		return ""
	}
	for _, check := range c.Checks {
		if check.ID == "context" && check.Verdict == FixtureCheckFail {
			return describeFixtureCheck(check)
		}
	}
	return ""
}

// Width is the viewport width of this reading, or 0 for the natural size.
func (c FixtureChecks) Width() int {
	if c.Environment == nil {
		return 0
	}
	return c.Environment.Width
}

// Row returns the harness's explicit reading kind. It does not infer a kind
// from environment fields: "natural", "width", "stress", "squeeze" or "alias".
func (c FixtureChecks) Row() string {
	return string(c.Reading)
}

// Answers returns every check this reading must answer, in report order. A check
// the harness did not report is unmeasured: a report from an older harness is
// never read as clean for a check it did not know.
func (c FixtureChecks) Answers() []FixtureCheck {
	reported := make(map[string]FixtureCheck, len(c.Checks))
	for _, check := range c.Checks {
		reported[check.ID] = check
	}
	answers := make([]FixtureCheck, 0, len(c.expectedCheckIDs()))
	for _, id := range c.expectedCheckIDs() {
		check, ok := reported[id]
		if !ok {
			check = FixtureCheck{ID: id, Verdict: FixtureCheckUnmeasured, Reason: "not-reported"}
		}
		answers = append(answers, check)
	}
	return answers
}

// expectedCheckIDs are the checks this reading must answer.
func (c FixtureChecks) expectedCheckIDs() []string {
	switch {
	case c.Alias() != nil:
		return aliasCheckIDs
	case c.Squeeze():
		return squeezeCheckIDs
	case c.Reading == FixtureReadingWidth || c.Reading == FixtureReadingStress:
		return widthCheckIDs
	}
	return fixtureCheckIDs
}

type FixtureSubject struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type FixtureTypography struct {
	FontFamily string `json:"fontFamily"`
	FontSize   string `json:"fontSize"`
	Label      string `json:"label"`
}

// FixtureCheck is one measurement. Value is check-specific (for example
// {"ratio":16.4,...} for contrast) and is kept verbatim for the workbench.
type FixtureCheck struct {
	ID      string              `json:"id"`
	Verdict FixtureCheckVerdict `json:"verdict"`
	Reason  string              `json:"reason,omitempty"`
	Value   json.RawMessage     `json:"value,omitempty"`
}

// decodeFixtureChecks parses the harness field. Absent input and an unknown
// schema return (nil, ""): the harness predates or postdates this runner and
// nothing is wrong. Malformed input returns (nil, note) so the result can say
// why there is no measurement. It never returns an error: a bad measurement
// must not discard the story's other evidence.
func decodeFixtureChecks(raw json.RawMessage) (*FixtureChecks, string) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, ""
	}
	if len(trimmed) > maxFixtureChecksBytes {
		return nil, fmt.Sprintf("fixture checks exceed %d bytes", maxFixtureChecksBytes)
	}
	var schema struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, "fixture checks are not a JSON object"
	}
	if schema.Schema != FixtureChecksSchema {
		return nil, ""
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(raw, &shape); err != nil || shape["reading"] == nil || shape["subject"] == nil {
		return nil, "fixture checks are malformed: reading and subject are required"
	}
	if string(shape["subject"]) != "null" {
		var subject map[string]json.RawMessage
		if err := json.Unmarshal(shape["subject"], &subject); err != nil || subject["width"] == nil || subject["height"] == nil {
			return nil, "fixture checks are malformed: subject requires width and height or null"
		}
	}
	var checks FixtureChecks
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&checks); err != nil {
		return nil, "fixture checks are malformed: " + err.Error()
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, "fixture checks are malformed: trailing JSON value"
	}
	if err := checks.validate(); err != nil {
		return nil, "fixture checks are malformed: " + err.Error()
	}
	checks.answerEveryCheck()
	checks.Verdict = checks.Rollup()
	return &checks, ""
}

// Rollup is the one verdict of a reading, the worst of its checks: any fail is
// fail; else any warn is warn; else any unmeasured is unmeasured (a missing
// check is never passed over); else any pass is pass; else (every check na, or
// none) na.
func (c FixtureChecks) Rollup() FixtureCheckVerdict {
	seen := map[FixtureCheckVerdict]bool{}
	for _, check := range c.Checks {
		seen[check.Verdict] = true
	}
	for _, verdict := range []FixtureCheckVerdict{FixtureCheckFail, FixtureCheckWarn, FixtureCheckUnmeasured, FixtureCheckPass} {
		if seen[verdict] {
			return verdict
		}
	}
	return FixtureCheckNA
}

// decodeWidthChecks parses the harness's readings at viewport widths. Only a
// readable reading that states the width it was taken at is kept, and only one
// per width (the first): everything else is dropped, so a width the harness
// did not deliver properly is absent and therefore unmeasured.
func decodeWidthChecks(raw []json.RawMessage) []*FixtureChecks {
	var readings []*FixtureChecks
	seen := map[int]bool{}
	for _, item := range raw {
		reading, _ := decodeFixtureChecks(item)
		if reading == nil || reading.Reading != FixtureReadingWidth || reading.Width() <= 0 || seen[reading.Width()] {
			continue
		}
		seen[reading.Width()] = true
		readings = append(readings, reading)
	}
	return readings
}

// answerEveryCheck marks any check the reading must answer and the harness did
// not report as unmeasured, so a partial report can never read as a clean one.
func (c *FixtureChecks) answerEveryCheck() {
	reported := make(map[string]bool, len(c.Checks))
	for _, check := range c.Checks {
		reported[check.ID] = true
	}
	for _, id := range c.expectedCheckIDs() {
		if !reported[id] {
			c.Checks = append(c.Checks, FixtureCheck{ID: id, Verdict: FixtureCheckUnmeasured, Reason: "not-reported"})
		}
	}
}

// unrenderedFixtureChecks is the measurement of a story that produced no
// render to measure, so it still has a row beside the stories that did. When
// the story failed to render (or its result could not be read) render fails
// with "not-rendered"; when nothing could be run at all (no browser) every
// check is unmeasured with `reason`. All other checks are unmeasured.
func unrenderedFixtureChecks(failed bool, reason string) *FixtureChecks {
	checks := &FixtureChecks{Schema: FixtureChecksSchema, Reading: FixtureReadingNatural}
	for _, id := range fixtureCheckIDs {
		check := FixtureCheck{ID: id, Verdict: FixtureCheckUnmeasured, Reason: reason}
		if id == "render" && failed {
			check.Verdict = FixtureCheckFail
		}
		checks.Checks = append(checks.Checks, check)
	}
	checks.Verdict = checks.Rollup()
	return checks
}

func (c FixtureChecks) validate() error {
	switch c.Reading {
	case FixtureReadingNatural, FixtureReadingWidth, FixtureReadingStress, FixtureReadingSqueeze, FixtureReadingAlias, FixtureReadingRTL, FixtureReadingReduce:
	default:
		return fmt.Errorf("unknown reading kind %q", c.Reading)
	}
	if c.Subject != nil && (c.Subject.Width < 0 || c.Subject.Height < 0) {
		return fmt.Errorf("subject size is negative")
	}
	if c.Environment != nil {
		switch c.Environment.Theme {
		case "system", "light", "dark":
		default:
			return fmt.Errorf("environment theme is unknown")
		}
		switch c.Environment.Dir {
		case "ltr", "rtl":
		default:
			return fmt.Errorf("environment direction is unknown")
		}
		switch c.Environment.Motion {
		case "normal", "reduce":
		default:
			return fmt.Errorf("environment motion is unknown")
		}
		if c.Environment.TextScale <= 0 {
			return fmt.Errorf("environment text scale must be positive")
		}
	}
	if c.Reading == FixtureReadingRTL && (c.Environment == nil || c.Environment.Dir != "rtl") {
		return fmt.Errorf("rtl reading requires an RTL environment")
	}
	if c.Reading == FixtureReadingReduce && (c.Environment == nil || c.Environment.Motion != "reduce") {
		return fmt.Errorf("reduce reading requires reduced motion")
	}
	switch c.Reading {
	case FixtureReadingNatural, FixtureReadingStress, FixtureReadingSqueeze, FixtureReadingRTL, FixtureReadingReduce:
		if c.Environment != nil && (c.Width() != 0 || c.Alias() != nil) {
			return fmt.Errorf("%s reading cannot declare width or alias", c.Reading)
		}
	case FixtureReadingWidth:
		if c.Environment == nil || c.Width() <= 0 || c.Alias() != nil {
			return fmt.Errorf("width reading requires a positive width and no alias")
		}
	case FixtureReadingAlias:
		if c.Environment == nil || c.Width() != 0 || c.Alias() == nil || !c.Alias().complete() {
			return fmt.Errorf("alias reading requires a complete alias and no width")
		}
	}
	if c.Typography != nil && (strings.TrimSpace(c.Typography.FontFamily) == "" || strings.TrimSpace(c.Typography.FontSize) == "") {
		return fmt.Errorf("typography requires font family and size")
	}
	if len(c.Checks) == 0 {
		return fmt.Errorf("no checks reported")
	}
	seen := make(map[string]bool, len(c.Checks))
	for _, check := range c.Checks {
		if strings.TrimSpace(check.ID) == "" {
			return fmt.Errorf("a check has no id")
		}
		if seen[check.ID] {
			return fmt.Errorf("check %q is reported twice", check.ID)
		}
		seen[check.ID] = true
		switch check.Verdict {
		case FixtureCheckPass, FixtureCheckWarn, FixtureCheckFail, FixtureCheckNA, FixtureCheckUnmeasured:
		default:
			return fmt.Errorf("check %q has unknown verdict %q", check.ID, check.Verdict)
		}
		if len(check.Value) > 0 {
			var value map[string]json.RawMessage
			if err := json.Unmarshal(check.Value, &value); err != nil || value == nil {
				return fmt.Errorf("check %q value is not an object", check.ID)
			}
		}
	}
	return nil
}

// contextNoOwnedRootRemediation answers a story whose rendered content holds
// none of the component's own elements (the preview bundle records what the
// component's source creates).
const contextNoOwnedRootRemediation = "the story paints content but none of it is rendered by the component itself: make the story render the component; a story where the component renders nothing declares rendersNothing and paints nothing; an asset with no element of its own (a hook) is not a component fixture"

// fixtureResult maps one story's measurement to its StageFixture result: the
// worst measured check decides. A fixture with nothing measured is blocked
// rather than passed, so a missing or failed measurement never reads as clean.
func fixtureResult(asset components.Component, version components.ComponentVersion, definition components.StoryDefinition, execution StoryExecution) Result {
	result := Result{Stage: StageFixture, AssetLibraryID: asset.LibraryID, Version: version.Version, Subject: definition.ID, Geometry: definition.Geometry}
	checks := execution.FixtureChecks
	if checks == nil {
		result.Verdict = VerdictBlocked
		result.Message = firstNonEmpty(execution.FixtureChecksNote, "the preview harness reported no fixture checks")
		result.Remediation = "rerun the component test against a current preview harness before trusting this fixture"
		return result
	}
	result.Evidence = []Evidence{{Kind: "fixture-checks", FixtureChecks: checks}}
	var failing, warning, unmeasured []string
	measured := false
	for _, check := range checks.Checks {
		switch check.Verdict {
		case FixtureCheckFail:
			failing = append(failing, describeFixtureCheck(check))
			measured = true
		case FixtureCheckWarn:
			warning = append(warning, describeFixtureCheck(check))
			measured = true
		case FixtureCheckUnmeasured:
			unmeasured = append(unmeasured, check.ID)
		default:
			measured = true
		}
	}
	switch {
	case checks.Rollup() == FixtureCheckFail:
		result.Verdict = VerdictFailed
		result.Message = strings.Join(failing, "; ")
		result.Remediation = fixtureRemediation(checks.Checks)
	case !measured:
		result.Verdict = VerdictBlocked
		result.Message = "no fixture check could be measured: " + strings.Join(unmeasured, ", ")
		result.Remediation = "rerun the component test against a current preview harness before trusting this fixture"
	default:
		result.Verdict = VerdictPassed
		result.Message = "fixture checks measured"
	}
	if len(warning) > 0 {
		result.Message += "; warnings: " + strings.Join(warning, "; ")
	}
	if result.Verdict != VerdictBlocked && len(unmeasured) > 0 {
		result.Message += "; not measured: " + strings.Join(unmeasured, ", ")
	}
	return result
}

// decodeStressCheck parses the harness's stress reading. It is kept only when
// it is readable and states that it is the stress reading, so a reading that is
// not (or none) is absent and therefore unmeasured, never passed.
func decodeStressCheck(raw json.RawMessage) *FixtureChecks {
	reading, _ := decodeFixtureChecks(raw)
	if reading == nil || !reading.restatesOnly("stress") {
		return nil
	}
	return reading
}

// decodeSqueezeCheck parses the harness's squeezed reading, kept under the same
// rule as the stress reading: only when it is readable and states that it is
// the squeezed one (and no width).
func decodeSqueezeCheck(raw json.RawMessage) *FixtureChecks {
	reading, _ := decodeFixtureChecks(raw)
	if reading == nil || !reading.restatesOnly("squeeze") {
		return nil
	}
	return reading
}

// maxAliasReadings bounds the alias readings kept for one story (the harness
// tries at most 24; a longer list is not trusted).
const maxAliasReadings = 64

// decodeAliasChecks parses the harness's alias readings. A reading is kept only
// when it is readable, states the alias it tried (prop, option and sameAs) and
// no other kind, and only the first reading of each (prop, option) is kept: an
// alias the harness did not deliver properly is absent, so its claim stays
// unverified, never passed.
func decodeAliasChecks(raw []json.RawMessage) []*FixtureChecks {
	var readings []*FixtureChecks
	seen := map[FixtureAlias]bool{}
	for _, item := range raw {
		reading, _ := decodeFixtureChecks(item)
		if reading == nil || !reading.restatesOnly("alias") || !reading.Alias().complete() {
			continue
		}
		key := FixtureAlias{Prop: reading.Alias().Prop, Option: reading.Alias().Option}
		if seen[key] || len(readings) >= maxAliasReadings {
			continue
		}
		seen[key] = true
		readings = append(readings, reading)
	}
	return readings
}

func decodeEnvironmentChecks(raw []json.RawMessage) []*FixtureChecks {
	readings := make([]*FixtureChecks, 0, 2)
	seen := map[FixtureReadingKind]bool{}
	for _, item := range raw {
		reading, _ := decodeFixtureChecks(item)
		if reading == nil || (reading.Reading != FixtureReadingRTL && reading.Reading != FixtureReadingReduce) || seen[reading.Reading] {
			continue
		}
		seen[reading.Reading] = true
		readings = append(readings, reading)
	}
	return readings
}

// fixtureRemediation is the next step for the first failing check that has a
// specific one, else the general one for a fixture that does not fit.
func fixtureRemediation(checks []FixtureCheck) string {
	for _, check := range checks {
		if check.ID == "context" && check.Verdict == FixtureCheckFail && check.Reason == "no-owned-root" {
			return contextNoOwnedRootRemediation
		}
		if check.ID == "words" && check.Verdict == FixtureCheckFail {
			return squeezeRemediation
		}
	}
	return "fix the fixture's rendered layout, text or contrast, or correct the story so it renders the component itself"
}

// widthFixtureResult maps a reading taken at a viewport width to its own
// StageFixture result. It shares the story's subject; the width is the
// reading's environment, so a consumer tells it from the natural-size row by
// Result.FixtureWidth.
func widthFixtureResult(asset components.Component, version components.ComponentVersion, definition components.StoryDefinition, reading *FixtureChecks) Result {
	result := fixtureResult(asset, version, definition, StoryExecution{FixtureChecks: reading})
	result.Geometry = nil
	result.Message = fmt.Sprintf("at %dpx: %s", reading.Width(), result.Message)
	return result
}

// stressRemediation answers a fixture that holds with ordinary text and breaks
// when one word is long: the component, not the story, must cope.
const stressRemediation = "bad data must not break a component: let a long word wrap (overflow-wrap: anywhere), truncate with text-overflow: ellipsis, or scroll inside the component, instead of cutting it off or pushing past the component's box"

// stressFixtureResult maps the stress reading to its own StageFixture result,
// told from the natural-size row by Result.FixtureStress.
func stressFixtureResult(asset components.Component, version components.ComponentVersion, definition components.StoryDefinition, reading *FixtureChecks) Result {
	result := fixtureResult(asset, version, definition, StoryExecution{FixtureChecks: reading})
	result.Geometry = nil
	if reading.noStressText() {
		result.Message = "no text to lengthen (no text node, field value, button caption or placeholder), so the stress reading has nothing to measure"
	} else {
		result.Message = fmt.Sprintf("with a %d-character word appended to every text: %s", stressTokenLength, result.Message)
	}
	if result.Verdict == VerdictFailed {
		result.Remediation = stressRemediation
	}
	return result
}

// squeezeRemediation answers a component whose words break when its row gives it
// less room than it asks for: its own CSS, not the story, lets the box shrink
// below its word.
const squeezeRemediation = "ordinary text must stay whole when a toolbar, button group or keys bar squeezes the component: do not use overflow-wrap: anywhere or word-break: break-all on labels (they let a box shrink to one character); use overflow-wrap: break-word, or truncate with an ellipsis, and give the label min-inline-size: min-content or a flex-shrink of 0"

// squeezeFixtureResult maps the squeezed reading to its own StageFixture
// result, told from the other rows by Result.FixtureSqueeze.
func squeezeFixtureResult(asset components.Component, version components.ComponentVersion, definition components.StoryDefinition, reading *FixtureChecks) Result {
	result := fixtureResult(asset, version, definition, StoryExecution{FixtureChecks: reading})
	result.Geometry = nil
	if reading.Rollup() == FixtureCheckNA {
		result.Message = "nothing to squeeze: the subject shows no text laid out in a row"
	} else {
		result.Message = fmt.Sprintf("in a row that gives it half the width it asks for: %s", result.Message)
	}
	if result.Verdict == VerdictFailed {
		result.Remediation = squeezeRemediation
	}
	return result
}

// aliasRemediation answers an alias the drawings contradict: the component draws
// the aliased option differently from the option it was claimed to draw as.
const aliasRemediation = "the component draws this option differently from the option the alias says it draws as: delete the alias and add a story that renders the option, or correct the declaration"

// aliasFixtureResult maps one alias reading to its own StageFixture result, told
// from the other rows by Result.FixtureAlias.
func aliasFixtureResult(asset components.Component, version components.ComponentVersion, definition components.StoryDefinition, reading *FixtureChecks) Result {
	result := fixtureResult(asset, version, definition, StoryExecution{FixtureChecks: reading})
	result.Geometry = nil
	alias := reading.Alias()
	result.Message = fmt.Sprintf("alias %s=%s as %s=%s: %s", alias.Prop, alias.Option, alias.Prop, alias.SameAs, result.Message)
	if result.Verdict == VerdictFailed {
		result.Remediation = aliasRemediation
	}
	return result
}

func environmentFixtureResult(asset components.Component, version components.ComponentVersion, definition components.StoryDefinition, reading *FixtureChecks) Result {
	return fixtureResult(asset, version, definition, StoryExecution{FixtureChecks: reading})
}

// StressNoTextReason is the reason every check of a stress reading carries when
// the subject shows no text to lengthen. It is a row, not an absent reading, so
// a reader sees the gap.
const StressNoTextReason = "stress-no-text"

// noStressText reports whether this stress reading measured nothing because the
// subject shows no text.
func (c FixtureChecks) noStressText() bool {
	if len(c.Checks) == 0 {
		return false
	}
	for _, check := range c.Checks {
		if check.Verdict != FixtureCheckNA || check.Reason != StressNoTextReason {
			return false
		}
	}
	return true
}

// stressTokenLength mirrors STRESS_TOKEN_LENGTH in the harness's fixture-checks.js.
const stressTokenLength = 48

// fixtureEvidence is the fixture-checks evidence of a StageFixture result.
func (r Result) fixtureEvidence() *FixtureChecks {
	if r.Stage != StageFixture {
		return nil
	}
	for _, evidence := range r.Evidence {
		if evidence.FixtureChecks != nil {
			return evidence.FixtureChecks
		}
	}
	return nil
}

// FixtureWidth is the viewport width a StageFixture result was measured at, or
// 0 when it is the fixture's natural-size reading, its stress reading, or not a
// fixture result.
func (r Result) FixtureWidth() int {
	if checks := r.fixtureEvidence(); checks != nil {
		if checks.Reading == FixtureReadingWidth {
			return checks.Width()
		}
	}
	return 0
}

// FixtureStress reports whether a StageFixture result is the stress reading of
// its story. Like FixtureWidth, it keeps a story's extra rows from reading as
// duplicates of its natural row.
func (r Result) FixtureStress() bool {
	checks := r.fixtureEvidence()
	return checks != nil && checks.Stress()
}

// FixtureSqueeze reports whether a StageFixture result is the squeezed reading
// of its story, kept apart from the natural row like FixtureStress.
func (r Result) FixtureSqueeze() bool {
	checks := r.fixtureEvidence()
	return checks != nil && checks.Squeeze()
}

// FixtureAlias is the option alias a StageFixture result tried, or nil when it
// is another reading. Like FixtureStress it keeps a story's extra rows from
// reading as duplicates of its natural row.
func (r Result) FixtureAlias() *FixtureAlias {
	if checks := r.fixtureEvidence(); checks != nil {
		if checks.Reading == FixtureReadingAlias {
			return checks.Alias()
		}
	}
	return nil
}

func (r Result) FixtureEnvironmentReading() FixtureReadingKind {
	if r.Stage != StageFixture || len(r.Evidence) == 0 || r.Evidence[0].FixtureChecks == nil {
		return ""
	}
	kind := r.Evidence[0].FixtureChecks.Reading
	if kind != FixtureReadingRTL && kind != FixtureReadingReduce {
		return ""
	}
	return kind
}

// Reasons a story has a fixture row without a render to measure: the story
// failed to mount, or nothing could be run at all.
const (
	FixtureReasonNotRendered         = "not-rendered"
	FixtureReasonExecutorUnavailable = "executor-unavailable"
)

// Unrendered reports whether this is a story's natural-size fixture row and
// the story produced no render to measure: the row is blocked (nothing could
// be measured, or no executor ran), or its render check failed with
// FixtureReasonNotRendered. Such a story has no width readings either, so a
// consumer of width rows skips it instead of reporting the one failure again
// for every width.
func (r Result) Unrendered() bool {
	if r.Stage != StageFixture || r.FixtureWidth() != 0 || r.FixtureStress() || r.FixtureSqueeze() || r.FixtureAlias() != nil {
		return false
	}
	if r.Verdict == VerdictBlocked {
		return true
	}
	for _, evidence := range r.Evidence {
		if evidence.FixtureChecks == nil {
			continue
		}
		for _, check := range evidence.FixtureChecks.Checks {
			if check.ID == "render" && check.Verdict == FixtureCheckFail && check.Reason == FixtureReasonNotRendered {
				return true
			}
		}
	}
	return false
}

// describeFixtureCheck renders one check for a human, from the harness
// vocabulary: the check id, its reason, and the headline number if it has one.
// Describe is the check's finding text: what was measured and, for a failure,
// the sample that shows it.
func (c FixtureCheck) Describe() string { return describeFixtureCheck(c) }

func describeFixtureCheck(check FixtureCheck) string {
	description, known := fixtureCheckDescriptions[check.ID]
	if !known {
		return check.ID
	}
	var value map[string]json.RawMessage
	_ = json.Unmarshal(check.Value, &value)
	for _, candidate := range description.cases {
		if candidate.verdict != "" && candidate.verdict != string(check.Verdict) || candidate.reason != "" && candidate.reason != check.Reason || !matchesDescriptionConditions(value, candidate.conditions) {
			continue
		}
		return renderDescription(candidate.template, check.ID, check.Reason, value)
	}
	if description.template == "{{id}}" && check.Reason != "" {
		return check.ID + " (" + check.Reason + ")"
	}
	return renderDescription(description.template, check.ID, check.Reason, value)
}

func matchesDescriptionConditions(value map[string]json.RawMessage, conditions map[string]json.RawMessage) bool {
	for field, condition := range conditions {
		actual, ok := value[field]
		if !ok {
			return false
		}
		var expected map[string]float64
		if json.Unmarshal(condition, &expected) == nil && strings.Contains(string(condition), `"gt"`) {
			var number float64
			if json.Unmarshal(actual, &number) != nil || number <= expected["gt"] {
				return false
			}
			continue
		}
		if strings.TrimSpace(string(actual)) != strings.TrimSpace(string(condition)) {
			return false
		}
	}
	return true
}

func renderDescription(template, id, reason string, value map[string]json.RawMessage) string {
	var out strings.Builder
	for len(template) > 0 {
		start := strings.Index(template, "{{")
		if start < 0 {
			out.WriteString(template)
			break
		}
		out.WriteString(template[:start])
		rest := template[start+2:]
		end := strings.Index(rest, "}}")
		if end < 0 {
			out.WriteString(template[start:])
			break
		}
		name, format, _ := strings.Cut(rest[:end], ":")
		var replacement string
		switch name {
		case "id":
			replacement = id
		case "reason":
			replacement = reason
		default:
			replacement = formatDescriptionValue(value[name], format)
		}
		out.WriteString(replacement)
		template = rest[end+2:]
	}
	return out.String()
}

func formatDescriptionValue(raw json.RawMessage, format string) string {
	if len(raw) == 0 {
		if format == "q" || format == "join" {
			return `""`
		}
		return "0"
	}
	switch format {
	case "q":
		var value string
		_ = json.Unmarshal(raw, &value)
		return strconv.Quote(value)
	case "join":
		var values []string
		_ = json.Unmarshal(raw, &values)
		return strconv.Quote(strings.Join(values, " / "))
	case ".2f":
		var number float64
		_ = json.Unmarshal(raw, &number)
		return fmt.Sprintf("%.2f", number)
	default:
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return text
		}
		return string(raw)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
