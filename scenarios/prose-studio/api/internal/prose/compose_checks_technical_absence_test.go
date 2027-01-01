package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const technicalAbsenceBadChecklist = "## Completion Checklist\n\n* The system has returned an `assembled` status.\n* No `checkpoint` markers remain in the log.\n"

func technicalAbsenceChecksRun(drafts ...string) Run {
	return Run{
		Request: Brief{
			Message: "Write a practical technical article about resuming a manuscript.",
			Context: "An accepted event reports the saved revision. A checkpoint means the limit was reached. Only assembled confirms a complete ordered snapshot.",
		},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    drafts,
	}
}

func TestAuthorChecksSurfaceTechnicalAbsenceOnExactDraftOnce(t *testing.T) {
	r := technicalAbsenceChecksRun(technicalAbsenceBadChecklist)
	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 1)
	require.Equal(t, technicalAbsenceBadChecklist, r.AuthorChecks[0].Text)
	checks := r.AuthorChecks[0].Checks
	require.Len(t, checks, 1)
	check := checks[0]
	require.Equal(t, "fidelity", check.Kind)
	require.Equal(t, "The source doesn't confirm this claim: \"No `checkpoint` markers remain in the log.\"", check.Message)
	require.NotContains(t, check.Message, "unsupported blanket absence claim")
	require.Equal(t, "Check the earlier records or describe only the final state.", check.Advice)
	require.NotContains(t, check.Advice, "supplied source supports")
	require.Equal(t, "No `checkpoint` markers remain in the log.", check.Literal)
}

func TestAuthorChecksTechnicalAbsenceDeduplicatesRepeatedClaim(t *testing.T) {
	draft := "## Completion Checklist\n\n* No `checkpoint` markers remain in the log.\n* No `checkpoint` markers remain in the log.\n"
	r := technicalAbsenceChecksRun(draft)
	checks := r.authorChecksFor(draft)
	require.Len(t, checks, 1)
	require.Equal(t, "No `checkpoint` markers remain in the log.", checks[0].Literal)
}

func TestAuthorChecksTechnicalAbsenceStaysOnExactDraftAndScope(t *testing.T) {
	clean := "The system has returned an `assembled` status."
	r := technicalAbsenceChecksRun(technicalAbsenceBadChecklist, clean)
	r.refreshAuthorChecks()
	require.Len(t, r.AuthorChecks, 2)
	require.Len(t, r.AuthorChecks[0].Checks, 1)
	require.Empty(t, r.AuthorChecks[1].Checks)
	require.Equal(t, clean, r.AuthorChecks[1].Text)

	otherSituation := technicalAbsenceChecksRun(technicalAbsenceBadChecklist)
	otherSituation.Situation = &Situation{ID: "research-essay"}
	require.Empty(t, otherSituation.authorChecksFor(technicalAbsenceBadChecklist))

	passage := new(string)
	scoped := technicalAbsenceChecksRun(technicalAbsenceBadChecklist)
	scoped.Request.Passage = passage
	require.Empty(t, scoped.authorChecksFor(technicalAbsenceBadChecklist))

	for _, draft := range []string{
		"## Example\n\n```text\nNo `checkpoint` markers remain in the log.\n```\n\nOnly assembled confirms a complete ordered snapshot.",
		"Do not claim that no checkpoint markers remain in the log. State only what the source supports.",
	} {
		run := technicalAbsenceChecksRun(draft)
		require.Empty(t, run.authorChecksFor(draft))
	}
}

func TestAuthorChecksTechnicalAbsenceDoesNotDuplicateExistingChecks(t *testing.T) {
	r := technicalAbsenceChecksRun(technicalAbsenceBadChecklist)
	checks := r.authorChecksFor(technicalAbsenceBadChecklist)
	seen := map[string]int{}
	for _, check := range checks {
		key := check.Kind + "\x00" + check.Message
		seen[key]++
		require.Equal(t, 1, seen[key], "%+v", checks)
	}
	var absence int
	for _, check := range checks {
		if strings.Contains(check.Message, "The source doesn't confirm this claim") {
			absence++
		}
	}
	require.Equal(t, 1, absence, "%+v", checks)
}
