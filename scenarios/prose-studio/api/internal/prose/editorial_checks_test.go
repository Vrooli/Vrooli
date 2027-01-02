package prose

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

const editorialImportedBrief = "Write a practical technical article about resuming a manuscript."
const editorialFalseChecklist = "* No checkpoint markers remain in the log.\n"
const editorialChecklistSentence = "No checkpoint markers remain in the log."

func editorialImportedArticle(t *testing.T, s *Studio, text string) DeskPiece {
	t.Helper()
	v, err := s.DeskWrite(t.Context(), DeskMutation{Input: &DeskNewProject{
		Title: "Imported", Format: "article",
		Pieces: []DeskNewPiece{{
			Title: "Completion", Format: "article", Text: text,
			Brief: editorialImportedBrief, Source: deskAuditSource,
		}},
	}})
	require.NoError(t, err)
	return readDeskPiece(t, s, v.(DeskProject).Pieces[0].ID)
}

func TestEditorialManualCandidateChecksImportedTechnicalArticle(t *testing.T) {
	ctx := t.Context()
	service, _ := newTestService(t)
	s := NewStudio(service)
	gw := &storyGateway{}
	s.service.gateway = gw
	base := "## Completion Checklist\n\n* The system has returned an `assembled` status.\n"
	p := editorialImportedArticle(t, s, base)
	candidate := base + editorialFalseChecklist
	view := p
	view.Text = candidate
	expected := currentDeskAuthorChecks(view)
	require.True(t, findAuthorCheck(expected, "fidelity", editorialChecklistSentence), "%+v", expected)
	var runsBefore int
	require.NoError(t, service.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM studio_runs`).Scan(&runsBefore))

	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "manual", Feedback{
		Message: "Pasted an alternate draft", Candidate: &candidate, Count: 1,
	})
	require.NoError(t, err)
	require.Equal(t, "available", req.Status)
	require.Empty(t, req.RunID)
	require.Len(t, req.AuthorChecks, 1)
	require.Equal(t, candidate, req.AuthorChecks[0].Text)
	require.Equal(t, expected, req.AuthorChecks[0].Checks)
	require.True(t, findAuthorCheck(req.AuthorChecks[0].Checks, "fidelity", editorialChecklistSentence))

	read, err := s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, req.AuthorChecks, read.AuthorChecks)

	list, err := s.EditorialRequests(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Empty(t, list[0].Candidates)
	require.Empty(t, list[0].AuthorChecks)
	raw, err := json.Marshal(list)
	require.NoError(t, err)
	require.NotContains(t, string(raw), editorialChecklistSentence)
	require.NotContains(t, string(raw), "authorChecks")
	require.NotContains(t, string(raw), "candidates")

	unchanged := readDeskPiece(t, s, p.ID)
	require.Equal(t, base, unchanged.Text)
	require.Equal(t, p.HeadID, unchanged.HeadID)
	require.Equal(t, p.Generation, unchanged.Generation)
	require.Equal(t, p.CurrentChecks, unchanged.CurrentChecks)
	require.Empty(t, gw.calls)
	var runs, queued int
	require.NoError(t, service.db.QueryRowContext(ctx, `SELECT COUNT(*),SUM(status='queued') FROM studio_runs`).Scan(&runs, &queued))
	require.Equal(t, runsBefore, runs)
	require.Zero(t, queued)

	d, err := s.CompareProposal(ctx, p.ID, p.Generation, ComparisonInput{RequestID: req.ID})
	require.NoError(t, err)
	require.False(t, d.Stale)
	require.Equal(t, candidate, d.Preview)
	require.NotEmpty(t, d.Hunks)

	updated := base + "\nA different writer changed this paragraph.\n"
	v, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: p.Generation, Input: &DeskEdit{Text: &updated}})
	require.NoError(t, err)
	next := v.(DeskPiece)
	stale, err := s.CompareProposal(ctx, p.ID, next.Generation, ComparisonInput{RequestID: req.ID})
	require.NoError(t, err)
	require.True(t, stale.Stale)
	require.Equal(t, updated, stale.CurrentText)
	_, err = s.DecideProposal(ctx, req.ID, next.Generation, "old-token", EditorialDecision{
		Action: "apply", Token: d.Token,
		ComparisonInput: ComparisonInput{Selected: []string{stale.Hunks[0].ID}},
	})
	require.ErrorIs(t, err, ErrDeskStale)
	_, err = s.DecideProposal(ctx, req.ID, next.Generation, "stale-apply", EditorialDecision{Action: "apply", Token: stale.Token})
	require.ErrorContains(t, err, "draft changed")
	require.Equal(t, updated, readDeskPiece(t, s, p.ID).Text)
	require.Empty(t, gw.calls)
}

func TestEditorialManualCandidateChecksPreservePassageEdits(t *testing.T) {
	ctx := t.Context()
	service, _ := newTestService(t)
	s := NewStudio(service)
	base := "Status: accepted.\nCheckpoint limit reached.\n"
	p := editorialImportedArticle(t, s, base)
	phrase := "Checkpoint limit reached."
	candidate := "Status: accepted.\nNo checkpoint markers remain in the log.\n"
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "passage", Feedback{
		Message: "Replace the selected passage", Passage: &phrase, Candidate: &candidate,
	})
	require.NoError(t, err)
	require.Len(t, req.AuthorChecks, 1)
	require.Equal(t, candidate, req.AuthorChecks[0].Text)
	require.True(t, findAuthorCheck(req.AuthorChecks[0].Checks, "fidelity", editorialChecklistSentence))

	d, err := s.CompareProposal(ctx, p.ID, p.Generation, ComparisonInput{RequestID: req.ID})
	require.NoError(t, err)
	require.False(t, d.Stale)
	require.Equal(t, candidate, d.Preview)
	require.Equal(t, base, readDeskPiece(t, s, p.ID).Text)

	bad := "Overwrite everything."
	_, err = s.RequestFeedback(ctx, p.ID, p.Generation, "bad-passage", Feedback{
		Message: "Replace the selected passage", Passage: &phrase, Candidate: &bad,
	})
	require.ErrorContains(t, err, "only the selected")
}
