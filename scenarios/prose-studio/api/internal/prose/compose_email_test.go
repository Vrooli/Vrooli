package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const emailFidelityMessage = "Write a support email with a subject line and greeting for a user whose import stopped at a checkpoint. Give the first action that keeps the existing workspace. Tell them which event proves the sealed archive was saved. Stay at most 90 words."

const emailFidelityContext = "" +
	"[docs/import.md] A `checkpoint` means the limit was reached. Only `sealed` confirms a complete ordered snapshot.\n" +
	"[docs/import.md] Retry the same command with the original key and plan.\n" +
	"[docs/import.md] A timeout leaves the server request running.\n" +
	"[docs/import.md] When settings need correction, keep the original workspace and use a new key for the revised settings."

func emailFidelityRun(draft string) Run {
	return Run{
		Request:   Brief{Message: emailFidelityMessage, Context: emailFidelityContext, LocalOnly: true},
		Situation: &Situation{ID: "email"},
		Drafts:    []string{draft},
	}
}

func TestEmailWordLimitParsing(t *testing.T) {
	for _, message := range []string{
		"Stay at most 115 words.",
		"Write an email of no more than 120 words.",
		"Use under 80 words.",
		"Keep the email within 65 words.",
		"Return a 90-word limit email.",
		"Write 70 words or fewer.",
	} {
		r := Run{Request: Brief{Message: message}, Situation: &Situation{ID: "email"}}
		limit, ok := r.emailWordLimit()
		require.True(t, ok, message)
		require.Positive(t, limit, message)
	}
	for _, message := range []string{"Write a 500 to 600 word article.", "Write at least 120 words.", "Write a short note."} {
		r := Run{Request: Brief{Message: message}, Situation: &Situation{ID: "email"}}
		_, ok := r.emailWordLimit()
		require.False(t, ok, message)
	}
	other := Run{Request: Brief{Message: "Stay at most 115 words."}, Situation: &Situation{ID: "social-post"}}
	_, ok := other.emailWordLimit()
	require.False(t, ok)
}

func TestEmailFidelityFlagsMissingEventMeaningAndEffect(t *testing.T) {
	r := emailFidelityRun("Subject: Resume your sealed import\n\nHello,\n\nYour import stopped at a checkpoint. Retry the same command with the original key and plan. When settings need correction, keep the existing workspace and use a new key for the revised settings. Only a `sealed` event means the archive is ready.\n\nThanks")
	issues := strings.Join(r.fidelityIssues(), "\n")
	require.Contains(t, issues, "complete ordered snapshot")
	require.Contains(t, issues, "timeout leaves the server request running")
	require.NotContains(t, issues, "Retry the same command", "a covered action must not be reported missing")
	require.Contains(t, r.briefPromptForTest(), "at most 90 words")
	require.Contains(t, r.briefPromptForTest(), "before dropping a requested point")
}

func (r Run) briefPromptForTest() string {
	instructions, _ := r.briefPrompt()
	return instructions
}

func TestEmailFidelityAcceptsCompleteDraftWithinBudget(t *testing.T) {
	r := emailFidelityRun("Subject: Resume your sealed import\n\nHello,\n\nYour import stopped at a checkpoint. Retry the same command with the original key and plan. If settings need correction, keep the existing workspace and use a new key for the revised settings. A timeout leaves the server request running. Only a `sealed` event confirms a complete ordered snapshot.\n\nThanks")
	require.LessOrEqual(t, len(strings.Fields(r.Drafts[0])), 90)
	require.Empty(t, r.fidelityIssues(), "%v", r.fidelityIssues())
}

func TestEmailFidelityFlagsOverLengthAndAuthorCheck(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write a short update email to a client. Stay at most 5 words."},
		Situation: &Situation{ID: "email"},
		Drafts:    []string{"Subject: Update\n\nHello, here is a longer update for you."},
	}
	issues := strings.Join(r.fidelityIssues(), "\n")
	require.Contains(t, issues, "Shorten the complete email to at most 5 words")
	require.Contains(t, issues, "instead of dropping required points")
	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 1)
	require.NotEmpty(t, r.AuthorChecks[0].Checks)
	require.Equal(t, 10, r.AuthorChecks[0].Checks[0].Actual)
	require.Equal(t, 5, r.AuthorChecks[0].Checks[0].Max)
}

func TestEmailFidelityReviewIsBoundedAndKeepsPoints(t *testing.T) {
	service, _ := newTestService(t)
	missing := "Subject: Resume your sealed import\n\nHello,\n\nYour import stopped at a checkpoint. Only a `sealed` event means the archive is ready.\n\nThanks"
	g := &fidelityGateway{replies: []string{missing, missing, "should not be called"}}
	service.gateway = g
	s := NewStudio(service)
	r := emailFidelityRun("Subject: Resume your sealed import\n\nHello,\n\nYour import stopped at a checkpoint.\n\nThanks")
	prompt := writingPrompt{role: "write.default", instructions: "Write the email.", input: "brief and evidence"}
	require.NoError(t, s.reviewDrafts(t.Context(), &r, &prompt))
	require.Len(t, g.calls, 2, "one review plus at most one bounded follow-up")
	require.Contains(t, g.calls[0].Instruction, "at most 90 words")
	require.Contains(t, g.calls[0].Instruction, "timeout leaves the server request running")
	require.Contains(t, g.calls[1].Instruction, "timeout leaves the server request running")
	require.Equal(t, "local_only", g.calls[0].Locality)
}
