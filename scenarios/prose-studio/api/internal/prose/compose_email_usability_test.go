package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEmailGuidanceKeepsNextActionAndConditionPathsPlain(t *testing.T) {
	r := Run{
		Request: Brief{
			Message: "Write a support email. Stay at most 100 words.",
			Context: "A timeout leaves the server request running.",
		},
		Situation: &Situation{ID: "email"},
	}
	instructions, _ := r.briefPrompt()
	require.Contains(t, instructions, "next action at the start of the body")
	require.Contains(t, instructions, "own sentence")
	require.Contains(t, instructions, "otherwise")
	require.Contains(t, instructions, "generic support boilerplate")
	require.NotContains(t, instructions, "event meaning")
}

func TestEmailIssuesRepairMergedPathsInferenceAndBoilerplate(t *testing.T) {
	r := Run{
		Request: Brief{
			Message: "Write a support email with a subject line and greeting. Give the first action and distinguish a changed plan from a timeout. Stay at most 100 words.",
			Context: "A timeout leaves the server request running.\nPlan needs correction | Keep the original project and use a new key for the revised plan.",
		},
		Situation: &Situation{ID: "email"},
		Drafts: []string{
			"Subject: Your manuscript command\n\nHello,\n\nYour command stopped waiting. If the plan changed, keep the project and use a new key for the revised plan; otherwise, a timeout leaves the server request running, which signifies a lost response.\n\nPlease let us know if you have further questions.",
		},
	}
	issues := strings.Join(r.fidelityIssues(), "\n")
	require.Contains(t, issues, "own sentence")
	require.Contains(t, issues, "otherwise")
	require.Contains(t, issues, "generic support boilerplate")
}

func TestEmailIssuesAcceptPlainActionFirstDraftWithoutBoilerplate(t *testing.T) {
	r := Run{
		Request: Brief{
			Message: "Write a support email with a subject line and greeting. Repeat the same command with the original key and plan. Distinguish a timeout from a changed plan. Keep the original project and use a new key for the revised plan. Stay at most 100 words.",
			Context: "Repeat the same command with the original key and plan.\nA timeout leaves the server request running.\nPlan needs correction | Keep the original project and use a new key for the revised plan.",
		},
		Situation: &Situation{ID: "email"},
		Drafts: []string{
			"Subject: Resume your manuscript command\n\nHello,\n\nRepeat the same command with the original key and plan. A timeout leaves the server request running. If your plan changed, keep the original project and use a new key for the revised plan.",
		},
	}
	require.Empty(t, r.fidelityIssues(), "%v", r.fidelityIssues())
}

func TestEmailBoilerplateAllowedWhenBriefRequestsFollowup(t *testing.T) {
	r := Run{
		Request: Brief{
			Message: "Write a short support email that invites questions and asks the reader to reply.",
			Context: "A timeout leaves the server request running.",
		},
		Situation: &Situation{ID: "email"},
		Drafts: []string{
			"Subject: Timeout follow-up\n\nHello,\n\nRetry the same command. A timeout leaves the server request running. Let us know if you have further questions.",
		},
	}
	require.NotContains(t, strings.Join(r.fidelityIssues(), "\n"), "generic support boilerplate")
}
