package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"time"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
var ErrRecord = errors.New("Use a short record name and a JSON object up to 4 MiB.")

type Record struct {
	Kind      string          `json:"kind"`
	Key       string          `json:"key"`
	Revision  int64           `json:"revision"`
	Data      json.RawMessage `json:"data"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

func GetSettings(ctx context.Context, db *sql.DB, actor string) (Record, error) {
	tx, wid, err := owner(ctx, db, actor, false)
	if err != nil {
		return Record{}, err
	}
	defer tx.Rollback()
	var r Record
	err = tx.QueryRowContext(ctx, `SELECT settings,settings_revision,settings_at FROM seo_workspaces WHERE id=$1 AND settings IS NOT NULL`, wid).Scan(&r.Data, &r.Revision, &r.UpdatedAt)
	return r, err
}

func PutSettings(ctx context.Context, db *sql.DB, actor string, data json.RawMessage, revision int64) (Record, error) {
	tx, wid, err := owner(ctx, db, actor, true)
	if err != nil {
		return Record{}, err
	}
	defer tx.Rollback()
	var r Record
	err = tx.QueryRowContext(ctx, `UPDATE seo_workspaces SET settings=$2,settings_revision=settings_revision+1,settings_at=now()
 WHERE id=$1 AND settings_revision=$3 RETURNING settings,settings_revision,settings_at`, wid, string(data), revision).Scan(&r.Data, &r.Revision, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrConflict
	}
	if err != nil {
		return Record{}, err
	}
	return r, tx.Commit()
}

func Get(ctx context.Context, tx *sql.Tx, p Project, kind, key string) (Record, error) {
	r := Record{Kind: kind, Key: key}
	err := tx.QueryRowContext(ctx, `SELECT revision,COALESCE(data,'null'::jsonb),updated_at FROM seo_records WHERE workspace_id=$1 AND project_id=$2 AND kind=$3 AND key=$4 ORDER BY revision DESC LIMIT 1`, p.WorkspaceID, p.ID, kind, key).Scan(&r.Revision, &r.Data, &r.UpdatedAt)
	if err == nil && string(r.Data) == "null" {
		return r, sql.ErrNoRows
	}
	return r, err
}
func ListRecords(ctx context.Context, tx *sql.Tx, p Project) ([]Record, error) {
	return records(ctx, tx, p, false)
}
func History(ctx context.Context, tx *sql.Tx, p Project) ([]Record, error) {
	return records(ctx, tx, p, true)
}
func records(ctx context.Context, tx *sql.Tx, p Project, history bool) ([]Record, error) {
	q := `SELECT kind,key,revision,COALESCE(data,'null'::jsonb),updated_at FROM seo_records WHERE workspace_id=$1 AND project_id=$2 ORDER BY kind,key,revision`
	if !history {
		q = `SELECT * FROM (SELECT DISTINCT ON(kind,key) kind,key,revision,data,updated_at FROM seo_records WHERE workspace_id=$1 AND project_id=$2 ORDER BY kind,key,revision DESC) latest WHERE data IS NOT NULL ORDER BY updated_at DESC,kind,key`
	}
	rows, err := tx.QueryContext(ctx, q, p.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		var r Record
		if err = rows.Scan(&r.Kind, &r.Key, &r.Revision, &r.Data, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func Put(ctx context.Context, tx *sql.Tx, p Project, r Record) (Record, error) {
	r.Data = bytes.TrimSpace(r.Data)
	if len(r.Data) == 0 || len(r.Data) > 4<<20 || r.Data[0] != '{' || !json.Valid(r.Data) {
		return Record{}, ErrRecord
	}
	return appendRecord(ctx, tx, p, r, "save")
}
func Remove(ctx context.Context, tx *sql.Tx, p Project, r Record) (Record, error) {
	r.Data = nil
	return appendRecord(ctx, tx, p, r, "remove")
}

// Begin serializes writers on the owning project. Tombstones retain the
// revision counter across removal and recreation of the same key.
func appendRecord(ctx context.Context, tx *sql.Tx, p Project, r Record, action string) (Record, error) {
	if !keyPattern.MatchString(r.Kind) || !keyPattern.MatchString(r.Key) {
		return Record{}, ErrRecord
	}
	prev, err := Get(ctx, tx, p, r.Kind, r.Key)
	if err != nil && (!errors.Is(err, sql.ErrNoRows) || action == "remove") {
		return Record{}, err
	}
	if r.Revision != prev.Revision && !(errors.Is(err, sql.ErrNoRows) && r.Revision == 0) {
		return Record{}, ErrConflict
	}
	r.Revision = prev.Revision + 1
	var data any
	if r.Data != nil {
		data = string(r.Data)
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO seo_records(workspace_id,project_id,kind,key,revision,data) VALUES($1,$2,$3,$4,$5,$6) RETURNING updated_at`, p.WorkspaceID, p.ID, r.Kind, r.Key, r.Revision, data).Scan(&r.UpdatedAt)
	if err != nil {
		return Record{}, err
	}
	return r, activity(ctx, tx, p, action, r.Kind, r.Key, r.Revision)
}

type Event struct {
	Action    string    `json:"action"`
	Kind      string    `json:"kind"`
	Key       string    `json:"key"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
}

func activity(ctx context.Context, tx *sql.Tx, p Project, action, kind, key string, rev int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO seo_activity(workspace_id,project_id,action,kind,key,revision) VALUES($1,$2,$3,$4,$5,$6)`, p.WorkspaceID, p.ID, action, kind, key, rev)
	return err
}
func Events(ctx context.Context, tx *sql.Tx, p Project, export bool) ([]Event, error) {
	q := `SELECT action,kind,key,revision,created_at FROM seo_activity WHERE workspace_id=$1 AND project_id=$2 ORDER BY sequence DESC`
	if export {
		if err := activity(ctx, tx, p, "export", "project", p.ID, p.Revision); err != nil {
			return nil, err
		}
	} else {
		q += " LIMIT 100"
	}
	rows, err := tx.QueryContext(ctx, q, p.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var v Event
		if err = rows.Scan(&v.Action, &v.Kind, &v.Key, &v.Revision, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ExecutionHistory exports reviewed work and its local receipts, excluding
// authentication and request deduplication keys. External artifacts remain
// with the services that own them.
func ExecutionHistory(ctx context.Context, tx *sql.Tx, p Project) ([]json.RawMessage, error) {
	rows, err := tx.QueryContext(ctx, `SELECT jsonb_build_object('review',r.brief,'batch',b.receipt)
 FROM seo_reviews r LEFT JOIN seo_batches b
 ON (b.workspace_id,b.project_id,b.actor,b.review_id)=(r.workspace_id,r.project_id,r.actor,r.id)
 WHERE r.workspace_id=$1 AND r.project_id=$2 ORDER BY r.expires_at,r.id`, p.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := []json.RawMessage{}
	for rows.Next() {
		var entry json.RawMessage
		if err = rows.Scan(&entry); err != nil {
			return nil, err
		}
		history = append(history, entry)
	}
	return history, rows.Err()
}
