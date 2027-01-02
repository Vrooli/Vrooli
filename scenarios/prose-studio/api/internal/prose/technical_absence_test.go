package prose

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func technicalAbsenceRun(draft string) Run {
	return Run{
		Request: Brief{
			Message: "Write a practical technical article about resuming a manuscript.",
			Context: "An `accepted` event reports the saved revision. A `checkpoint` means the limit was reached. Only `assembled` confirms a complete ordered snapshot.",
		},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{draft},
	}
}

func TestTechnicalAbsenceFindsUnsupportedChecklistClaim(t *testing.T) {
	r := technicalAbsenceRun("## Completion Checklist\n\n* The system has returned an `assembled` status.\n* No `checkpoint` markers remain in the log.\n")
	issues := strings.Join(r.fidelityIssues(), "\n")
	require.Contains(t, issues, "No `checkpoint` markers remain in the log.")
	require.Contains(t, issues, "unsupported blanket absence claim")

	r.Drafts = []string{"The limit did not reach a `checkpoint`; a historical checkpoint does not preclude later assembly."}
	require.Empty(t, r.technicalAbsenceIssues(), "%v", r.technicalAbsenceIssues())
}

func TestTechnicalAbsenceSkipsFencesCautionsAndSupportedClaims(t *testing.T) {
	fenced := "## Example\n\n```text\nNo `checkpoint` markers remain in the log.\n```\n\nOnly `assembled` confirms a complete ordered snapshot."
	fencedRun := technicalAbsenceRun(fenced)
	require.Empty(t, fencedRun.technicalAbsenceIssues(), "%v", fencedRun.technicalAbsenceIssues())

	caution := "Do not claim that no checkpoint markers remain in the log. State only what the source supports."
	cautionRun := technicalAbsenceRun(caution)
	require.Empty(t, cautionRun.technicalAbsenceIssues(), "%v", cautionRun.technicalAbsenceIssues())

	supported := Run{
		Request:   Brief{Message: "Write a technical article.", Context: "The operation completed with no  `checkpoint`   markers remaining."},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{"* No checkpoint markers remain in the log."},
	}
	require.Empty(t, supported.technicalAbsenceIssues(), "%v", supported.technicalAbsenceIssues())
}

func TestTechnicalAbsenceReviewsFullDraftThroughExistingFidelityIssue(t *testing.T) {
	service, _ := newTestService(t)
	g := &fidelityGateway{replies: []string{"## Completion Checklist\n\n* The system has returned an `assembled` status.\n* No `checkpoint` markers remain in the log.\n"}}
	service.gateway = g
	r := technicalAbsenceRun("## Completion Checklist\n\n* No `checkpoint` markers remain in the log.")
	r.Request.LocalOnly = true
	prompt := writingPrompt{role: "write.default", instructions: "Write the article.", input: "brief and evidence"}
	require.NoError(t, NewStudio(service).reviewDrafts(context.Background(), &r, &prompt))
	require.NotEmpty(t, g.calls)
	require.Contains(t, g.calls[0].Instruction, "No `checkpoint` markers remain in the log.")
	require.Contains(t, g.calls[0].Instruction, "unsupported blanket absence claim")
}
