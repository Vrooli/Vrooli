package commitments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (r *sqliteRepository) Get(ctx context.Context, id string) (Commitment, error) {
	x, err := scanCommitment(r.db.QueryRowContext(ctx, commitmentSelect+` WHERE c.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Commitment{}, ErrCommitmentNotFound{id}
	}
	return x, err
}

func (r *sqliteRepository) GoalExists(ctx context.Context, id string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM goals WHERE id=?)`, id).Scan(&exists)
	return exists, err
}

func (r *sqliteRepository) ListForWork(ctx context.Context, workItemID string) ([]Commitment, error) {
	rows, err := r.db.QueryContext(ctx, commitmentSelect+` JOIN commitment_work_items w ON w.commitment_id=c.id WHERE w.work_item_id=?
		ORDER BY CASE WHEN c.state='active' THEN 0 WHEN c.state='proposed' THEN 1 ELSE 2 END,c.promised_boundary,c.id`, workItemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Commitment{}
	for rows.Next() {
		x, err := scanCommitment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// bumpRevision advances the promise at its expected revision inside tx.
func (r *sqliteRepository) bumpRevision(ctx context.Context, tx *sql.Tx, id string, expectedRevision int64) error {
	res, err := tx.ExecContext(ctx, `UPDATE commitments SET updated_at=?,revision=revision+1 WHERE id=? AND revision=?`, r.clock.Now().Unix(), id, expectedRevision)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM commitments WHERE id=?)`, id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrCommitmentNotFound{id}
		}
		return ErrRevisionConflict{id}
	}
	return nil
}

func (r *sqliteRepository) Link(ctx context.Context, in LinkInput) (Commitment, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Commitment{}, err
	}
	defer tx.Rollback()
	if err := r.bumpRevision(ctx, tx, in.ID, in.ExpectedRevision); err != nil {
		return Commitment{}, err
	}
	// A new Portfolio ref starts without an answered upstream fact.
	if _, err := tx.ExecContext(ctx, `INSERT INTO commitment_links (commitment_id,goal_id,portfolio_ref) VALUES (?,?,?)
		ON CONFLICT(commitment_id) DO UPDATE SET goal_id=excluded.goal_id,
			upstream_decision=CASE WHEN portfolio_ref=excluded.portfolio_ref THEN upstream_decision ELSE '' END,
			portfolio_ref=excluded.portfolio_ref`, in.ID, in.GoalID, in.PortfolioRef); err != nil {
		return Commitment{}, fmt.Errorf("save commitment links: %w", err)
	}
	x, err := scanCommitment(tx.QueryRowContext(ctx, commitmentSelect+` WHERE c.id=?`, in.ID))
	if err != nil {
		return Commitment{}, err
	}
	return x, tx.Commit()
}

func (r *sqliteRepository) Resolve(ctx context.Context, id string, expectedRevision int64, decision, boundary, reason string) (Commitment, *Revision, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Commitment{}, nil, err
	}
	defer tx.Rollback()
	if boundary != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE commitments SET promised_boundary=? WHERE id=? AND revision=?`, boundary, id, expectedRevision); err != nil {
			return Commitment{}, nil, err
		}
	}
	if err := r.bumpRevision(ctx, tx, id, expectedRevision); err != nil {
		return Commitment{}, nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE commitment_links SET upstream_decision=? WHERE commitment_id=?`, decision, id); err != nil {
		return Commitment{}, nil, fmt.Errorf("record upstream decision: %w", err)
	}
	x, err := scanCommitment(tx.QueryRowContext(ctx, commitmentSelect+` WHERE c.id=?`, id))
	if err != nil {
		return Commitment{}, nil, err
	}
	var revision *Revision
	if boundary != "" {
		rev := Revision{ID: r.id(), CommitmentID: x.ID, PromisedBoundary: x.PromisedBoundary, Assumptions: x.Assumptions, ScopeExclusions: x.ScopeExclusions,
			Reason: reason, AcknowledgmentStatus: x.AcknowledgmentStatus, CreatedAt: x.UpdatedAt, Revision: x.Revision}
		if err := insertRevision(ctx, tx, rev); err != nil {
			return Commitment{}, nil, err
		}
		revision = &rev
	}
	return x, revision, tx.Commit()
}
