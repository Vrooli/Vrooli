// Package store is the persistent library model for Video Studio.
//
// It owns works, exact versions, media records, location locators, operator
// reviews, tags, collections and the synced format registry. Bytes are never
// stored in SQLite: locations point at managed storage, external files, Asset
// Studio asset ids, or remote references.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrNotFound = errors.New("not found")
var ErrDifferentCut = errors.New("these bytes belong to a different cut. Register a new version to keep feedback with the original")

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) DB() *sql.DB { return s.db }

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

func NewVersionID(workID string) string { return newID(workID + "-v") }

func locID(mediaID, uri string) string {
	sum := sha1.Sum([]byte(mediaID + "|" + uri))
	return "loc-" + hex.EncodeToString(sum[:8])
}

func (s *Store) Init(ctx context.Context) error {
	stmts := []string{
		`PRAGMA journal_mode = WAL;`,
		`PRAGMA foreign_keys = ON;`,
		`CREATE TABLE IF NOT EXISTS workspace (key TEXT PRIMARY KEY, revision INTEGER NOT NULL, value BLOB NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS review_settings (id INTEGER PRIMARY KEY CHECK(id=1), value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS works (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT '',
			lane TEXT NOT NULL DEFAULT '',
			format_key TEXT NOT NULL DEFAULT '',
			campaign TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			scope TEXT NOT NULL DEFAULT 'project',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS versions (
			id TEXT PRIMARY KEY,
			work_id TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
			version_label TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			origin TEXT NOT NULL DEFAULT '',
			owner TEXT NOT NULL DEFAULT '',
			deliverable_id TEXT NOT NULL DEFAULT '',
			manifest_path TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			duration_seconds REAL NOT NULL DEFAULT 0,
			width INTEGER NOT NULL DEFAULT 0,
			height INTEGER NOT NULL DEFAULT 0,
			fps REAL NOT NULL DEFAULT 0,
			video_codec TEXT NOT NULL DEFAULT '',
			audio_codec TEXT NOT NULL DEFAULT '',
			has_audio INTEGER NOT NULL DEFAULT 0,
			size_bytes INTEGER NOT NULL DEFAULT 0,
			sha256 TEXT NOT NULL DEFAULT '',
			mtime TEXT NOT NULL DEFAULT '',
			aliases_json TEXT NOT NULL DEFAULT '[]',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_versions_work ON versions(work_id);`,
		`CREATE TABLE IF NOT EXISTS concept_baselines (concept_id TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE, version_id TEXT PRIMARY KEY REFERENCES versions(id) ON DELETE CASCADE, sha256 TEXT NOT NULL, manifest_path TEXT NOT NULL, delivered_at TEXT NOT NULL);`,
		`CREATE TABLE IF NOT EXISTS media (
			id TEXT PRIMARY KEY,
			version_id TEXT NOT NULL REFERENCES versions(id) ON DELETE CASCADE,
			role TEXT NOT NULL DEFAULT 'picture',
			mime_type TEXT NOT NULL DEFAULT '',
			container TEXT NOT NULL DEFAULT '',
			duration_seconds REAL NOT NULL DEFAULT 0,
			width INTEGER NOT NULL DEFAULT 0,
			height INTEGER NOT NULL DEFAULT 0,
			fps REAL NOT NULL DEFAULT 0,
			video_codec TEXT NOT NULL DEFAULT '',
			audio_codec TEXT NOT NULL DEFAULT '',
			has_audio INTEGER NOT NULL DEFAULT 0,
			size_bytes INTEGER NOT NULL DEFAULT 0,
			sha256 TEXT NOT NULL DEFAULT '',
			metadata_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_media_version ON media(version_id);`,
		`CREATE TABLE IF NOT EXISTS locations (
			id TEXT PRIMARY KEY,
			media_id TEXT NOT NULL REFERENCES media(id) ON DELETE CASCADE,
			uri TEXT NOT NULL,
			scheme TEXT NOT NULL,
			provider TEXT NOT NULL DEFAULT '',
			storage_scenario TEXT NOT NULL DEFAULT '',
			storage_class TEXT NOT NULL DEFAULT '',
			storage_subpath TEXT NOT NULL DEFAULT '',
			label TEXT NOT NULL DEFAULT '',
			managed INTEGER NOT NULL DEFAULT 0,
			available INTEGER,
			verified_checksum TEXT NOT NULL DEFAULT '',
			verified_size_bytes INTEGER NOT NULL DEFAULT 0,
			verified_at TEXT NOT NULL DEFAULT '',
			rights TEXT NOT NULL DEFAULT '',
			retention TEXT NOT NULL DEFAULT '',
			promotion_status TEXT NOT NULL DEFAULT 'external',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(media_id, uri)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_locations_media ON locations(media_id);`,
		`CREATE INDEX IF NOT EXISTS idx_locations_scheme ON locations(scheme);`,
		`CREATE TABLE IF NOT EXISTS reviews (
			id TEXT PRIMARY KEY,
			version_id TEXT NOT NULL REFERENCES versions(id) ON DELETE CASCADE,
			reviewer TEXT NOT NULL,
			rating REAL,
			scale REAL NOT NULL DEFAULT 10,
			decision TEXT NOT NULL DEFAULT '',
			feedback TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT 'manual',
			reviewed_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_reviews_version ON reviews(version_id);`,
		`CREATE TABLE IF NOT EXISTS tags (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE
		);`,
		`CREATE TABLE IF NOT EXISTS work_tags (
			work_id TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
			tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
			PRIMARY KEY (work_id, tag_id)
		);`,
		`CREATE TABLE IF NOT EXISTS collections (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS collection_items (
			collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
			work_id TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
			added_at TEXT NOT NULL,
			PRIMARY KEY (collection_id, work_id)
		);`,
		`CREATE TABLE IF NOT EXISTS formats (
			key TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			category TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			source_path TEXT NOT NULL DEFAULT '',
			record_json TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS import_runs (
			id TEXT PRIMARY KEY,
			source TEXT NOT NULL DEFAULT '',
			mode TEXT NOT NULL DEFAULT '',
			summary_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS production_snapshots (
			version_id TEXT PRIMARY KEY REFERENCES versions(id) ON DELETE CASCADE,
			work_id TEXT NOT NULL,
			production_id TEXT NOT NULL DEFAULT '',
			snapshot_id TEXT NOT NULL,
			schema_version TEXT NOT NULL,
			snapshot_json TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_snapshots_production ON production_snapshots(production_id);`,
		`CREATE TABLE IF NOT EXISTS quality_findings (
			id TEXT PRIMARY KEY,
			version_id TEXT NOT NULL REFERENCES versions(id) ON DELETE CASCADE,
			work_id TEXT NOT NULL,
			production_id TEXT NOT NULL DEFAULT '',
			facet TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'defect',
			severity TEXT NOT NULL DEFAULT 'medium',
			status TEXT NOT NULL DEFAULT 'open',
			decision TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL,
			statement TEXT NOT NULL,
			root_cause_class TEXT NOT NULL DEFAULT '',
			shared_entity TEXT NOT NULL DEFAULT '',
			snapshot_id TEXT NOT NULL DEFAULT '',
			record_json TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_findings_version ON quality_findings(version_id);`,
		`CREATE INDEX IF NOT EXISTS idx_findings_facet ON quality_findings(facet);`,
		`CREATE INDEX IF NOT EXISTS idx_findings_status ON quality_findings(status);`,
		`CREATE INDEX IF NOT EXISTS idx_findings_severity ON quality_findings(severity);`,
		`CREATE TABLE IF NOT EXISTS quality_flags (
			id TEXT PRIMARY KEY,
			finding_id TEXT NOT NULL REFERENCES quality_findings(id) ON DELETE CASCADE,
			source_version_id TEXT NOT NULL,
			target_kind TEXT NOT NULL,
			target_id TEXT NOT NULL,
			target_version_id TEXT NOT NULL DEFAULT '',
			target_title TEXT NOT NULL DEFAULT '',
			facet TEXT NOT NULL DEFAULT '',
			severity TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'open',
			score REAL NOT NULL DEFAULT 0,
			why TEXT NOT NULL DEFAULT '',
			matched_json TEXT NOT NULL DEFAULT '[]',
			record_json TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(finding_id, target_kind, target_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_flags_finding ON quality_flags(finding_id);`,
		`CREATE INDEX IF NOT EXISTS idx_flags_target ON quality_flags(target_kind, target_id);`,
		`CREATE INDEX IF NOT EXISTS idx_flags_status ON quality_flags(status);`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("init schema: %w", err)
		}
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('works') WHERE name='purpose'").Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		if _, err := s.db.ExecContext(ctx, "ALTER TABLE works ADD COLUMN purpose TEXT NOT NULL DEFAULT 'unclassified' CHECK (purpose IN ('concept','showcase','supporting','unclassified'))"); err != nil {
			return fmt.Errorf("add work purpose: %w", err)
		}
	}
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('versions') WHERE name='models_json'").Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		if _, err := s.db.ExecContext(ctx, "ALTER TABLE versions ADD COLUMN models_json TEXT NOT NULL DEFAULT '{}'"); err != nil {
			return fmt.Errorf("add model attribution: %w", err)
		}
	}
	if err := s.initProductions(ctx); err != nil {
		return err
	}
	return s.initLibraryRefs(ctx)
}

type Work struct {
	Purpose   string    `json:"purpose"`
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Summary   string    `json:"summary"`
	Category  string    `json:"category"`
	Lane      string    `json:"lane"`
	FormatKey string    `json:"format_key"`
	Campaign  string    `json:"campaign"`
	Status    string    `json:"status"`
	Scope     string    `json:"scope"`
	CreatedAt string    `json:"created_at"`
	UpdatedAt string    `json:"updated_at"`
	Tags      []string  `json:"tags"`
	Versions  []Version `json:"versions"`
	WorkCount int       `json:"-"`
}

type Version struct {
	Baseline        *Baseline         `json:"baseline,omitempty"`
	Models          map[string]string `json:"models,omitempty"`
	ID              string            `json:"id"`
	WorkID          string            `json:"work_id"`
	VersionLabel    string            `json:"version_label"`
	Role            string            `json:"role"`
	Kind            string            `json:"kind"`
	Status          string            `json:"status"`
	Origin          string            `json:"origin"`
	Owner           string            `json:"owner"`
	DeliverableID   string            `json:"deliverable_id"`
	ManifestPath    string            `json:"manifest_path"`
	Summary         string            `json:"summary"`
	DurationSeconds float64           `json:"duration_seconds"`
	Width           int               `json:"width"`
	Height          int               `json:"height"`
	FPS             float64           `json:"fps"`
	VideoCodec      string            `json:"video_codec"`
	AudioCodec      string            `json:"audio_codec"`
	HasAudio        bool              `json:"has_audio"`
	SizeBytes       int64             `json:"size_bytes"`
	Sha256          string            `json:"sha256"`
	Mtime           string            `json:"mtime"`
	Aliases         []string          `json:"aliases,omitempty"`
	CreatedAt       string            `json:"created_at"`
	UpdatedAt       string            `json:"updated_at"`
	Reviews         []Review          `json:"reviews,omitempty"`
	Media           []Media           `json:"media,omitempty"`
}

type Media struct {
	ID              string     `json:"id"`
	VersionID       string     `json:"version_id"`
	Role            string     `json:"role"`
	MimeType        string     `json:"mime_type"`
	Container       string     `json:"container"`
	DurationSeconds float64    `json:"duration_seconds"`
	Width           int        `json:"width"`
	Height          int        `json:"height"`
	FPS             float64    `json:"fps"`
	VideoCodec      string     `json:"video_codec"`
	AudioCodec      string     `json:"audio_codec"`
	HasAudio        bool       `json:"has_audio"`
	SizeBytes       int64      `json:"size_bytes"`
	Sha256          string     `json:"sha256"`
	MetadataJSON    string     `json:"metadata_json"`
	CreatedAt       string     `json:"created_at"`
	Locations       []Location `json:"locations"`
}

type Location struct {
	ID                string `json:"id"`
	MediaID           string `json:"media_id"`
	URI               string `json:"uri"`
	Scheme            string `json:"scheme"`
	Provider          string `json:"provider"`
	StorageScenario   string `json:"storage_scenario,omitempty"`
	StorageClass      string `json:"storage_class,omitempty"`
	StorageSubpath    string `json:"storage_subpath,omitempty"`
	Label             string `json:"label"`
	Managed           bool   `json:"managed"`
	Available         *bool  `json:"available"`
	VerifiedChecksum  string `json:"verified_checksum"`
	VerifiedSizeBytes int64  `json:"verified_size_bytes"`
	VerifiedAt        string `json:"verified_at"`
	Rights            string `json:"rights"`
	Retention         string `json:"retention"`
	PromotionStatus   string `json:"promotion_status"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
}

type Review struct {
	CurrentOperatorReview bool     `json:"current_operator_review,omitempty"`
	OperatorScore         *float64 `json:"operator_score,omitempty"`
	ID                    string   `json:"id"`
	VersionID             string   `json:"version_id"`
	Reviewer              string   `json:"reviewer"`
	Rating                *float64 `json:"rating"`
	Scale                 float64  `json:"scale"`
	Decision              string   `json:"decision"`
	Feedback              string   `json:"feedback"`
	Source                string   `json:"source"`
	ReviewedAt            string   `json:"reviewed_at"`
	CreatedAt             string   `json:"created_at"`
}

type FormatRecord struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Status      string `json:"status"`
	ProofStatus string `json:"proof_status,omitempty"`
	ProofCount  int    `json:"proof_count,omitempty"`
	SourcePath  string `json:"source_path"`
	Record      any    `json:"record"`
	UpdatedAt   string `json:"updated_at"`
}

type Collection struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
	WorkIDs     []string `json:"work_ids"`
}

type ListFilter struct {
	Purpose   string
	Scope     string
	Category  string
	Lane      string
	Status    string
	FormatKey string
	Query     string
	Tag       string
	Sort      string
	Limit     int
	Offset    int
}

type Stats struct {
	Works             int            `json:"works"`
	Versions          int            `json:"versions"`
	Media             int            `json:"media"`
	Locations         int            `json:"locations"`
	Reviews           int            `json:"reviews"`
	Formats           int            `json:"formats"`
	ManagedBytes      int64          `json:"managed_bytes"`
	TotalKnownBytes   int64          `json:"total_known_bytes"`
	ByScope           map[string]int `json:"by_scope"`
	ByCategory        map[string]int `json:"by_category"`
	ByLane            map[string]int `json:"by_lane"`
	ByStatus          map[string]int `json:"by_status"`
	ByScheme          map[string]int `json:"by_scheme"`
	ByRetention       map[string]int `json:"by_retention"`
	ManagedLocations  int            `json:"managed_locations"`
	AvailableLocation int            `json:"available_locations"`
	UnavailableLoc    int            `json:"unavailable_locations"`
	RatedVersions     int            `json:"rated_versions"`
	TopRated          []TopRated     `json:"top_rated"`
}

type TopRated struct {
	WorkID     string   `json:"work_id"`
	VersionID  string   `json:"version_id"`
	Title      string   `json:"title"`
	Rating     *float64 `json:"rating"`
	Opinion    string   `json:"decision"`
	Feedback   string   `json:"feedback"`
	ReviewDate string   `json:"review_date"`
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (s *Store) UpsertWork(ctx context.Context, w Work) error {
	return s.UpsertWorkWithDefault(ctx, w, "unclassified")
}

// UpsertWorkWithDefault uses the importer's purpose only on first registration.
// Explicit editorial choices survive subsequent imports.
func (s *Store) UpsertWorkWithDefault(ctx context.Context, w Work, initialPurpose string) error {
	if w.ID == "" {
		return errors.New("work id is required")
	}
	if w.Status == "" {
		w.Status = "active"
	}
	if w.Scope == "" {
		w.Scope = "project"
	}
	ts := now()
	if w.CreatedAt == "" {
		w.CreatedAt = ts
	}
	w.UpdatedAt = ts
	_, err := s.db.ExecContext(ctx, `INSERT INTO works
		(id,title,summary,category,lane,format_key,campaign,status,scope,created_at,updated_at,purpose)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,COALESCE(NULLIF(?,''),?))
		ON CONFLICT(id) DO UPDATE SET
			purpose=CASE WHEN ?='' THEN works.purpose ELSE excluded.purpose END,
 title=CASE WHEN excluded.title<>'' THEN excluded.title ELSE works.title END,
			summary=CASE WHEN excluded.summary<>'' THEN excluded.summary ELSE works.summary END,
			category=CASE WHEN excluded.category<>'' THEN excluded.category ELSE works.category END,
			lane=CASE WHEN excluded.lane<>'' THEN excluded.lane ELSE works.lane END,
			format_key=CASE WHEN excluded.format_key<>'' THEN excluded.format_key ELSE works.format_key END,
			campaign=CASE WHEN excluded.campaign<>'' THEN excluded.campaign ELSE works.campaign END,
			status=CASE WHEN excluded.status<>'' THEN excluded.status ELSE works.status END,
			scope=CASE WHEN excluded.scope<>'' THEN excluded.scope ELSE works.scope END,
			updated_at=excluded.updated_at`,
		w.ID, w.Title, w.Summary, w.Category, w.Lane, w.FormatKey, w.Campaign, w.Status, w.Scope, w.CreatedAt, w.UpdatedAt, w.Purpose, initialPurpose, w.Purpose)
	if err != nil {
		return fmt.Errorf("upsert work: %w", err)
	}
	if w.Tags != nil {
		if err := s.SetTags(ctx, w.ID, w.Tags); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SetTags(ctx context.Context, workID string, tags []string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM work_tags WHERE work_id = ?`, workID); err != nil {
		return fmt.Errorf("clear tags: %w", err)
	}
	seen := map[string]bool{}
	for _, raw := range tags {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if _, err := s.db.ExecContext(ctx, `INSERT INTO tags(name) VALUES (?) ON CONFLICT(name) DO NOTHING`, name); err != nil {
			return fmt.Errorf("upsert tag: %w", err)
		}
		var tagID int64
		if err := s.db.QueryRowContext(ctx, `SELECT id FROM tags WHERE name = ?`, name).Scan(&tagID); err != nil {
			return fmt.Errorf("read tag: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO work_tags(work_id, tag_id) VALUES (?, ?)`, workID, tagID); err != nil {
			return fmt.Errorf("link tag: %w", err)
		}
	}
	return nil
}

func (s *Store) UpsertVersion(ctx context.Context, v Version) error {
	if v.ID == "" {
		return errors.New("version id is required")
	}
	models, _ := json.Marshal(v.Models)
	aliases, _ := json.Marshal(v.Aliases)
	if v.CreatedAt == "" {
		v.CreatedAt = now()
	}
	v.UpdatedAt = now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO versions
		(id,work_id,version_label,role,kind,status,origin,owner,deliverable_id,manifest_path,summary,
		 duration_seconds,width,height,fps,video_codec,audio_codec,has_audio,size_bytes,sha256,mtime,aliases_json,created_at,updated_at,models_json)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			models_json=CASE WHEN excluded.models_json='null' THEN versions.models_json ELSE excluded.models_json END,
 work_id=excluded.work_id, version_label=excluded.version_label, role=excluded.role,
			kind=excluded.kind, status=excluded.status, origin=excluded.origin, owner=excluded.owner,
			deliverable_id=excluded.deliverable_id, manifest_path=excluded.manifest_path, summary=excluded.summary,
			duration_seconds=excluded.duration_seconds, width=excluded.width, height=excluded.height, fps=excluded.fps,
			video_codec=excluded.video_codec, audio_codec=excluded.audio_codec, has_audio=excluded.has_audio,
			size_bytes=excluded.size_bytes, sha256=excluded.sha256, mtime=excluded.mtime,
			aliases_json=excluded.aliases_json, updated_at=excluded.updated_at
		WHERE versions.work_id=excluded.work_id
		  AND (versions.sha256='' OR versions.sha256=excluded.sha256 COLLATE NOCASE)`,
		v.ID, v.WorkID, v.VersionLabel, v.Role, v.Kind, v.Status, v.Origin, v.Owner, v.DeliverableID, v.ManifestPath, v.Summary,
		v.DurationSeconds, v.Width, v.Height, v.FPS, v.VideoCodec, v.AudioCodec, boolInt(v.HasAudio), v.SizeBytes, v.Sha256, v.Mtime,
		string(aliases), v.CreatedAt, v.UpdatedAt, string(models))
	if err != nil {
		return fmt.Errorf("upsert version: %w", err)
	}
	return checkBinding(res)
}

func checkBinding(result sql.Result) error {
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrDifferentCut
	}
	return err
}

func (s *Store) UpsertMedia(ctx context.Context, m Media) error {
	if m.ID == "" {
		return errors.New("media id is required")
	}
	if m.CreatedAt == "" {
		m.CreatedAt = now()
	}
	meta := m.MetadataJSON
	if meta == "" {
		meta = "{}"
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO media
		(id,version_id,role,mime_type,container,duration_seconds,width,height,fps,video_codec,audio_codec,has_audio,size_bytes,sha256,metadata_json,created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			version_id=excluded.version_id, role=excluded.role, mime_type=excluded.mime_type, container=excluded.container,
			duration_seconds=excluded.duration_seconds, width=excluded.width, height=excluded.height, fps=excluded.fps,
			video_codec=excluded.video_codec, audio_codec=excluded.audio_codec, has_audio=excluded.has_audio,
			size_bytes=excluded.size_bytes, sha256=excluded.sha256, metadata_json=excluded.metadata_json
		WHERE media.version_id=excluded.version_id AND media.role=excluded.role
		  AND (media.sha256='' OR media.sha256=excluded.sha256 COLLATE NOCASE)`,
		m.ID, m.VersionID, m.Role, m.MimeType, m.Container, m.DurationSeconds, m.Width, m.Height, m.FPS,
		m.VideoCodec, m.AudioCodec, boolInt(m.HasAudio), m.SizeBytes, m.Sha256, meta, m.CreatedAt)
	if err != nil {
		return fmt.Errorf("upsert media: %w", err)
	}
	return checkBinding(res)
}

type UpsertLocationParams struct {
	MediaID           string
	URI               string
	Scheme            string
	Provider          string
	StorageScenario   string
	StorageClass      string
	StorageSubpath    string
	Label             string
	Managed           bool
	Available         *bool
	VerifiedChecksum  string
	VerifiedSizeBytes int64
	VerifiedAt        string
	Rights            string
	Retention         string
	PromotionStatus   string
	KeepExistingState bool
}

func (s *Store) UpsertLocation(ctx context.Context, p UpsertLocationParams) (Location, error) {
	if p.MediaID == "" || p.URI == "" {
		return Location{}, errors.New("media_id and uri are required")
	}
	if p.VerifiedChecksum != "" {
		if err := s.ApplyVerifiedMediaChecksum(ctx, p.MediaID, p.VerifiedChecksum, p.VerifiedSizeBytes); err != nil {
			return Location{}, err
		}
	}
	ts := now()
	if p.PromotionStatus == "" {
		if p.Managed {
			p.PromotionStatus = "managed"
		} else {
			p.PromotionStatus = "external"
		}
	}
	id := locID(p.MediaID, p.URI)
	var avail any
	if p.Available != nil {
		avail = boolInt(*p.Available)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO locations
		(id,media_id,uri,scheme,provider,storage_scenario,storage_class,storage_subpath,label,managed,available,
		 verified_checksum,verified_size_bytes,verified_at,rights,retention,promotion_status,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			scheme=excluded.scheme, provider=CASE WHEN excluded.provider<>'' THEN excluded.provider ELSE locations.provider END,
			storage_scenario=excluded.storage_scenario, storage_class=excluded.storage_class, storage_subpath=excluded.storage_subpath,
			label=CASE WHEN excluded.label<>'' THEN excluded.label ELSE locations.label END,
			managed=excluded.managed,
			available=CASE WHEN excluded.available IS NOT NULL THEN excluded.available ELSE locations.available END,
			verified_checksum=CASE WHEN excluded.verified_checksum<>'' THEN excluded.verified_checksum ELSE locations.verified_checksum END,
			verified_size_bytes=CASE WHEN excluded.verified_size_bytes>0 THEN excluded.verified_size_bytes ELSE locations.verified_size_bytes END,
			verified_at=CASE WHEN excluded.verified_at<>'' THEN excluded.verified_at ELSE locations.verified_at END,
			rights=CASE WHEN excluded.rights<>'' THEN excluded.rights ELSE locations.rights END,
			retention=CASE WHEN excluded.retention<>'' THEN excluded.retention ELSE locations.retention END,
			promotion_status=excluded.promotion_status,
			updated_at=excluded.updated_at`,
		id, p.MediaID, p.URI, p.Scheme, p.Provider, p.StorageScenario, p.StorageClass, p.StorageSubpath, p.Label,
		boolInt(p.Managed), avail, p.VerifiedChecksum, p.VerifiedSizeBytes, p.VerifiedAt, p.Rights, p.Retention,
		p.PromotionStatus, ts, ts)
	if err != nil {
		return Location{}, fmt.Errorf("upsert location: %w", err)
	}
	return s.GetLocation(ctx, id)
}

func (s *Store) GetLocation(ctx context.Context, id string) (Location, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id,media_id,uri,scheme,provider,storage_scenario,storage_class,storage_subpath,
		label,managed,available,verified_checksum,verified_size_bytes,verified_at,rights,retention,promotion_status,created_at,updated_at
		FROM locations WHERE id = ?`, id)
	loc, err := scanLocation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Location{}, ErrNotFound
	}
	return loc, err
}

func (s *Store) UpdateLocationVerification(ctx context.Context, id string, available bool, checksum string, size int64, verifiedAt string) (Location, error) {
	var mismatch error
	if available && checksum != "" {
		loc, err := s.GetLocation(ctx, id)
		if err != nil {
			return Location{}, err
		}
		if err := s.ApplyVerifiedMediaChecksum(ctx, loc.MediaID, checksum, size); err != nil {
			if !errors.Is(err, ErrDifferentCut) {
				return Location{}, err
			}
			available, mismatch = false, err
		}
	}
	_, err := s.db.ExecContext(ctx, `UPDATE locations SET available=?, verified_checksum=?, verified_size_bytes=?, verified_at=?, updated_at=? WHERE id=?`,
		boolInt(available), checksum, size, verifiedAt, now(), id)
	if err != nil {
		return Location{}, fmt.Errorf("update location verification: %w", err)
	}
	loc, err := s.GetLocation(ctx, id)
	if err != nil {
		return Location{}, err
	}
	return loc, mismatch
}

func (s *Store) SetLocationPromotion(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE locations SET promotion_status=?, updated_at=? WHERE id=?`, status, now(), id)
	return err
}

func (s *Store) DeleteLocation(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM locations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AddReview(ctx context.Context, r Review) (Review, error) {
	if r.VersionID == "" {
		return Review{}, errors.New("version_id is required")
	}
	if r.Reviewer == "" {
		r.Reviewer = "operator"
	}
	if r.Scale <= 0 {
		r.Scale = 10
	}
	if r.Source == "" {
		r.Source = "manual"
	}
	if r.ReviewedAt == "" {
		r.ReviewedAt = now()
	}
	if r.CreatedAt == "" {
		r.CreatedAt = now()
	}
	if r.ID == "" {
		r.ID = newID("rev")
	} else {
		r.ID = "review-" + r.ID
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO reviews
		(id,version_id,reviewer,rating,scale,decision,feedback,source,reviewed_at,created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO NOTHING`,
		r.ID, r.VersionID, r.Reviewer, nullableFloat(r.Rating), r.Scale, r.Decision, r.Feedback, r.Source, r.ReviewedAt, r.CreatedAt)
	if err != nil {
		return Review{}, fmt.Errorf("insert review: %w", err)
	}
	return r, nil
}

// The first verified copy binds a master. Later locations must have the same
// bytes, including when two writers race to register the first copy.
func (s *Store) ApplyVerifiedMediaChecksum(ctx context.Context, mediaID, checksum string, sizeBytes int64) error {
	if checksum == "" || mediaID == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `UPDATE media SET sha256=?, size_bytes=?
		WHERE id=? AND (sha256='' OR sha256=? COLLATE NOCASE)
		RETURNING version_id, role`, checksum, sizeBytes, mediaID, checksum)
	var versionID, role string
	if err := row.Scan(&versionID, &role); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDifferentCut
		}
		return err
	}
	if role == "picture" || role == "video" || role == "master" {
		res, err := tx.ExecContext(ctx, `UPDATE versions SET sha256=?, size_bytes=?
			WHERE id=? AND (sha256='' OR sha256=? COLLATE NOCASE)`, checksum, sizeBytes, versionID, checksum)
		if err != nil {
			return err
		}
		if err := checkBinding(res); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) GetVersion(ctx context.Context, id string) (Version, error) {
	v, err := scanVersion(s.db.QueryRowContext(ctx, versionSelect+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	if err != nil {
		return Version{}, err
	}
	if err := s.hydrateVersion(ctx, &v); err != nil {
		return Version{}, err
	}
	return v, nil
}

const versionSelect = `SELECT id,work_id,version_label,role,kind,status,origin,owner,deliverable_id,manifest_path,summary,
	duration_seconds,width,height,fps,video_codec,audio_codec,has_audio,size_bytes,sha256,mtime,aliases_json,created_at,updated_at,models_json FROM versions`

type scanner interface{ Scan(dest ...any) error }

func scanVersion(sc scanner) (Version, error) {
	var v Version
	var hasAudio int
	var aliases, models string
	err := sc.Scan(&v.ID, &v.WorkID, &v.VersionLabel, &v.Role, &v.Kind, &v.Status, &v.Origin, &v.Owner, &v.DeliverableID,
		&v.ManifestPath, &v.Summary, &v.DurationSeconds, &v.Width, &v.Height, &v.FPS, &v.VideoCodec, &v.AudioCodec,
		&hasAudio, &v.SizeBytes, &v.Sha256, &v.Mtime, &aliases, &v.CreatedAt, &v.UpdatedAt, &models)
	if err != nil {
		return v, err
	}
	_ = json.Unmarshal([]byte(models), &v.Models)
	v.HasAudio = hasAudio != 0
	_ = json.Unmarshal([]byte(aliases), &v.Aliases)
	return v, nil
}

func scanLocation(sc scanner) (Location, error) {
	var l Location
	var managed int
	var available sql.NullInt64
	err := sc.Scan(&l.ID, &l.MediaID, &l.URI, &l.Scheme, &l.Provider, &l.StorageScenario, &l.StorageClass,
		&l.StorageSubpath, &l.Label, &managed, &available, &l.VerifiedChecksum, &l.VerifiedSizeBytes, &l.VerifiedAt,
		&l.Rights, &l.Retention, &l.PromotionStatus, &l.CreatedAt, &l.UpdatedAt)
	if err != nil {
		return l, err
	}
	l.Managed = managed != 0
	if available.Valid {
		b := available.Int64 != 0
		l.Available = &b
	}
	return l, nil
}

func (s *Store) hydrateVersion(ctx context.Context, v *Version) error {
	mediaRows, err := s.db.QueryContext(ctx, `SELECT id,version_id,role,mime_type,container,duration_seconds,width,height,fps,
		video_codec,audio_codec,has_audio,size_bytes,sha256,metadata_json,created_at FROM media WHERE version_id = ? ORDER BY CASE role WHEN 'picture' THEN 0 WHEN 'video' THEN 0 ELSE 1 END, role`, v.ID)
	if err != nil {
		return fmt.Errorf("load media: %w", err)
	}
	var mediaList []Media
	for mediaRows.Next() {
		var m Media
		var hasAudio int
		if err := mediaRows.Scan(&m.ID, &m.VersionID, &m.Role, &m.MimeType, &m.Container, &m.DurationSeconds, &m.Width, &m.Height,
			&m.FPS, &m.VideoCodec, &m.AudioCodec, &hasAudio, &m.SizeBytes, &m.Sha256, &m.MetadataJSON, &m.CreatedAt); err != nil {
			mediaRows.Close()
			return err
		}
		m.HasAudio = hasAudio != 0
		m.Locations = []Location{}
		mediaList = append(mediaList, m)
	}
	if err := mediaRows.Err(); err != nil {
		mediaRows.Close()
		return err
	}
	if err := mediaRows.Close(); err != nil {
		return err
	}
	// With a single SQLite writer connection, every result set must be fully
	// read and closed before issuing the next query.
	for i := range mediaList {
		locRows, err := s.db.QueryContext(ctx, `SELECT id,media_id,uri,scheme,provider,storage_scenario,storage_class,storage_subpath,
			label,managed,available,verified_checksum,verified_size_bytes,verified_at,rights,retention,promotion_status,created_at,updated_at
			FROM locations WHERE media_id = ? ORDER BY managed DESC, CASE WHEN available=1 THEN 0 ELSE 1 END, created_at`, mediaList[i].ID)
		if err != nil {
			return fmt.Errorf("load locations: %w", err)
		}
		for locRows.Next() {
			loc, err := scanLocation(locRows)
			if err != nil {
				locRows.Close()
				return err
			}
			mediaList[i].Locations = append(mediaList[i].Locations, loc)
		}
		if err := locRows.Err(); err != nil {
			locRows.Close()
			return err
		}
		if err := locRows.Close(); err != nil {
			return err
		}
	}
	v.Media = mediaList
	if v.Media == nil {
		v.Media = []Media{}
	}
	revRows, err := s.db.QueryContext(ctx, currentReviews+`SELECT r.id,r.version_id,r.reviewer,r.rating,r.scale,r.decision,r.feedback,r.source,r.reviewed_at,r.created_at,
           cur.id IS NOT NULL,cur.score
    FROM reviews r LEFT JOIN current_reviews cur ON cur.id=r.id AND cur.version_id=?1
    WHERE r.version_id=?1 ORDER BY r.reviewed_at DESC,r.created_at DESC,r.rowid DESC`, v.ID)
	if err != nil {
		return fmt.Errorf("load reviews: %w", err)
	}
	for revRows.Next() {
		var r Review
		var rating sql.NullFloat64
		if err := revRows.Scan(&r.ID, &r.VersionID, &r.Reviewer, &rating, &r.Scale, &r.Decision, &r.Feedback, &r.Source, &r.ReviewedAt, &r.CreatedAt, &r.CurrentOperatorReview, &r.OperatorScore); err != nil {
			revRows.Close()
			return err
		}
		if rating.Valid {
			x := rating.Float64
			r.Rating = &x
		}
		v.Reviews = append(v.Reviews, r)
	}
	if err := revRows.Err(); err != nil {
		revRows.Close()
		return err
	}
	return revRows.Close()
}

func (s *Store) ListWorks(ctx context.Context, f ListFilter) ([]Work, int, error) {
	if f.Scope == "" {
		f.Scope = "project"
	}
	if f.Limit <= 0 {
		f.Limit = 100
	}
	if f.Limit > 500 {
		f.Limit = 500
	}
	var where []string
	var args []any
	if f.Purpose != "" {
		where = append(where, "w.purpose = ?")
		args = append(args, f.Purpose)
	}
	if f.Scope != "all" {
		where = append(where, "w.scope = ?")
		args = append(args, f.Scope)
	}
	if f.Category != "" {
		where = append(where, "w.category = ?")
		args = append(args, f.Category)
	}
	if f.Lane != "" {
		where = append(where, "w.lane = ?")
		args = append(args, f.Lane)
	}
	if f.Status != "" {
		where = append(where, "w.status = ?")
		args = append(args, f.Status)
	}
	if f.FormatKey != "" {
		where = append(where, "w.format_key = ?")
		args = append(args, f.FormatKey)
	}
	if f.Tag != "" {
		where = append(where, `EXISTS (SELECT 1 FROM work_tags wt2 JOIN tags t2 ON t2.id = wt2.tag_id WHERE wt2.work_id = w.id AND t2.name = ?)`)
		args = append(args, strings.ToLower(strings.TrimSpace(f.Tag)))
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		like := "%" + q + "%"
		where = append(where, `(lower(w.id) LIKE ? OR lower(w.title) LIKE ? OR lower(w.summary) LIKE ? OR lower(w.lane) LIKE ? OR lower(w.category) LIKE ? OR EXISTS (
			SELECT 1 FROM versions v WHERE v.work_id = w.id AND (lower(v.id) LIKE ? OR lower(v.owner) LIKE ? OR lower(v.deliverable_id) LIKE ? OR lower(v.summary) LIKE ? OR lower(v.sha256) LIKE ? OR lower(v.role) LIKE ?)))`)
		args = append(args, like, like, like, like, like, like, like, like, like, like, like)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM works w`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count works: %w", err)
	}
	prefix := ""
	order := "w.title COLLATE NOCASE ASC"
	switch f.Sort {
	case "recent":
		order = "w.updated_at DESC, w.title COLLATE NOCASE ASC"
	case "rating":
		prefix = currentReviews
		order = `COALESCE((SELECT MAX(r.score) FROM current_reviews r JOIN versions v ON v.id = r.version_id WHERE v.work_id = w.id), -1) DESC, w.title COLLATE NOCASE ASC`
	case "duration":
		order = `COALESCE((SELECT MAX(v.duration_seconds) FROM versions v WHERE v.work_id = w.id), 0) DESC, w.title COLLATE NOCASE ASC`
	}
	queryArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, prefix+`SELECT w.id FROM works w`+whereSQL+` ORDER BY `+order+` LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list works: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, err
	}
	works := make([]Work, 0, len(ids))
	for _, id := range ids {
		w, err := s.GetWork(ctx, id)
		if err != nil {
			return nil, 0, err
		}
		works = append(works, w)
	}
	return works, total, nil
}

func (s *Store) GetWork(ctx context.Context, id string) (Work, error) {
	var w Work
	row := s.db.QueryRowContext(ctx, `SELECT id,title,summary,category,lane,format_key,campaign,status,scope,purpose,created_at,updated_at FROM works WHERE id = ?`, id)
	err := row.Scan(&w.ID, &w.Title, &w.Summary, &w.Category, &w.Lane, &w.FormatKey, &w.Campaign, &w.Status, &w.Scope, &w.Purpose, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Work{}, ErrNotFound
	}
	if err != nil {
		return Work{}, err
	}
	w.Tags = []string{}
	tagRows, err := s.db.QueryContext(ctx, `SELECT t.name FROM tags t JOIN work_tags wt ON wt.tag_id=t.id WHERE wt.work_id=? ORDER BY t.name`, id)
	if err != nil {
		return Work{}, err
	}
	for tagRows.Next() {
		var name string
		if err := tagRows.Scan(&name); err != nil {
			tagRows.Close()
			return Work{}, err
		}
		w.Tags = append(w.Tags, name)
	}
	tagRows.Close()
	vRows, err := s.db.QueryContext(ctx, versionSelect+` WHERE work_id = ? ORDER BY CASE WHEN role IN ('master','film') THEN 0 ELSE 1 END, created_at DESC, id`, id)
	if err != nil {
		return Work{}, err
	}
	for vRows.Next() {
		v, err := scanVersion(vRows)
		if err != nil {
			vRows.Close()
			return Work{}, err
		}
		w.Versions = append(w.Versions, v)
	}
	if err := vRows.Close(); err != nil {
		return Work{}, err
	}
	if w.Versions == nil {
		w.Versions = []Version{}
	}
	for i := range w.Versions {
		if err := s.hydrateVersion(ctx, &w.Versions[i]); err != nil {
			return Work{}, err
		}
	}
	if w.Purpose == "concept" {
		if err := s.appendBaselines(ctx, &w); err != nil {
			return Work{}, err
		}
	}
	w.WorkCount = len(w.Versions)
	return w, nil
}

func (s *Store) UpdateWork(ctx context.Context, id string, fields map[string]string) (Work, error) {
	if _, err := s.GetWork(ctx, id); err != nil {
		return Work{}, err
	}
	allowed := map[string]bool{"title": true, "summary": true, "category": true, "lane": true, "format_key": true, "campaign": true, "status": true, "scope": true, "purpose": true}
	var sets []string
	var args []any
	for k, v := range fields {
		if !allowed[k] {
			continue
		}
		sets = append(sets, k+" = ?")
		args = append(args, v)
	}
	if len(sets) > 0 {
		// Refiling the library is not production activity.
		if len(sets) != 1 || fields["purpose"] == "" {
			sets = append(sets, "updated_at = ?")
			args = append(args, now())
		}
		args = append(args, id)
		if _, err := s.db.ExecContext(ctx, `UPDATE works SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
			return Work{}, fmt.Errorf("update work: %w", err)
		}
	}
	return s.GetWork(ctx, id)
}

func (s *Store) UpsertFormat(ctx context.Context, f FormatRecord) error {
	if f.Key == "" {
		return errors.New("format key is required")
	}
	if f.Record == nil {
		f.Record = map[string]any{}
	}
	recordJSON, err := json.Marshal(f.Record)
	if err != nil {
		return err
	}
	f.UpdatedAt = now()
	_, err = s.db.ExecContext(ctx, `INSERT INTO formats(key,name,category,status,source_path,record_json,updated_at)
		VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET name=excluded.name, category=excluded.category, status=excluded.status,
			source_path=excluded.source_path, record_json=excluded.record_json, updated_at=excluded.updated_at`,
		f.Key, f.Name, f.Category, f.Status, f.SourcePath, string(recordJSON), f.UpdatedAt)
	if err != nil {
		return fmt.Errorf("upsert format: %w", err)
	}
	return nil
}

func (s *Store) GetFormat(ctx context.Context, key string) (FormatRecord, error) {
	var f FormatRecord
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT key,name,category,status,source_path,record_json,updated_at FROM formats WHERE key = ?`, key).
		Scan(&f.Key, &f.Name, &f.Category, &f.Status, &f.SourcePath, &raw, &f.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return FormatRecord{}, ErrNotFound
	}
	if err != nil {
		return FormatRecord{}, err
	}
	var rec any
	_ = json.Unmarshal([]byte(raw), &rec)
	f.Record = rec
	return f, nil
}

func (s *Store) ListFormats(ctx context.Context) ([]FormatRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key,name,category,status,source_path,record_json,updated_at FROM formats ORDER BY category, key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FormatRecord{}
	for rows.Next() {
		var f FormatRecord
		var raw string
		if err := rows.Scan(&f.Key, &f.Name, &f.Category, &f.Status, &f.SourcePath, &raw, &f.UpdatedAt); err != nil {
			return nil, err
		}
		var rec any
		_ = json.Unmarshal([]byte(raw), &rec)
		f.Record = rec
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) ListCollections(ctx context.Context) ([]Collection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,description,created_at,updated_at FROM collections ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []Collection
	for rows.Next() {
		var c Collection
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &c.CreatedAt, &c.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Collection{}
	}
	for i := range out {
		itemRows, err := s.db.QueryContext(ctx, `SELECT work_id FROM collection_items WHERE collection_id=? ORDER BY added_at`, out[i].ID)
		if err != nil {
			return nil, err
		}
		for itemRows.Next() {
			var wid string
			if err := itemRows.Scan(&wid); err != nil {
				itemRows.Close()
				return nil, err
			}
			out[i].WorkIDs = append(out[i].WorkIDs, wid)
		}
		itemRows.Close()
		if out[i].WorkIDs == nil {
			out[i].WorkIDs = []string{}
		}
	}
	return out, nil
}

func (s *Store) CreateCollection(ctx context.Context, c Collection) (Collection, error) {
	if c.Name == "" {
		return Collection{}, errors.New("collection name is required")
	}
	if c.ID == "" {
		c.ID = newID("col")
	}
	ts := now()
	c.CreatedAt, c.UpdatedAt = ts, ts
	if _, err := s.db.ExecContext(ctx, `INSERT INTO collections(id,name,description,created_at,updated_at) VALUES(?,?,?,?,?)`, c.ID, c.Name, c.Description, ts, ts); err != nil {
		return Collection{}, err
	}
	if c.WorkIDs == nil {
		c.WorkIDs = []string{}
	}
	for _, wid := range c.WorkIDs {
		if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO collection_items(collection_id,work_id,added_at) VALUES(?,?,?)`, c.ID, wid, ts); err != nil {
			return Collection{}, err
		}
	}
	return c, nil
}

func (s *Store) AddCollectionItem(ctx context.Context, collectionID, workID string) error {
	if _, err := s.GetWork(ctx, workID); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO collection_items(collection_id,work_id,added_at) VALUES(?,?,?)`, collectionID, workID, now())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM collections WHERE id=?`, collectionID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	st := Stats{
		ByScope: map[string]int{}, ByCategory: map[string]int{}, ByLane: map[string]int{},
		ByStatus: map[string]int{}, ByScheme: map[string]int{}, ByRetention: map[string]int{},
		TopRated: []TopRated{},
	}
	counts := []struct {
		query string
		dest  *int
	}{
		{`SELECT COUNT(*) FROM works`, &st.Works},
		{`SELECT COUNT(*) FROM versions`, &st.Versions},
		{`SELECT COUNT(*) FROM media`, &st.Media},
		{`SELECT COUNT(*) FROM locations`, &st.Locations},
		{`SELECT COUNT(*) FROM reviews`, &st.Reviews},
		{`SELECT COUNT(*) FROM formats`, &st.Formats},
		{`SELECT COUNT(*) FROM locations WHERE managed=1`, &st.ManagedLocations},
		{`SELECT COUNT(*) FROM locations WHERE available=1`, &st.AvailableLocation},
		{`SELECT COUNT(*) FROM locations WHERE available=0`, &st.UnavailableLoc},
		{currentReviews + `SELECT COUNT(score) FROM current_reviews`, &st.RatedVersions},
	}
	for _, c := range counts {
		if err := s.db.QueryRowContext(ctx, c.query).Scan(c.dest); err != nil {
			return st, err
		}
	}
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(verified_size_bytes),0) FROM locations WHERE managed=1`).Scan(&st.ManagedBytes)
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(size_bytes),0) FROM media`).Scan(&st.TotalKnownBytes)
	groupQueries := []struct {
		query string
		dest  map[string]int
	}{
		{`SELECT scope, COUNT(*) FROM works GROUP BY scope`, st.ByScope},
		{`SELECT category, COUNT(*) FROM works GROUP BY category`, st.ByCategory},
		{`SELECT lane, COUNT(*) FROM works GROUP BY lane`, st.ByLane},
		{`SELECT status, COUNT(*) FROM works GROUP BY status`, st.ByStatus},
		{`SELECT scheme, COUNT(*) FROM locations GROUP BY scheme`, st.ByScheme},
		{`SELECT retention, COUNT(*) FROM locations GROUP BY retention`, st.ByRetention},
	}
	for _, g := range groupQueries {
		rows, err := s.db.QueryContext(ctx, g.query)
		if err != nil {
			return st, err
		}
		for rows.Next() {
			var k string
			var n int
			if err := rows.Scan(&k, &n); err != nil {
				rows.Close()
				return st, err
			}
			g.dest[k] = n
		}
		rows.Close()
	}
	rows, err := s.db.QueryContext(ctx, currentReviews+`SELECT w.id, v.id, w.title, r.score, r.decision, r.feedback, r.reviewed_at
		FROM current_reviews r JOIN versions v ON v.id=r.version_id JOIN works w ON w.id=v.work_id
		WHERE r.score IS NOT NULL ORDER BY r.score DESC, r.reviewed_at DESC,v.id LIMIT 10`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var t TopRated
		var rating sql.NullFloat64
		if err := rows.Scan(&t.WorkID, &t.VersionID, &t.Title, &rating, &t.Opinion, &t.Feedback, &t.ReviewDate); err != nil {
			return st, err
		}
		if rating.Valid {
			x := rating.Float64
			t.Rating = &x
		}
		st.TopRated = append(st.TopRated, t)
	}
	return st, rows.Err()
}

func (s *Store) RecordImportRun(ctx context.Context, source, mode string, summary any) error {
	raw, _ := json.Marshal(summary)
	_, err := s.db.ExecContext(ctx, `INSERT INTO import_runs(id,source,mode,summary_json,created_at) VALUES(?,?,?,?,?)`,
		newID("import"), source, mode, string(raw), now())
	return err
}

func nullableFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
