package commitments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

type sqliteRepository struct {
	db    database.SQLTxExecutor
	clock schedule.Clock
	id    func() string
}

func NewSQLiteRepository(db database.SQLTxExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock, id: uuid.NewString}
}

const commitmentSelect = `SELECT c.id,c.result,c.definition_of_done,c.promised_boundary,c.timezone,c.beneficiary,c.assumptions,c.scope_exclusions,c.state,c.risk,c.acknowledgment_status,c.created_at,c.updated_at,c.revision,
	COALESCE(l.goal_id,''),COALESCE(l.portfolio_ref,''),COALESCE(l.upstream_decision,'')
	FROM commitments c LEFT JOIN commitment_links l ON l.commitment_id=c.id`

func scanCommitment(row interface{ Scan(...any) error }) (Commitment, error) {
	var x Commitment
	err := row.Scan(&x.ID, &x.Result, &x.DefinitionOfDone, &x.PromisedBoundary, &x.Timezone, &x.Beneficiary, &x.Assumptions, &x.ScopeExclusions, &x.State, &x.Risk, &x.AcknowledgmentStatus, &x.CreatedAt, &x.UpdatedAt, &x.Revision,
		&x.GoalID, &x.PortfolioRef, &x.UpstreamDecision)
	return x, err
}

func (r *sqliteRepository) List(ctx context.Context) ([]Commitment, error) {
	rows, err := r.db.QueryContext(ctx, commitmentSelect+` ORDER BY CASE WHEN c.state='active' THEN 0 WHEN c.state='proposed' THEN 1 ELSE 2 END,c.promised_boundary,c.updated_at DESC`)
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

func (r *sqliteRepository) ListRevisions(ctx context.Context, id string) ([]Revision, error) {
	// This repository is mounted on the caller's verified workspace. The
	// join prevents a history row without its parent from being returned.
	rows, err := r.db.QueryContext(ctx, `SELECT h.id,h.commitment_id,h.promised_boundary,h.assumptions,h.scope_exclusions,h.reason,h.acknowledgment_status,h.created_at,h.revision
		FROM commitment_revisions h JOIN commitments c ON c.id=h.commitment_id WHERE c.id=? ORDER BY h.revision,h.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Revision{}
	for rows.Next() {
		var rev Revision
		if err := rows.Scan(&rev.ID, &rev.CommitmentID, &rev.PromisedBoundary, &rev.Assumptions, &rev.ScopeExclusions, &rev.Reason, &rev.AcknowledgmentStatus, &rev.CreatedAt, &rev.Revision); err != nil {
			return nil, err
		}
		list = append(list, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		var exists bool
		if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM commitments WHERE id=?)`, id).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists {
			return nil, ErrCommitmentNotFound{id}
		}
	}
	return list, nil
}

func (r *sqliteRepository) Create(ctx context.Context, x Commitment) (Commitment, error) {
	if x.ID == "" {
		x.ID = r.id()
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Commitment{}, err
	}
	defer tx.Rollback()
	now := r.clock.Now().Unix()
	_, err = tx.ExecContext(ctx, `INSERT INTO commitments (id,result,definition_of_done,promised_boundary,timezone,beneficiary,assumptions,scope_exclusions,state,risk,acknowledgment_status,created_at,updated_at,revision) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, x.ID, x.Result, x.DefinitionOfDone, x.PromisedBoundary, x.Timezone, x.Beneficiary, x.Assumptions, x.ScopeExclusions, x.State, x.Risk, x.AcknowledgmentStatus, now, now, x.Revision)
	if err != nil {
		return Commitment{}, fmt.Errorf("insert commitment: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO commitment_links (commitment_id,goal_id,portfolio_ref) VALUES (?,?,?)`, x.ID, x.GoalID, x.PortfolioRef); err != nil {
		return Commitment{}, fmt.Errorf("insert commitment links: %w", err)
	}
	if err := insertRevision(ctx, tx, Revision{
		ID: r.id(), CommitmentID: x.ID, PromisedBoundary: x.PromisedBoundary, Assumptions: x.Assumptions,
		ScopeExclusions: x.ScopeExclusions, Reason: "initial promise", AcknowledgmentStatus: x.AcknowledgmentStatus,
		CreatedAt: now, Revision: x.Revision,
	}); err != nil {
		return Commitment{}, err
	}
	if err := tx.Commit(); err != nil {
		return Commitment{}, err
	}
	x.CreatedAt, x.UpdatedAt = now, now
	return x, nil
}

func (r *sqliteRepository) UpdateState(ctx context.Context, id, state string, revision int64) (Commitment, error) {
	now := r.clock.Now().Unix()
	res, err := r.db.ExecContext(ctx, `UPDATE commitments SET state=?,updated_at=?,revision=revision+1 WHERE id=? AND revision=?`, state, now, id, revision)
	if err != nil {
		return Commitment{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Commitment{}, err
	}
	if n != 1 {
		return Commitment{}, ErrRevisionConflict{id}
	}
	x, err := scanCommitment(r.db.QueryRowContext(ctx, commitmentSelect+` WHERE c.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Commitment{}, ErrCommitmentNotFound{id}
	}
	return x, err
}

func (r *sqliteRepository) Revise(ctx context.Context, in ReviseInput) (Commitment, Revision, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Commitment{}, Revision{}, err
	}
	defer tx.Rollback()
	now := r.clock.Now().Unix()
	res, err := tx.ExecContext(ctx, `UPDATE commitments SET promised_boundary=?,assumptions=?,scope_exclusions=?,acknowledgment_status=?,updated_at=?,revision=revision+1 WHERE id=? AND revision=?`, in.PromisedBoundary, in.Assumptions, in.ScopeExclusions, in.AcknowledgmentStatus, now, in.ID, in.ExpectedRevision)
	if err != nil {
		return Commitment{}, Revision{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Commitment{}, Revision{}, err
	}
	if n != 1 {
		return Commitment{}, Revision{}, ErrRevisionConflict{in.ID}
	}
	x, err := scanCommitment(tx.QueryRowContext(ctx, commitmentSelect+` WHERE c.id=?`, in.ID))
	if err != nil {
		return Commitment{}, Revision{}, err
	}
	rev := Revision{ID: r.id(), CommitmentID: x.ID, PromisedBoundary: x.PromisedBoundary, Assumptions: x.Assumptions, ScopeExclusions: x.ScopeExclusions, Reason: in.Reason, AcknowledgmentStatus: x.AcknowledgmentStatus, CreatedAt: now, Revision: x.Revision}
	if err := insertRevision(ctx, tx, rev); err != nil {
		return Commitment{}, Revision{}, err
	}
	if err := tx.Commit(); err != nil {
		return Commitment{}, Revision{}, err
	}
	return x, rev, nil
}

func insertRevision(ctx context.Context, tx *sql.Tx, rev Revision) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO commitment_revisions (id,commitment_id,promised_boundary,assumptions,scope_exclusions,reason,acknowledgment_status,created_at,revision) VALUES (?,?,?,?,?,?,?,?,?)`, rev.ID, rev.CommitmentID, rev.PromisedBoundary, rev.Assumptions, rev.ScopeExclusions, rev.Reason, rev.AcknowledgmentStatus, rev.CreatedAt, rev.Revision)
	if err != nil {
		return fmt.Errorf("insert commitment revision: %w", err)
	}
	return nil
}

func (r *sqliteRepository) GetWorkLinks(ctx context.Context, id string) (WorkLinks, error) {
	var rev int64
	err := r.db.QueryRowContext(ctx, `SELECT revision FROM commitment_work_links WHERE commitment_id=?`, id).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		var exists bool
		if e := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM commitments WHERE id=?)`, id).Scan(&exists); e != nil {
			return WorkLinks{}, e
		}
		if !exists {
			return WorkLinks{}, ErrCommitmentNotFound{id}
		}
		return WorkLinks{CommitmentID: id, WorkItemIDs: []string{}, Revision: 0}, nil
	}
	if err != nil {
		return WorkLinks{}, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT work_item_id FROM commitment_work_items WHERE commitment_id=? ORDER BY work_item_id`, id)
	if err != nil {
		return WorkLinks{}, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var wid string
		if err := rows.Scan(&wid); err != nil {
			return WorkLinks{}, err
		}
		ids = append(ids, wid)
	}
	if err := rows.Err(); err != nil {
		return WorkLinks{}, err
	}
	return WorkLinks{CommitmentID: id, WorkItemIDs: ids, Revision: rev}, nil
}

func (r *sqliteRepository) ReplaceWorkLinks(ctx context.Context, in ReplaceWorkLinksInput) (WorkLinks, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkLinks{}, err
	}
	defer tx.Rollback()
	var rev int64
	err = tx.QueryRowContext(ctx, `SELECT revision FROM commitment_work_links WHERE commitment_id=?`, in.CommitmentID).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		var exists bool
		if e := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM commitments WHERE id=?)`, in.CommitmentID).Scan(&exists); e != nil {
			return WorkLinks{}, e
		}
		if !exists {
			return WorkLinks{}, ErrCommitmentNotFound{in.CommitmentID}
		}
		if in.ExpectedRevision != 0 {
			return WorkLinks{}, ErrRevisionConflict{in.CommitmentID}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO commitment_work_links(commitment_id,revision) VALUES(?,1)`, in.CommitmentID)
		rev = 0
	} else if err == nil {
		if rev != in.ExpectedRevision {
			return WorkLinks{}, ErrRevisionConflict{in.CommitmentID}
		}
		_, err = tx.ExecContext(ctx, `UPDATE commitment_work_links SET revision=revision+1 WHERE commitment_id=? AND revision=?`, in.CommitmentID, rev)
	}
	if err != nil {
		return WorkLinks{}, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM commitment_work_items WHERE commitment_id=?`, in.CommitmentID); err != nil {
		return WorkLinks{}, err
	}
	for _, id := range in.WorkItemIDs {
		if _, err = tx.ExecContext(ctx, `INSERT INTO commitment_work_items(commitment_id,work_item_id) VALUES(?,?)`, in.CommitmentID, id); err != nil {
			return WorkLinks{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return WorkLinks{}, err
	}
	return WorkLinks{CommitmentID: in.CommitmentID, WorkItemIDs: append([]string{}, in.WorkItemIDs...), Revision: rev + 1}, nil
}
