package componenttests

// Report freshness is one rule with one list of inputs. A stored component-test
// report may be served as current evidence only when every input below is
// unchanged since the run that produced it; the moment any one moves, the
// report's identity moves and it reads as stale (Service.Currency), is not
// reused by a run (Service.RunWithReuse) and is not offered to the preflight
// (Service.Reusable).
//
// The inputs, and where each is folded into a report's identity:
//
//	component revision   what is being tested: its declaration, manifest, source
//	                     (.ts/.tsx/.css), story contract, dependency lock and the
//	                     revisions of everything its lock selects
//	                     (catalogcoverage.CurrentRevisionForVersion). It is the
//	                     SourceRevision inside reportID, not part of the
//	                     executor key.
//	capture policy       hand-kept: how the runner turns a capture into rows
//	harness              derived: harness JS/CSS, story sheet, evaluator, the
//	                     fixture rules, the axe runner and the axe-core engine
//	rendering            derived: the design-system CSS and React runtime the
//	                     page paints with
//	row mapping          derived: how a harness reading becomes a result row
//
// Why a report is stale is read off the same comparison (judge in service.go),
// never decided separately: source-changed when the component revision moved,
// policy-changed when the capture policy version in the stored executor key
// differs, measurement-changed for any other executor input, and
// executor-unavailable for a run the browser could not take.
//
// The executor key (BASCaptureExecutor.ReportFreshnessKey) carries the last
// four. Each is pinned by a test that changes only that input and asserts the
// key moves (freshness_test.go).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	repocontract "github.com/vrooli/repo-contract-go"
	previewpkg "react-component-library/handlers/preview"
	previewassets "react-component-library/handlers/preview/assets"
	"react-component-library/internal/components"
)

// capturePolicyVersion is the only hand-kept number in the freshness key.
// Bump it when a change would alter the stored report for the same harness
// reading and the same source, in a way no digest above can see:
//   - runner.go or bas_executor.go change which rows a story produces, their
//     verdict rules, their messages, or what evidence they persist (for
//     example the declared, experience-evidence or console rows, or how a BAS
//     bundle is decoded into a StoryExecution);
//   - the story URL the executor visits changes (query parameters such as
//     motion, widths or runner).
//
// Do NOT bump it for fixture_checks.go: its row mapping is fingerprinted by
// fixtureRowMappingDigest, and the harness, axe and design CSS by their own
// digests. Version history: 6 every executed story has a fixture_checks row;
// 7 every story is also measured at each of MeasuredWidthsPx; 8 the story URL
// also asks for the stress and squeezed readings; 9 it also asks for the
// option-alias readings.
const capturePolicyVersion = 9

// freshnessInputs are the executor-side inputs of a report's freshness key.
// Every field is part of Key; a field that is not folded in there is a bug,
// and TestEveryFreshnessInputMovesTheKey fails on it.
type freshnessInputs struct {
	CapturePolicy int
	Harness       string
	Rendering     string
	RowMapping    string
}

// Key is the stable text identity of the inputs.
func (in freshnessInputs) Key() string {
	return fmt.Sprintf("capture=%d;harness=%s;rendering=%s;rows=%s", in.CapturePolicy, in.Harness, in.Rendering, in.RowMapping)
}

// liveFreshnessInputs reads the inputs as they are now. The digests are cheap:
// the harness digest is memoized per repository root and the rendering digest
// reads the preview server's mtime-validated stylesheet cache, so an edit to a
// design token is seen without a restart.
func liveFreshnessInputs() freshnessInputs {
	root := measurementRepoRoot()
	return freshnessInputs{
		CapturePolicy: capturePolicyVersion,
		Harness:       shortDigest(previewassets.MeasurementDigest(root)),
		Rendering:     shortDigest(previewpkg.RenderingDigest(root)),
		RowMapping:    shortDigest(fixtureRowMappingDigest()),
	}
}

// ReportFreshnessKey versions the canonical UX bundle evidence consumed by
// component reports: everything in freshnessInputs, so a stored report is
// never reused as if the current rules, design system or runtime had produced
// it.
func (BASCaptureExecutor) ReportFreshnessKey() string {
	return liveFreshnessInputs().Key()
}

// movedExecutorInput says which executor-side input a stored report's key no
// longer matches: the capture policy version, or the measurement (harness,
// rendering, row mapping, or any input of an executor with its own key format).
// A report with no recorded key predates this and can only be told apart as a
// change in how it is measured.
func movedExecutorInput(storedKey, currentKey string) StaleReason {
	stored, current := keyInputs(storedKey), keyInputs(currentKey)
	if stored["capture"] != "" && stored["capture"] != current["capture"] {
		return StalePolicyChanged
	}
	return StaleMeasurementChanged
}

// keyInputs reads a freshnessInputs.Key back into its named inputs.
func keyInputs(key string) map[string]string {
	inputs := map[string]string{}
	for _, part := range strings.Split(key, ";") {
		if name, value, ok := strings.Cut(part, "="); ok {
			inputs[name] = value
		}
	}
	return inputs
}

func shortDigest(digest string) string {
	if len(digest) > 16 {
		return digest[:16]
	}
	return digest
}

// measurementRepoRoot is the repository root that holds the axe-core engine the
// harness embeds and the design templates the page paints with. An
// unresolvable root only drops those from the fingerprint.
var measurementRepoRoot = sync.OnceValue(func() string {
	root, err := repocontract.ResolveRepoRoot()
	if err != nil {
		return ""
	}
	return root
})

// rawReadings are the raw harness readings of one story: the natural one and
// the re-measurements taken in the same visit.
type rawReadings struct {
	natural json.RawMessage
	widths  []json.RawMessage
	stress  json.RawMessage
	squeeze json.RawMessage
	aliases []json.RawMessage
}

// rowMapper turns the raw harness reading(s) of one story into the
// StageFixture rows the runner would persist for it.
type rowMapper func(rawReadings) []Result

// mapFixtureRows is the production mapping, composed exactly as the executor
// (decode) and the runner (rows) do.
func mapFixtureRows(raw rawReadings) []Result {
	natural, widths, stress, squeeze, aliases := raw.natural, raw.widths, raw.stress, raw.squeeze, raw.aliases
	asset := components.Component{LibraryID: "probe"}
	version := components.ComponentVersion{Version: "0.0.0"}
	definition := components.StoryDefinition{ID: "probe"}
	execution := StoryExecution{}
	execution.FixtureChecks, execution.FixtureChecksNote = decodeFixtureChecks(natural)
	rows := []Result{fixtureResult(asset, version, definition, execution)}
	for _, reading := range decodeWidthChecks(widths) {
		rows = append(rows, widthFixtureResult(asset, version, definition, reading))
	}
	if reading := decodeStressCheck(stress); reading != nil {
		rows = append(rows, stressFixtureResult(asset, version, definition, reading))
	}
	if reading := decodeSqueezeCheck(squeeze); reading != nil {
		rows = append(rows, squeezeFixtureResult(asset, version, definition, reading))
	}
	for _, reading := range decodeAliasChecks(aliases) {
		rows = append(rows, aliasFixtureResult(asset, version, definition, reading))
	}
	return rows
}

// fixtureRowMappingDigest fingerprints the Go side of the fixture rules by
// behaviour: it runs the row mapping over a corpus that exercises every check,
// every verdict and every message branch, and hashes what comes out. Changing
// how a reading becomes a row (verdicts, thresholds in describeFixtureCheck,
// message or remediation text, unmeasured filling, width de-duplication) moves
// the digest on its own; an edit that does not change any output (a comment, a
// refactor) does not, so reports are not invalidated for nothing.
var fixtureRowMappingDigest = sync.OnceValue(func() string { return rowMappingDigestOf(mapFixtureRows) })

func rowMappingDigestOf(mapRows rowMapper) string {
	sum := sha256.New()
	encoder := json.NewEncoder(sum)
	for _, probe := range rowMappingProbes() {
		// Marshalling a Result cannot fail: every field is plain data.
		_ = encoder.Encode(mapRows(probe))
	}
	return hex.EncodeToString(sum.Sum(nil))
}

type rowMappingProbe = rawReadings

// probeCheckValues are the check values the row text reads, so each
// describeFixtureCheck branch has something to describe.
var probeCheckValues = map[string][]string{
	"render":   {`{}`},
	"size":     {`{"width":0,"height":0}`},
	"touch":    {`{"small":1,"total":3,"threshold":44}`},
	"contrast": {`{"ratio":2.5,"label":"Label"}`},
	"clip":     {`{"clipped":2,"sample":"Sample"}`},
	"contain":  {`{"overflowX":12}`, `{"overflowX":0,"viewportX":9}`},
	"words":    {`{"words":4,"split":1,"sample":"Esc"}`},
	"alias":    {`{"prop":"tone","option":"primary","sameAs":"default"}`},
	"context":  {`{}`},
}

var probeVerdicts = []FixtureCheckVerdict{FixtureCheckPass, FixtureCheckWarn, FixtureCheckFail, FixtureCheckNA, FixtureCheckUnmeasured}

// rowMappingProbes is the fixed corpus. It is built from the vocabulary
// (fixtureCheckIDs, widthCheckIDs) so a new check joins it without an edit
// here: each check is probed alone at every verdict, with the rest passing.
func rowMappingProbes() []rowMappingProbe {
	var probes []rowMappingProbe
	probes = append(probes,
		rowMappingProbe{natural: nil},
		rowMappingProbe{natural: json.RawMessage(`null`)},
		rowMappingProbe{natural: json.RawMessage(`[1]`)},
		rowMappingProbe{natural: json.RawMessage(`{"schema":"rcl-fixture-checks/v0","checks":[]}`)},
		rowMappingProbe{natural: json.RawMessage(`{"schema":"` + FixtureChecksSchema + `","checks":[]}`)},
		rowMappingProbe{natural: json.RawMessage(`{"schema":"` + FixtureChecksSchema + `","checks":[{"id":"render","verdict":"maybe"}]}`)},
		// Only one check reported: the rest must read as unmeasured.
		rowMappingProbe{natural: reading(0, map[string]probeCheck{"render": {verdict: FixtureCheckPass}})},
	)
	for _, id := range fixtureCheckIDs {
		for _, value := range probeCheckValues[id] {
			for _, verdict := range probeVerdicts {
				probes = append(probes, rowMappingProbe{natural: reading(0, allPassing(fixtureCheckIDs, map[string]probeCheck{id: {verdict: verdict, value: value}}))})
			}
		}
	}
	probes = append(probes,
		rowMappingProbe{natural: reading(0, allPassing(fixtureCheckIDs, map[string]probeCheck{
			"contrast": {verdict: FixtureCheckFail, value: probeCheckValues["contrast"][0]},
			"touch":    {verdict: FixtureCheckWarn, value: probeCheckValues["touch"][0]},
			"clip":     {verdict: FixtureCheckUnmeasured},
		}))},
		rowMappingProbe{natural: reading(0, allVerdict(fixtureCheckIDs, FixtureCheckUnmeasured))},
		rowMappingProbe{natural: reading(0, allVerdict(fixtureCheckIDs, FixtureCheckNA))},
	)
	for _, failed := range []bool{true, false} {
		unrendered, _ := json.Marshal(unrenderedFixtureChecks(failed, "probe"))
		probes = append(probes, rowMappingProbe{natural: unrendered})
	}
	for _, id := range widthCheckIDs {
		for _, verdict := range probeVerdicts {
			width := reading(320, allPassing(widthCheckIDs, map[string]probeCheck{id: {verdict: verdict, value: probeCheckValues[id][0]}}))
			probes = append(probes, rowMappingProbe{natural: nil, widths: []json.RawMessage{width}})
		}
	}
	// Width readings: a duplicate width is dropped, one without a width is
	// dropped, one that omits a width check has it filled as unmeasured.
	probes = append(probes, rowMappingProbe{natural: nil, widths: []json.RawMessage{
		reading(320, allPassing(widthCheckIDs, nil)),
		reading(320, allVerdict(widthCheckIDs, FixtureCheckFail)),
		reading(0, allPassing(widthCheckIDs, nil)),
		reading(390, map[string]probeCheck{"clip": {verdict: FixtureCheckPass}}),
	}})
	// The stress reading: each width check alone at every verdict; one that does
	// not state it is the stress reading, or that also states a width, is dropped.
	for _, id := range widthCheckIDs {
		for _, verdict := range probeVerdicts {
			stress := stressReading(allPassing(widthCheckIDs, map[string]probeCheck{id: {verdict: verdict, value: probeCheckValues[id][0]}}))
			probes = append(probes, rowMappingProbe{natural: nil, stress: stress})
		}
	}
	for _, verdict := range probeVerdicts {
		squeeze := squeezeReading(map[string]probeCheck{"words": {verdict: verdict, value: probeCheckValues["words"][0]}})
		probes = append(probes, rowMappingProbe{squeeze: squeeze})
	}
	probes = append(probes,
		rowMappingProbe{stress: reading(0, allPassing(widthCheckIDs, nil))},
		rowMappingProbe{stress: reading(320, allPassing(widthCheckIDs, nil))},
		rowMappingProbe{stress: stressReading(map[string]probeCheck{"clip": {verdict: FixtureCheckFail, value: probeCheckValues["clip"][0]}})},
		// The squeezed reading: the one check at every verdict, a reading that is
		// not the squeezed one (or also states a width or stress) is dropped, and
		// a subject with no row to squeeze answers with a gap row of its own.
		rowMappingProbe{squeeze: reading(0, allPassing(squeezeCheckIDs, nil))},
		rowMappingProbe{squeeze: reading(320, allPassing(squeezeCheckIDs, nil))},
		rowMappingProbe{squeeze: squeezeReading(map[string]probeCheck{"words": {verdict: FixtureCheckNA, reason: "no-row"}})},
		// Alias readings: the claim at every verdict; a reading that does not state
		// the alias (or states another kind too) is dropped, as is a repeat of the
		// same option.
		rowMappingProbe{aliases: []json.RawMessage{aliasReading("tone", "primary", "default", FixtureCheckPass, "")}},
		rowMappingProbe{aliases: []json.RawMessage{aliasReading("tone", "primary", "default", FixtureCheckFail, "draws-differently")}},
		rowMappingProbe{aliases: []json.RawMessage{aliasReading("tone", "primary", "default", FixtureCheckUnmeasured, "unstable-render")}},
		rowMappingProbe{aliases: []json.RawMessage{aliasReading("tone", "primary", "default", FixtureCheckPass, ""), aliasReading("tone", "primary", "default", FixtureCheckFail, "draws-differently"), aliasReading("tone", "quiet", "default", FixtureCheckPass, "")}},
		rowMappingProbe{aliases: []json.RawMessage{aliasReading("", "primary", "default", FixtureCheckPass, ""), squeezeReading(allPassing(squeezeCheckIDs, nil))}},
		// A subject with no text to lengthen answers with a gap row of its own.
		rowMappingProbe{stress: stressReading(map[string]probeCheck{
			"clip":    {verdict: FixtureCheckNA, reason: StressNoTextReason},
			"contain": {verdict: FixtureCheckNA, reason: StressNoTextReason},
		})},
	)
	return probes
}

type probeCheck struct {
	verdict FixtureCheckVerdict
	reason  string
	value   string
}

func allVerdict(ids []string, verdict FixtureCheckVerdict) map[string]probeCheck {
	checks := make(map[string]probeCheck, len(ids))
	for _, id := range ids {
		checks[id] = probeCheck{verdict: verdict}
	}
	return checks
}

// allPassing is every id passing, with overrides replacing individual checks.
func allPassing(ids []string, overrides map[string]probeCheck) map[string]probeCheck {
	checks := allVerdict(ids, FixtureCheckPass)
	for id, check := range overrides {
		checks[id] = check
	}
	return checks
}

// reading encodes checks as the harness would, in vocabulary order, stamped
// with a width when it is a viewport reading.
func reading(width int, checks map[string]probeCheck) json.RawMessage {
	reading := FixtureChecks{Schema: FixtureChecksSchema, Reading: FixtureReadingNatural, Subject: &FixtureSubject{Width: 200, Height: 100}}
	if width > 0 {
		reading.Reading = FixtureReadingWidth
		reading.Environment = &FixtureEnvironment{Theme: "system", Dir: "ltr", Motion: "reduce", TextScale: 1, Width: width}
	}
	for _, id := range fixtureCheckIDs {
		check, ok := checks[id]
		if !ok {
			continue
		}
		entry := FixtureCheck{ID: id, Verdict: check.verdict, Reason: check.reason}
		if check.value != "" {
			entry.Value = json.RawMessage(check.value)
		}
		reading.Checks = append(reading.Checks, entry)
	}
	raw, _ := json.Marshal(reading)
	return raw
}

// stressReading encodes checks as the harness's stress reading: a reading at the
// natural width that states environment.stress.
func stressReading(checks map[string]probeCheck) json.RawMessage {
	var decoded FixtureChecks
	_ = json.Unmarshal(reading(0, checks), &decoded)
	decoded.Reading = FixtureReadingStress
	decoded.Environment = &FixtureEnvironment{Theme: "system", Dir: "ltr", Motion: "reduce", TextScale: 1}
	raw, _ := json.Marshal(decoded)
	return raw
}

// squeezeReading encodes checks as the harness's squeezed reading: a reading at
// the natural width that states environment.squeeze.
func squeezeReading(checks map[string]probeCheck) json.RawMessage {
	var decoded FixtureChecks
	_ = json.Unmarshal(reading(0, checks), &decoded)
	decoded.Reading = FixtureReadingSqueeze
	decoded.Environment = &FixtureEnvironment{Theme: "system", Dir: "ltr", Motion: "reduce", TextScale: 1}
	raw, _ := json.Marshal(decoded)
	return raw
}

// aliasReading encodes the harness's reading of one option alias: the one check
// at the natural width, stating environment.alias.
func aliasReading(prop, option, sameAs string, verdict FixtureCheckVerdict, reason string) json.RawMessage {
	check := FixtureCheck{ID: "alias", Verdict: verdict, Reason: reason, Value: json.RawMessage(probeCheckValues["alias"][0])}
	raw, _ := json.Marshal(FixtureChecks{
		Schema:      FixtureChecksSchema,
		Reading:     FixtureReadingAlias,
		Subject:     &FixtureSubject{Width: 200, Height: 100},
		Checks:      []FixtureCheck{check},
		Environment: &FixtureEnvironment{Theme: "system", Dir: "ltr", Motion: "reduce", TextScale: 1, Alias: &FixtureAlias{Prop: prop, Option: option, SameAs: sameAs}},
	})
	return raw
}
