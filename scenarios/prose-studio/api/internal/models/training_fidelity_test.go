package models

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSourceDocumentAndThreadStayTogether(t *testing.T) {
	base := Sample{ID: "a", SampleFields: SampleFields{
		Source: "file", SourceID: "guide-a", Thread: "thread-1", Text: "First passage.",
		Author: "writer", Rights: "own", Evidence: "written here", Local: true, Use: "train",
	}}
	sameThread := base
	sameThread.ID = "b"
	sameThread.SourceID = "other-post"
	sameThread.Text = "A reply in the same conversation."
	sameThread.Use = "holdout"

	rows := []Sample{base, sameThread}
	require.NotEmpty(t, audit(rows), "shared source or thread must block a split")

	groups := documentGroups(rows)
	require.Equal(t, groups[0], groups[1])

	// A shared document also links samples whose thread identifiers differ.
	sameDocument := base
	sameDocument.ID = "c"
	sameDocument.Thread = "thread-2"
	sameDocument.Text = "A second passage from the same document."
	groups = documentGroups([]Sample{base, sameDocument})
	require.Equal(t, groups[0], groups[1])

	independent := base
	independent.ID = "d"
	independent.SourceID = "guide-z"
	independent.Thread = "thread-z"
	independent.Text = "Unrelated text."
	groups = documentGroups([]Sample{base, independent})
	require.NotEqual(t, groups[0], groups[1])

	_, _, _, lines := reviewedRows([]Sample{base, sameDocument})
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(lines), "\n") {
		var row struct{ Group string }
		require.NoError(t, json.Unmarshal([]byte(line), &row))
		seen[row.Group] = true
	}
	require.Len(t, seen, 1)
}

func TestCandidateFactsRejectsKnownInstructionFailures(t *testing.T) {
	source := comparisonSource{
		Input:  "Open Checks → Continuity in a project. Read both excerpts.",
		Grader: "rewrite_v2",
	}
	require.True(t, candidateFacts(source, "Open Checks → Continuity in a project. Compare both excerpts."))
	require.False(t, candidateFacts(source, "Open Checks → Collaboration in a project. Compare both excerpts."))

	privacy := comparisonSource{
		Input:  "Open Export on a piece. Briefs, check results, feedback and version history stay private.",
		Grader: "rewrite_v2",
	}
	require.True(t, candidateFacts(privacy, "Choose Export on a piece. Briefs, check results, feedback and version history stay private."))
	require.False(t, candidateFacts(privacy, "Open Export on a piece. Briefs show the feedback and keep sources private."))
}
