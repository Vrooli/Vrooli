package studio

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"prose-studio/internal/prose"
)

// TestManuscriptAuditLive exercises the built CLI and production HTTP handler
// against a real loopback AI Gateway. It writes only private local receipts;
// the temporary server has no database or library. Enable with
// PROSE_STORY_AUDIT_LIVE=1 and provide PROSE_MANUSCRIPT_CLI,
// AI_GATEWAY_URL, PROSE_STORY_AUDIT_PLAN, PROSE_STORY_AUDIT_ORIGINAL and
// PROSE_STORY_AUDIT_REVISED. Receipts land in PROSE_STORY_AUDIT_OUT (default
// /tmp/prose5/live/storyaudit).
func TestManuscriptAuditLive(t *testing.T) {
	if os.Getenv("PROSE_STORY_AUDIT_LIVE") != "1" {
		t.Skip("set PROSE_STORY_AUDIT_LIVE=1 to run the opt-in local Gateway audit")
	}
	gatewayURL := strings.TrimSpace(os.Getenv("AI_GATEWAY_URL"))
	require.NotEmpty(t, gatewayURL, "AI_GATEWAY_URL must point at the local AI Gateway")
	parsed, err := url.Parse(gatewayURL)
	require.NoError(t, err)
	host := parsed.Hostname()
	require.True(t, host == "127.0.0.1" || host == "localhost" || host == "::1", "gateway must be loopback, got %q", host)
	binary := strings.TrimSpace(os.Getenv("PROSE_MANUSCRIPT_CLI"))
	require.NotEmpty(t, binary)
	require.True(t, filepath.IsAbs(binary))
	planPath := strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_PLAN"))
	require.NotEmpty(t, planPath)
	planRaw, err := os.ReadFile(planPath)
	require.NoError(t, err)
	planStrings := auditStringsFromJSON(t, planRaw)
	outDir := strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_OUT"))
	if outDir == "" {
		outDir = "/tmp/prose5/live/storyaudit"
	}
	require.NoError(t, os.MkdirAll(outDir, 0700))

	studio := prose.NewStudio(prose.NewWithGateway(nil, prose.HTTPGateway{BaseURL: gatewayURL}))
	router := mux.NewRouter()
	Module(studio).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	cases := []struct {
		name, env, file string
		requireOwen     bool
	}{
		{name: "original", env: "PROSE_STORY_AUDIT_ORIGINAL", file: "original-chapter3.json", requireOwen: true},
		{name: "revised", env: "PROSE_STORY_AUDIT_REVISED", file: "revised-chapter3.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copyPath := strings.TrimSpace(os.Getenv(tc.env))
			require.NotEmpty(t, copyPath)
			copyRaw, err := os.ReadFile(copyPath)
			require.NoError(t, err)
			receipt := filepath.Join(outDir, tc.file)
			_ = os.Remove(receipt)
			args := []string{"--api-base", server.URL, "write", "manuscript", "audit",
				"--plan", planPath, "--copy", copyPath, "--chapter", "3", "--out", receipt}
			cmd := exec.CommandContext(t.Context(), binary, args...)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			output, err := cmd.Output()
			require.NoError(t, err, stderr.String())
			require.NotEmpty(t, output)
			info, err := os.Stat(receipt)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0600), info.Mode().Perm())
			var result prose.ManuscriptAuditResponse
			receiptBytes, err := os.ReadFile(receipt)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(receiptBytes, &result))
			require.Equal(t, "manuscript-continuity-audit", result.Workflow)
			require.Equal(t, "complete", result.Status)
			require.True(t, result.LocalOnly)
			require.False(t, result.CPUOnly)
			require.False(t, result.Uploaded)
			require.False(t, result.Stored)
			require.False(t, result.AutomaticApproval)
			require.Equal(t, "required", result.HumanReview)
			require.Equal(t, "none", result.Decision)
			require.Equal(t, "none", result.Guarantee)
			require.NotEmpty(t, result.Provider)
			require.NotEmpty(t, result.Model)
			require.NotContains(t, strings.ToLower(result.Provider), "fixture")
			require.Len(t, result.Chapters, 1)
			chapter := result.Chapters[0]
			require.Equal(t, 3, chapter.Chapter)
			require.Equal(t, "complete", chapter.Status)
			require.NotNil(t, chapter.Findings)
			require.Equal(t, len(chapter.Findings), result.Summary.Assertions)
			owen := false
			for _, finding := range chapter.Findings {
				require.Contains(t, string(copyRaw), finding.ActualQuote)
				planHit := false
				for _, field := range planStrings {
					if strings.Contains(field, finding.PlanQuote) {
						planHit = true
						break
					}
				}
				require.True(t, planHit, "planQuote must occur in the plan: %q", finding.PlanQuote)
				require.Greater(t, finding.Line, 0)
				require.GreaterOrEqual(t, finding.EndLine, finding.Line)
				require.Greater(t, finding.ChapterLine, 0)
				joined := strings.ToLower(strings.Join([]string{finding.Summary, finding.Explanation, finding.ActualQuote, finding.PlanQuote}, " "))
				if strings.Contains(joined, "owen") && (strings.Contains(joined, "2019") || strings.Contains(joined, "died") || strings.Contains(joined, "dead") || strings.Contains(joined, "three years")) {
					owen = true
				}
			}
			if tc.requireOwen {
				require.NotEmpty(t, chapter.Findings)
				require.True(t, owen, "chapter 3 audit must flag the Owen death/age conflict; receipt %s", receipt)
			}
			t.Logf("%s: %d findings, %d skipped, provider=%s model=%s receipt=%s",
				tc.name, len(chapter.Findings), len(chapter.Skipped), result.Provider, result.Model, receipt)
		})
	}
}

func auditStringsFromJSON(t *testing.T, raw []byte) []string {
	t.Helper()
	var value any
	require.NoError(t, json.Unmarshal(raw, &value))
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			out = append(out, x)
		case []any:
			for _, item := range x {
				walk(item)
			}
		case map[string]any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(value)
	if len(out) == 0 {
		t.Fatalf("%s", fmt.Sprintf("plan had no strings: %d bytes", len(raw)))
	}
	return out
}
