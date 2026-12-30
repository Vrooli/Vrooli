package office

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"
)

// Proposal is an agent's proposed Office change awaiting an operator decision.
// It never changes Office until an operator approves it. The base revision
// makes a proposal that the operator has since overtaken detectable instead of
// silently applying a stale change. This mirrors the release approval seam:
// an agent creates a request; only an independent operator decides it.
type Proposal struct {
	At           string `json:"at"`
	Actor        string `json:"actor"`
	State        string `json:"state"`
	Edit         Edit   `json:"edit"`
	ID           int64  `json:"id"`
	BaseRevision int64  `json:"base_revision"`
}

// Proposal states. "superseded" means the proposer replaced it with a newer
// proposal for the same subject before the operator decided.
const (
	ProposalPending    = "pending"
	ProposalApproved   = "approved"
	ProposalRejected   = "rejected"
	ProposalStale      = "stale"
	ProposalSuperseded = "superseded"
)

var (
	ErrProposalStale   = errors.New("Office changed since this proposal. Review a fresh proposal.")
	ErrProposalClosed  = errors.New("This proposal already has a decision.")
	ErrProposalMissing = errors.New("Unknown Office proposal.")
)

// Propose validates a proposed edit against the current revision and stores it
// for an operator to approve or reject. It records a diary line so the operator
// sees the waiting proposal, and supersedes any earlier open proposal for the
// same subject so the review list stays current.
func (s *Service) Propose(ctx context.Context, actor string, e Edit) (Proposal, error) {
	current, err := s.Load(ctx)
	if err != nil {
		return Proposal{}, err
	}
	if e.Revision != current.Revision {
		return Proposal{}, ErrConflict
	}
	// Validate the edit against a private copy so a proposal can never be
	// stored as a change the operator cannot apply.
	scratch := cloneState(current)
	if _, err := s.edit(&scratch, e); err != nil {
		return Proposal{}, err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return Proposal{}, err
	}
	at := s.now().UTC().Format(time.RFC3339Nano)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Proposal{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE office_proposals SET state='superseded' WHERE state='pending' AND kind=? AND subject=?`, e.Kind, e.ID); err != nil {
		return Proposal{}, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO office_proposals(at,actor,base_revision,kind,subject,body,state) VALUES(?,?,?,?,?,?,?)`,
		at, actor, current.Revision, e.Kind, e.ID, string(body), ProposalPending)
	if err != nil {
		return Proposal{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Proposal{}, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO office_diary(at,actor,event) VALUES(?,?,?)", at, actor, "Proposed · "+proposalLabel(e)); err != nil {
		return Proposal{}, err
	}
	if err := tx.Commit(); err != nil {
		return Proposal{}, err
	}
	return Proposal{ID: id, At: at, Actor: actor, BaseRevision: current.Revision, Edit: e, State: ProposalPending}, nil
}

// Proposals lists proposals newest first, including decided ones so the record
// remains readable. An empty list is never nil.
func (s *Service) Proposals(ctx context.Context) ([]Proposal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,at,actor,base_revision,body,state FROM office_proposals ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Proposal{}
	for rows.Next() {
		p, err := scanProposal(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

// Proposal reads one proposal by id.
func (s *Service) Proposal(ctx context.Context, id int64) (Proposal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,at,actor,base_revision,body,state FROM office_proposals WHERE id=?`, id)
	if err != nil {
		return Proposal{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Proposal{}, err
		}
		return Proposal{}, ErrProposalMissing
	}
	return scanProposal(rows)
}

// ApproveProposal applies an open proposal through the ordinary operator save,
// then marks it approved. A proposal the operator has overtaken is marked stale
// rather than applied, so an out-of-date seller, paper or rule can never land.
func (s *Service) ApproveProposal(ctx context.Context, id int64, actor string) (Proposal, error) {
	p, err := s.Proposal(ctx, id)
	if err != nil {
		return Proposal{}, err
	}
	if p.State != ProposalPending {
		return Proposal{}, ErrProposalClosed
	}
	current, err := s.Load(ctx)
	if err != nil {
		return Proposal{}, err
	}
	if current.Revision != p.BaseRevision {
		_, _ = s.db.ExecContext(ctx, `UPDATE office_proposals SET state='stale' WHERE id=? AND state='pending'`, id)
		return Proposal{}, ErrProposalStale
	}
	if err := s.Save(ctx, actor, p.Edit); err != nil {
		if errors.Is(err, ErrConflict) {
			_, _ = s.db.ExecContext(ctx, `UPDATE office_proposals SET state='stale' WHERE id=? AND state='pending'`, id)
			return Proposal{}, ErrProposalStale
		}
		return Proposal{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE office_proposals SET state='approved' WHERE id=? AND state='pending'`, id); err != nil {
		return Proposal{}, err
	}
	p.State = ProposalApproved
	return p, nil
}

// RejectProposal closes an open proposal without changing Office.
func (s *Service) RejectProposal(ctx context.Context, id int64, actor string) (Proposal, error) {
	p, err := s.Proposal(ctx, id)
	if err != nil {
		return Proposal{}, err
	}
	if p.State != ProposalPending {
		return Proposal{}, ErrProposalClosed
	}
	at := s.now().UTC().Format(time.RFC3339Nano)
	if _, err := s.db.ExecContext(ctx, `UPDATE office_proposals SET state='rejected' WHERE id=? AND state='pending'`, id); err != nil {
		return Proposal{}, err
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO office_diary(at,actor,event) VALUES(?,?,?)", at, actor, "Returned · "+proposalLabel(p.Edit)); err != nil {
		return Proposal{}, err
	}
	p.State = ProposalRejected
	return p, nil
}

func scanProposal(row interface{ Scan(...any) error }) (Proposal, error) {
	var p Proposal
	var raw string
	if err := row.Scan(&p.ID, &p.At, &p.Actor, &p.BaseRevision, &raw, &p.State); err != nil {
		return Proposal{}, err
	}
	if err := json.Unmarshal([]byte(raw), &p.Edit); err != nil {
		return Proposal{}, err
	}
	return p, nil
}

func proposalLabel(e Edit) string {
	switch e.Kind {
	case "seller":
		return "seller details"
	case "paper":
		return "paper " + e.ID
	case "rule":
		return "rule " + e.ID
	case "alert":
		return "alert " + e.ID
	case "later":
		return "task " + e.ID
	case "play":
		return "a Play test"
	default:
		return "an Office change"
	}
}

// cloneState copies the mutable maps so a proposal can be validated without
// touching the live record.
func cloneState(d State) State {
	out := d
	out.Records = maps.Clone(d.Records)
	out.Rules = maps.Clone(d.Rules)
	out.Alerts = maps.Clone(d.Alerts)
	out.Play = maps.Clone(d.Play)
	out.Later = slices.Clone(d.Later)
	return out
}
