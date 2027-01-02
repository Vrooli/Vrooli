package componenttests

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	previewpkg "react-component-library/handlers/preview"
	previewassets "react-component-library/handlers/preview/assets"
)

func TestFixedFixtureReportsRemainByteForByteUnchanged(t *testing.T) {
	var reports [][]Result
	for _, probe := range rowMappingProbes() {
		reports = append(reports, mapFixtureRows(probe))
	}
	actual, err := json.Marshal(reports)
	require.NoError(t, err)
	want, err := os.ReadFile("testdata/rcv21-fixed-fixture-reports.json")
	require.NoError(t, err)
	require.True(t, bytes.Equal(want, actual), "fixed component-test report set changed")
}

// TestEveryFreshnessInputMovesTheKey changes one input at a time and requires
// the key to move. A field that Key does not fold in would let a stored report
// stay current after that input changed, so adding an input to freshnessInputs
// without folding it into Key fails here.
func TestEveryFreshnessInputMovesTheKey(t *testing.T) {
	base := liveFreshnessInputs()
	baseKey := base.Key()
	fields := reflect.TypeOf(base)
	require.Equal(t, 4, fields.NumField(), "a new freshness input must be documented in freshness.go and pinned by its own source test below")
	for i := 0; i < fields.NumField(); i++ {
		changed := base
		field := reflect.ValueOf(&changed).Elem().Field(i)
		switch field.Kind() {
		case reflect.Int:
			field.SetInt(field.Int() + 1)
		case reflect.String:
			field.SetString(field.String() + "x")
		default:
			t.Fatalf("freshness input %s has unsupported kind %s", fields.Field(i).Name, field.Kind())
		}
		require.NotEqual(t, baseKey, changed.Key(), "changing %s alone must change the key", fields.Field(i).Name)
	}
}

func TestExecutorFreshnessKeyReadsEveryInputFromItsSource(t *testing.T) {
	root := measurementRepoRoot()
	inputs := liveFreshnessInputs()
	require.Equal(t, capturePolicyVersion, inputs.CapturePolicy)
	require.Equal(t, shortDigest(previewassets.MeasurementDigest(root)), inputs.Harness, "harness assets and the axe engine")
	require.Equal(t, shortDigest(previewpkg.RenderingDigest(root)), inputs.Rendering, "design-system CSS and the React runtime")
	require.Equal(t, shortDigest(fixtureRowMappingDigest()), inputs.RowMapping, "the Go row mapping")
	for name, value := range map[string]string{"harness": inputs.Harness, "rendering": inputs.Rendering, "rows": inputs.RowMapping} {
		require.Len(t, value, 16, "%s digest", name)
	}
	key := BASCaptureExecutor{}.ReportFreshnessKey()
	require.Equal(t, inputs.Key(), key)
	require.Equal(t, key, BASCaptureExecutor{}.ReportFreshnessKey(), "the key is stable for one build and one tree")
}

func TestRowMappingDigestMovesWithTheMapping(t *testing.T) {
	require.Equal(t, rowMappingDigestOf(mapFixtureRows), rowMappingDigestOf(mapFixtureRows), "a pure mapping has one digest")
	changes := map[string]func(Result) Result{
		"verdict":     func(r Result) Result { r.Verdict = VerdictFailed; return r },
		"message":     func(r Result) Result { r.Message += " (reworded)"; return r },
		"remediation": func(r Result) Result { r.Remediation += " (reworded)"; return r },
		"evidence":    func(r Result) Result { r.Evidence = nil; return r },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			mapped := func(raw rawReadings) []Result {
				rows := mapFixtureRows(raw)
				for i := range rows {
					rows[i] = change(rows[i])
				}
				return rows
			}
			require.NotEqual(t, rowMappingDigestOf(mapFixtureRows), rowMappingDigestOf(mapped), "a changed row %s must make stored reports stale", name)
		})
	}
}

// TestRowMappingProbesReachEveryRowBranch keeps the corpus honest: the digest
// is only as strong as the branches its probes exercise.
func TestRowMappingProbesReachEveryRowBranch(t *testing.T) {
	verdicts := map[Verdict]bool{}
	var messages []string
	for _, probe := range rowMappingProbes() {
		for _, row := range mapFixtureRows(probe) {
			verdicts[row.Verdict] = true
			messages = append(messages, row.Message)
		}
	}
	for _, verdict := range []Verdict{VerdictPassed, VerdictFailed, VerdictBlocked} {
		require.True(t, verdicts[verdict], "no probe produces a %s row", verdict)
	}
	all := strings.Join(messages, "\n")
	for _, fragment := range []string{
		"contrast ", "interactive targets under", "text element(s) cut off", "component extends", "content spills",
		"subject has no usable size", "render (", "warnings: ", "not measured: ", "no fixture check could be measured",
		"the preview harness reported no fixture checks", "fixture checks are malformed", "at 320px: ", "at 390px: ",
		"with a 48-character word appended to every text: ", "word(s) split across lines", "in a row that gives it half the width it asks for: ",
		"nothing to squeeze: ", "alias tone=primary as tone=default: ", "draws differently from",
	} {
		require.Contains(t, all, fragment, "no probe reaches the row text %q", fragment)
	}
	require.NotContains(t, all, "at 0px", "a reading without a width is not a width row")
}
