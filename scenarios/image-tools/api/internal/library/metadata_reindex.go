package library

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const photoMetadataParserVersion = "github.com/bep/imagemeta@v1.2.1"
const metadataReindexLease = 5 * time.Minute

type MetadataReindexRun struct {
	ID               string     `json:"id"`
	LibraryID        string     `json:"library_id"`
	Policy           string     `json:"policy"`
	Timezone         string     `json:"timezone"`
	ExtractorVersion string     `json:"extractor_version"`
	ParserVersion    string     `json:"parser_version"`
	Status           string     `json:"status"`
	Total            int        `json:"total_count"`
	Pending          int        `json:"pending_count"`
	Processing       int        `json:"processing_count"`
	Complete         int        `json:"complete_count"`
	Failed           int        `json:"failed_count"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
}

type MetadataReindexItem struct {
	AssetID     string    `json:"asset_id"`
	State       string    `json:"state"`
	FailureCode string    `json:"failure_code,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// MetadataReindexClaim is server-only. Blob references never leave this package's
// worker boundary or appear in an API response.
type MetadataReindexClaim struct {
	MetadataReindexItem
	RunID          string
	LibraryID      string
	OwnerKey       string
	Policy         string
	Timezone       string
	ExpectedSHA256 string
	BlobRef        string
	LeaseToken     string
}

func (r *SQLRepository) CreateMetadataReindex(ctx context.Context, owner, libraryID, policy string) (MetadataReindexRun, error) {
	if (policy != "basic" && policy != "descriptive") || strings.TrimSpace(owner) == "" {
		return MetadataReindexRun{}, ErrInvalid
	}
	tx, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return MetadataReindexRun{}, fmt.Errorf("metadata reindex requires transactional database")
	}
	t, err := tx.BeginTx(ctx, nil)
	if err != nil {
		return MetadataReindexRun{}, err
	}
	defer t.Rollback()
	var owned int
	if err = t.QueryRowContext(ctx, `SELECT 1 FROM photo_library WHERE id=? AND owner_key=?`, libraryID, owner).Scan(&owned); err != nil {
		if err == sql.ErrNoRows {
			return MetadataReindexRun{}, ErrNotFound
		}
		return MetadataReindexRun{}, err
	}
	var timezone string
	if err = t.QueryRowContext(ctx, `SELECT timezone FROM photo_library WHERE id=? AND owner_key=?`, libraryID, owner).Scan(&timezone); err != nil {
		return MetadataReindexRun{}, err
	}
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	id := uuid.NewString()
	if _, err = t.ExecContext(ctx, `INSERT INTO photo_metadata_reindex_run(id,library_id,policy,timezone,extractor_version,parser_version,status,total_count,created_at,updated_at) VALUES(?,?,?,?,?,?,'pending',0,?,?)`, id, libraryID, policy, timezone, photoMetadataExtractorVersion, photoMetadataParserVersion, stamp, stamp); err != nil {
		return MetadataReindexRun{}, err
	}
	res, err := t.ExecContext(ctx, `INSERT INTO photo_metadata_reindex_item(run_id,library_id,asset_id,expected_sha256,state,created_at,updated_at)
SELECT ?,a.library_id,a.id,a.sha256,'pending',?,? FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.library_id=? AND l.owner_key=? ORDER BY a.id`, id, stamp, stamp, libraryID, owner)
	if err != nil {
		return MetadataReindexRun{}, err
	}
	count, _ := res.RowsAffected()
	status := "pending"
	var completed any
	if count == 0 {
		status = "completed"
		completed = stamp
	}
	if _, err = t.ExecContext(ctx, `UPDATE photo_metadata_reindex_run SET total_count=?,status=?,updated_at=?,completed_at=? WHERE id=?`, count, status, stamp, completed, id); err != nil {
		return MetadataReindexRun{}, err
	}
	if err = recordLibraryAudit(ctx, t, libraryID, "metadata_reindex_started", id, "", int(count), policy); err != nil {
		return MetadataReindexRun{}, err
	}
	if count == 0 {
		if err = recordLibraryAudit(ctx, t, libraryID, "metadata_reindex_terminal", id, "", 0, "completed"); err != nil {
			return MetadataReindexRun{}, err
		}
	}
	if err = t.Commit(); err != nil {
		return MetadataReindexRun{}, err
	}
	return r.GetMetadataReindex(ctx, owner, libraryID, id)
}

type metadataRunCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	Resource  string `json:"resource"`
	CreatedAt string `json:"created_at"`
	ID        string `json:"id"`
}

func parseMetadataCursor(cursor, libraryID string) (metadataRunCursor, error) {
	if cursor == "" {
		return metadataRunCursor{}, nil
	}
	b, e := base64.RawURLEncoding.DecodeString(cursor)
	if e != nil || len(b) > 2048 {
		return metadataRunCursor{}, ErrInvalidCursor
	}
	var c metadataRunCursor
	if json.Unmarshal(b, &c) != nil || c.Version != 1 || c.LibraryID != libraryID || c.Resource != "runs" || c.ID == "" || c.CreatedAt == "" {
		return metadataRunCursor{}, ErrInvalidCursor
	}
	if _, err := time.Parse(timestampFormat, c.CreatedAt); err != nil {
		return metadataRunCursor{}, ErrInvalidCursor
	}
	return c, nil
}
func nextMetadataCursor(libraryID string, run MetadataReindexRun) string {
	b, _ := json.Marshal(metadataRunCursor{Version: 1, LibraryID: libraryID, Resource: "runs", CreatedAt: run.CreatedAt.Format(timestampFormat), ID: run.ID})
	return base64.RawURLEncoding.EncodeToString(b)
}

type metadataItemCursor struct {
	Version   int    `json:"version"`
	LibraryID string `json:"library_id"`
	RunID     string `json:"run_id"`
	Resource  string `json:"resource"`
	State     string `json:"state,omitempty"`
	AssetID   string `json:"asset_id"`
}

func parseMetadataItemCursor(cursor, libraryID, runID, resource, state string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	b, e := base64.RawURLEncoding.DecodeString(cursor)
	if e != nil || len(b) > 2048 {
		return "", ErrInvalidCursor
	}
	var c metadataItemCursor
	if json.Unmarshal(b, &c) != nil || c.Version != 1 || c.LibraryID != libraryID || c.RunID != runID || c.Resource != resource || c.State != state || c.AssetID == "" {
		return "", ErrInvalidCursor
	}
	return c.AssetID, nil
}
func nextMetadataItemCursor(libraryID, runID, assetID, resource, state string) string {
	b, _ := json.Marshal(metadataItemCursor{Version: 1, LibraryID: libraryID, RunID: runID, Resource: resource, State: state, AssetID: assetID})
	return base64.RawURLEncoding.EncodeToString(b)
}
func scanMetadataRun(row interface{ Scan(...any) error }) (MetadataReindexRun, error) {
	var v MetadataReindexRun
	var created, updated string
	var completed sql.NullString
	err := row.Scan(&v.ID, &v.LibraryID, &v.Policy, &v.Timezone, &v.ExtractorVersion, &v.ParserVersion, &v.Status, &v.Total, &v.Pending, &v.Processing, &v.Complete, &v.Failed, &created, &updated, &completed)
	if err != nil {
		return v, err
	}
	v.CreatedAt, _ = time.Parse(timestampFormat, created)
	v.UpdatedAt, _ = time.Parse(timestampFormat, updated)
	if completed.Valid {
		t, e := time.Parse(timestampFormat, completed.String)
		if e == nil {
			v.CompletedAt = &t
		}
	}
	return v, nil
}

const metadataRunSelect = `SELECT r.id,r.library_id,r.policy,r.timezone,r.extractor_version,r.parser_version,r.status,r.total_count,
(SELECT count(*) FROM photo_metadata_reindex_item i WHERE i.run_id=r.id AND i.state='pending'),
(SELECT count(*) FROM photo_metadata_reindex_item i WHERE i.run_id=r.id AND i.state='processing'),
(SELECT count(*) FROM photo_metadata_reindex_item i WHERE i.run_id=r.id AND i.state='complete'),
(SELECT count(*) FROM photo_metadata_reindex_item i WHERE i.run_id=r.id AND i.state='failed'),r.created_at,r.updated_at,r.completed_at
FROM photo_metadata_reindex_run r JOIN photo_library l ON l.id=r.library_id WHERE l.owner_key=? AND r.library_id=?`

func (r *SQLRepository) GetMetadataReindex(ctx context.Context, owner, libraryID, id string) (MetadataReindexRun, error) {
	v, e := scanMetadataRun(r.db.QueryRowContext(ctx, metadataRunSelect+` AND r.id=?`, owner, libraryID, id))
	if e == sql.ErrNoRows {
		return v, ErrNotFound
	}
	return v, e
}
func (r *SQLRepository) ListMetadataReindexes(ctx context.Context, owner, libraryID string, limit int, cursor string) ([]MetadataReindexRun, string, error) {
	if limit < 1 || limit > 200 {
		return nil, "", ErrInvalid
	}
	after, e := parseMetadataCursor(cursor, libraryID)
	if e != nil {
		return nil, "", e
	}
	query := metadataRunSelect + ` ORDER BY r.created_at DESC,r.id DESC LIMIT ?`
	args := []any{owner, libraryID, limit + 1}
	if after.ID != "" {
		query = metadataRunSelect + ` AND (r.created_at<? OR (r.created_at=? AND r.id<?)) ORDER BY r.created_at DESC,r.id DESC LIMIT ?`
		args = []any{owner, libraryID, after.CreatedAt, after.CreatedAt, after.ID, limit + 1}
	}
	rows, e := r.db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	out := []MetadataReindexRun{}
	for rows.Next() {
		v, e := scanMetadataRun(rows)
		if e != nil {
			return nil, "", e
		}
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		return nil, "", e
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = nextMetadataCursor(libraryID, out[len(out)-1])
	}
	return out, next, nil
}
func (r *SQLRepository) ListMetadataReindexItems(ctx context.Context, owner, libraryID, runID string, limit int, cursor, state string) ([]MetadataReindexItem, string, error) {
	if limit < 1 || limit > 200 {
		return nil, "", ErrInvalid
	}
	if state != "" && state != "pending" && state != "processing" && state != "complete" && state != "failed" {
		return nil, "", ErrInvalid
	}
	after, e := parseMetadataItemCursor(cursor, libraryID, runID, "items", state)
	if e != nil {
		return nil, "", e
	}
	var owns int
	if e = r.db.QueryRowContext(ctx, `SELECT 1 FROM photo_metadata_reindex_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&owns); e == sql.ErrNoRows {
		return nil, "", ErrNotFound
	} else if e != nil {
		return nil, "", e
	}
	query := `SELECT asset_id,state,failure_code,updated_at FROM photo_metadata_reindex_item WHERE run_id=? AND asset_id>?`
	args := []any{runID, after}
	if state != "" {
		query += ` AND state=?`
		args = append(args, state)
	}
	query += ` ORDER BY asset_id LIMIT ?`
	args = append(args, limit+1)
	rows, e := r.db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, "", e
	}
	defer rows.Close()
	out := []MetadataReindexItem{}
	for rows.Next() {
		var v MetadataReindexItem
		var stamp string
		if e = rows.Scan(&v.AssetID, &v.State, &v.FailureCode, &stamp); e != nil {
			return nil, "", e
		}
		v.UpdatedAt, _ = time.Parse(timestampFormat, stamp)
		out = append(out, v)
	}
	if e = rows.Err(); e != nil {
		return nil, "", e
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = nextMetadataItemCursor(libraryID, runID, out[len(out)-1].AssetID, "items", state)
	}
	return out, next, nil
}

func (r *SQLRepository) ClaimMetadataReindexPage(ctx context.Context, owner, libraryID, runID string, limit int, cursor string) ([]MetadataReindexClaim, string, error) {
	if limit < 1 || limit > 200 {
		return nil, "", ErrInvalid
	}
	after, e := parseMetadataItemCursor(cursor, libraryID, runID, "process", "")
	if e != nil {
		return nil, "", e
	}
	txer, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return nil, "", fmt.Errorf("metadata reindex requires transaction")
	}
	tx, e := txer.BeginTx(ctx, nil)
	if e != nil {
		return nil, "", e
	}
	defer tx.Rollback()
	var status string
	if e = tx.QueryRowContext(ctx, `SELECT r.status FROM photo_metadata_reindex_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&status); e == sql.ErrNoRows {
		return nil, "", ErrNotFound
	} else if e != nil {
		return nil, "", e
	}
	if status == "cancelled" || status == "completed" || status == "completed_with_failures" {
		return []MetadataReindexClaim{}, "", nil
	}
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	token := uuid.NewString()
	expiry := now.Add(metadataReindexLease).Format(timestampFormat)
	rows, e := tx.QueryContext(ctx, `SELECT i.asset_id,i.expected_sha256,COALESCE(a.blob_ref,''),i.state,i.failure_code,i.updated_at FROM photo_metadata_reindex_item i LEFT JOIN photo_asset a ON a.id=i.asset_id AND a.library_id=i.library_id JOIN photo_library l ON l.id=i.library_id WHERE i.run_id=? AND i.asset_id>? AND l.owner_key=? AND (i.state='pending' OR (i.state='processing' AND i.lease_expires_at<?)) ORDER BY i.asset_id LIMIT ?`, runID, after, owner, stamp, limit+1)
	if e != nil {
		return nil, "", e
	}
	items := []MetadataReindexClaim{}
	for rows.Next() {
		var v MetadataReindexClaim
		var updated string
		if e = rows.Scan(&v.AssetID, &v.ExpectedSHA256, &v.BlobRef, &v.State, &v.FailureCode, &updated); e != nil {
			rows.Close()
			return nil, "", e
		}
		v.RunID = runID
		v.LibraryID = libraryID
		v.LeaseToken = token
		v.UpdatedAt, _ = time.Parse(timestampFormat, updated)
		items = append(items, v)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, "", e
	}
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	var policy, timezone string
	if e = tx.QueryRowContext(ctx, `SELECT policy,timezone FROM photo_metadata_reindex_run WHERE id=?`, runID).Scan(&policy, &timezone); e != nil {
		return nil, "", e
	}
	for i := range items {
		items[i].Policy = policy
		items[i].Timezone = timezone
		items[i].OwnerKey = owner
		_, e = tx.ExecContext(ctx, `UPDATE photo_metadata_reindex_item SET state='processing',failure_code='',lease_token=?,lease_expires_at=?,updated_at=? WHERE run_id=? AND asset_id=?`, token, expiry, stamp, runID, items[i].AssetID)
		if e != nil {
			return nil, "", e
		}
	}
	if len(items) > 0 {
		_, _ = tx.ExecContext(ctx, `UPDATE photo_metadata_reindex_run SET status='running',updated_at=? WHERE id=?`, stamp, runID)
	}
	if e = tx.Commit(); e != nil {
		return nil, "", e
	}
	next := ""
	if hasMore && len(items) > 0 {
		next = nextMetadataItemCursor(libraryID, runID, items[len(items)-1].AssetID, "process", "")
	}
	return items, next, nil
}

func (r *SQLRepository) FinishMetadataReindexItem(ctx context.Context, w MetadataReindexClaim, success bool, extractedJSON, failureCode string) error {
	state := "failed"
	if success {
		state = "complete"
	}
	if len(failureCode) > 64 {
		failureCode = failureCode[:64]
	}
	txer, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return fmt.Errorf("metadata reindex requires transaction")
	}
	tx, e := txer.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	stamp := now.Format(timestampFormat)
	var currentState, leaseToken, leaseExpiry, runStatus string
	e = tx.QueryRowContext(ctx, `SELECT i.state,i.lease_token,i.lease_expires_at,r.status FROM photo_metadata_reindex_item i JOIN photo_metadata_reindex_run r ON r.id=i.run_id AND r.library_id=i.library_id JOIN photo_library l ON l.id=r.library_id WHERE i.run_id=? AND i.library_id=? AND i.asset_id=? AND l.owner_key=?`, w.RunID, w.LibraryID, w.AssetID, w.OwnerKey).Scan(&currentState, &leaseToken, &leaseExpiry, &runStatus)
	if e == sql.ErrNoRows {
		return ErrNotFound
	}
	if e != nil {
		return e
	}
	expiry, parseErr := time.Parse(timestampFormat, leaseExpiry)
	if currentState != "processing" || leaseToken != w.LeaseToken || parseErr != nil || !now.Before(expiry) || runStatus == "cancelled" {
		return ErrLeaseConflict
	}
	if success {
		var current string
		e = tx.QueryRowContext(ctx, `SELECT a.metadata_json FROM photo_asset a JOIN photo_library l ON l.id=a.library_id WHERE a.id=? AND a.library_id=? AND l.owner_key=? AND a.sha256=?`, w.AssetID, w.LibraryID, w.OwnerKey, w.ExpectedSHA256).Scan(&current)
		if e == sql.ErrNoRows {
			success = false
			state = "failed"
			failureCode = "asset_changed"
		} else if e != nil {
			return e
		} else {
			merged, changed := mergeBasicPhotoMetadata(current, extractedJSON)
			if changed {
				if _, e = tx.ExecContext(ctx, `UPDATE photo_asset SET metadata_json=? WHERE id=? AND library_id=? AND sha256=?`, merged, w.AssetID, w.LibraryID, w.ExpectedSHA256); e != nil {
					return e
				}
			}
		}
	}
	if _, e = tx.ExecContext(ctx, `UPDATE photo_metadata_reindex_item SET state=?,failure_code=?,lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND library_id=? AND asset_id=?`, state, failureCode, stamp, w.RunID, w.LibraryID, w.AssetID); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE photo_metadata_reindex_run SET status=CASE WHEN status='cancelled' THEN 'cancelled' WHEN EXISTS(SELECT 1 FROM photo_metadata_reindex_item WHERE run_id=? AND state IN ('pending','processing')) THEN 'running' WHEN EXISTS(SELECT 1 FROM photo_metadata_reindex_item WHERE run_id=? AND state='failed') THEN 'completed_with_failures' ELSE 'completed' END,updated_at=?,completed_at=CASE WHEN EXISTS(SELECT 1 FROM photo_metadata_reindex_item WHERE run_id=? AND state IN ('pending','processing')) THEN NULL ELSE ? END WHERE id=?`, w.RunID, w.RunID, stamp, w.RunID, stamp, w.RunID); e != nil {
		return e
	}
	var terminal string
	if e = tx.QueryRowContext(ctx, `SELECT status FROM photo_metadata_reindex_run WHERE id=?`, w.RunID).Scan(&terminal); e != nil {
		return e
	}
	if terminal == "completed" || terminal == "completed_with_failures" {
		if e = recordLibraryAudit(ctx, tx, w.LibraryID, "metadata_reindex_terminal", w.RunID, "", 0, terminal); e != nil {
			return e
		}
	}
	return tx.Commit()
}

func (r *SQLRepository) RetryMetadataReindexFailures(ctx context.Context, owner, libraryID, runID string) error {
	txer, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return fmt.Errorf("metadata reindex requires transaction")
	}
	tx, e := txer.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var status string
	e = tx.QueryRowContext(ctx, `SELECT r.status FROM photo_metadata_reindex_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&status)
	if e == sql.ErrNoRows {
		return ErrNotFound
	}
	if e != nil {
		return e
	}
	if status == "cancelled" {
		return ErrInvalid
	}
	now := time.Now().UTC().Format(timestampFormat)
	res, e := tx.ExecContext(ctx, `UPDATE photo_metadata_reindex_item SET state='pending',failure_code='',lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND library_id=? AND state='failed'`, now, runID, libraryID)
	if e != nil {
		return e
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		if _, e = tx.ExecContext(ctx, `UPDATE photo_metadata_reindex_run SET status='pending',completed_at=NULL,updated_at=? WHERE id=? AND library_id=?`, now, runID, libraryID); e != nil {
			return e
		}
		if e = recordLibraryAudit(ctx, tx, libraryID, "metadata_reindex_retry", runID, "", int(n), "failed_items"); e != nil {
			return e
		}
	}
	return tx.Commit()
}

func (r *SQLRepository) CancelMetadataReindex(ctx context.Context, owner, libraryID, runID string) error {
	txer, ok := r.db.(interface {
		BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	})
	if !ok {
		return fmt.Errorf("metadata reindex requires transaction")
	}
	tx, e := txer.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var status string
	e = tx.QueryRowContext(ctx, `SELECT r.status FROM photo_metadata_reindex_run r JOIN photo_library l ON l.id=r.library_id WHERE r.id=? AND r.library_id=? AND l.owner_key=?`, runID, libraryID, owner).Scan(&status)
	if e == sql.ErrNoRows {
		return ErrNotFound
	}
	if e != nil {
		return e
	}
	if status == "cancelled" {
		return tx.Commit()
	}
	if status == "completed" || status == "completed_with_failures" {
		return tx.Commit()
	}
	now := time.Now().UTC().Format(timestampFormat)
	if _, e = tx.ExecContext(ctx, `UPDATE photo_metadata_reindex_item SET state='pending',lease_token='',lease_expires_at='',updated_at=? WHERE run_id=? AND library_id=? AND state='processing'`, now, runID, libraryID); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE photo_metadata_reindex_run SET status='cancelled',updated_at=?,completed_at=? WHERE id=? AND library_id=?`, now, now, runID, libraryID); e != nil {
		return e
	}
	if e = recordLibraryAudit(ctx, tx, libraryID, "metadata_reindex_cancelled", runID, "", 0, "cancelled"); e != nil {
		return e
	}
	return tx.Commit()
}
