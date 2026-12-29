package prose

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"prose-studio/internal/jobs"
)

type fidelityGateway struct {
	calls   []GatewayRequest
	replies []string
}

func (g *fidelityGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	text := "Corrected deliverable."
	if len(g.replies) > 0 {
		text, g.replies = g.replies[0], g.replies[1:]
	}
	return []GatewayCandidate{{Text: text, Model: "test", Provider: "test"}}, nil
}

func TestTimedScriptBudgetSeparatesSpokenTimeline(t *testing.T) {
	timing := scriptTiming("Write a 15-second vertical creator-style script with on-screen captions.", 0)
	require.NotNil(t, timing)
	require.Equal(t, 15, timing.DurationSeconds)
	require.Equal(t, 140, timing.Pace)
	require.Equal(t, 32, timing.SpokenMin)
	require.Equal(t, 38, timing.SpokenMax)
	require.Equal(t, 120, timing.TotalMax)
	require.True(t, timing.outside([]string{strings.Repeat("word ", 121)}))
	require.False(t, timing.outside([]string{strings.Repeat("word ", 120)}))
	require.Nil(t, narrationTiming("15 seconds", 0), "shot lists must not become narration-only prompts")

	r := Run{Request: Brief{Message: "Write a 15-second vertical creator-style script."}, Situation: &Situation{ID: "ai-ugc", TimedScript: true}, ScriptTiming: timing}
	instructions := r.scriptInstructions()
	require.Contains(t, instructions, "timed script")
	require.Contains(t, instructions, "vertical 15-second")
	require.Contains(t, instructions, "32 to 38")
	require.Contains(t, instructions, "at most 120 words")
}

func TestTimedScriptPreviewSetsBudgetWithoutNarration(t *testing.T) {
	service, _ := newTestService(t)
	studio := NewStudio(service)
	studio.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	r := Run{
		Request:   Brief{Message: "Write a 20-second product film script with timed beats.", Situation: "launch-video", Preview: true, Count: 1},
		Situation: &Situation{ID: "launch-video", TimedScript: true, Instructions: "Write a timed script."},
	}
	require.NoError(t, studio.compose(t.Context(), &r))
	require.Nil(t, r.Timing)
	require.NotNil(t, r.ScriptTiming)
	require.Equal(t, 20, r.ScriptTiming.DurationSeconds)
	require.Equal(t, 160, r.ScriptTiming.TotalMax)
}

func TestFidelityIssuesCatchLiteralStructureAndScriptGaps(t *testing.T) {
	message := "Write a short comparison with a heading and a scannable list, one entry per surface, as a 15-second vertical script with timed beats, ending with 'Share one tab, not your session.'"
	r := Run{
		Request: Brief{
			Message: message,
			Context: `Repeat the exact command ` + "`prose-studio write manuscript --plan \"$PLAN\"`" + ` with the original key.`,
		},
		Situation:    &Situation{ID: "directory-page"},
		ScriptTiming: scriptTiming(message, 0),
		Drafts:       []string{"### Surfaces\n\n**Prose Studio**: draft.\n\nUse prose_studio instead."},
	}
	issues := strings.Join(r.fidelityIssues(), "\n")
	require.Contains(t, issues, "prose-studio write manuscript")
	require.Contains(t, issues, "Share one tab, not your session.")
	require.Contains(t, issues, "Markdown heading and one Markdown list item")
	require.NotContains(t, issues, "Shorten the timed script", "a short draft must not trigger the total-word cap")
	require.Contains(t, issues, `format "vertical"`)
	require.Contains(t, issues, "at least two contiguous timed beats")
}

func TestFidelityIssuesSeparateOverlongScriptFromMissingBeats(t *testing.T) {
	r := Run{
		Request:      Brief{Message: "Write a 15-second vertical script with timed beats."},
		Situation:    &Situation{ID: "ai-ugc", TimedScript: true},
		ScriptTiming: scriptTiming("Write a 15-second vertical script with timed beats.", 0),
		Drafts:       []string{strings.Repeat("word ", 121)},
	}
	issues := strings.Join(r.fidelityIssues(), "\n")
	require.Contains(t, issues, "Shorten the timed script to at most 120 words")
	require.Contains(t, issues, "at least two contiguous timed beats")

	r.Drafts = []string{"[0:00-0:75] Host: Opening.\n[0:05-0:15] Host: Closing."}
	issues = strings.Join(r.fidelityIssues(), "\n")
	require.Contains(t, issues, "malformed timestamp", "revisers must receive the precise ScriptTiming.reviewIssues diagnostics")
	require.NotContains(t, issues, "Shorten the timed script")
}

func TestFidelityFollowupRevisesRemainingStructuralIssue(t *testing.T) {
	service, _ := newTestService(t)
	g := &fidelityGateway{replies: []string{"Still just a paragraph.", "# Surfaces\n\n- Prose Studio: draft.\n- Web Console: remote operation."}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{
		Request:   Brief{Message: "Write a short comparison with a heading and a scannable list, ending with 'Share one tab, not your session.'", LocalOnly: true},
		Situation: &Situation{ID: "directory-page"},
		Drafts:    []string{"Missing both the list and the closing line."},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the comparison.", input: "brief and evidence"}
	require.NoError(t, s.reviewDrafts(t.Context(), &r, &prompt))
	require.Len(t, g.calls, 2)
	require.Contains(t, g.calls[1].Instruction, "Markdown heading and one Markdown list item")
	require.Equal(t, "# Surfaces\n\n- Prose Studio: draft.\n- Web Console: remote operation.", r.Drafts[0])
}

func TestFidelityFollowupChecksNarrationLengthGate(t *testing.T) {
	service, _ := newTestService(t)
	g := &fidelityGateway{replies: []string{"one two three four five six", "one two three"}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{
		Request:   Brief{Message: "Write a short spoken line.", LocalOnly: true},
		Situation: &Situation{ID: "email"},
		Timing:    &NarrationTiming{Pace: 140, Target: 3, Min: 1, Max: 5},
		Drafts:    []string{"too many words here for the requested spoken length"},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the line.", input: "brief"}
	require.NoError(t, s.reviewDrafts(t.Context(), &r, &prompt))
	require.Len(t, g.calls, 2)
	require.Equal(t, "one two three", r.Drafts[0])
}

func TestFidelityIssuesAcceptCompliantDraft(t *testing.T) {
	r := Run{
		Request: Brief{
			Message: "Write a short comparison with a heading and a scannable list, ending with 'Share one tab, not your session.'",
			Context: "Run `prose-studio write manuscript --plan \"$PLAN\"` first.",
		},
		Situation: &Situation{ID: "directory-page"},
		Drafts: []string{
			"# Surfaces\n\n- Prose Studio: draft and revise.\n- Web Console: remote operation.\n\nUse `prose-studio write manuscript --plan \"$PLAN\"` first. Share one tab, not your session.",
		},
	}
	// The literal has a backtick in the draft only when the context supplied one;
	// the request's quoted closing line must still be exact.
	require.Empty(t, r.fidelityIssues(), "%v", r.fidelityIssues())
}

func TestFidelityReviewRestoresMissingLiteralAndAuditsEvidence(t *testing.T) {
	service, _ := newTestService(t)
	exact := `prose-studio write manuscript --plan "$PLAN"`
	g := &fidelityGateway{replies: []string{"Revised article using " + exact + " exactly."}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{
		Request:   Brief{Message: "Write a practical article about resuming a manuscript with the exact command and the original key and plan.", Context: "Command: `" + exact + "`. A timeout leaves the server request running.", LocalOnly: true},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{"Draft using prose_studio write manuscript."},
	}
	prompt := writingPrompt{role: "write.default", instructions: "Write the article.", input: "brief and evidence"}
	require.NoError(t, s.reviewDrafts(t.Context(), &r, &prompt))
	require.Len(t, g.calls, 1)
	require.Contains(t, g.calls[0].Instruction, "Copy these required literal strings")
	require.Contains(t, g.calls[0].Instruction, exact)
	require.Contains(t, g.calls[0].Instruction, "every supplied fact, condition, consequence, privacy boundary and limitation")
	require.Equal(t, "Revised article using "+exact+" exactly.", r.Drafts[0])
}

func TestCompactAndScriptGuidanceScopesClaimsAndRejectsArtifacts(t *testing.T) {
	service, _ := newTestService(t)
	studio := NewStudio(service)
	situations, err := studio.Situations(t.Context())
	require.NoError(t, err)
	byID := map[string]Situation{}
	for _, s := range situations {
		byID[s.ID] = s
	}
	for _, id := range []string{"social-post", "launch-video", "ai-ugc"} {
		require.Contains(t, byID[id].Instructions, "exact strength and scope of the supplied evidence", id)
		require.Contains(t, byID[id].Instructions, "absolute guarantee", id)
		require.Contains(t, byID[id].Instructions, "footer artifact", id)
	}

	r := Run{Request: Brief{Message: "Write a 15-second vertical script with timed beats."}, Situation: &Situation{ID: "launch-video", TimedScript: true}, ScriptTiming: scriptTiming("Write a 15-second vertical script with timed beats.", 0)}
	instructions := r.scriptInstructions()
	require.Contains(t, instructions, "exact strength and scope of the supplied evidence")
	require.Contains(t, instructions, "absolute guarantee")
	require.Contains(t, instructions, "unrequested footer")
	require.Contains(t, instructions, "underscore-joined artifact")

	review, _ := r.reviewInstruction(instructions, "brief")
	require.Contains(t, review, "exact strength and scope of the supplied evidence")
	require.Contains(t, review, "privacy boundary")
	require.Contains(t, review, "Remove any unrequested footer")
	require.Contains(t, review, "underscore-joined artifact")
}

func TestOrdinaryShortWritingSkipsFidelityReview(t *testing.T) {
	short := Run{Request: Brief{Message: "Write a short note.", Context: "Remember the date.", LocalOnly: true}, Situation: &Situation{ID: "email"}}
	require.False(t, short.needsFidelityReview())
	revision := Run{Request: Brief{Message: strings.Repeat("Refine this existing draft carefully. ", 4), RevisionOf: "parent", Context: "notes", LocalOnly: true}, Situation: &Situation{ID: "email"}}
	require.False(t, revision.needsFidelityReview())
	manual := Run{Request: Brief{Message: strings.Repeat("Use the selected material carefully. ", 4), Context: "notes", LocalOnly: true}, Situation: &Situation{ID: "cover-letter"}, Material: &jobs.WritingMaterial{}}
	require.False(t, manual.needsFidelityReview())
}

func TestTechnicalArticleUnescapesParagraphsWithoutTouchingCode(t *testing.T) {
	r := Run{Request: Brief{}, Situation: &Situation{ID: "technical-article"}}
	out, err := r.withExamples("First.\\n\nNext paragraph.")
	require.NoError(t, err)
	require.Equal(t, "First.\n\nNext paragraph.", out)
	fenced := "Intro.\n```go\nfmt.Println(\"a\\\\nb\")\n```\nOutro."
	preserved, err := r.withExamples(fenced)
	require.NoError(t, err)
	require.Equal(t, fenced, preserved)
}
