package rental

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

type txn = *sql.Tx

func itoa(n int) string { return strconv.Itoa(n) }

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parse(value string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, value)
	return t
}

// write runs one change of the records. Its first statement takes SQLite's
// write lock, so what it reads cannot change before it commits.
func (e *Engine) write(ctx context.Context, change func(*sql.Tx) error) error {
	// A caller that hangs up must not leave half a decision behind.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO rental_list(id,version) VALUES(1,0) ON CONFLICT(id) DO UPDATE SET version=version`); err != nil {
		return err
	}
	if err := change(tx); err != nil {
		return err
	}
	return tx.Commit()
}

const rentalColumns = `id,request_key,owner,name,purpose,provider,payer,state,mark,server_id,region,size,image,address,bridge_machine_id,reservation_id,starts_at,started_at,ends_at,kept,ended_at,detail_json,version,created_at,updated_at`

func scanRental(scan func(...any) error) (*Rental, error) {
	var r Rental
	var starts, started, ends, ended, detail, created, updated string
	err := scan(&r.ID, &r.RequestKey, &r.Owner, &r.Name, &r.Purpose, &r.Provider, &r.Payer, &r.State, &r.Mark, &r.ServerID, &r.Region, &r.Size, &r.Image, &r.Address, &r.MachineID, &r.ReservationID, &starts, &started, &ends, &r.Kept, &ended, &detail, &r.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(detail), &r.Detail); err != nil {
		return nil, fmt.Errorf("read rental %s: %w", r.ID, err)
	}
	r.StartsAt, r.StartedAt, r.EndsAt, r.EndedAt, r.CreatedAt, r.UpdatedAt = parse(starts), parse(started), parse(ends), parse(ended), parse(created), parse(updated)
	if r.EndsAt.IsZero() && !r.Kept {
		return nil, fmt.Errorf("rental %s has no readable end", r.ID)
	}
	return &r, nil
}

func (e *Engine) rentals(ctx context.Context, q limit.Querier, where string, args ...any) ([]*Rental, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+rentalColumns+` FROM rentals `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("read rentals: %w", err)
	}
	defer rows.Close()
	var out []*Rental
	for rows.Next() {
		r, err := scanRental(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for _, r := range out {
		if r.Resources, err = resources(ctx, q, r.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func resources(ctx context.Context, q limit.Querier, rentalID string) ([]Owned, error) {
	rows, err := q.QueryContext(ctx, `SELECT kind,provider_resource_id,confirmed_gone_at,confirmed_by FROM rental_resources WHERE rental_id=? ORDER BY created_at,CASE kind WHEN 'server' THEN 0 WHEN 'disk' THEN 1 ELSE 2 END,provider_resource_id`, rentalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Owned
	for rows.Next() {
		var o Owned
		var gone string
		if err := rows.Scan(&o.Kind, &o.Resource.ID, &gone, &o.ConfirmedBy); err != nil {
			return nil, err
		}
		o.GoneAt = parse(gone)
		out = append(out, o)
	}
	return out, rows.Err()
}

func (e *Engine) load(ctx context.Context, q limit.Querier, id string) (*Rental, error) {
	return e.one(ctx, q, `WHERE id=?`, id)
}

func (e *Engine) one(ctx context.Context, q limit.Querier, where string, args ...any) (*Rental, error) {
	found, err := e.rentals(ctx, q, where, args...)
	if err != nil {
		return nil, err
	}
	if len(found) != 1 {
		return nil, ErrNotFound
	}
	return found[0], nil
}

// save writes a rental the caller read before. It fails when someone else
// changed it in between.
func (e *Engine) save(ctx context.Context, tx *sql.Tx, r *Rental) error {
	if r.EndsAt.IsZero() && !r.Kept {
		return errors.New("a rental without an end must be kept on by a person")
	}
	detail, err := json.Marshal(r.Detail)
	if err != nil {
		return err
	}
	now := e.now()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	values := []any{r.RequestKey, r.Owner, r.Name, r.Purpose, r.Provider, int32(r.Payer), r.State, r.Mark, r.ServerID, r.Region, r.Size, r.Image, r.Address, r.MachineID, r.ReservationID, stamp(r.StartsAt), stamp(r.StartedAt), stamp(r.EndsAt), r.Kept, stamp(r.EndedAt), string(detail), r.Version + 1, stamp(r.CreatedAt), stamp(now)}
	var result sql.Result
	if r.Version == 0 {
		result, err = tx.ExecContext(ctx, `INSERT INTO rentals(`+rentalColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, append([]any{r.ID}, values...)...)
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE rentals SET request_key=?,owner=?,name=?,purpose=?,provider=?,payer=?,state=?,mark=?,server_id=?,region=?,size=?,image=?,address=?,bridge_machine_id=?,reservation_id=?,starts_at=?,started_at=?,ends_at=?,kept=?,ended_at=?,detail_json=?,version=?,created_at=?,updated_at=? WHERE id=? AND version=?`, append(values, r.ID, r.Version)...)
	}
	if err != nil {
		return fmt.Errorf("save rental: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(errChanged, err)
	}
	for _, o := range r.Resources {
		if _, err := tx.ExecContext(ctx, `INSERT INTO rental_resources(rental_id,kind,provider_resource_id,confirmed_gone_at,confirmed_by,created_at) VALUES(?,?,?,?,?,?)
 ON CONFLICT(rental_id,kind,provider_resource_id) DO UPDATE SET confirmed_gone_at=excluded.confirmed_gone_at,confirmed_by=excluded.confirmed_by WHERE rental_resources.confirmed_gone_at=''`,
			r.ID, o.Kind, o.Resource.ID, stamp(o.GoneAt), o.ConfirmedBy, stamp(now)); err != nil {
			return fmt.Errorf("save rental resources: %w", err)
		}
	}
	r.Version++
	r.UpdatedAt = now
	return nil
}

// bump gives the watcher's list its next number.
func bump(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE rental_list SET version=version+1 WHERE id=1`)
	return err
}

type operationDetail struct {
	Change   json.RawMessage `json:"change,omitempty"`
	Steps    []Step          `json:"steps,omitempty"`
	NextBest json.RawMessage `json:"next_best,omitempty"`
	AtMost   *sharedv1.Money `json:"at_most,omitempty"`
	Agent    *Agent          `json:"agent,omitempty"`
	Approved bool            `json:"approved,omitempty"`
	Approval string          `json:"approval,omitempty"`
	AnswerBy time.Time       `json:"answer_by,omitzero"`
	Round    *Round          `json:"round,omitempty"`
	// Code, Subject and Detail go with the reason, which has a column.
	Code    string `json:"reason_code,omitempty"`
	Subject string `json:"reason_subject,omitempty"`
	Detail  string `json:"reason_detail,omitempty"`
}

const operationColumns = `id,request_key,digest,owner,rental_id,kind,state,reason,asked_by,detail_json,created_at,updated_at`

func (e *Engine) operations(ctx context.Context, q limit.Querier, where string, args ...any) ([]*Operation, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+operationColumns+` FROM rental_operations `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("read operations: %w", err)
	}
	defer rows.Close()
	var out []*Operation
	for rows.Next() {
		var o Operation
		var raw, created, updated string
		if err := rows.Scan(&o.ID, &o.RequestKey, &o.Digest, &o.Owner, &o.RentalID, &o.Kind, &o.State, &o.Reason, &o.AskedBy, &raw, &created, &updated); err != nil {
			return nil, err
		}
		var d operationDetail
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			return nil, fmt.Errorf("read operation %s: %w", o.ID, err)
		}
		o.Steps, o.AtMost, o.Agent, o.Approved, o.Approval, o.AnswerBy, o.Round = d.Steps, d.AtMost, d.Agent, d.Approved, d.Approval, d.AnswerBy, d.Round
		o.Code, o.Subject, o.Detail = d.Code, d.Subject, d.Detail
		o.CreatedAt, o.UpdatedAt = parse(created), parse(updated)
		o.Change = &rentalv1.Change{}
		lenient := protojson.UnmarshalOptions{DiscardUnknown: true}
		if len(d.Change) > 0 {
			if err := lenient.Unmarshal(d.Change, o.Change); err != nil {
				return nil, err
			}
		}
		if len(d.NextBest) > 0 {
			o.NextBest = &rentalv1.Offer{}
			if err := lenient.Unmarshal(d.NextBest, o.NextBest); err != nil {
				return nil, err
			}
		}
		out = append(out, &o)
	}
	return out, rows.Err()
}

func (e *Engine) operation(ctx context.Context, q limit.Querier, where string, args ...any) (*Operation, error) {
	found, err := e.operations(ctx, q, where, args...)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, ErrNotFound
	}
	return found[0], nil
}

// saveOperation writes one down, unless somebody else did since it was read.
// Two rentals can be at work on the same change, such as a move.
func (e *Engine) saveOperation(ctx context.Context, tx *sql.Tx, o *Operation) error {
	d := operationDetail{Steps: o.Steps, AtMost: o.AtMost, Agent: o.Agent, Approved: o.Approved, Approval: o.Approval, AnswerBy: o.AnswerBy, Round: o.Round,
		Code: o.Code, Subject: o.Subject, Detail: o.Detail}
	var err error
	if o.Change != nil {
		if d.Change, err = protojson.Marshal(o.Change); err != nil {
			return err
		}
	}
	if o.NextBest != nil {
		if d.NextBest, err = protojson.Marshal(o.NextBest); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	read := stamp(o.UpdatedAt)
	o.UpdatedAt = latest(e.now(), o.UpdatedAt.Add(1)) // Never the same twice.
	if o.CreatedAt.IsZero() {
		o.CreatedAt = o.UpdatedAt
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO rental_operations(`+operationColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET rental_id=excluded.rental_id,state=excluded.state,reason=excluded.reason,detail_json=excluded.detail_json,updated_at=excluded.updated_at
 WHERE ?13='' OR rental_operations.updated_at=?13`,
		o.ID, o.RequestKey, o.Digest, o.Owner, o.RentalID, o.Kind, int32(o.State), o.Reason, o.AskedBy, string(raw), stamp(o.CreatedAt), stamp(o.UpdatedAt), read)
	if err != nil {
		return fmt.Errorf("save operation: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(errChanged, err)
	}
	return nil
}

const openOperation = `state NOT IN (4,5,7)`

// openFor lists what is still to do for one rental, oldest first.
func (e *Engine) openFor(ctx context.Context, q limit.Querier, rentalID string) ([]*Operation, error) {
	return e.operations(ctx, q, `WHERE rental_id=? AND `+openOperation+` ORDER BY created_at,id`, rentalID)
}

func own(kind provider.ResourceKind, id string) Owned {
	return Owned{Resource: provider.Resource{Kind: kind, ID: id}}
}
