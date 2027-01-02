package prose

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

// TestAudienceLive runs the source-backed audience acceptance suite through
// the isolated local Studio route. It is opt-in because it calls the local AI
// Gateway. Set PROSE_AUDIENCE_LIVE=1 and AI_GATEWAY_URL to a loopback gateway.
// Optional PROSE_AUDIENCE_CASES filters comma-separated case IDs.
// Optional PROSE_AUDIENCE_OUT names a private output directory; otherwise a
// private temporary directory receives the JSON receipt. The receipt is written
// even when cases fail and includes evidence paths and per-draft reasons.
func TestAudienceLive(t *testing.T) {
	if os.Getenv("PROSE_AUDIENCE_LIVE") != "1" {
		t.Skip("optional local audience acceptance; set PROSE_AUDIENCE_LIVE=1 and a loopback AI_GATEWAY_URL")
	}
	gatewayURL := requireLoopbackAudienceGateway(t, strings.TrimSpace(os.Getenv("AI_GATEWAY_URL")))
	allCases := audienceAcceptanceCases()
	require.NoError(t, validateAudienceCases(allCases, audienceRepoRoot(t)))
	cases := selectAudienceLiveCases(t, allCases)

	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: gatewayURL}
	studio := NewStudio(service)
	requireAudienceSituations(t, studio, cases)

	out := audienceAcceptanceOutput{
		Version:     1,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Gateway:     gatewayURL,
		Cases:       runAudienceCases(t, t.Context(), studio, cases),
	}
	summarizeAudienceOutput(&out)
	outPath, saveErr := saveAudienceOutput(os.Getenv("PROSE_AUDIENCE_OUT"), out)
	if saveErr != nil {
		t.Errorf("save private audience outputs: %v", saveErr)
	} else {
		t.Logf("private audience outputs written to %s", outPath)
	}
	requireAudienceOutputPassed(t, out, outPath)
}

func selectAudienceLiveCases(t *testing.T, allCases []audienceCase) []audienceCase {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("PROSE_AUDIENCE_CASES"))
	if raw == "" {
		return allCases
	}
	cases, err := filterAudienceCases(allCases, raw)
	require.NoError(t, err)
	return cases
}

func requireAudienceSituations(t *testing.T, studio *Studio, cases []audienceCase) {
	t.Helper()
	supported, err := studio.Situations(t.Context())
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, v := range supported {
		ids[v.ID] = true
	}
	for _, c := range cases {
		require.True(t, ids[c.Situation], "case %s uses unsupported situation %q", c.ID, c.Situation)
	}
}

func runAudienceCases(t *testing.T, ctx context.Context, studio *Studio, cases []audienceCase) []audienceCaseOutput {
	t.Helper()
	out := make([]audienceCaseOutput, 0, len(cases))
	for _, c := range cases {
		co := runAudienceCase(ctx, studio, c)
		out = append(out, co)
		t.Logf("case %s status=%s accepted=%v drafts=%d rejected=%v", co.ID, co.Status, co.Accepted, len(co.Drafts), co.RejectionReasons)
	}
	return out
}

func summarizeAudienceOutput(out *audienceAcceptanceOutput) {
	out.Summary.Cases = len(out.Cases)
	for _, co := range out.Cases {
		if co.Accepted {
			out.Summary.AcceptedCases++
		} else {
			out.Summary.RejectedCases++
		}
		for _, d := range co.Drafts {
			out.Summary.TotalDrafts++
			if !d.Accepted {
				out.Summary.RejectedDrafts++
			}
		}
	}
}

func requireAudienceOutputPassed(t *testing.T, out audienceAcceptanceOutput, outPath string) {
	t.Helper()
	for _, co := range out.Cases {
		co := co
		t.Run(co.ID, func(t *testing.T) {
			require.Empty(t, co.RejectionReasons, "case rejected; inspect %s", outPath)
			require.Equal(t, "done", co.Status, "case did not complete; inspect %s", outPath)
			require.True(t, co.Accepted, "case rejected; inspect %s", outPath)
			require.Len(t, co.Drafts, 1)
			for _, d := range co.Drafts {
				require.True(t, d.Accepted, "draft %d rejected: %s", d.Version, strings.Join(d.RejectionReasons, "; "))
			}
		})
	}
	require.Equal(t, len(out.Cases), out.Summary.AcceptedCases, "inspect %s", outPath)
}

func requireLoopbackAudienceGateway(t *testing.T, raw string) string {
	t.Helper()
	require.NotEmpty(t, raw, "AI_GATEWAY_URL must point at the local AI Gateway")
	parsed, err := url.Parse(raw)
	require.NoError(t, err)
	require.Contains(t, []string{"http", "https"}, parsed.Scheme)
	require.Empty(t, parsed.User, "loopback gateway URL must not contain credentials")
	host := parsed.Hostname()
	require.True(t, host == "127.0.0.1" || host == "localhost" || host == "::1", "gateway must be loopback, got %q", host)
	return strings.TrimRight(raw, "/")
}

func filterAudienceCases(all []audienceCase, raw string) ([]audienceCase, error) {
	wanted := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id != "" {
			wanted[id] = true
		}
	}
	if len(wanted) == 0 {
		return all, nil
	}
	known := map[string]bool{}
	var out []audienceCase
	for _, c := range all {
		known[c.ID] = true
		if wanted[c.ID] {
			out = append(out, c)
		}
	}
	for id := range wanted {
		if !known[id] {
			return nil, fmt.Errorf("unknown PROSE_AUDIENCE_CASES id %q", id)
		}
	}
	if len(out) != len(wanted) {
		return nil, fmt.Errorf("PROSE_AUDIENCE_CASES requested %d cases, matched %d", len(wanted), len(out))
	}
	return out, nil
}

func runAudienceCase(ctx context.Context, studio *Studio, c audienceCase) audienceCaseOutput {
	runCtx, cancel := audienceCaseRunContext(ctx, c)
	defer cancel()
	out := initialAudienceCaseOutput(c)
	r, err := submitAudienceBrief(runCtx, studio, c)
	if err != nil {
		out.Status = "submit_failed"
		out.Error = err.Error()
		out.RejectionReasons = append(out.RejectionReasons, "submit failed: "+err.Error())
		return out
	}
	out.RunID = r.ID
	out.Status = "done"
	if composeErr := studio.compose(runCtx, &r); composeErr != nil {
		out.Status = "compose_failed"
		out.Error = composeErr.Error()
		out.RejectionReasons = append(out.RejectionReasons, "compose failed: "+composeErr.Error())
	}
	out.Model = r.Model
	if r.Situation != nil {
		out.Resolved = r.Situation.ID
	}
	out.RejectionReasons = append(out.RejectionReasons, audienceSituationReasons(c, r)...)
	if len(r.Drafts) == 0 {
		out.RejectionReasons = append(out.RejectionReasons, "no drafts returned")
		out.Accepted = false
		return out
	}
	out.Drafts = audienceDraftOutputs(c, r.Drafts, &out)
	out.Accepted = len(out.RejectionReasons) == 0 && len(out.Drafts) > 0
	return out
}

func audienceCaseRunContext(ctx context.Context, c audienceCase) (context.Context, context.CancelFunc) {
	timeout := 4 * time.Minute
	if c.Situation == "technical-article" {
		timeout = 9 * time.Minute
	}
	return context.WithTimeout(ctx, timeout)
}

func initialAudienceCaseOutput(c audienceCase) audienceCaseOutput {
	return audienceCaseOutput{
		ID:            c.ID,
		Group:         c.Group,
		Situation:     c.Situation,
		Audience:      c.Audience,
		Medium:        c.Medium,
		Brief:         c.Message,
		EvidencePaths: audienceEvidencePaths(c),
		Evidence:      c.Evidence,
		Status:        "queued",
	}
}

func submitAudienceBrief(ctx context.Context, studio *Studio, c audienceCase) (Run, error) {
	req := Brief{
		Message:   c.Message,
		Context:   audienceCaseContext(c),
		Situation: c.Situation,
		Count:     1,
		LocalOnly: true,
	}
	return studio.Submit(ctx, req, false)
}

func audienceSituationReasons(c audienceCase, r Run) []string {
	if r.Situation != nil && r.Situation.ID == c.Situation {
		return nil
	}
	resolved := "<nil>"
	if r.Situation != nil {
		resolved = r.Situation.ID
	}
	return []string{fmt.Sprintf("situation mismatch: want %s, got %s", c.Situation, resolved)}
}

func audienceDraftOutputs(c audienceCase, texts []string, out *audienceCaseOutput) []audienceDraftOutput {
	drafts := make([]audienceDraftOutput, 0, len(texts))
	for i, text := range texts {
		reasons := validateAudienceDraft(c, text)
		d := audienceDraftOutput{
			Version:          i + 1,
			Text:             text,
			Chars:            utf8.RuneCountInString(strings.TrimSpace(text)),
			Words:            len(strings.Fields(text)),
			Accepted:         len(reasons) == 0,
			RejectionReasons: reasons,
		}
		drafts = append(drafts, d)
		if len(reasons) > 0 {
			out.RejectionReasons = append(out.RejectionReasons, fmt.Sprintf("draft %d: %s", i+1, strings.Join(reasons, "; ")))
		}
	}
	return drafts
}
