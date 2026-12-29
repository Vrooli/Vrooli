package validation

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func simulatedReceipt(t *testing.T, now time.Time) *experimentv1.QualificationEvidence {
	t.Helper()
	data, err := simulatedAcceptanceMachineJSON(runSimulatedQualification(), "D1", "current", "test-ref")
	require.NoError(t, err)
	return &experimentv1.QualificationEvidence{Passed: true, ArtifactRef: "test-ref", EngineId: "simulated-policy", ModelId: "simulation-v1", Strategy: "simulation",
		Kind:          experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_ACCEPTANCE_COMPOSITE,
		PolicyProfile: "policy-v1", ObservedAt: timestamppb.New(now), MachineJson: string(data)}
}

func TestLocalArchiveIsPrivateExclusiveAndSimulationOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "archive.json")
	now := time.Now()
	item := simulatedReceipt(t, now)
	require.NoError(t, writeReceiptArchive(path, item))
	require.ErrorIs(t, writeReceiptArchive(path, ownerReceipt(t, now, "replacement", "current", "dictation-trust")), os.ErrExist)
	stat, err := os.Stat(path)
	require.NoError(t, err)
	require.Zero(t, stat.Mode().Perm()&0077)
	data, err := readReceiptArchive(path)
	require.NoError(t, err)
	report := assessReceipts(data.Evidence, "current", now)
	require.Len(t, report.Rows, 5)
	require.ElementsMatch(t, compositeRequiredRows, report.Missing)
	require.False(t, report.complete())
	for _, attempts := range report.Rows {
		require.Len(t, attempts, 1)
		require.Equal(t, "simulation_only", attempts[0].Result)
		require.Equal(t, "test-ref", attempts[0].ArtifactRef)
	}
	require.NotContains(t, item.MachineJson, "latency_attempts")
	require.NotContains(t, item.MachineJson, "corpus_recipe")
	for _, payload := range []string{"{}", `{"evidence":[]}`, `{"secret":"private-sample"}`} {
		require.NoError(t, os.WriteFile(path, []byte(payload), 0600))
		_, err = readReceiptArchive(path)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "private-sample")
	}
	require.NoError(t, os.Truncate(path, 8<<20+1))
	_, err = readReceiptArchive(path)
	require.ErrorContains(t, err, "exceeds")
}

func TestJoinRejectsRelabelledOrIncompleteSimulation(t *testing.T) {
	now := time.Now()
	for _, name := range []string{"missing lane", "false native", "simulated as native", "no controls", "wrong checks", "copied row"} {
		t.Run(name, func(t *testing.T) {
			item := simulatedReceipt(t, now)
			row := "explicit-routing"
			editOwnerReceipt(t, item, func(doc map[string]any) {
				claims := doc["acceptance"].(map[string]any)
				claim := claims[row].(map[string]any)
				switch name {
				case "missing lane":
					delete(doc, "execution_lane")
				case "false native":
					doc["execution_lane"] = "native"
					claim["execution_lane"] = "native"
				case "simulated as native":
					doc["simulated_as_native"] = true
				case "no controls":
					delete(claim, "negative_controls_passed")
				case "wrong checks":
					claim["checks"] = []string{"always_true"}
				case "copied row":
					row = "dictation-trust"
					claim["target_id"] = row
					claims[row] = claim
				}
			})
			report := assessReceipts([]*experimentv1.QualificationEvidence{item}, "current", now)
			require.Contains(t, report.Missing, row)
			require.Contains(t, []string{"invalid", "failed"}, report.Rows[row][0].Result)
		})
	}
}

func TestJoinSuppressesFreeTextAndUnrelatedKinds(t *testing.T) {
	now := time.Now()
	item := ownerReceipt(t, now, "private sample", "current", "speaker-policy")
	editOwnerReceipt(t, item, func(doc map[string]any) { doc["transcript"] = "private sample" })
	other := ownerReceipt(t, now, "memory", "current", "dictation-trust")
	other.Kind = experimentv1.QualificationEvidenceKind_QUALIFICATION_EVIDENCE_KIND_MODEL_MEMORY
	report := assessReceipts([]*experimentv1.QualificationEvidence{item, other}, "current", now)
	raw, err := json.Marshal(report)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private sample")
	require.Empty(t, report.Rows["dictation-trust"])
	require.Equal(t, 1, report.Excluded["model_memory_only"])
	require.Equal(t, "invalid", report.Rows["speaker-policy"][0].Result)
}

func TestArchiveCommandsReadOnlyRunningBuild(t *testing.T) {
	var reads, unexpected atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/health" {
			unexpected.Add(1)
			http.Error(w, "unexpected lab request", http.StatusForbidden)
			return
		}
		reads.Add(1)
		_, _ = w.Write([]byte(`{"build_identity":"current"}`))
	}))
	defer server.Close()
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "archive-test", Version: "test", Description: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	require.NoError(t, err)
	now := time.Now().UTC()
	h := newHandlersWithClock(app, func() time.Time { return now })
	path := filepath.Join(t.TempDir(), "test.json")
	makeCtx := func(flag string) (cliapp.RunContext, *bytes.Buffer) {
		return cliapptest.NewCapturedRunContext(app, cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: flag}, {Name: "device-profile"}}}, cliapptest.TestRunContextOptions{JSON: true, Flags: map[string]string{flag: path}})
	}
	sim, _ := makeCtx("evidence-path")
	require.NoError(t, h.runSimulated(sim))
	join, stdout := makeCtx("receipt-path")
	require.NoError(t, h.runAcceptanceJoin(join))
	var result map[string]any
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &result))
	require.Equal(t, true, result["inspection_only"])
	require.Equal(t, false, result["passed"])
	require.Equal(t, false, result["acceptance_complete"])
	require.Empty(t, result["artifact_ref"])
	require.Len(t, result["observations"], 5)
	require.Len(t, result["missing_rows"], 18)
	require.EqualValues(t, 2, reads.Load())
	require.Zero(t, unexpected.Load())
}

func TestLocalOutputStagesRelatedItemsAndRejectsASecondWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "multi.json")
	out, err := prepareQualificationOutput(path, "test", nil)
	require.NoError(t, err)
	now := time.Now()
	_, err = out.record(ownerReceipt(t, now, "a", "current", "dictation-trust"))
	require.NoError(t, err)
	require.NoFileExists(t, path)
	require.NoError(t, out.finish(ownerReceipt(t, now, "b", "current", "speaker-policy")))
	data, err := readReceiptArchive(path)
	require.NoError(t, err)
	require.Len(t, data.Evidence, 2)
	_, err = prepareQualificationOutput(path, "test", nil)
	require.ErrorIs(t, err, os.ErrExist)
}
