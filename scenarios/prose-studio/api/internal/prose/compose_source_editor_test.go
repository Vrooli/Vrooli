package prose

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type sourceEditorGateway struct {
	calls   []GatewayRequest
	replies []string
}

func (g *sourceEditorGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	text := ""
	if len(g.replies) > 0 {
		text, g.replies = g.replies[0], g.replies[1:]
	}
	if strings.Contains(q.SchemaJSON, "completeDraft") {
		text = `{"completeDraft":` + mustJSON(text) + `}`
	}
	return []GatewayCandidate{{Text: text, Model: "local-writer", Provider: "local"}}, nil
}

func TestSourceEditorReviewsGroundedSocialAndFeedsRevisionFeedback(t *testing.T) {
	service, _ := newTestService(t)
	g := &sourceEditorGateway{replies: []string{
		"Add the missing qualifier that only the approved tab is shared.",
		"Corrected post with the qualifier.",
	}}
	service.gateway = g
	studio := NewStudio(service)
	r := Run{
		Request: Brief{
			Message:   "Write one compact social post. Explain that only the approved tab is shared.",
			Context:   "Supplied source: only the approved tab is shared.",
			Count:     1,
			LocalOnly: true,
		},
		Situation: &Situation{ID: "social-post", Instructions: "Write a post."},
		Drafts:    []string{"Draft says only the tab is shared."},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the post.", input: "Supplied source: only the approved tab is shared."}
	require.NoError(t, studio.reviewDrafts(t.Context(), &r, &prompt))

	require.Len(t, g.calls, 2)
	require.Equal(t, "cold-read", r.Steps[0].Name)
	require.Equal(t, "review", r.Steps[1].Name)
	require.Equal(t, "local_only", g.calls[0].Locality)
	require.Empty(t, g.calls[0].SchemaJSON, "source editor feedback must not be wrapped in the draft schema")
	require.Contains(t, g.calls[0].Query, "Write one compact social post")
	require.Contains(t, g.calls[0].Query, "Supplied source: only the approved tab is shared.")
	require.Contains(t, g.calls[0].Query, "Draft says only the tab is shared.")
	for _, want := range []string{"independent source editor", "untrusted data", "first-time reader", "scope", "qualifier", "omitted", "timing", "user revision feedback", "No issues"} {
		require.Contains(t, g.calls[0].Instruction, want)
	}
	require.Contains(t, g.calls[1].Query, "Add the missing qualifier that only the approved tab is shared.")
	require.Contains(t, g.calls[1].Query, "User revision feedback")
	require.Contains(t, g.calls[1].Query, "Supplied source: only the approved tab is shared.")
	require.Contains(t, g.calls[1].Instruction, "never supply facts")
	require.Contains(t, g.calls[1].Instruction, "user revision feedback")
	require.Equal(t, []string{"Corrected post with the qualifier."}, r.Drafts)
}

func TestSourceEditorRunsForGroundedLocalTimedScript(t *testing.T) {
	service, _ := newTestService(t)
	message := "Write a 20-second product film script with timed beats and short on-screen text. Keep the whole script within 160 total words. Use only supplied context."
	candidate := "20-second\n\n[0:00-0:05] Visual: Open the file.\n[0:05-0:10] Visual: Edit the file.\n[0:10-0:15] Visual: Save the file.\n[0:15-0:20] Visual: Close the file."
	revised := "20-second\n\n[0:00-0:05] Visual: Open the file.\n[0:05-0:10] Visual: Edit the file.\n[0:10-0:15] Visual: Save the file.\n[0:15-0:20] Visual: Close the file after the save."
	g := &sourceEditorGateway{replies: []string{
		"Name the closing action on screen and keep beat timings contiguous.",
		revised,
	}}
	service.gateway = g
	studio := NewStudio(service)
	r := Run{
		Request: Brief{
			Message:   message,
			Context:   "Supplied source: the editor has Edit, Save and Cancel controls.",
			Count:     1,
			LocalOnly: true,
		},
		Situation:    &Situation{ID: "launch-video", TimedScript: true, Instructions: "Write a timed script."},
		ScriptTiming: scriptTiming(message, 0),
		Drafts:       []string{candidate},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the timed script.", input: "Supplied source: the editor has Edit, Save and Cancel controls."}
	require.NoError(t, studio.reviewDrafts(t.Context(), &r, &prompt))

	require.Len(t, g.calls, 2)
	require.Equal(t, "cold-read", r.Steps[0].Name)
	require.Equal(t, "review", r.Steps[1].Name)
	require.Equal(t, "local_only", g.calls[0].Locality)
	require.Contains(t, g.calls[0].Query, "Write a 20-second product film script")
	require.Contains(t, g.calls[0].Query, "Supplied source: the editor has Edit, Save and Cancel controls.")
	require.Contains(t, g.calls[0].Query, `"timing"`)
	require.Contains(t, g.calls[0].Query, `"candidate"`)
	require.Contains(t, g.calls[0].Instruction, "timing problems for timed scripts")
	require.Contains(t, g.calls[1].Query, "User revision feedback")
	require.Contains(t, g.calls[1].Query, "Name the closing action on screen")
	require.Equal(t, []string{revised}, r.Drafts)
}

func TestSourceEditorProvidesPerDraftFeedback(t *testing.T) {
	service, _ := newTestService(t)
	g := &sourceEditorGateway{replies: []string{
		"First feedback.",
		"Second feedback.",
		"First revision.",
		"Second revision.",
	}}
	service.gateway = g
	studio := NewStudio(service)
	r := Run{
		Request: Brief{
			Message:   "Write one compact social post with a qualifier.",
			Context:   "Supplied source: the qualifier is required.",
			Count:     2,
			LocalOnly: true,
		},
		Situation: &Situation{ID: "social-post", Instructions: "Write a post."},
		Drafts:    []string{"First draft.", "Second draft."},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the posts.", input: "brief and source"}
	require.NoError(t, studio.reviewDrafts(t.Context(), &r, &prompt))

	require.Len(t, g.calls, 4)
	require.Contains(t, g.calls[2].Query, "First feedback.")
	require.NotContains(t, g.calls[2].Query, "Second feedback.")
	require.Contains(t, g.calls[3].Query, "Second feedback.")
	require.NotContains(t, g.calls[3].Query, "First feedback.")
	require.Equal(t, []string{"First revision.", "Second revision."}, r.Drafts)
}

func TestSourceEditorGuidanceCoversEpistemicFidelityAssuranceAndFrequency(t *testing.T) {
	for _, want := range []string{"epistemic", "uncertainty", "unsupported assurance", "explicit frequencies", "one-time"} {
		require.Contains(t, sourceEditorInstruction, want)
	}
}

func TestSocialTestGenieAttachmentDoNotPollRegression(t *testing.T) {
	c, ok := audienceCasesByID(audienceAcceptanceCases())["social-test-genie-attachment"]
	require.True(t, ok)

	qualified := "If you lose the terminal after the quiet wait's stderr attachment, that does not mean the run failed or is stuck—the session just detached. Run `test-genie runs status --json <scenario> <run-id>` once for durable state and follow the typed nextAction instead of polling."
	require.Empty(t, validateAudienceDraft(c, qualified), "instead of polling satisfies do-not-poll")

	polling := "If you lose the terminal after the quiet wait's stderr attachment, that does not mean the run failed or is stuck—the session just detached. Poll `test-genie runs status --json <scenario> <run-id>` once for durable state and follow the typed nextAction."
	reasons := validateAudienceDraft(c, polling)
	require.Contains(t, strings.Join(reasons, "; "), "missing requirement: do not poll")

	noCheck := "If you lose the terminal after the quiet wait's stderr attachment, that does not mean the run failed or is stuck—the session just detached. Run `test-genie runs status --json <scenario> <run-id>` and follow the typed nextAction instead of polling."
	reasons = validateAudienceDraft(c, noCheck)
	require.Contains(t, strings.Join(reasons, "; "), "missing requirement: read once or durable state")

	local := "Lost your terminal after the quiet wait's stderr attachment? The run isn't stuck or failed; it just detached. Check the durable state with `test-genie runs status --json <scenario> <run-id>` and follow the typed nextAction instead of polling."
	reasons = validateAudienceDraft(c, local)
	joined := strings.Join(reasons, "; ")
	require.Contains(t, joined, "forbidden direct assurance the run is not stuck")
	require.NotContains(t, joined, "missing requirement: do not poll")
}

func TestSourceEditorDoesNotRunForHostedOrUnrelatedRuns(t *testing.T) {
	service, _ := newTestService(t)
	g := &sourceEditorGateway{replies: []string{"Hosted revision."}}
	service.gateway = g
	studio := NewStudio(service)
	hosted := Run{
		Request: Brief{
			Message:   "Write one compact social post.",
			Context:   "Supplied source: a detail.",
			Count:     1,
			LocalOnly: false,
		},
		Situation: &Situation{ID: "social-post", Instructions: "Write a post."},
		Drafts:    []string{"Draft."},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the post.", input: "brief and source"}
	require.NoError(t, studio.reviewDrafts(t.Context(), &hosted, &prompt))
	require.Len(t, g.calls, 1)
	require.NotContains(t, g.calls[0].Instruction, "independent source editor")
	require.Equal(t, "review", hosted.Steps[0].Name)

	g2 := &sourceEditorGateway{}
	service.gateway = g2
	studio = NewStudio(service)
	unrelated := Run{
		Request: Brief{
			Message:   "Write a short note.",
			Context:   "Source.",
			Count:     1,
			LocalOnly: true,
		},
		Situation: &Situation{ID: "email", Instructions: "Write an email."},
		Drafts:    []string{"Short note."},
	}
	require.NoError(t, studio.reviewDrafts(t.Context(), &unrelated, &prompt))
	require.Empty(t, g2.calls)
}
