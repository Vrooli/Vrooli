// Package catalogstate implements the common persistence mechanics for the model
// and conditioning catalogs. Each catalog retains its schema and domain policy.
package catalogstate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type SQLExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Kind string

const (
	Models   Kind = "model"
	Adapters Kind = "adapter"
)

func (k Kind) table(suffix string) string {
	if k != Models && k != Adapters {
		panic("invalid catalog kind")
	}
	if suffix == "custom" {
		return "custom_" + string(k)
	}
	return string(k) + "_" + suffix
}

type InstallRecord struct {
	ID          string
	Installed   bool
	Path        string
	Checksum    string
	SizeBytes   int64
	InstalledAt time.Time
}

type table struct {
	db   SQLExecutor
	name string
}

func (t table) Delete(ctx context.Context, id string) error {
	_, err := t.db.ExecContext(ctx, "DELETE FROM "+t.name+" WHERE id=?", id)
	return err
}

type Installs struct{ table }

func NewInstalls(db SQLExecutor, kind Kind) *Installs {
	return &Installs{table{db, kind.table("install")}}
}
func (s *Installs) Set(ctx context.Context, r InstallRecord) error {
	at := ""
	if !r.InstalledAt.IsZero() {
		at = r.InstalledAt.UTC().Format(time.RFC3339)
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO "+s.name+` (id,installed,path,checksum,size_bytes,installed_at)
VALUES (?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET installed=excluded.installed,
path=excluded.path, checksum=excluded.checksum,size_bytes=excluded.size_bytes,installed_at=excluded.installed_at`,
		r.ID, r.Installed, r.Path, r.Checksum, r.SizeBytes, at)
	return err
}

const installColumns = "id,installed,path,checksum,size_bytes,installed_at"

func scanInstall(scan func(...any) error) (r InstallRecord, err error) {
	var at string
	err = scan(&r.ID, &r.Installed, &r.Path, &r.Checksum, &r.SizeBytes, &at)
	if err == nil && at != "" {
		r.InstalledAt, err = time.Parse(time.RFC3339, at)
	}
	return
}
func (s *Installs) Get(ctx context.Context, id string) (InstallRecord, bool, error) {
	r, err := scanInstall(s.db.QueryRowContext(ctx, "SELECT "+installColumns+" FROM "+s.name+" WHERE id=?", id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return InstallRecord{}, false, nil
	}
	return r, err == nil, err
}
func (s *Installs) List(ctx context.Context) ([]InstallRecord, error) {
	return list(ctx, s.table, installColumns, scanInstall)
}

type Custom[T any] struct {
	table
	id func(T) string
}

func NewCustom[T any](db SQLExecutor, kind Kind, id func(T) string) *Custom[T] {
	return &Custom[T]{table{db, kind.table("custom")}, id}
}

var (
	ErrRegistered = errors.New("already registered. Check Jobs or choose Install to continue")
	ErrIDConflict = errors.New("this ID belongs to a different catalog entry. Choose a new ID")
)

// Add claims the ID once, before a job can reference it. A later request
// cannot retarget queued work, inherit an existing installation or change
// the rights attached to that ID. Only an exact replay can reuse a receipt.
func (s *Custom[T]) Add(ctx context.Context, value T) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	id, definition := s.id(value), string(raw)
	result, err := s.db.ExecContext(ctx, "INSERT INTO "+s.name+" (id,json) VALUES (?,?) ON CONFLICT(id) DO NOTHING", id, definition)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 1 {
		return err
	}
	var same bool
	if err := s.db.QueryRowContext(ctx, "SELECT json=? FROM "+s.name+" WHERE id=?", definition, id).Scan(&same); err != nil {
		return err
	}
	if same {
		return ErrRegistered
	}
	return ErrIDConflict
}
func (s *Custom[T]) List(ctx context.Context) ([]T, error) {
	return list(ctx, s.table, "json", func(scan func(...any) error) (value T, err error) {
		var raw string
		if err = scan(&raw); err == nil {
			err = json.Unmarshal([]byte(raw), &value)
		}
		return
	})
}

func list[T any](ctx context.Context, t table, columns string, scan func(func(...any) error) (T, error)) ([]T, error) {
	rows, err := t.db.QueryContext(ctx, "SELECT "+columns+" FROM "+t.name+" ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		value, err := scan(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}
