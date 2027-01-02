package watch

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"time"

	"github.com/google/uuid"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	"google.golang.org/protobuf/encoding/protojson"
)

//go:embed schema.sql
var schema string

// Schema is the watcher domain's tables.
func Schema() string { return schema }

type role string

const (
	chosen  role = "chosen"
	next    role = "next"
	leaving role = "leaving"
)

// host is one computer that may hold a list.
type host struct {
	Node, Name      string
	Role            role
	Program         string
	AskedAt         time.Time
	Installed       bool
	Sent, Confirmed int64
	HeardAt         time.Time
	Ahead           time.Duration
	Report          *watchv1.WatchReport
	Problem         string
}

type store struct{ db *sql.DB }

func (s store) sender(ctx context.Context) (string, error) {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO watch_sender(id,sender_id) VALUES(1,?) ON CONFLICT(id) DO NOTHING`, uuid.NewString()); err != nil {
		return "", err
	}
	var id string
	return id, s.db.QueryRowContext(ctx, `SELECT sender_id FROM watch_sender WHERE id=1`).Scan(&id)
}

const hostColumns = `node_id,name,role,program,asked_at,installed,sent_version,confirmed_version,heard_at,ahead_seconds,report_json,problem`

func (s store) hosts(ctx context.Context) ([]host, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+hostColumns+` FROM watch_hosts ORDER BY role,node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []host
	for rows.Next() {
		h := host{Report: &watchv1.WatchReport{}}
		var asked, heard, report string
		var ahead int64
		if err := rows.Scan(&h.Node, &h.Name, &h.Role, &h.Program, &asked, &h.Installed, &h.Sent, &h.Confirmed, &heard, &ahead, &report, &h.Problem); err != nil {
			return nil, err
		}
		h.AskedAt, h.HeardAt, h.Ahead = parse(asked), parse(heard), time.Duration(ahead)*time.Second
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(report), h.Report); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// choose makes node the next watcher, or the first. Whoever else was waiting
// to take over leaves. An empty node only sends everyone away.
func (s store) choose(ctx context.Context, node, name string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if node == "" {
		if _, err := tx.ExecContext(ctx, `UPDATE watch_hosts SET role='leaving',problem='',asked_at=''`); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `UPDATE watch_hosts SET role='leaving',problem='',asked_at='' WHERE role='next' AND node_id<>?`, node); err != nil {
		return err
	}
	var current string
	if err := tx.QueryRowContext(ctx, `SELECT node_id FROM watch_hosts WHERE role='chosen'`).Scan(&current); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	as := next
	if current == "" || current == node {
		as = chosen
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO watch_hosts(node_id,name,role) VALUES(?,?,?)
 ON CONFLICT(node_id) DO UPDATE SET name=excluded.name,role=excluded.role,problem='',asked_at='',program=CASE WHEN watch_hosts.role='leaving' THEN '' ELSE watch_hosts.program END`, node, name, as); err != nil {
		return err
	}
	return tx.Commit()
}

// promote makes the next watcher the chosen one, and the old one leave.
func (s store) promote(ctx context.Context, node string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE watch_hosts SET role='leaving',problem='',asked_at='' WHERE role='chosen' AND EXISTS (SELECT 1 FROM watch_hosts WHERE node_id=? AND role='next')`, node); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE watch_hosts SET role='chosen' WHERE node_id=? AND role='next'`, node); err != nil {
		return err
	}
	return tx.Commit()
}

func (s store) asked(ctx context.Context, node, program string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE watch_hosts SET program=?,asked_at=? WHERE node_id=?`, program, stamp(at), node)
	return err
}

// sending is noted before the list leaves, because a lost answer can hide a
// list that arrived.
func (s store) sending(ctx context.Context, node string, version int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE watch_hosts SET sent_version=? WHERE node_id=?`, version, node)
	return err
}

func (s store) problem(ctx context.Context, node, text string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE watch_hosts SET problem=? WHERE node_id=?`, text, node)
	return err
}

// firstProblem keeps an earlier one, which is closer to the cause.
func (s store) firstProblem(ctx context.Context, node, text string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE watch_hosts SET problem=? WHERE node_id=? AND problem=''`, text, node)
	return err
}

func (s store) forget(ctx context.Context, node string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	done, err := tx.ExecContext(ctx, `DELETE FROM watch_hosts WHERE node_id=? AND role='leaving'`, node)
	if err != nil {
		return err
	}
	// Someone may have chosen it again in the meantime.
	if n, err := done.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM watch_keys WHERE node_id=?`, node); err != nil {
		return err
	}
	return tx.Commit()
}

// heard stores one answer and its results together, so a result can never be
// acknowledged before it is here.
func (s store) heard(ctx context.Context, node string, sent int64, report *watchv1.WatchReport, ahead time.Duration, at time.Time) error {
	raw, err := protojson.Marshal(report)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE watch_hosts SET problem=CASE WHEN installed THEN problem ELSE '' END,installed=TRUE,sent_version=?,confirmed_version=?,heard_at=?,ahead_seconds=?,report_json=? WHERE node_id=?`,
		sent, report.GetConfirmedVersion(), stamp(at), int64(ahead/time.Second), string(raw), node); err != nil {
		return err
	}
	for _, result := range report.GetResults() {
		raw, err := protojson.Marshal(result)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO watch_results(id,node_id,rental_id,result_json,stored_at) VALUES(?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
			result.GetId(), node, result.GetRentalId(), string(raw), stamp(at)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// waiting are the results the rental record does not have yet, oldest first.
func (s store) waiting(ctx context.Context) ([]*watchv1.WatchResult, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT result_json FROM watch_results WHERE taken_at='' ORDER BY stored_at,rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*watchv1.WatchResult
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		result := &watchv1.WatchResult{}
		if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(raw), result); err != nil {
			return nil, err
		}
		out = append(out, result)
	}
	return out, rows.Err()
}

func (s store) taken(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE watch_results SET taken_at=? WHERE id=? AND taken_at=''`, stamp(at), id)
	return err
}

// acknowledged picks, from the results a watcher still holds, the ones it may
// forget.
func (s store) acknowledged(ctx context.Context, report *watchv1.WatchReport) ([]string, error) {
	var out []string
	for _, result := range report.GetResults() {
		var one int
		err := s.db.QueryRowContext(ctx, `SELECT 1 FROM watch_results WHERE id=? AND taken_at<>''`, result.GetId()).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, result.GetId())
	}
	return out, nil
}

func (s store) keys(ctx context.Context, node string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT provider_id,grant_id FROM watch_keys WHERE node_id=?`, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var providerID, grant string
		if err := rows.Scan(&providerID, &grant); err != nil {
			return nil, err
		}
		out[providerID] = grant
	}
	return out, rows.Err()
}

func (s store) lent(ctx context.Context, node, providerID, grant string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO watch_keys(node_id,provider_id,grant_id) VALUES(?,?,?) ON CONFLICT(node_id,provider_id) DO UPDATE SET grant_id=excluded.grant_id`, node, providerID, grant)
	return err
}

func (s store) returned(ctx context.Context, node, providerID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM watch_keys WHERE node_id=? AND provider_id=?`, node, providerID)
	return err
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

func parse(value string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, value)
	return t
}
