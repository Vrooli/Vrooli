package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReviewV5PreciseChange(t *testing.T) {
	t.Run("keeps feedback on its exact base and passage scope [REQ:PS-P0-041]", func(t *testing.T) {
		ctx := t.Context()
		s, p := editorialFixture(t, "Keep. Fix this. Keep.")
		phrase := "Fix this"
		candidate := "Keep. Improve this. Keep."
		duplicate := "Keep."
		_, err := s.RequestFeedback(ctx, p.ID, p.Generation, "dup", Feedback{Message: "Fix", Passage: &duplicate})
		require.ErrorContains(t, err, "occurs once")
		bad := "Changed. Improve this. Keep."
		_, err = s.RequestFeedback(ctx, p.ID, p.Generation, "outside", Feedback{Message: "Fix", Passage: &phrase, Candidate: &bad})
		require.ErrorContains(t, err, "only the selected")
		req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "scoped", Feedback{Message: "Fix", Passage: &phrase, Candidate: &candidate})
		require.NoError(t, err)
		require.Equal(t, p.HeadID, req.BaseID)
		require.Equal(t, phrase, *req.Passage)
		stored, err := s.EditorialRequest(ctx, req.ID)
		require.NoError(t, err)
		require.Equal(t, p.Text, stored.BaseText)
		next := "Changed. Fix this. Keep."
		written, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: p.Generation, Input: &DeskEdit{Text: &next}})
		require.NoError(t, err)
		d, err := s.CompareProposal(ctx, p.ID, written.(DeskPiece).Generation, ComparisonInput{RequestID: req.ID})
		require.NoError(t, err)
		require.True(t, d.Stale)
		require.Equal(t, p.Text, d.BaseText)
		require.Equal(t, next, d.CurrentText)
		require.Equal(t, "Changed. Improve this. Keep.", d.Preview)
	})

	t.Run("compares and accepts only the chosen change [REQ:PS-P0-041]", func(t *testing.T) {
		ctx := t.Context()
		original := "Blue moon. Last word."
		candidate := "Gold moon. Final word."
		s, p := editorialFixture(t, original)
		req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "manual", Feedback{Message: "Two edits", Candidate: &candidate})
		require.NoError(t, err)
		d, err := s.CompareProposal(ctx, p.ID, p.Generation, ComparisonInput{RequestID: req.ID})
		require.NoError(t, err)
		require.Equal(t, candidate, d.Preview)
		require.Len(t, d.Hunks, 2)
		selected := []string{d.Hunks[0].ID}
		expected, err := s.CompareProposal(ctx, p.ID, p.Generation, ComparisonInput{RequestID: req.ID, Selected: selected})
		require.NoError(t, err)
		require.NotEqual(t, candidate, expected.Preview)
		decision := EditorialDecision{Action: "select", Token: d.Token, ComparisonInput: ComparisonInput{Selected: selected}}
		_, err = s.DecideProposal(ctx, req.ID, p.Generation, "pick", decision)
		require.NoError(t, err)
		decision.Action = "apply"
		applied, err := s.DecideProposal(ctx, req.ID, p.Generation, "apply", decision)
		require.NoError(t, err)
		require.Equal(t, "applied", applied.Status)
		read, err := s.DeskRead(ctx, "studio_piece", p.ID, nil)
		require.NoError(t, err)
		require.Equal(t, expected.Preview, read.(DeskPiece).Text)
	})

	t.Run("recovers from a concurrent edit without losing either change [REQ:PS-P0-041]", func(t *testing.T) {
		ctx := t.Context()
		original := "One. Two. Three."
		candidate := "Uno. Two. Three."
		s, p := editorialFixture(t, original)
		req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "manual", Feedback{Message: "Rename one", Candidate: &candidate})
		require.NoError(t, err)
		concurrent := "One. Two. Tres."
		written, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: p.Generation, Input: &DeskEdit{Text: &concurrent}})
		require.NoError(t, err)
		current := written.(DeskPiece)
		d, err := s.CompareProposal(ctx, p.ID, current.Generation, ComparisonInput{RequestID: req.ID})
		require.NoError(t, err)
		require.True(t, d.Stale)
		require.Equal(t, original, d.BaseText)
		require.Equal(t, concurrent, d.CurrentText)
		require.Equal(t, candidate, d.Candidate)
		_, err = s.DecideProposal(ctx, req.ID, p.Generation, "old", EditorialDecision{Action: "apply", Token: d.Token})
		require.ErrorIs(t, err, ErrDeskStale)
		_, err = s.DecideProposal(ctx, req.ID, current.Generation, "implicit", EditorialDecision{Action: "apply", Token: d.Token})
		require.ErrorContains(t, err, "draft changed")
		merged := "Uno. Two. Tres."
		reviewed, err := s.CompareProposal(ctx, p.ID, current.Generation, ComparisonInput{RequestID: req.ID, Candidate: &merged})
		require.NoError(t, err)
		require.Equal(t, merged, reviewed.Preview)
		ids := make([]string, len(reviewed.Hunks))
		for i, hunk := range reviewed.Hunks {
			ids[i] = hunk.ID
		}
		applied, err := s.DecideProposal(ctx, req.ID, current.Generation, "merge", EditorialDecision{Action: "apply", Token: reviewed.Token, ComparisonInput: ComparisonInput{Candidate: &merged, Selected: ids}})
		require.NoError(t, err)
		require.Equal(t, "applied", applied.Status)
		read, err := s.DeskRead(ctx, "studio_piece", p.ID, nil)
		require.NoError(t, err)
		require.Equal(t, "Uno. Two. Tres.", read.(DeskPiece).Text)
	})

	t.Run("restores a named revision as a child [REQ:PS-P0-041]", func(t *testing.T) {
		ctx := t.Context()
		s, p := editorialFixture(t, "First version.")
		second := "Second version."
		written, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: p.Generation, Input: &DeskEdit{Text: &second}})
		require.NoError(t, err)
		current := written.(DeskPiece)
		named, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: current.Generation, Input: &DeskSnapshot{Label: "Published"}})
		require.NoError(t, err)
		namedID := named.(DeskPiece).HeadID
		third := "Third version."
		written, err = s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: named.(DeskPiece).Generation, Input: &DeskEdit{Text: &third}})
		require.NoError(t, err)
		restored, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: written.(DeskPiece).Generation, Input: &DeskRestore{RevisionID: namedID}})
		require.NoError(t, err)
		child := restored.(DeskPiece)
		require.Equal(t, second, child.Text)
		require.NotEqual(t, namedID, child.HeadID)
		read, err := s.DeskRead(ctx, "studio_versions", p.ID, nil)
		require.NoError(t, err)
		versions := read.(map[string]any)["versions"].([]DeskVersion)
		require.GreaterOrEqual(t, len(versions), 4)
		require.Equal(t, "Restored version", versions[0].Label)
		require.Equal(t, namedID, versions[0].RestoreID)
		var labels []string
		var texts []string
		for _, version := range versions {
			labels = append(labels, version.Label)
			texts = append(texts, version.Text)
		}
		require.Contains(t, labels, "Published")
		require.Contains(t, labels, "Before restore")
		require.Contains(t, texts, "First version.")
		require.Contains(t, texts, "Third version.")
	})

	t.Run("keeps private review distinct from an external verdict [REQ:PS-P0-041]", func(t *testing.T) {
		ctx := t.Context()
		s, _ := editorialFixture(t, "Other copy")
		owner := t.TempDir()
		external := reviewCopyFor(t, owner, "example", "v1", "Exact copy")
		link, err := s.OpenReviewCopy(ctx, owner, external)
		require.NoError(t, err)
		require.NotEmpty(t, link.PieceID)
		note, err := s.DeskWrite(ctx, DeskMutation{ID: link.PieceID, Generation: 1, Input: &DeskAnnotation{Text: "Private question"}})
		require.NoError(t, err)
		reviewed := true
		reviewNote := "Private read, not an external verdict"
		private, err := s.DeskWrite(ctx, DeskMutation{ID: link.PieceID, Generation: note.(DeskPiece).Generation, Input: &DeskEdit{Reviewed: &reviewed, ReviewNote: &reviewNote}})
		require.NoError(t, err)
		piece := private.(DeskPiece)
		require.True(t, piece.Reviewed)
		require.Equal(t, reviewNote, piece.ReviewNote)
		require.Equal(t, 1, piece.OpenNotes)
		require.Equal(t, "Exact copy", external.Text)
		require.Empty(t, external.Open)
		edited := "My private edit."
		_, err = s.DeskWrite(ctx, DeskMutation{ID: link.PieceID, Generation: piece.Generation, Input: &DeskEdit{Text: &edited}})
		require.NoError(t, err)
		again, err := s.OpenReviewCopy(ctx, owner, external)
		require.NoError(t, err)
		require.Equal(t, link.PieceID, again.PieceID)
		require.True(t, again.Changed)
		require.True(t, strings.HasPrefix(external.Text, "Exact copy"))
	})
}
