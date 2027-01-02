package prose

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Each case is a separate classification request. Do not call
// drafting, web search, or external models to measure situation selection.
func TestLiveSituationRouting(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_ROUTING_TEST") != "1" {
		t.Skip("opt-in local routing benchmark")
	}
	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	studio := NewStudio(service)
	custom, err := studio.PutSituation(t.Context(), Situation{ID: "incident-report", Title: "Incident postmortem", Description: "Document an outage, impact, root cause, recovery timeline and follow-up actions for the engineering team.", Instructions: "Use only the supplied incident timeline."})
	require.NoError(t, err)
	for _, tc := range []struct{ want, brief string }{
		{custom.ID, "Turn the incident timeline into an engineering postmortem of our database outage."},
		{"proposal", "Pitch a paid checkout accessibility review to a freelance client with a defined deliverable and acceptance check."},
		{"educational-video", "Write a 15-minute video explaining the current status of the Riemann hypothesis to high school students."},
		{"cover-letter", "Write a cover letter connecting my keyboard testing experience to this employer's requirements."},
		{"resume", "Tailor my résumé bullets to this QA engineer opening."},
		{"slides", "Turn our retention report into six slides with speaker notes."},
		{"devlog", "Turn this week's commits into a short devlog for other developers."},
		{"marketing", "Write landing page copy for our new invoicing tool with a call to action."},
		{"email", "Follow up by email about the unpaid invoice and ask when to expect payment."},
		{"in-this-town", "Write a Roblox In This Town meme about a town where nobody can jump."},
		{"minecraft", "Narrate a Minecraft survival challenge where I build a shelter before sunset."},
		{"entertainment-video", "Script a five minute comedy sketch about a baker who only makes imaginary cakes."},
		{"short-video", "Write a vertical 20-second short with a surprise ending about a missing sock."},
		{"general", "Rewrite this paragraph for clarity and remove repetition."},
	} {
		t.Run(tc.want, func(t *testing.T) {
			r := Run{Request: Brief{Message: tc.brief, LocalOnly: true, Preview: true}}
			require.NoError(t, studio.route(t.Context(), &r))
			require.Equal(t, tc.want, r.Situation.ID, tc.brief)
		})
	}
}

type narrationProbe struct {
	HTTPGateway
	t *testing.T
}

func (g narrationProbe) Generate(ctx context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	out, err := g.HTTPGateway.Generate(ctx, q)
	if err == nil && len(out) > 0 {
		g.t.Logf("role=%s words=%d redacted=%v", q.Role, len(strings.Fields(out[0].Text)), unexpectedRedaction([]string{out[0].Text}, ""))
	}
	return out, err
}

func TestLiveLongScript(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_LONG_TEST") != "1" {
		t.Skip("opt-in local long narration")
	}
	service, _ := newTestService(t)
	service.gateway = narrationProbe{HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}, t}
	studio := NewStudio(service)
	r := Run{Request: Brief{LocalOnly: true, Count: 1, Message: "Write an educational video script for middle school students, at least 15 minutes long. Explain prime numbers using groups of tiles, work through 12 and 13, explain why 1 is not prime and finish with a practice question about 17 and its answer. Spoken narration only."}}
	queued, err := studio.Submit(t.Context(), r.Request, false)
	require.NoError(t, err)
	require.NoError(t, studio.next(t.Context()))
	r, err = studio.Run(t.Context(), queued.ID)
	require.NoError(t, err)
	for _, step := range r.Steps {
		t.Log(step.Name, step.Model, step.OutputTokens)
	}
	for _, draft := range r.Drafts {
		t.Log("words", len(strings.Fields(draft)))
		t.Log(draft)
	}
	require.Equal(t, "done", r.Status, r.Error)
	require.NotNil(t, r.Timing)
	require.Positive(t, r.Timing.Planned)
	require.Equal(t, r.Timing.Planned, r.Timing.Completed)
	require.Equal(t, "educational-video", r.Situation.ID)
	require.Len(t, r.Drafts, 1)
	draft := r.Drafts[0]
	require.GreaterOrEqual(t, len(strings.Fields(draft)), 2100)
	for _, pattern := range []string{`(?i)\b(12|twelve)\b`, `(?i)\b(13|thirteen)\b`, `(?i)\b(17|seventeen)\b`} {
		require.Regexp(t, pattern, draft)
	}
	tail := strings.Fields(draft)
	closing := strings.Join(tail[len(tail)-350:], " ")
	require.Regexp(t, `(?i)\b(17|seventeen)\b[^.!?]{0,85}\bprime\b`, closing)
	require.Regexp(t, `(?i)\b(1|one)\b[^.!?]{0,120}(only (?:has )?one|one (?:distinct )?(?:positive )?(factor|divisor)|not (?:a )?prime|isn't (?:a )?prime)`, draft)
	require.NotContains(t, strings.ToLower(draft), "[redacted]")
}
