package prose

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

func editorialFixture(t *testing.T, text string) (*Studio, DeskPiece) {
	t.Helper()
	service, _ := newTestService(t)
	s := NewStudio(service)
	v, err := s.DeskWrite(t.Context(), DeskMutation{Input: &DeskNewProject{Title: "Personal", Pieces: []DeskNewPiece{{Title: "Draft", Text: text}}}})
	require.NoError(t, err)
	project := v.(DeskProject)
	tx, err := service.db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	p, err := deskPiece(t.Context(), tx, project.Pieces[0].ID)
	require.NoError(t, err)
	return s, p
}

func TestEditorialPartialDecisionAndTwoWriters(t *testing.T) {
	ctx := t.Context()
	original := "🌊 blue moon.\r\n\r\nKeep [the source](https://example.test).\nLast word."
	candidate := strings.NewReplacer("blue", "gold", "Last", "Final").Replace(original)
	s, p := editorialFixture(t, original)
	input := Feedback{Message: "Change the colour and the ending", Candidate: &candidate}
	first, err := s.RequestFeedback(ctx, p.ID, p.Generation, "first", input)
	require.NoError(t, err)
	second, err := s.RequestFeedback(ctx, p.ID, p.Generation, "second", input)
	require.NoError(t, err)
	d, err := s.CompareProposal(ctx, p.ID, p.Generation, ComparisonInput{RequestID: first.ID})
	require.NoError(t, err)
	require.Equal(t, candidate, d.Preview)
	require.Len(t, d.Hunks, 2)
	require.Equal(t, 3, d.Hunks[0].Start)
	choose := EditorialDecision{Action: "select", Token: d.Token, ComparisonInput: ComparisonInput{Selected: []string{d.Hunks[0].ID}}}
	_, err = s.DecideProposal(ctx, first.ID, p.Generation, "pick", choose)
	require.NoError(t, err)
	stored, err := s.EditorialRequest(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, choose.Selected, stored.Selected)
	choose.Action = "apply"
	applied, err := s.DecideProposal(ctx, first.ID, p.Generation, "apply", choose)
	require.NoError(t, err)
	require.Equal(t, "applied", applied.Status)
	repeat, err := s.DecideProposal(ctx, first.ID, p.Generation, "apply", choose)
	require.NoError(t, err)
	require.Equal(t, applied.ResultID, repeat.ResultID)
	require.Equal(t, []string{candidate}, repeat.Candidates)
	_, err = s.DecideProposal(ctx, second.ID, p.Generation, "race", choose)
	require.ErrorIs(t, err, ErrDeskStale)
	_, err = s.DecideProposal(ctx, second.ID, applied.Generation, "forged", choose)
	require.Error(t, err)
	stale, err := s.CompareProposal(ctx, p.ID, applied.Generation, ComparisonInput{RequestID: second.ID})
	require.NoError(t, err)
	require.True(t, stale.Stale)
	require.Equal(t, strings.Replace(original, "blue", "gold", 1), stale.CurrentText)
	require.Equal(t, original, stale.BaseText)
	require.Len(t, stale.Hunks, 1)
	_, err = s.DecideProposal(ctx, second.ID, applied.Generation, "implicit", EditorialDecision{Action: "apply", Token: stale.Token})
	require.ErrorContains(t, err, "draft changed")
	choose.Token = stale.Token
	choose.Selected = []string{stale.Hunks[0].ID}
	final, err := s.DecideProposal(ctx, second.ID, applied.Generation, "resolve", choose)
	require.NoError(t, err)
	clean, err := s.CleanHandback(ctx, p.ID, final.Generation, "clean")
	require.NoError(t, err)
	require.Equal(t, candidate, clean.Text)
	data, err := json.Marshal(clean)
	require.NoError(t, err)
	require.NotContains(t, string(data), input.Message)
	require.NotContains(t, string(data), "candidates")
}

func TestEditorialPassageIsolation(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, "Keep. Fix this. Keep.")
	phrase := "Fix this"
	bad := "Overwrite this."
	_, err := s.RequestFeedback(ctx, p.ID, p.Generation, "bad", Feedback{Message: "Fix", Passage: &phrase, Candidate: &bad})
	require.ErrorContains(t, err, "only the selected")
	dup := "Keep."
	_, err = s.RequestFeedback(ctx, p.ID, p.Generation, "dupe", Feedback{Message: "Fix", Passage: &dup})
	require.ErrorContains(t, err, "occurs once")
	good := "Keep. Improve this. Keep."
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "edit", Feedback{Message: "Fix", Passage: &phrase, Candidate: &good})
	require.NoError(t, err)
	next := "Changed. Fix this. Keep."
	v, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: p.Generation, Input: &DeskEdit{Text: &next}})
	require.NoError(t, err)
	d, err := s.CompareProposal(ctx, p.ID, v.(DeskPiece).Generation, ComparisonInput{RequestID: req.ID})
	require.NoError(t, err)
	require.Equal(t, "Changed. Improve this. Keep.", d.Preview)
	require.True(t, d.Stale)
	_, err = s.CompareProposal(ctx, p.ID, v.(DeskPiece).Generation, ComparisonInput{RequestID: req.ID, Candidate: &bad})
	require.Error(t, err)
}

func TestEditorialRetryAndCancellation(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, "A good start.")
	input := Feedback{Message: "Shorter", Count: 2}
	r, err := s.RequestFeedback(ctx, p.ID, p.Generation, "lost", input)
	require.NoError(t, err)
	require.Equal(t, "queued", r.Status)
	again, err := s.RequestFeedback(ctx, p.ID, p.Generation, "lost", input)
	require.NoError(t, err)
	require.Equal(t, r.RunID, again.RunID)
	_, err = s.RequestFeedback(ctx, p.ID, p.Generation, "lost", Feedback{Message: "Longer"})
	require.ErrorIs(t, err, ErrDeskKey)
	run, err := s.Run(ctx, r.RunID)
	require.NoError(t, err)
	require.True(t, run.Request.LocalOnly)
	require.Equal(t, p.RunID, run.Request.RevisionOf)
	require.Equal(t, p.Text, run.Request.Draft)
	list, err := s.EditorialRequests(ctx, p.ID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Empty(t, list[0].BaseText)
	cancelled, err := s.DecideProposal(ctx, r.ID, p.Generation, "stop", EditorialDecision{Action: "cancel"})
	require.NoError(t, err)
	require.Equal(t, "cancelled", cancelled.Status)
	require.ErrorIs(t, s.next(ctx), sql.ErrNoRows)
	history, err := s.History(ctx)
	require.NoError(t, err)
	require.Len(t, history, 1)
	saved, err := s.RequestFeedback(ctx, p.ID, p.Generation, "note", Feedback{Message: "shorter", SaveOnly: true})
	require.NoError(t, err)
	require.Empty(t, saved.RunID)
	require.Equal(t, "saved", saved.Status)
}

func TestEditorialGeneratedProposal(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, "A good start.")
	s.service.gateway = &storyGateway{}
	r, err := s.RequestFeedback(ctx, p.ID, p.Generation, "generate", Feedback{Message: "More direct"})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	r, err = s.EditorialRequest(ctx, r.ID)
	require.NoError(t, err)
	require.Equal(t, "available", r.Status, r.Error)
	require.Len(t, r.Candidates, 1)
	d, err := s.CompareProposal(ctx, p.ID, p.Generation, ComparisonInput{RequestID: r.ID})
	require.NoError(t, err)
	edited := "A different sentence"
	_, err = s.DecideProposal(ctx, r.ID, p.Generation, "changed", EditorialDecision{Action: "apply", Token: d.Token, ComparisonInput: ComparisonInput{Candidate: &edited}})
	require.ErrorIs(t, err, ErrDeskStale)
	applied, err := s.DecideProposal(ctx, r.ID, p.Generation, "apply", EditorialDecision{Action: "apply", Token: d.Token})
	require.NoError(t, err)
	out, err := s.CleanHandback(ctx, p.ID, applied.Generation, "export")
	require.NoError(t, err)
	require.Equal(t, r.Candidates[0], out.Text)
}

func TestEditorialReviewOwnerAndVersion(t *testing.T) {
	ctx := t.Context()
	s, _ := editorialFixture(t, "Other copy")
	c := ReviewCopy{ID: "example", Kind: "copy", Version: "v1", Title: "A", Text: "Exact", Binding: "snapshot"}
	c.SHA256 = fmt.Sprintf("%x", sha256.Sum256([]byte(c.Text)))
	a, err := s.OpenReviewCopy(ctx, "owner", c)
	require.NoError(t, err)
	next := "Mine"
	_, err = s.DeskWrite(ctx, DeskMutation{ID: a.PieceID, Generation: 1, Input: &DeskEdit{Text: &next}})
	require.NoError(t, err)
	b, err := s.OpenReviewCopy(ctx, "owner", c)
	require.NoError(t, err)
	require.Equal(t, a.PieceID, b.PieceID)
	require.True(t, b.Changed)
	other, err := s.OpenReviewCopy(ctx, "another owner", c)
	require.NoError(t, err)
	require.NotEqual(t, a.PieceID, other.PieceID)
	c.Version = "v2"
	newer, err := s.OpenReviewCopy(ctx, "owner", c)
	require.NoError(t, err)
	require.NotEqual(t, a.PieceID, newer.PieceID)
	c.Text = "Wrong"
	_, err = s.OpenReviewCopy(ctx, "owner", c)
	require.Error(t, err)
}

func FuzzEditorialDiff(f *testing.F) {
	f.Add("a\r\nGüe\u0301. 👩🏿‍🚀", "b\nGüe. 👨🏿‍🚀")
	f.Add("", "a")
	f.Add("x\n", "")
	f.Add("abc\n\nnext", "a\n\nnew\n")
	f.Fuzz(func(t *testing.T, a, b string) {
		if !utf8.ValidString(a) || !utf8.ValidString(b) || len(a)+len(b) > 65536 {
			return
		}
		d, err := compareText(a, a, b, "piece", nil)
		require.NoError(t, err)
		require.Equal(t, b, d.Preview)
		empty, err := compareText(a, a, b, "piece", []string{})
		require.NoError(t, err)
		require.Equal(t, a, empty.Preview)
		require.Equal(t, d.Hunks, empty.Hunks)
	})
}

func TestEditorialManuscriptSnapshot(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, "First")
	r, err := s.DeskWrite(ctx, DeskMutation{ID: p.ProjectID, Generation: 1, Input: &DeskNewPiece{Title: "Two", Text: "Second"}})
	require.NoError(t, err)
	second := r.(DeskPiece)
	first := HandbackPiece{p.ID, p.Generation}
	last := HandbackPiece{second.ID, second.Generation}
	for _, bad := range [][]HandbackPiece{{last, first}, {first}, {first, first}, {first, last, last}} {
		_, err = s.ProjectHandback(ctx, p.ProjectID, 2, "bad", HandbackInput{bad})
		require.ErrorIs(t, err, ErrDeskStale)
	}
	input := HandbackInput{[]HandbackPiece{first, last}}
	frozen, err := s.ProjectHandback(ctx, p.ProjectID, 2, "export", input)
	require.NoError(t, err)
	require.Equal(t, "Second", frozen.Pieces[1].Text)
	text := "Updated"
	_, err = s.DeskWrite(ctx, DeskMutation{ID: second.ID, Generation: second.Generation, Input: &DeskEdit{Text: &text}})
	require.NoError(t, err)
	_, err = s.ProjectHandback(ctx, p.ProjectID, 2, "new", input)
	require.ErrorIs(t, err, ErrDeskStale)
	replay, err := s.ProjectHandback(ctx, p.ProjectID, 2, "export", input)
	require.NoError(t, err)
	require.Equal(t, frozen, replay)
}

func TestEditorialSourceWithdrawal(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, "A good start.")
	s.service.gateway = &storyGateway{}
	source := "Reviewed source note"
	brief := "Explain the finding"
	v, err := s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: p.Generation, Input: &DeskEdit{Source: &source, Brief: &brief}})
	require.NoError(t, err)
	r, err := s.RequestFeedback(ctx, p.ID, v.(DeskPiece).Generation, "fresh", Feedback{Message: "More direct", NewBrief: true})
	require.NoError(t, err)
	run, err := s.Run(ctx, r.RunID)
	require.NoError(t, err)
	require.Empty(t, run.Request.RevisionOf)
	require.True(t, run.Request.LocalOnly)
	require.False(t, run.Request.Research)
	require.Contains(t, run.Request.Context, source)
	require.Contains(t, run.Request.Context, brief)
	require.NoError(t, s.next(ctx))
	withdrawn := ""
	v, err = s.DeskWrite(ctx, DeskMutation{ID: p.ID, Generation: r.Generation, Input: &DeskEdit{Source: &withdrawn}})
	require.NoError(t, err)
	next := v.(DeskPiece)
	d, err := s.CompareProposal(ctx, p.ID, next.Generation, ComparisonInput{RequestID: r.ID})
	require.NoError(t, err)
	require.NotEmpty(t, d.Hunks)
	_, err = s.DecideProposal(ctx, r.ID, next.Generation, "stale", EditorialDecision{Action: "apply", Token: d.Token, ComparisonInput: ComparisonInput{Selected: []string{d.Hunks[0].ID}}})
	require.ErrorContains(t, err, "sources changed")
	clean, err := s.CleanHandback(ctx, p.ID, next.Generation, "after")
	require.NoError(t, err)
	require.Equal(t, p.Text, clean.Text)
}

// A second writer can finish preparation before the first receipt exists.
// Start both at the transaction boundary so we exercise that window on every run.
func TestConcurrentFeedbackReceipt(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, "Keep this.")
	in := Feedback{Message: "Make this shorter", Count: 1}
	digest := editorialDigest("feedback", p.ID, p.Generation, in)
	type reply struct {
		q   EditorialRequest
		err error
	}
	results := make(chan reply, 2)
	start := make(chan struct{})
	for range 2 {
		run, err := s.prepareFeedback(ctx, p.ID, p.Generation, in)
		require.NoError(t, err)
		go func() {
			<-start
			q, e := s.storeFeedback(ctx, p.ID, p.Generation, "retry", digest, in, run)
			results <- reply{q, e}
		}()
	}
	close(start)
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEmpty(t, first.q.RunID)
	require.Equal(t, first.q.RunID, second.q.RunID)
	require.Equal(t, first.q.ID, second.q.ID)
	var count int
	require.NoError(t, s.service.db.QueryRow("SELECT COUNT(*) FROM studio_runs WHERE status='queued'").Scan(&count))
	require.Equal(t, 1, count)
}
