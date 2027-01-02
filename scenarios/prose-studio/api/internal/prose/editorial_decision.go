package prose

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Rebase a passage only when both boundaries are still known. Never offer
// changes to the rest of the manuscript as part of a scoped proposal.
func proposalText(q EditorialRequest, current, candidate string) (string, error) {
	if q.Passage == nil {
		return candidate, nil
	}
	phrase := *q.Passage
	if err := validatePassage(current, phrase); err != nil {
		return "", err
	}
	before, after, ok := strings.Cut(q.BaseText, phrase)
	if !ok || len(candidate) < len(before)+len(after) || !strings.HasPrefix(candidate, before) || !strings.HasSuffix(candidate, after) {
		return "", errors.New("edit only the selected passage")
	}
	replacement := candidate[len(before) : len(candidate)-len(after)]
	if strings.ContainsAny(replacement, "\r\n\t*|[]") {
		return "", errors.New("keep passage edits within one plain line")
	}
	return strings.Replace(current, phrase, replacement, 1), nil
}

func previewProposal(p DeskPiece, q EditorialRequest, in ComparisonInput) (Comparison, error) {
	var c Comparison
	base, candidate := p.Text, ""
	if q.ID != "" {
		if q.PieceID != p.ID {
			return c, errors.New("this proposal belongs to another piece")
		}
		base = q.BaseText
		if in.Version == 0 {
			in.Version = 1
		}
		var err error
		candidate, err = q.candidateAt(in.Version)
		if err != nil {
			return c, err
		}
	} else if in.Candidate == nil {
		return c, errors.New("choose a revision or provide the proposed text")
	}
	if in.Candidate != nil {
		candidate = *in.Candidate
	}
	candidate, err := proposalText(q, p.Text, candidate)
	if err != nil {
		return c, err
	}
	identity := editorialDigest(p.ID, p.HeadID, p.Generation, q.ID, in.Version)
	c, err = compareText(base, p.Text, candidate, identity, in.Selected)
	if q.ID != "" && q.BaseID != p.HeadID {
		c.Stale = true
	}
	return c, err
}

func (s *Studio) CompareProposal(ctx context.Context, id string, generation int, in ComparisonInput) (Comparison, error) {
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return Comparison{}, err
	}
	defer tx.Rollback()
	p, err := editorialPiece(ctx, tx, id, generation)
	if err != nil {
		return Comparison{}, err
	}
	var q EditorialRequest
	if in.RequestID != "" {
		q, err = readEditorial(ctx, tx, in.RequestID)
		if err != nil {
			return Comparison{}, err
		}
	}
	tx.Rollback()
	return previewProposal(p, q, in)
}

func (s *Studio) DecideProposal(ctx context.Context, id string, generation int, key string, in EditorialDecision) (EditorialRequest, error) {
	var q EditorialRequest
	digest := editorialDigest("decision", id, generation, in)
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return q, err
	}
	defer tx.Rollback()
	if ref, err := editorialReplay(ctx, tx, key, digest); err != nil {
		return q, err
	} else if ref != "" {
		return readEditorial(ctx, tx, ref)
	}
	if in.RequestID != "" && in.RequestID != id {
		return q, errors.New("select the request in the path")
	}
	q, err = readEditorial(ctx, tx, id)
	if err != nil {
		return q, err
	}
	p, err := editorialPiece(ctx, tx, q.PieceID, generation)
	if err != nil {
		return q, err
	}
	if err := q.decide(ctx, tx, &p, in); err != nil {
		return q, err
	}
	q.Generation = p.Generation
	return q, q.commit(ctx, tx, key, digest)
}

func (q EditorialRequest) candidateAt(version int) (string, error) {
	if version < 1 || version > len(q.Candidates) {
		return "", errors.New("choose an available proposal")
	}
	return q.Candidates[version-1], nil
}

func (q *EditorialRequest) decide(ctx context.Context, tx *sql.Tx, p *DeskPiece, in EditorialDecision) error {
	switch in.Action {
	case "cancel":
		return q.cancelQueued(ctx, tx)
	case "discard":
		switch q.Status {
		case "available", "saved", "failed", "interrupted":
			q.Status = "discarded"
		default:
			return errors.New("this request cannot be discarded")
		}

	case "select", "apply":
		preview, err := q.selectChanges(*p, in)
		if err != nil || in.Action == "select" {
			return err
		}
		return q.apply(ctx, tx, p, preview)
	default:
		return errors.New("choose select, apply, discard or cancel")
	}
	return nil
}
func (q *EditorialRequest) cancelQueued(ctx context.Context, tx *sql.Tx) error {
	if q.Status != "queued" {
		return errors.New("only waiting work can be cancelled. A running job will return a separate proposal")
	}
	res, err := tx.ExecContext(ctx, `UPDATE studio_runs SET status='cancelled',payload=json_set(payload,'$.status','cancelled') WHERE id=? AND status='queued'`, q.RunID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("the runner already started this job")
	}
	q.Status = "cancelled"
	return nil
}
func (q *EditorialRequest) selectChanges(p DeskPiece, in EditorialDecision) (string, error) {
	if q.Status != "available" {
		return "", errors.New("this proposal is no longer available")
	}
	c, err := previewProposal(p, *q, in.ComparisonInput)
	if err != nil {
		return "", err
	}
	if c.Token != in.Token {
		return "", ErrDeskStale
	}
	if c.Stale && in.Selected == nil {
		return "", errors.New("the draft changed. Choose which changes to keep in the new comparison")
	}
	q.Token, q.Selected, q.EditedCandidate, q.Version = c.Token, in.Selected, in.Candidate, max(1, in.Version)
	if q.Selected == nil {
		q.Selected = []string{}
		for _, h := range c.Hunks {
			q.Selected = append(q.Selected, h.ID)
		}
	}
	return c.Preview, nil
}

func (q *EditorialRequest) apply(ctx context.Context, tx *sql.Tx, p *DeskPiece, preview string) error {
	if preview == p.Text {
		return errors.New("choose at least one change or discard this proposal")
	}
	p.UpdatedAt = deskNow()
	if err := snapshotDirty(ctx, tx, p, "Before applying changes"); err != nil {
		return err
	}
	p.Text = preview

	if q.RunID != "" {
		if err := q.checkInputs(ctx, tx, *p); err != nil {
			return err
		}
		p.RunID, p.Version = q.RunID, q.Version
	}
	saved, err := saveDeskRevision(ctx, tx, *p, "Accepted changes", "writer", "")
	if err != nil {
		return err
	}
	*p = saved
	q.Status, q.ResultID = "applied", p.HeadID
	return nil
}

func (q EditorialRequest) checkInputs(ctx context.Context, tx *sql.Tx, p DeskPiece) error {
	var sameInputs bool
	if err := tx.QueryRowContext(ctx, `SELECT source=? AND brief=? AND voice=? AND situation=? FROM desk_versions WHERE owner=? AND piece_id=? AND id=?`, p.Source, p.Brief, p.Voice, p.Situation, deskOwner, p.ID, q.BaseID).Scan(&sameInputs); err != nil {
		return err
	}
	if !sameInputs {
		return errors.New("the brief, voice or sources changed since this request. Review them and request a fresh revision")
	}
	var run Run
	if err := loadEditorialRun(ctx, tx, q.RunID, &run); err != nil {
		return err
	}
	if run.Request.Voice != p.Voice || run.Request.Situation != p.Situation {
		return errors.New("the voice or situation changed. Request a new revision")
	}
	return nil
}
