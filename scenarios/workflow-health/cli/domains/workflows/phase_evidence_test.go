package workflows

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestPhaseEvidenceReportStateMatrix(t *testing.T) {
	for _, tc := range []struct {
		name        string
		response    map[string]any
		want        []string
		wantMissing []string
	}{
		{
			name: "matching identities do not imply current test health",
			response: map[string]any{
				"scenario": "demo", "currentTestHealth": "UNKNOWN",
				"results": []any{map[string]any{
					"runId": "run-current", "runState": "succeeded", "phase": "unit", "phaseStatus": "VALIDATION_STATUS_SUCCEEDED", "completedAt": "2026-11-24T10:00:00Z",
					"freshness": map[string]any{"state": "CURRENT", "reason": "all identity scopes match", "scopes": []any{map[string]any{"scope": "unit", "state": "CURRENT", "capturedIdentity": "sha-a", "currentIdentity": "sha-a", "reason": "unchanged"}}},
					"findings":  []any{map[string]any{"severity": "ERROR", "code": "assertion", "title": "Assertion failed", "message": "expected value did not match", "location": "pkg/example_test.go:18"}},
				}},
			},
			want: []string{"current test health is UNKNOWN", "run=run-current run_state=succeeded", "terminal_status=VALIDATION_STATUS_SUCCEEDED", "freshness=CURRENT", "identity scope=unit state=CURRENT captured=sha-a current=sha-a", "ERROR assertion"},
		},
		{
			name: "changed identity remains visible as stale",
			response: map[string]any{
				"scenario": "demo", "currentTestHealth": "UNKNOWN",
				"results": []any{map[string]any{"runId": "run-stale", "runState": "succeeded", "phase": "unit", "phaseStatus": "VALIDATION_STATUS_SUCCEEDED", "freshness": map[string]any{"state": "STALE", "reason": "source changed", "scopes": []any{map[string]any{"scope": "unit", "state": "STALE", "capturedIdentity": "sha-old", "currentIdentity": "sha-new", "reason": "source changed"}}}, "findings": []any{}}},
			},
			want: []string{"current test health is UNKNOWN", "freshness=STALE", "captured=sha-old current=sha-new", "freshness_reason=source changed"},
		},
		{
			name: "missing identity stays unknown",
			response: map[string]any{
				"scenario": "demo", "currentTestHealth": "UNKNOWN",
				"results": []any{map[string]any{"runId": "run-legacy", "runState": "succeeded", "phase": "unit", "phaseStatus": "VALIDATION_STATUS_SUCCEEDED", "freshness": map[string]any{"state": "UNKNOWN", "reason": "current identity unavailable", "scopes": []any{map[string]any{"scope": "unit", "state": "UNKNOWN", "capturedIdentity": "sha-a", "reason": "current identity unavailable"}}}, "findings": []any{}}},
			},
			want: []string{"current test health is UNKNOWN", "freshness=UNKNOWN", "captured=sha-a current=UNKNOWN", "current identity unavailable"},
		},
		{
			name:        "active latest run has no older-result fallback",
			response:    map[string]any{"scenario": "demo", "currentTestHealth": "UNKNOWN", "results": []any{}, "degradations": []any{map[string]any{"code": "latest_run_not_terminal", "reason": "the latest accepted run is queued or running; no older run is substituted"}}},
			want:        []string{"current test health is UNKNOWN", "latest_run_not_terminal", "no older run is substituted"},
			wantMissing: []string{"run="},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message, err := structpb.NewStruct(tc.response)
			require.NoError(t, err)
			var output bytes.Buffer
			require.NoError(t, cliapp.RenderListReport(&output, phaseEvidenceReport(message)))
			for _, fragment := range tc.want {
				require.Contains(t, output.String(), fragment)
			}
			for _, fragment := range tc.wantMissing {
				require.NotContains(t, output.String(), fragment)
			}
		})
	}

	// A future/partial owner response cannot promote test health. The CLI holds
	// current test health at UNKNOWN and emits a contract degradation.
	message, err := structpb.NewStruct(map[string]any{"scenario": "demo", "currentTestHealth": "PASS", "results": []any{}})
	require.NoError(t, err)
	var output bytes.Buffer
	require.NoError(t, cliapp.RenderListReport(&output, phaseEvidenceReport(message)))
	require.Contains(t, output.String(), "current test health is UNKNOWN")
	require.Contains(t, output.String(), "current_test_health_unverified")
	require.True(t, strings.Contains(output.String(), "degraded"))
}
