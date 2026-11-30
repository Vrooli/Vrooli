package validation

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	scenariov1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func runWithFreshness(t *testing.T, scopes []any) *scenariov1.ValidationRun {
	t.Helper()
	detail, err := structpb.NewStruct(map[string]any{"current_evidence": map[string]any{"schema_version": 1, "scopes": scopes}})
	require.NoError(t, err)
	native, err := anypb.New(detail)
	require.NoError(t, err)
	return &scenariov1.ValidationRun{TerminalResult: &scenariov1.ValidateScenarioResponse{NativeDetail: native}}
}

func TestPhaseEvidenceFreshnessRequiresMatchingNonemptyIdentities(t *testing.T) {
	for _, tc := range []struct {
		name   string
		scopes []any
		want   string
	}{
		{name: "all scopes match", scopes: []any{
			map[string]any{"scope": "smoke", "state": "current", "captured_identity": "sha-a", "current_identity": "sha-a"},
			map[string]any{"scope": "shared", "state": "CURRENT", "captured_identity": "sha-shared", "current_identity": "sha-shared"},
		}, want: "CURRENT"},
		{name: "explicit stale scope", scopes: []any{map[string]any{"scope": "smoke", "state": "stale", "captured_identity": "sha-a", "current_identity": "sha-b"}}, want: "STALE"},
		{name: "identity mismatch defeats current label", scopes: []any{map[string]any{"scope": "smoke", "state": "current", "captured_identity": "sha-a", "current_identity": "sha-b"}}, want: "STALE"},
		{name: "unknown state", scopes: []any{map[string]any{"scope": "scenario", "state": "unknown", "reason": "identity unavailable"}}, want: "UNKNOWN"},
		{name: "missing captured identity", scopes: []any{map[string]any{"scope": "scenario", "state": "current", "current_identity": "sha-a"}}, want: "UNKNOWN"},
		{name: "missing current identity", scopes: []any{map[string]any{"scope": "scenario", "state": "current", "captured_identity": "sha-a"}}, want: "UNKNOWN"},
		{name: "empty scope", scopes: []any{map[string]any{"scope": "", "state": "current", "captured_identity": "sha-a", "current_identity": "sha-a"}}, want: "UNKNOWN"},
		{name: "whitespace identity", scopes: []any{map[string]any{"scope": "unit", "state": "current", "captured_identity": " ", "current_identity": " "}}, want: "UNKNOWN"},
		{name: "mixed current and unknown scopes", scopes: []any{map[string]any{"scope": "smoke", "state": "current", "captured_identity": "sha-a", "current_identity": "sha-a"}, map[string]any{"scope": "shared", "state": "unknown"}}, want: "UNKNOWN"},
		{name: "malformed scope row", scopes: []any{"not-an-identity-map"}, want: "UNKNOWN"},
		{name: "no qualified scopes", scopes: []any{}, want: "UNKNOWN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := phaseEvidenceFreshnessFromRun(runWithFreshness(t, tc.scopes))
			require.Equal(t, tc.want, got.State)
			if tc.want == "CURRENT" {
				require.Equal(t, "sha-a", got.Scopes[0].CapturedIdentity)
			}
		})
	}
	legacy := &scenariov1.ValidationRun{TerminalResult: &scenariov1.ValidateScenarioResponse{}}
	require.Equal(t, "UNKNOWN", phaseEvidenceFreshnessFromRun(legacy).State)
}

func TestPhaseEvidenceContractKeepsCurrentTestHealthUnknown(t *testing.T) {
	encoded, err := json.Marshal(phaseEvidenceResponse{CurrentTestHealth: "UNKNOWN"})
	require.NoError(t, err)
	var response map[string]any
	require.NoError(t, json.Unmarshal(encoded, &response))
	require.Equal(t, "UNKNOWN", response["currentTestHealth"])
}

func TestPhaseEvidenceRequiresCompletedTimeBeforeCallingIdentitiesCurrent(t *testing.T) {
	run := runWithFreshness(t, []any{map[string]any{"scope": "unit", "state": "CURRENT", "captured_identity": "sha-a", "current_identity": "sha-a"}})
	withoutCompletion := phaseEvidenceResultFromRun(run, "source", "basis", "unit", 5)
	require.Equal(t, "UNKNOWN", withoutCompletion.Freshness.State)
	require.Contains(t, withoutCompletion.Freshness.Reason, "no completed time")

	run.CompletedAt = timestamppb.New(time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC))
	withCompletion := phaseEvidenceResultFromRun(run, "source", "basis", "unit", 5)
	require.Equal(t, "CURRENT", withCompletion.Freshness.State)
}

func TestPhaseEvidenceSearchScoreAbstainsOnUnrelatedTerms(t *testing.T) {
	result := phaseEvidenceResult{Scenario: "demo", Phase: "workflow", PhaseStatus: "VALIDATION_STATUS_FAILED", Snippet: "validation ERROR requirement finding"}
	require.Greater(t, phaseEvidenceScore("workflow failed finding", result), 0.0)
	require.Equal(t, 0.0, phaseEvidenceScore("lunar penguin", result))
}
