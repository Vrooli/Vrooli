package prose

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const deskAuditSource = "An `accepted` event reports the saved revision. A `checkpoint` means the limit was reached. Only `assembled` confirms a complete ordered snapshot."
const deskAuditBadClaim = "## Completion Checklist\n\n* The system has returned an `assembled` status.\n* No `checkpoint` markers remain in the log.\n"

func saveDeskPiece(t *testing.T, s *Studio, piece DeskNewPiece) DeskPiece {
	t.Helper()
	v, err := s.DeskWrite(t.Context(), DeskMutation{Input: &DeskNewProject{Title: "Import", Format: piece.Format, Pieces: []DeskNewPiece{piece}}})
	require.NoError(t, err)
	return v.(DeskProject).Pieces[0]
}

func readDeskPiece(t *testing.T, s *Studio, id string) DeskPiece {
	t.Helper()
	v, err := s.DeskRead(t.Context(), "studio_piece", id, nil)
	require.NoError(t, err)
	return v.(DeskPiece)
}

func findAuthorCheck(checks []AuthorCheck, kind, literal string) bool {
	for _, check := range checks {
		if check.Kind == kind && (literal == "" || check.Literal == literal) {
			return true
		}
	}
	return false
}

func TestDeskCurrentChecksImportedTechnicalArticleEditAndLists(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	projectV, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{
		Title: "Imported", Format: "article",
		Pieces: []DeskNewPiece{{
			Title: "Completion", Format: "article", Text: deskAuditBadClaim,
			Brief:  "Write a practical technical article about resuming a manuscript.",
			Source: deskAuditSource,
		}},
	}})
	require.NoError(t, err)
	project := projectV.(DeskProject)
	id := project.Pieces[0].ID
	require.NotContains(t, string(mustDeskJSON(t, projectV)), "currentChecks")

	piece := readDeskPiece(t, s, id)
	require.True(t, findAuthorCheck(piece.CurrentChecks, "fidelity", "No `checkpoint` markers remain in the log."), "%+v", piece.CurrentChecks)
	require.Contains(t, string(mustDeskJSON(t, piece)), "currentChecks")

	projects, err := s.DeskRead(ctx, "studio_projects", "", url.Values{})
	require.NoError(t, err)
	require.NotContains(t, string(mustDeskJSON(t, projects)), "currentChecks")
	one, err := s.DeskRead(ctx, "studio_project", project.ID, nil)
	require.NoError(t, err)
	require.NotContains(t, string(mustDeskJSON(t, one)), "currentChecks")

	clean := "An `accepted` event reports the saved revision. A `checkpoint` means the limit was reached. The system has returned an `assembled` status.\n"
	updated, err := s.DeskWrite(ctx, DeskMutation{ID: id, Generation: piece.Generation, Input: &DeskEdit{Text: &clean}})
	require.NoError(t, err)
	require.Empty(t, updated.(DeskPiece).CurrentChecks)
	again := readDeskPiece(t, s, id)
	require.Empty(t, again.CurrentChecks)

	restoredBad := readDeskPiece(t, s, id)
	require.Equal(t, clean, restoredBad.Text)
}

func TestDeskCurrentChecksSourceBackedSupportedAndOtherFormats(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)

	supported := saveDeskPiece(t, s, DeskNewPiece{
		Title: "Supported", Format: "technical-article", Text: "* No checkpoint markers remain in the log.\n",
		Brief: "Write a technical article.", Source: "The operation completed with no  `checkpoint`   markers remaining.",
	})
	require.Empty(t, readDeskPiece(t, s, supported.ID).CurrentChecks)

	script := saveDeskPiece(t, s, DeskNewPiece{
		Title: "Script", Format: "script", Text: overBudgetScript(),
		Brief: "Write a 15-second vertical script with a host.",
	})
	require.NotEmpty(t, readDeskPiece(t, s, script.ID).CurrentChecks)

	email := saveDeskPiece(t, s, DeskNewPiece{
		Title: "Email", Format: "email", Text: strings.Repeat("word ", 120),
		Brief: "Write an email in at most 90 words.",
	})
	require.True(t, findAuthorCheck(readDeskPiece(t, s, email.ID).CurrentChecks, "length", ""))

	post := saveDeskPiece(t, s, DeskNewPiece{
		Title: "Post", Format: "social-post", Text: strings.Repeat("x", 300),
		Brief: "Write a post in at most 280 characters.",
	})
	require.True(t, findAuthorCheck(readDeskPiece(t, s, post.ID).CurrentChecks, "length", ""))
}

func TestDeskCurrentChecksSkipNovels(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	novel := saveDeskPiece(t, s, DeskNewPiece{
		Title: "Novel", Format: "novel-chapter", Text: deskAuditBadClaim,
		Brief: "Write a 900–1200 word technical article about a chapter.",
	})
	require.Empty(t, readDeskPiece(t, s, novel.ID).CurrentChecks)
}

func mustDeskJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return data
}
