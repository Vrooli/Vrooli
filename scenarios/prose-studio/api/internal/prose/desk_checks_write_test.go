package prose

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeskWriteReturnsCurrentChecksOnEverySinglePieceResponse(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	clean := "An `accepted` event reports the saved revision. A `checkpoint` means the limit was reached. The system has returned an `assembled` status.\n"
	bad := deskAuditBadClaim
	created, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{
		Title: "Checks", Format: "article",
		Pieces: []DeskNewPiece{{
			Title: "Draft", Format: "article", Text: clean,
			Brief:  "Write a practical technical article about resuming a manuscript.",
			Source: deskAuditSource,
		}},
	}})
	require.NoError(t, err)
	project := created.(DeskProject)
	id := project.Pieces[0].ID
	require.Empty(t, project.Pieces[0].CurrentChecks)

	updated, err := s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 1, Key: "introduces-warning", Input: &DeskEdit{Text: &bad}})
	require.NoError(t, err)
	piece := updated.(DeskPiece)
	require.True(t, findAuthorCheck(piece.CurrentChecks, "fidelity", "No `checkpoint` markers remain in the log."), "%+v", piece.CurrentChecks)
	require.Equal(t, bad, piece.Text)

	replayed, err := s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 1, Key: "introduces-warning", Input: &DeskEdit{Text: &bad}})
	require.NoError(t, err)
	replayPiece := replayed.(DeskPiece)
	require.Equal(t, bad, replayPiece.Text)
	require.Equal(t, piece.Generation, replayPiece.Generation)
	require.True(t, findAuthorCheck(replayPiece.CurrentChecks, "fidelity", "No `checkpoint` markers remain in the log."), "%+v", replayPiece.CurrentChecks)
	stored := readDeskPiece(t, s, id)
	require.Equal(t, bad, stored.Text)
	require.Equal(t, piece.Generation, stored.Generation)

	title := "Renamed"
	renamed, err := s.DeskWrite(ctx, DeskMutation{ID: id, Generation: stored.Generation, Input: &DeskEdit{Title: &title}})
	require.NoError(t, err)
	require.True(t, findAuthorCheck(renamed.(DeskPiece).CurrentChecks, "fidelity", "No `checkpoint` markers remain in the log."), "%+v", renamed.(DeskPiece).CurrentChecks)
	require.Equal(t, bad, renamed.(DeskPiece).Text)

	snapshot, err := s.DeskWrite(ctx, DeskMutation{ID: id, Generation: renamed.(DeskPiece).Generation, Input: &DeskSnapshot{Label: "Kept"}})
	require.NoError(t, err)
	require.True(t, findAuthorCheck(snapshot.(DeskPiece).CurrentChecks, "fidelity", "No `checkpoint` markers remain in the log."), "%+v", snapshot.(DeskPiece).CurrentChecks)

	cleaned, err := s.DeskWrite(ctx, DeskMutation{ID: id, Generation: snapshot.(DeskPiece).Generation, Input: &DeskEdit{Text: &clean}})
	require.NoError(t, err)
	require.Empty(t, cleaned.(DeskPiece).CurrentChecks)
	require.Equal(t, clean, cleaned.(DeskPiece).Text)

	added, err := s.DeskWrite(ctx, DeskMutation{ID: project.ID, Generation: project.Generation, Input: &DeskNewPiece{Title: "Added", Text: bad, Format: "article", Brief: "Write a practical technical article about resuming a manuscript.", Source: deskAuditSource}})
	require.NoError(t, err)
	require.NotEmpty(t, added.(DeskPiece).CurrentChecks)
}
