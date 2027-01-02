package steps

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"image-tools/internal/access"
)

// Request is the immutable receipt of a caller who submitted a saved tool.
// The picture remains editable. Replaying the receipt always reads the
// original revision and never orders a second job.
type Request struct {
	OperationID string
	Fingerprint string
	PresetID    string
	Snapshot    json.RawMessage
}

type Attempt struct {
	Position    int               `json:"-"`
	Number      int               `json:"number"`
	OperationID string            `json:"operation_id"`
	JobID       string            `json:"job_id,omitempty"`
	State       string            `json:"state"`
	Progress    int               `json:"progress"`
	InputRef    string            `json:"input_ref,omitempty"`
	OutputRef   string            `json:"output_ref,omitempty"`
	ResultMeta  map[string]string `json:"result_meta,omitempty"`
	Error       string            `json:"error,omitempty"`
}

type Receipt struct {
	Request
	Picture
	Attempts []Attempt
	Cursor   int
}

// Apply saves and accepts work in a single transaction. If two submissions
// race, only the transaction that owns the request key can publish work.
func (e *Engine) Apply(ctx context.Context, input Input, req Request) (Receipt, error) {
	lookup := func() (Receipt, error) {
		var id, fingerprint string
		err := e.DB.QueryRowContext(ctx, `SELECT v.picture_id,r.fingerprint FROM step_request r JOIN step_revision v ON v.id=r.revision_id WHERE r.owner_key=? AND r.operation_id=?`, access.Owner(ctx), req.OperationID).Scan(&id, &fingerprint)
		if err != nil {
			return Receipt{}, err
		}
		if req.Fingerprint != fingerprint {
			return Receipt{}, errors.New("operation_id is already bound to a different recipe request")
		}
		return e.Receipt(ctx, id)
	}
	if r, err := lookup(); !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	p, err := e.edit(ctx, "", input, &req)
	if err != nil {
		if r, lookupErr := lookup(); !errors.Is(lookupErr, sql.ErrNoRows) {
			return r, lookupErr
		}
		return Receipt{}, err
	}
	return e.Receipt(ctx, p.ID)
}

func (e *Engine) Receipt(ctx context.Context, id string) (Receipt, error) {
	var r Receipt
	var rev, snapshot string
	err := e.DB.QueryRowContext(ctx, `SELECT r.revision_id,r.operation_id,r.fingerprint,r.preset_id,r.snapshot,u.cursor
	FROM step_request r JOIN step_revision v ON v.id=r.revision_id JOIN step_run u ON v.id=u.revision_id
	WHERE r.owner_key=? AND v.picture_id=?`, access.Owner(ctx), id).Scan(&rev, &r.OperationID, &r.Fingerprint, &r.PresetID, &snapshot, &r.Cursor)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, ErrNotFound
	}
	if err != nil {
		return Receipt{}, err
	}
	r.Snapshot = json.RawMessage(snapshot)
	r.Picture, err = e.Get(ctx, id, rev)
	if err != nil {
		return Receipt{}, err
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT a.position,a.attempt,a.operation_id,a.job_id,
		CASE WHEN a.state='submitting' THEN COALESCE(j.state,a.state) ELSE a.state END,
		COALESCE(j.progress,0),a.input_ref,a.output_ref,a.meta,a.error_text
		FROM step_attempt a LEFT JOIN jobs j ON a.job_id=j.id AND j.owner_key=?
		WHERE a.revision_id=? ORDER BY a.position,a.attempt`, access.Owner(ctx), rev)
	if err != nil {
		return Receipt{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var a Attempt
		var meta string
		if err := rows.Scan(&a.Position, &a.Number, &a.OperationID, &a.JobID, &a.State, &a.Progress, &a.InputRef, &a.OutputRef, &meta, &a.Error); err != nil {
			return Receipt{}, err
		}
		if a.State == "succeeded" {
			a.Progress = 100
		}
		if meta != "" {
			if err := json.Unmarshal([]byte(meta), &a.ResultMeta); err != nil {
				return Receipt{}, err
			}
		}
		r.Attempts = append(r.Attempts, a)
	}
	return r, rows.Err()
}

// startAttempt is called only by the durable run that owns this cursor. A
// missing admission reply leaves the operation id here for the next process.
func (e *Engine) startAttempt(ctx context.Context, rev string, index int, input string) (string, error) {
	var id, state string
	var count int
	err := e.DB.QueryRowContext(ctx, `SELECT operation_id,state,attempt FROM step_attempt WHERE revision_id=? AND position=? ORDER BY attempt DESC LIMIT 1`, rev, index).Scan(&id, &state, &count)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if state == "submitting" {
		return id, nil
	}
	id = uuid.NewString()
	_, err = e.DB.ExecContext(ctx, `INSERT INTO step_attempt(revision_id,position,attempt,operation_id,input_ref) VALUES(?,?,?,?,?)`, rev, index, count+1, id, input)
	return id, err
}

func (e *Engine) failAttempt(ctx context.Context, rev string, index int, err error) error {
	if ctx.Err() != nil {
		return err
	}
	_, fail := e.DB.ExecContext(ctx, `UPDATE step_attempt SET state='failed',error_text=? WHERE revision_id=? AND position=? AND state='submitting'`, err.Error(), rev, index)
	return errors.Join(err, fail)
}
