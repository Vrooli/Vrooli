package releasedesk

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"git-control-tower/internal/dbschema"
)

var (
	ErrNotFound = errors.New("release desk not found")
	ErrConflict = errors.New("release desk changed; reload and try again")
)

// Store persists snapshots, desk documents and the per-fingerprint area
// summary cache next to the advisory job table in GCT's database.
type Store struct{ db dbschema.DB }

func NewStore(ctx context.Context, db dbschema.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("release desk database is required")
	}
	s := &Store{db: db}
	return s, s.ensureSchema(ctx)
}

const schema = `
CREATE TABLE IF NOT EXISTS gct_release_snapshots (
	id TEXT PRIMARY KEY,
	repository_id TEXT NOT NULL,
	base_commit TEXT NOT NULL,
	head_commit TEXT NOT NULL,
	format INTEGER NOT NULL,
	payload BLOB NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_gct_release_snapshots_repo ON gct_release_snapshots(repository_id, created_at);
CREATE TABLE IF NOT EXISTS gct_release_desks (
	id TEXT PRIMARY KEY,
	repository_id TEXT NOT NULL,
	base_ref TEXT NOT NULL,
	head_ref TEXT NOT NULL,
	revision INTEGER NOT NULL,
	active INTEGER NOT NULL DEFAULT 0,
	document TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(repository_id, base_ref, head_ref)
);
CREATE INDEX IF NOT EXISTS idx_gct_release_desks_active ON gct_release_desks(active);
CREATE TABLE IF NOT EXISTS gct_release_area_summaries (
	repository_id TEXT NOT NULL,
	area_key TEXT NOT NULL,
	fingerprint TEXT NOT NULL,
	tier TEXT NOT NULL,
	prompt_version TEXT NOT NULL,
	job_id TEXT NOT NULL,
	result_json TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY(repository_id, area_key, fingerprint, tier, prompt_version)
);
CREATE INDEX IF NOT EXISTS idx_gct_release_area_summaries_area ON gct_release_area_summaries(repository_id, area_key, created_at);
`

func (s *Store) ensureSchema(ctx context.Context) error {
	for _, statement := range strings.Split(schema, ";") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("release desk schema: %w", err)
		}
	}
	return nil
}

// SnapshotID is deterministic: the same pins and format share one snapshot.
func SnapshotID(repo, base, head string) string {
	return fmt.Sprintf("snap-%d-%s", SnapshotFormat, shortDigest(repo+"\x00"+base+"\x00"+head))
}

func (s *Store) PutSnapshot(ctx context.Context, id string, snap *Snapshot) error {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(snap); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO gct_release_snapshots (id,repository_id,base_commit,head_commit,format,payload,created_at) VALUES (?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
		id, snap.RepositoryID, snap.Base.Commit, snap.Head.Commit, snap.Format, buf.Bytes(), snap.BuiltAt.Format(time.RFC3339Nano))
	return err
}

func (s *Store) GetSnapshot(ctx context.Context, id string) (*Snapshot, error) {
	var payload []byte
	err := s.db.QueryRowContext(ctx, `SELECT payload FROM gct_release_snapshots WHERE id=? AND format=?`, id, SnapshotFormat).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	zr, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var snap Snapshot
	if err := json.NewDecoder(io.LimitReader(zr, 1<<30)).Decode(&snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

// PruneSnapshots keeps the snapshots desks still point at plus the newest few.
func (s *Store) PruneSnapshots(ctx context.Context, repo string, keep int) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM gct_release_snapshots WHERE repository_id=? AND id NOT IN (SELECT json_extract(document,'$.snapshot_id') FROM gct_release_desks WHERE repository_id=?) AND id NOT IN (SELECT id FROM gct_release_snapshots WHERE repository_id=? ORDER BY created_at DESC LIMIT ?)`, repo, repo, repo, keep)
	return err
}

func (s *Store) CreateDesk(ctx context.Context, d *Desk) (*Desk, bool, error) {
	doc, err := json.Marshal(d)
	if err != nil {
		return nil, false, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO gct_release_desks (id,repository_id,base_ref,head_ref,revision,active,document,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?) ON CONFLICT(repository_id,base_ref,head_ref) DO NOTHING`,
		d.ID, d.RepositoryID, d.BaseRef, d.HeadRef, d.Revision, boolInt(d.active()), string(doc), d.OpenedAt.Format(time.RFC3339Nano), d.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return nil, false, err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return d, true, nil
	}
	existing, err := s.FindDesk(ctx, d.RepositoryID, d.BaseRef, d.HeadRef)
	return existing, false, err
}

func (s *Store) FindDesk(ctx context.Context, repo, base, head string) (*Desk, error) {
	return s.queryDesk(ctx, `WHERE repository_id=? AND base_ref=? AND head_ref=?`, repo, base, head)
}

func (s *Store) GetDesk(ctx context.Context, repo, id string) (*Desk, error) {
	return s.queryDesk(ctx, `WHERE repository_id=? AND id=?`, repo, id)
}

func (s *Store) queryDesk(ctx context.Context, where string, args ...any) (*Desk, error) {
	var doc string
	err := s.db.QueryRowContext(ctx, `SELECT document FROM gct_release_desks `+where, args...).Scan(&doc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var d Desk
	if err := json.Unmarshal([]byte(doc), &d); err != nil {
		return nil, fmt.Errorf("decode release desk: %w", err)
	}
	return &d, nil
}

func (s *Store) ListDesks(ctx context.Context, repo string) ([]*Desk, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT document FROM gct_release_desks WHERE repository_id=? ORDER BY updated_at DESC LIMIT 20`, repo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Desk
	for rows.Next() {
		var doc string
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		var d Desk
		if err := json.Unmarshal([]byte(doc), &d); err == nil {
			out = append(out, &d)
		}
	}
	return out, rows.Err()
}

// ActiveDesks lists desks with AI work in flight, for background settling.
func (s *Store) ActiveDesks(ctx context.Context, limit int) ([]*Desk, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT document FROM gct_release_desks WHERE active=1 ORDER BY updated_at ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Desk
	for rows.Next() {
		var doc string
		if err := rows.Scan(&doc); err != nil {
			return nil, err
		}
		var d Desk
		if err := json.Unmarshal([]byte(doc), &d); err == nil {
			out = append(out, &d)
		}
	}
	return out, rows.Err()
}

// SaveDesk writes d if its revision still matches the stored revision, then
// advances the revision.
func (s *Store) SaveDesk(ctx context.Context, d *Desk, now time.Time) error {
	expected := d.Revision
	d.Revision++
	d.UpdatedAt = now
	doc, err := json.Marshal(d)
	if err != nil {
		d.Revision = expected
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE gct_release_desks SET document=?, revision=?, active=?, updated_at=? WHERE id=? AND repository_id=? AND revision=?`,
		string(doc), d.Revision, boolInt(d.active()), now.Format(time.RFC3339Nano), d.ID, d.RepositoryID, expected)
	if err != nil {
		d.Revision = expected
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		d.Revision = expected
		return ErrConflict
	}
	return nil
}

type CachedSummary struct {
	AreaKey     string
	Fingerprint string
	Tier        string
	JobID       string
	Result      AreaSummaryResult
	CreatedAt   time.Time
}

func (s *Store) PutSummary(ctx context.Context, repo, promptVersion string, c CachedSummary) error {
	data, err := json.Marshal(c.Result)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO gct_release_area_summaries (repository_id,area_key,fingerprint,tier,prompt_version,job_id,result_json,created_at) VALUES (?,?,?,?,?,?,?,?) ON CONFLICT(repository_id,area_key,fingerprint,tier,prompt_version) DO UPDATE SET job_id=excluded.job_id, result_json=excluded.result_json, created_at=excluded.created_at`,
		repo, c.AreaKey, c.Fingerprint, c.Tier, promptVersion, c.JobID, string(data), c.CreatedAt.Format(time.RFC3339Nano))
	return err
}

// LatestSummaries returns the newest cached summary per area, preferring one
// whose fingerprint matches the current snapshot. Older fingerprints are
// returned so the desk can show them as stale instead of discarding work.
func (s *Store) LatestSummaries(ctx context.Context, repo string, current map[string]string) (map[string]CachedSummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT area_key,fingerprint,tier,job_id,result_json,created_at FROM gct_release_area_summaries WHERE repository_id=? AND prompt_version=? ORDER BY created_at ASC`, repo, PromptVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]CachedSummary{}
	for rows.Next() {
		var c CachedSummary
		var raw, created string
		if err := rows.Scan(&c.AreaKey, &c.Fingerprint, &c.Tier, &c.JobID, &raw, &created); err != nil {
			return nil, err
		}
		if _, wanted := current[c.AreaKey]; !wanted {
			continue
		}
		if json.Unmarshal([]byte(raw), &c.Result) != nil {
			continue
		}
		c.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		prev, seen := out[c.AreaKey]
		matches := c.Fingerprint == current[c.AreaKey]
		prevMatches := seen && prev.Fingerprint == current[c.AreaKey]
		if !seen || matches || !prevMatches {
			out[c.AreaKey] = c
		}
	}
	return out, rows.Err()
}

func (d *Desk) active() bool {
	if len(d.Run.Superseded) > 0 || d.Run.Areas.State == "running" || d.Run.Areas.State == "cancelling" || d.Run.Themes.State == "running" || d.Run.Draft.State == "running" {
		return true
	}
	for _, run := range d.Run.Sections {
		if run.State == "running" {
			return true
		}
	}
	return false
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
