package portfolioread

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
)

var ErrConcurrentUpdate = errors.New("portfolio observation changed concurrently; reload and retry")
var ErrCannotAccept = errors.New("portfolio item is withdrawn or omitted and cannot be accepted")

type sqlStore interface {
	database.SQLExecutor
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

// Store atomically persists the latest complete Portfolio observation and the
// Planner's per-item acceptance decisions in its private workspace database.
type Store struct{ db sqlStore }

func NewStore(db sqlStore) *Store { return &Store{db: db} }

func (s *Store) Current(ctx context.Context) (Snapshot, error) {
	return load(ctx, s.db)
}

func (s *Store) Reconcile(ctx context.Context, data []byte, now time.Time) (Snapshot, []Change, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Snapshot{}, nil, err
	}
	defer tx.Rollback()
	previous, err := load(ctx, tx)
	if err != nil {
		return Snapshot{}, nil, err
	}
	next, changes, err := Reconcile(previous, data, now)
	if err != nil {
		return previous, nil, err
	}
	if next.Revision != previous.Revision || !next.ObservedAt.Equal(previous.ObservedAt) ||
		!next.FreshUntil.Equal(previous.FreshUntil) || next.Producer != previous.Producer ||
		next.Version != previous.Version || next.Completeness != previous.Completeness || next.DateSemantics != previous.DateSemantics {
		observed := next.ObservedAt.UTC().Format(time.RFC3339Nano)
		freshUntil := next.FreshUntil.UTC().Format(time.RFC3339Nano)
		if previous.Revision == "" {
			result, err := tx.ExecContext(ctx, `INSERT INTO portfolio_read_snapshot(id,producer,version,revision,observed_at,fresh_until,completeness,date_semantics)
				VALUES(1,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, next.Producer, next.Version, next.Revision, observed,
				freshUntil, next.Completeness, next.DateSemantics)
			if err != nil {
				return previous, nil, err
			}
			inserted, err := result.RowsAffected()
			if err != nil {
				return previous, nil, err
			}
			if inserted != 1 {
				return previous, nil, ErrConcurrentUpdate
			}
		} else {
			result, err := tx.ExecContext(ctx, `UPDATE portfolio_read_snapshot SET producer=?,version=?,revision=?,observed_at=?,fresh_until=?,completeness=?,date_semantics=?
				WHERE id=1 AND revision=? AND observed_at=?`, next.Producer, next.Version, next.Revision, observed, freshUntil,
				next.Completeness, next.DateSemantics, previous.Revision, previous.ObservedAt.UTC().Format(time.RFC3339Nano))
			if err != nil {
				return previous, nil, err
			}
			changed, err := result.RowsAffected()
			if err != nil {
				return previous, nil, err
			}
			if changed != 1 {
				return previous, nil, ErrConcurrentUpdate
			}
		}
	}
	for _, row := range next.Items {
		raw, err := json.Marshal(row.Item)
		if err != nil {
			return previous, nil, err
		}
		accepted, present := 0, 0
		if row.Accepted {
			accepted = 1
		}
		if row.Present {
			present = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO portfolio_read_items(ref,item_json,accepted,present) VALUES(?,?,?,?)
			ON CONFLICT(ref) DO UPDATE SET item_json=excluded.item_json,accepted=excluded.accepted,present=excluded.present`, row.Item.Ref, string(raw), accepted, present); err != nil {
			return previous, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return previous, nil, err
	}
	return next, changes, nil
}

// SetAccepted records only the owner's local planning decision. It cannot
// change or publish any Portfolio data.
func (s *Store) SetAccepted(ctx context.Context, ref string, accepted bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if accepted {
		var raw string
		var present bool
		if err := tx.QueryRowContext(ctx, `SELECT item_json,present FROM portfolio_read_items WHERE ref=?`, ref).Scan(&raw, &present); err != nil {
			return err
		}
		var item Item
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			return fmt.Errorf("read Portfolio item before acceptance: %w", err)
		}
		if !present || item.Change == "withdrawn" {
			return ErrCannotAccept
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO portfolio_read_acceptances(ref,accepted_item_json)
			SELECT ref,item_json FROM portfolio_read_items WHERE ref=?
			ON CONFLICT(ref) DO UPDATE SET accepted_item_json=excluded.accepted_item_json`, ref)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("portfolio item not found")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE portfolio_read_items SET accepted=1 WHERE ref=?`, ref); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM portfolio_read_acceptances WHERE ref=?`, ref); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE portfolio_read_items SET accepted=0 WHERE ref=?`, ref); err != nil {
		return err
	}
	return tx.Commit()
}

// RestoreAcceptance puts back an earlier local acceptance exactly: the
// accepted Portfolio facts, or no acceptance when previous is nil. It backs
// undo of an acceptance decision and never changes Portfolio data.
func (s *Store) RestoreAcceptance(ctx context.Context, ref string, previous *Item) error {
	if previous != nil && previous.Ref != ref {
		return fmt.Errorf("accepted Portfolio item key does not match its ref")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if previous == nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM portfolio_read_acceptances WHERE ref=?`, ref); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE portfolio_read_items SET accepted=0 WHERE ref=?`, ref); err != nil {
			return err
		}
		return tx.Commit()
	}
	raw, err := json.Marshal(previous)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO portfolio_read_acceptances(ref,accepted_item_json) VALUES(?,?)
		ON CONFLICT(ref) DO UPDATE SET accepted_item_json=excluded.accepted_item_json`, ref, string(raw)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE portfolio_read_items SET accepted=1 WHERE ref=?`, ref); err != nil {
		return err
	}
	return tx.Commit()
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func load(ctx context.Context, q queryer) (Snapshot, error) {
	var snapshot Snapshot
	var observed, freshUntil string
	err := q.QueryRowContext(ctx, `SELECT producer,version,revision,observed_at,fresh_until,completeness,date_semantics
		FROM portfolio_read_snapshot WHERE id=1`).Scan(&snapshot.Producer, &snapshot.Version, &snapshot.Revision, &observed,
		&freshUntil, &snapshot.Completeness, &snapshot.DateSemantics)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return snapshot, err
	}
	if err == nil {
		snapshot.ObservedAt, err = time.Parse(time.RFC3339Nano, observed)
		if err != nil {
			return Snapshot{}, fmt.Errorf("read Portfolio observation time: %w", err)
		}
		snapshot.FreshUntil, err = time.Parse(time.RFC3339Nano, freshUntil)
		if err != nil {
			return Snapshot{}, fmt.Errorf("read Portfolio freshness time: %w", err)
		}
	}
	rows, err := q.QueryContext(ctx, `SELECT i.ref,i.item_json,i.accepted,i.present,a.accepted_item_json FROM portfolio_read_items i
		LEFT JOIN portfolio_read_acceptances a ON a.ref=i.ref ORDER BY i.ref`)
	if err != nil {
		return Snapshot{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref, raw string
		var acceptedRaw sql.NullString
		var accepted, present bool
		var item Item
		if err := rows.Scan(&ref, &raw, &accepted, &present, &acceptedRaw); err != nil {
			return Snapshot{}, err
		}
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			return Snapshot{}, err
		}
		if ref != item.Ref {
			return Snapshot{}, fmt.Errorf("Portfolio item key does not match its payload")
		}
		tracked := Tracked{Item: item, Accepted: accepted, Present: present}
		if acceptedRaw.Valid {
			var acceptedItem Item
			if err := json.Unmarshal([]byte(acceptedRaw.String), &acceptedItem); err != nil {
				return Snapshot{}, err
			}
			if acceptedItem.Ref != ref {
				return Snapshot{}, fmt.Errorf("accepted Portfolio item key does not match its payload")
			}
			tracked.AcceptedItem = &acceptedItem
		}
		snapshot.Items = append(snapshot.Items, tracked)
	}
	if err := rows.Err(); err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}
