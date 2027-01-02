package prose

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type rewriteSuiteCase struct {
	ID    string `json:"id"`
	Input string `json:"input"`
}

type rewriteSuiteFile struct {
	Cases []rewriteSuiteCase `json:"cases"`
}

type rewriteSuiteOutput struct {
	ID       string `json:"id"`
	Input    string `json:"input"`
	Output   string `json:"output,omitempty"`
	Status   string `json:"status"`
	Accepted bool   `json:"accepted"`
	Grade    string `json:"grade,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Error    string `json:"error,omitempty"`
	Attempts int    `json:"attempts"`
}

type fixedRoleGateway struct {
	Gateway
	role string
}

func (g fixedRoleGateway) Generate(ctx context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	req.Role = g.role
	return g.Gateway.Generate(ctx, req)
}

// Opt-in acceptance harness for the real editorial rewrite path.
// Set PROSE_STUDIO_REWRITE_SUITE to a private JSON file with cases[].id and
// cases[].input. It logs no source or output text; results are written to a
// private temp file unless PROSE_STUDIO_REWRITE_OUT names one. Optional
// PROSE_STUDIO_REWRITE_ROLE selects the local gateway role to exercise.
func TestLocalInstructionalRewriteSuite(t *testing.T) {
	suitePath := os.Getenv("PROSE_STUDIO_REWRITE_SUITE")
	if suitePath == "" {
		t.Skip("set PROSE_STUDIO_REWRITE_SUITE to opt in to the private rewrite suite")
	}
	raw, err := os.ReadFile(suitePath)
	require.NoError(t, err)
	var suite rewriteSuiteFile
	require.NoError(t, json.Unmarshal(raw, &suite))
	require.NotEmpty(t, suite.Cases, "suite has no cases")
	baseURL := os.Getenv("AI_GATEWAY_URL")
	require.NotEmpty(t, baseURL, "AI_GATEWAY_URL is required for local gateway acceptance")
	service, _ := newTestService(t)
	var gateway Gateway = HTTPGateway{BaseURL: baseURL}
	if role := strings.TrimSpace(os.Getenv("PROSE_STUDIO_REWRITE_ROLE")); role != "" {
		gateway = fixedRoleGateway{Gateway: gateway, role: role}
	}
	service.gateway = gateway
	studio := NewStudio(service)
	ctx := t.Context()

	outPath := os.Getenv("PROSE_STUDIO_REWRITE_OUT")
	if outPath == "" {
		dir, err := os.MkdirTemp("", "prose-studio-rewrite-")
		require.NoError(t, err)
		outPath = filepath.Join(dir, "outputs.json")
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(outPath), 0o700))
	outputs := make([]rewriteSuiteOutput, 0, len(suite.Cases))
	seen := map[string]bool{}
	failures := 0

	for index, evalCase := range suite.Cases {
		require.NotEmpty(t, strings.TrimSpace(evalCase.ID), "case %d has no id", index)
		require.False(t, seen[evalCase.ID], "duplicate case id %q", evalCase.ID)
		seen[evalCase.ID] = true
		require.NotEmpty(t, strings.TrimSpace(evalCase.Input), "case %q has no input", evalCase.ID)
		output := rewriteSuiteOutput{ID: evalCase.ID, Input: evalCase.Input, Status: "queued"}
		runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		pieceValue, err := studio.DeskWrite(runCtx, DeskMutation{Input: &DeskNewProject{Title: "Rewrite " + evalCase.ID, Pieces: []DeskNewPiece{{Title: "Rewrite " + evalCase.ID, Text: evalCase.Input}}}})
		if err != nil {
			output.Status, output.Error = "setup_failed", err.Error()
			cancel()
			outputs = append(outputs, output)
			failures++
			continue
		}
		piece := pieceValue.(DeskProject).Pieces[0]
		req, err := studio.RequestFeedback(runCtx, piece.ID, piece.Generation, fmt.Sprintf("rewrite-suite-%d", index), Feedback{
			Message: "Rewrite this instructional passage in a natural voice while preserving all source details.",
			Route:   RewriteRouteInstructional,
			Count:   1,
		})
		if err == nil {
			err = studio.next(runCtx)
		}
		if err == nil {
			req, err = studio.EditorialRequest(runCtx, req.ID)
		}
		if err != nil {
			output.Status, output.Error = "route_failed", err.Error()
			cancel()
			outputs = append(outputs, output)
			failures++
			continue
		}
		output.Status, output.Error = req.Status, req.Error
		run, _ := studio.Run(runCtx, req.RunID)
		for _, step := range run.Steps {
			if step.Name == "rewrite" || step.Name == "rewrite correction" {
				output.Attempts++
			}
		}
		if req.Status == "available" && len(req.Candidates) == 1 {
			output.Output = req.Candidates[0]
			ok, reason := validateInstructionalRewrite(evalCase.Input, output.Output)
			output.Accepted, output.Grade = ok, "rewrite_v2"
			output.Reason = reason
			if ok {
				if _, err := studio.CompareProposal(runCtx, piece.ID, piece.Generation, ComparisonInput{RequestID: req.ID}); err != nil {
					output.Status, output.Error = "review_failed", err.Error()
					ok = false
				}
			}
			if !ok {
				failures++
			}
		} else {
			output.Reason = req.Error
			failures++
		}
		cancel()
		t.Logf("case %s status=%s accepted=%v attempts=%d", output.ID, output.Status, output.Accepted, output.Attempts)
		outputs = append(outputs, output)
	}

	encoded, err := json.MarshalIndent(outputs, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(outPath, encoded, 0o600))
	require.NoError(t, os.Chmod(outPath, 0o600))
	t.Logf("outputs written to private file %s (%d cases, %d rejected)", outPath, len(outputs), failures)
	require.Zero(t, failures, "%d of %d rewrite cases were not accepted; inspect %s", failures, len(outputs), outPath)
}
