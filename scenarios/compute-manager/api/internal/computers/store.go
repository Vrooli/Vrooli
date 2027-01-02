package computers

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"time"
)

//go:embed schema.sql
var schema string

// Schema is this domain's tables.
func Schema() string { return schema }

type preference struct {
	Name                            string
	NeverSuggest, NeverRunTasks     bool
	AgentsAllowed, RemoveAfterTasks bool
}

type idle struct{ Since, ObservedAt time.Time }

type store struct{ db *sql.DB }

func (s store) preferences(ctx context.Context) (map[string]preference, error) {
	out := map[string]preference{}
	err := s.each(ctx, `SELECT computer_id,name,never_suggest,never_run_tasks,agents_allowed,remove_after_tasks FROM computer_preferences`, func(rows *sql.Rows) error {
		var id string
		var p preference
		if err := rows.Scan(&id, &p.Name, &p.NeverSuggest, &p.NeverRunTasks, &p.AgentsAllowed, &p.RemoveAfterTasks); err != nil {
			return err
		}
		out[id] = p
		return nil
	})
	return out, err
}

func (s store) savePreference(ctx context.Context, id string, p preference) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO computer_preferences(computer_id,name,never_suggest,never_run_tasks,agents_allowed,remove_after_tasks) VALUES(?,?,?,?,?,?)
 ON CONFLICT(computer_id) DO UPDATE SET name=excluded.name,never_suggest=excluded.never_suggest,never_run_tasks=excluded.never_run_tasks,agents_allowed=excluded.agents_allowed,remove_after_tasks=excluded.remove_after_tasks`,
		id, p.Name, p.NeverSuggest, p.NeverRunTasks, p.AgentsAllowed, p.RemoveAfterTasks)
	return err
}

func (s store) ids(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	err := s.each(ctx, `SELECT source_key,computer_id FROM computer_ids`, func(rows *sql.Rows) error {
		var key, id string
		if err := rows.Scan(&key, &id); err != nil {
			return err
		}
		out[key] = id
		return nil
	})
	return out, err
}

func (s store) saveIDs(ctx context.Context, ids map[string]string) error {
	if len(ids) == 0 {
		return nil
	}
	// One transaction, so a first list of many computers is one disk write.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for key, id := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO computer_ids(source_key,computer_id) VALUES(?,?) ON CONFLICT(source_key) DO UPDATE SET computer_id=excluded.computer_id`, key, id); err != nil {
			return fmt.Errorf("keep computer id: %w", err)
		}
	}
	return tx.Commit()
}

func (s store) forget(ctx context.Context, id string) error {
	for _, query := range []string{
		`DELETE FROM computer_preferences WHERE computer_id=?`,
		`DELETE FROM computer_ids WHERE computer_id=?`,
		`DELETE FROM computer_idle WHERE computer_id=?`,
		`DELETE FROM computer_hours WHERE computer_id=?`,
		`DELETE FROM computer_setups WHERE computer_id=?`,
	} {
		if _, err := s.db.ExecContext(ctx, query, id); err != nil {
			return err
		}
	}
	return nil
}

func (s store) idle(ctx context.Context) (map[string]idle, error) {
	out := map[string]idle{}
	err := s.each(ctx, `SELECT computer_id,idle_since,observed_at FROM computer_idle`, func(rows *sql.Rows) error {
		var id, since, observed string
		if err := rows.Scan(&id, &since, &observed); err != nil {
			return err
		}
		var v idle
		var err error
		if v.Since, err = time.Parse(time.RFC3339Nano, since); err != nil {
			return err
		}
		if v.ObservedAt, err = time.Parse(time.RFC3339Nano, observed); err != nil {
			return err
		}
		out[id] = v
		return nil
	})
	return out, err
}

func (s store) saveIdle(ctx context.Context, all map[string]idle) error {
	if len(all) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, v := range all {
		if _, err := tx.ExecContext(ctx, `INSERT INTO computer_idle(computer_id,idle_since,observed_at) VALUES(?,?,?)
 ON CONFLICT(computer_id) DO UPDATE SET idle_since=excluded.idle_since,observed_at=excluded.observed_at`,
			id, v.Since.UTC().Format(time.RFC3339Nano), v.ObservedAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s store) setups(ctx context.Context) (map[string]map[string]setup, error) {
	out := map[string]map[string]setup{}
	err := s.each(ctx, `SELECT computer_id,what,state,reason,operation_id,address,started_at FROM computer_setups`, func(rows *sql.Rows) error {
		var v setup
		var started string
		if err := rows.Scan(&v.ComputerID, &v.What, &v.State, &v.Reason, &v.OperationID, &v.Address, &started); err != nil {
			return err
		}
		var err error
		if v.StartedAt, err = time.Parse(time.RFC3339Nano, started); err != nil {
			return err
		}
		if out[v.ComputerID] == nil {
			out[v.ComputerID] = map[string]setup{}
		}
		out[v.ComputerID][v.What] = v
		return nil
	})
	return out, err
}

func (s store) saveSetup(ctx context.Context, v setup) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO computer_setups(computer_id,what,state,reason,operation_id,address,started_at) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(computer_id,what) DO UPDATE SET state=excluded.state,reason=excluded.reason,operation_id=excluded.operation_id,address=excluded.address,started_at=excluded.started_at`,
		v.ComputerID, v.What, v.State, v.Reason, v.OperationID, v.Address, v.StartedAt.UTC().Format(time.RFC3339Nano))
	return err
}

func (s store) dropSetup(ctx context.Context, computerID, what string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM computer_setups WHERE computer_id=? AND what=?`, computerID, what)
	return err
}

func (s store) each(ctx context.Context, query string, scan func(*sql.Rows) error, args ...any) error {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
