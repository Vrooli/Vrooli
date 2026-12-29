package studio

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/studioreview"

	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Studio struct {
	reviewService     *studioreview.Service
	liveNotifications bool
	db                *database.RoutedDB
	dataDir           string
	roots             *filerouting.RoutedRoots
	capture           *CaptureService
}

func New(ctx context.Context) (*Studio, error) { return newStudio(ctx, "") }

// NewAt opens an isolated studio store rooted at dir (tests and sandboxes).
func NewAt(ctx context.Context, rootOverride string) (*Studio, error) {
	return newStudio(ctx, rootOverride)
}

func newStudio(ctx context.Context, rootOverride string) (*Studio, error) {
	// Live lifecycle injects SCENARIO_DATA_DIR pointing inside the source tree.
	// Web Studio keeps its durable store under the canonical data class root
	// (~/.vrooli/data/vrooli/web-studio, variant-aware) so exact-version
	// snapshots and captures never mutate the scenario source identity.
	cfg := storage.SQLiteConfig{
		Scenario:     "web-studio",
		RootOverride: rootOverride,
		EnvGet: func(key string) string {
			if rootOverride != "" && strings.HasPrefix(key, "VROOLI_") {
				return ""
			}
			if key == "SCENARIO_DATA_DIR" {
				return ""
			}
			return os.Getenv(key)
		},
	}
	dbPath, err := storage.SQLitePath(cfg)
	if err != nil {
		return nil, err
	}
	if err := storage.EnsureDirectory(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, err
	}
	dsn, err := storage.SQLiteDSN(cfg)
	if err != nil {
		return nil, err
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{EnvGet: cfg.EnvGet})
	if err != nil {
		return nil, err
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: filepath.Base(filepath.Dir(dbPath)), RootOverride: rootOverride})
	if err != nil {
		return nil, err
	}
	paths.DataDir = filepath.Dir(dbPath)
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		return nil, err
	}
	db.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error { return database.EnsureSchemas(ctx, pool, studioSchema) })
	s := &Studio{liveNotifications: rootOverride == "", db: db, dataDir: paths.DataDir, roots: filerouting.New(paths)}
	s.capture = newCaptureService(s)
	if err := s.initSchema(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Studio) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

//go:embed schema.sql
var schemaSQL string

var studioSchema = database.SchemaProviderFunc(func() string { return schemaSQL })

// migrateDecisionForm adds the decisions.form column to databases created before it existed.
func (s *Studio) migrateDecisionForm(ctx context.Context) error {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('decisions') WHERE name='form'`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `ALTER TABLE decisions ADD COLUMN form TEXT`)
	return err
}

func (s *Studio) initSchema(ctx context.Context) error {
	if err := database.EnsureSchemas(ctx, s.db, studioSchema); err != nil {
		return err
	}
	if err := s.migrateLegacyScores(ctx); err != nil {
		return err
	}
	if err := s.migrateDecisionForm(ctx); err != nil {
		return err
	}
	if err := s.backfillFeedbackEntries(ctx); err != nil {
		return err
	}
	if err := s.backfillRegions(ctx); err != nil {
		return err
	}
	return nil
}

// backfillRegions detects the review-shell regions declared in already-snapshotted HTML entries so
// versions imported before region metadata existed still surface their layers. It is idempotent and
// only touches rows with an empty regions column.
func (s *Studio) backfillRegions(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(entry_path,'') FROM versions WHERE COALESCE(regions,'')='' AND media='html'`)
	if err != nil {
		return err
	}
	type row struct{ id, entry string }
	var pending []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.entry); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range pending {
		regions := detectRegions(filepath.Join(s.versionSnapshotDir(r.id), filepath.FromSlash(r.entry)))
		if _, err := s.db.ExecContext(ctx, `UPDATE versions SET regions=? WHERE id=?`, strings.Join(regions, ","), r.id); err != nil {
			return err
		}
	}
	return nil
}

func nowISO() string { return time.Now().UTC().Format(time.RFC3339) }

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	out := slugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-")
	out = strings.Trim(out, "-")
	if out == "" {
		return "item"
	}
	return out
}

func dateLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("Jan 2")
}

func humanAgo(iso string) string {
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	d := time.Since(t)
	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	if d < 48*time.Hour {
		return "yesterday"
	}
	return t.Format("Jan 2")
}

type studioWriter interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func nextID(ctx context.Context, db studioWriter, table, base string) (string, error) {
	id := slugify(base)
	for n := 2; ; n++ {
		var exists int
		err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE id=?`, id).Scan(&exists)
		if err != nil {
			return "", err
		}
		if exists == 0 {
			return id, nil
		}
		id = fmt.Sprintf("%s-%d", slugify(base), n)
	}
}

func (s *Studio) EnsureProject(ctx context.Context, id, name, description string) error {
	if strings.TrimSpace(id) == "" {
		id = slugify(name)
	}
	if name == "" {
		name = id
	}
	_, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO projects (id,name,description,created_at) VALUES (?,?,?,?)`, id, name, description, nowISO())
	return err
}

func (s *Studio) CreateProject(ctx context.Context, name, description string) (Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, fmt.Errorf("project name is required")
	}
	id, err := nextID(ctx, s.db, "projects", name)
	if err != nil {
		return Project{}, err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO projects (id,name,description,created_at) VALUES (?,?,?,?)`, id, name, description, nowISO()); err != nil {
		return Project{}, err
	}
	return Project{ID: id, Name: name, Description: description}, nil
}

func (s *Studio) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,COALESCE(description,'') FROM projects ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Description); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type CreateWorkInput struct {
	ProjectID    string
	Title        string
	Target       string
	FormatKey    string
	FormatLabel  string
	ScopeKey     string
	ScopeLabel   string
	Kind         string
	Concept      json.RawMessage
	PrimaryLabel string
}

func (s *Studio) CreateWork(ctx context.Context, in CreateWorkInput) (Work, error) {
	if strings.TrimSpace(in.Title) == "" {
		return Work{}, fmt.Errorf("work title is required")
	}
	if in.ProjectID == "" {
		projects, err := s.ListProjects(ctx)
		if err != nil {
			return Work{}, err
		}
		if len(projects) == 0 {
			if _, err := s.CreateProject(ctx, "General", "Design work that is not yet grouped."); err != nil {
				return Work{}, err
			}
			projects, _ = s.ListProjects(ctx)
		}
		in.ProjectID = projects[0].ID
	}
	id, err := insertWork(ctx, s.db, in)
	if err != nil {
		return Work{}, err
	}
	s.notifyWork(ctx, id, "Work created", true)
	return s.GetWork(ctx, id)
}

func insertWork(ctx context.Context, db studioWriter, in CreateWorkInput) (string, error) {
	if in.FormatKey == "" {
		in.FormatKey = "html"
	}
	if in.FormatLabel == "" {
		switch in.FormatKey {
		case "image":
			in.FormatLabel = "Images"
		default:
			in.FormatLabel = "HTML"
		}
	}
	if in.ScopeKey == "" {
		in.ScopeKey = "page"
	}
	if in.ScopeLabel == "" {
		in.ScopeLabel = scopeLabel(in.ScopeKey)
	}
	if in.Kind == "" {
		if in.FormatKey == "image" {
			in.Kind = "Image study"
		} else {
			in.Kind = in.ScopeLabel
		}
	}
	id, err := nextID(ctx, db, "works", in.Title)
	if err != nil {
		return "", err
	}
	now := nowISO()
	var concept any
	if len(in.Concept) > 0 {
		concept = string(in.Concept)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO works (id,project_id,title,target,kind,format_key,format_label,scope_key,scope_label,concept_json,primary_label,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, in.ProjectID, strings.TrimSpace(in.Title), in.Target, in.Kind, in.FormatKey, in.FormatLabel, in.ScopeKey, in.ScopeLabel, concept, strings.TrimSpace(in.PrimaryLabel), now, now); err != nil {
		return "", err
	}
	return id, nil
}

// SetWorkArchived hides a work from the default views without deleting its evidence. Archiving is the
// normal "this is done/outdated" move; DeleteWork is the hard removal.
func (s *Studio) SetWorkArchived(ctx context.Context, id string, archived bool) error {
	if _, err := s.GetWork(ctx, id); err != nil {
		return err
	}
	v := 0
	if archived {
		v = 1
	}
	_, err := s.db.ExecContext(ctx, `UPDATE works SET archived=?, updated_at=? WHERE id=?`, v, nowISO(), id)
	return err
}

// DeleteWork removes a work, its versions, their evidence rows and their on-disk snapshots. It is
// irreversible; prefer SetWorkArchived unless the work must be gone.
func (s *Studio) DeleteWork(ctx context.Context, id string) error {
	if _, err := s.GetWork(ctx, id); err != nil {
		return err
	}
	versions, err := s.listVersions(ctx, id)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, v := range versions {
		if _, err := tx.ExecContext(ctx, "DELETE FROM resource_evidence WHERE context='work' AND version_id=?", v.ID); err != nil {
			_ = tx.Rollback()
			return err
		}
		for _, t := range []string{"captures", "findings", "feedback", "inputs", "feedback_entries", "legacy_score_backup"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+t+" WHERE version_id=?", v.ID); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM versions WHERE work_id=?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM decisions WHERE work_id=?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM design_briefs WHERE work_id=?", id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM works WHERE id=?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, v := range versions {
		_ = storage.RemoveTree(filepath.Join(s.dataDir, "versions", v.ID))
		_ = storage.RemoveTree(filepath.Join(s.dataDir, "captures", v.ID))
		_ = storage.RemoveTree(filepath.Join(s.dataDir, "attachments", v.ID))
	}
	return nil
}

func scopeLabel(key string) string {
	switch key {
	case "full":
		return "Full product"
	case "page":
		return "Page"
	case "pageset":
		return "Page set"
	case "component":
		return "Component"
	case "componentset":
		return "Component set"
	case "oneoff":
		return "One-off"
	default:
		return key
	}
}

// versionLabelRE captures a label's leading semantic version: v4, v4.1, 3.2.1 and so on. Anything after
// the numeric part is the descriptive suffix (v4-static -> suffix "-static").
var versionLabelRE = regexp.MustCompile(`^[vV]?(\d+(?:\.\d+)*)`)

func parseVersionLabel(label string) (nums []int, suffix string) {
	m := versionLabelRE.FindStringSubmatch(label)
	if m == nil {
		return nil, label
	}
	for _, part := range strings.Split(m[1], ".") {
		n, _ := strconv.Atoi(part)
		nums = append(nums, n)
	}
	return nums, label[len(m[0]):]
}

func compareVersionNums(a, b []int) int {
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

// newestVersionFirst orders versions newest-first by semantic version so v4.1 precedes v4, and v3.1
// precedes v3. Non-numeric labels sort last; ties prefer the shorter label, so a plain v4 is the
// primary over a named variant such as v4-static.
func newestVersionFirst(versions []Version) {
	sort.SliceStable(versions, func(i, j int) bool {
		ai, as := parseVersionLabel(versions[i].Label)
		bj, bs := parseVersionLabel(versions[j].Label)
		if (ai == nil) != (bj == nil) {
			return bj == nil
		}
		if c := compareVersionNums(ai, bj); c != 0 {
			return c > 0
		}
		if len(as) != len(bs) {
			return len(as) < len(bs)
		}
		return versions[i].Label > versions[j].Label
	})
}

func (s *Studio) GetWork(ctx context.Context, id string) (Work, error) {
	var w Work
	var target, kind, formatKey, formatLabel, scopeKey, scopeLabel, concept, updated, primaryLabel sql.NullString
	var archived int
	err := s.db.QueryRowContext(ctx, `SELECT id,project_id,title,target,kind,format_key,format_label,scope_key,scope_label,concept_json,updated_at,primary_label,archived,lifecycle FROM works WHERE id=?`, id).
		Scan(&w.ID, &w.ProjectID, &w.Title, &target, &kind, &formatKey, &formatLabel, &scopeKey, &scopeLabel, &concept, &updated, &primaryLabel, &archived, &w.Lifecycle)
	if errors.Is(err, sql.ErrNoRows) {
		return Work{}, ErrNotFound
	}
	if err != nil {
		return Work{}, err
	}
	w.Archived = archived == 1
	w.Target, w.Kind, w.FormatKey, w.FormatLabel, w.ScopeKey, w.ScopeLabel = target.String, kind.String, formatKey.String, formatLabel.String, scopeKey.String, scopeLabel.String
	w.PrimaryLabel = primaryLabel.String
	if concept.Valid && concept.String != "" {
		w.Concept = json.RawMessage(concept.String)
	}
	w.Updated = "Updated " + humanAgo(updated.String)
	versions, err := s.listVersions(ctx, id)
	if err != nil {
		return Work{}, err
	}
	newestVersionFirst(versions)
	w.Versions = versions
	// The card/hero visual is the work's declared primary version (its entry point), falling back to the
	// newest when none is set. This is the explicit answer to "what is the main entry for this work".
	thumbFrom := ""
	for _, v := range versions {
		if w.PrimaryLabel != "" && v.Label == w.PrimaryLabel {
			thumbFrom = v.Thumb
			break
		}
	}
	if thumbFrom == "" && len(versions) > 0 {
		thumbFrom = versions[0].Thumb
	}
	w.Thumb = thumbFrom
	return w, nil
}

func (s *Studio) listVersions(ctx context.Context, workID string) ([]Version, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,label,media,status,COALESCE(notes,''),COALESCE(author,''),COALESCE(date_label,''),COALESCE(source_hash,''),COALESCE(entry_path,''),COALESCE(image_dims,''),COALESCE(regions,''),COALESCE(revises,''),created_at FROM versions WHERE work_id=? ORDER BY rowid`, workID)
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0)
	for rows.Next() {
		var v Version
		var regions string
		if err := rows.Scan(&v.ID, &v.Label, &v.Media, &v.Status, &v.Notes, &v.Author, &v.Date, &v.SourceHash, &v.Entry, &v.ImageDims, &regions, &v.Revises, &v.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if v.Media == "" {
			v.Media = "html"
		}
		v.Regions = splitRegions(regions)
		v.Sequence = len(out) + 1
		out = append(out, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		v := &out[i]
		v.Preview = "/preview/" + v.ID + "/" + escapedPath(v.Entry)
		if v.Media == "image" {
			v.Thumb = v.Preview
		} else if s.thumbnailPath(ctx, v.ID) != "" {
			v.Thumb = "/api/v1/versions/" + v.ID + "/thumbnail"
		}
		if err := s.populateVersion(ctx, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func escapedPath(p string) string {
	parts := strings.Split(filepath.ToSlash(p), "/")
	for i, part := range parts {
		parts[i] = strings.ReplaceAll(part, " ", "%20")
	}
	return strings.Join(parts, "/")
}

func (s *Studio) GetVersionByID(ctx context.Context, id string) (Version, string, error) {
	var workID string
	err := s.db.QueryRowContext(ctx, `SELECT work_id FROM versions WHERE id=?`, id).Scan(&workID)
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, "", ErrNotFound
	}
	if err != nil {
		return Version{}, "", err
	}
	w, err := s.GetWork(ctx, workID)
	if err != nil {
		return Version{}, "", err
	}
	for _, v := range w.Versions {
		if v.ID == id {
			return v, workID, nil
		}
	}
	return Version{}, "", ErrNotFound
}

func (s *Studio) populateVersion(ctx context.Context, v *Version) error {
	// findings
	rows, err := s.db.QueryContext(ctx, `SELECT id,COALESCE(severity,'medium'),COALESCE(facet,''),COALESCE(state,'open'),COALESCE(skill,''),COALESCE(title,''),COALESCE(detail,''),COALESCE(evidence,''),COALESCE(fix,''),COALESCE(carried_from,''),COALESCE(check_key,'') FROM findings WHERE version_id=? ORDER BY seq, id`, v.ID)
	if err != nil {
		return err
	}
	findings := []Finding{}
	for rows.Next() {
		var f Finding
		if err := rows.Scan(&f.ID, &f.Severity, &f.Facet, &f.State, &f.Skill, &f.Title, &f.Detail, &f.Evidence, &f.Fix, &f.CarriedFrom, &f.CheckKey); err != nil {
			rows.Close()
			return err
		}
		findings = append(findings, f)
	}
	rows.Close()
	v.Findings = findings
	// feedback
	v.Feedback = Feedback{Verdict: "Needs work", Scores: map[string]int{}, Markups: []map[string]any{}, Attachments: []map[string]any{}}
	var verdict, notes, recordedAt, scoresJSON, markupsJSON, attJSON sql.NullString
	var recorded int
	err = s.db.QueryRowContext(ctx, `SELECT verdict,scores_json,notes,recorded,recorded_at,markups_json,attachments_json FROM feedback WHERE version_id=?`, v.ID).
		Scan(&verdict, &scoresJSON, &notes, &recorded, &recordedAt, &markupsJSON, &attJSON)
	if err == nil {
		if verdict.Valid && verdict.String != "" {
			v.Feedback.Verdict = verdict.String
		}
		v.Feedback.Notes = notes.String
		v.Feedback.Recorded = recorded != 0
		v.Feedback.RecordedAt = recordedAt.String
		if scoresJSON.Valid && scoresJSON.String != "" {
			_ = json.Unmarshal([]byte(scoresJSON.String), &v.Feedback.Scores)
		}
		if markupsJSON.Valid && markupsJSON.String != "" {
			_ = json.Unmarshal([]byte(markupsJSON.String), &v.Feedback.Markups)
		}
		if attJSON.Valid && attJSON.String != "" {
			_ = json.Unmarshal([]byte(attJSON.String), &v.Feedback.Attachments)
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	entries, err := s.listFeedbackEntries(ctx, v.ID)
	if err != nil {
		return err
	}
	v.Feedback.Entries = entries
	// inputs trace
	var traceJSON sql.NullString
	err = s.db.QueryRowContext(ctx, `SELECT payload_json FROM inputs WHERE version_id=?`, v.ID).Scan(&traceJSON)
	if err == nil && traceJSON.Valid && traceJSON.String != "" {
		_ = json.Unmarshal([]byte(traceJSON.String), &v.Trace)
	}
	// capture
	var payloadJSON, capturedAt, engine sql.NullString
	err = s.db.QueryRowContext(ctx, `SELECT payload_json, captured_at, COALESCE(engine,'') FROM captures WHERE version_id=? ORDER BY id DESC LIMIT 1`, v.ID).Scan(&payloadJSON, &capturedAt, &engine)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && payloadJSON.Valid {
		var payload map[string]any
		if json.Unmarshal([]byte(payloadJSON.String), &payload) == nil {
			if rawMetrics, ok := payload["metrics"].(map[string]any); ok {
				b, _ := json.Marshal(rawMetrics)
				var m Metrics
				if json.Unmarshal(b, &m) == nil {
					v.Metrics = &m
				}
			}
			if rawChecks, ok := payload["checks"].([]any); ok {
				b, _ := json.Marshal(rawChecks)
				var checks []Check
				if json.Unmarshal(b, &checks) == nil {
					v.Checks = checks
				}
			}
			viewports := ""
			if vs, ok := payload["viewports"].([]any); ok {
				var parts []string
				for _, item := range vs {
					if m, ok := item.(map[string]any); ok {
						w, _ := m["width"].(float64)
						h, _ := m["height"].(float64)
						if w > 0 && h > 0 {
							parts = append(parts, fmt.Sprintf("%.0f×%.0f", w, h))
						}
					}
				}
				viewports = strings.Join(parts, " · ")
			}
			if viewports == "" {
				viewports = "1440×900 · 390×844"
			}
			ranAt := "just now"
			if t, perr := time.Parse(time.RFC3339, capturedAt.String); perr == nil {
				ranAt = humanAgo(t.Format(time.RFC3339))
			}
			v.Capture = &CaptureMeta{RanAt: ranAt, Viewports: viewports, Engine: engine.String, Hash: shortHash(v.SourceHash)}
		}
	}
	return nil
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

func (s *Studio) loadWorks(ctx context.Context) ([]string, map[string]Work, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM works ORDER BY updated_at DESC, rowid DESC`)
	if err != nil {
		return nil, nil, err
	}
	var workOrder []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		workOrder = append(workOrder, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	worksMap := map[string]Work{}
	for _, id := range workOrder {
		w, err := s.GetWork(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		worksMap[id] = w
	}
	return workOrder, worksMap, nil
}

// buildReviews folds exact versions and their decision asks into one stream.
// A decision is not a separate review record: it attaches to the exact version
// (or compare pair) and changes that review's state to needs_answer/answered.
func buildReviews(workOrder []string, worksMap map[string]Work, decisions map[string]Decision, decisionOrder []string) ([]ReviewItem, ReviewSummary) {
	decisionByVersion := map[string]Decision{}
	for _, id := range decisionOrder {
		d := decisions[id]
		key := d.WorkID + "--" + d.VersionLabel
		if _, exists := decisionByVersion[key]; !exists {
			decisionByVersion[key] = d
		}
	}
	var needs, inReview, decided []ReviewItem
	openFindings := func(v Version) int {
		n := 0
		for _, f := range v.Findings {
			if f.State != "resolved" && f.State != "dismissed" {
				n++
			}
		}
		return n
	}
	for _, wid := range workOrder {
		w := worksMap[wid]
		if w.Archived {
			continue
		}
		for i, v := range w.Versions {
			item := ReviewItem{
				ID: v.ID, WorkID: w.ID, WorkTitle: w.Title, ProjectID: w.ProjectID,
				VersionLabel: v.Label, Target: w.Target, FormatKey: w.FormatKey,
				FormatLabel: w.FormatLabel, ScopeLabel: w.ScopeLabel, Media: v.Media,
				Notes: v.Notes, Status: v.Status, OpenFindings: openFindings(v),
			}
			if v.Feedback.Recorded {
				item.Verdict = v.Feedback.Verdict
			}
			if d, ok := decisionByVersion[v.ID]; ok {
				dd := d
				item.DecisionID = d.ID
				item.Question = d.Question
				item.Decision = &dd
				if d.Status == "answered" {
					item.State = "answered"
				} else {
					item.State = "needs_answer"
				}
			} else if v.Status == "in_review" || v.Status == "draft" || v.Status == "" {
				item.State = "in_review"
			} else {
				item.State = "reviewed"
			}
			item.Pending = item.State == "needs_answer" || (i == 0 && item.State == "in_review" && v.Status == "in_review" && !v.Feedback.Recorded && (w.Lifecycle == "" || w.Lifecycle == "in_review"))
			switch item.State {
			case "needs_answer":
				needs = append(needs, item)
			case "in_review":
				inReview = append(inReview, item)
			default:
				decided = append(decided, item)
			}
		}
	}
	// Keep in-review work ordered by open findings first, then stable work order.
	orderIndex := map[string]int{}
	i := 0
	for _, wid := range workOrder {
		for _, v := range worksMap[wid].Versions {
			orderIndex[v.ID] = i
			i++
		}
	}
	sort.SliceStable(inReview, func(a, b int) bool {
		if inReview[a].OpenFindings != inReview[b].OpenFindings {
			return inReview[a].OpenFindings > inReview[b].OpenFindings
		}
		return orderIndex[inReview[a].ID] < orderIndex[inReview[b].ID]
	})
	reviews := make([]ReviewItem, 0, len(needs)+len(inReview)+len(decided))
	reviews = append(reviews, needs...)
	reviews = append(reviews, inReview...)
	reviews = append(reviews, decided...)
	summary := ReviewSummary{All: len(reviews), NeedsAnswer: len(needs), InReview: len(inReview), Decided: len(decided)}
	return reviews, summary
}

func (s *Studio) Reviews(ctx context.Context) ([]ReviewItem, ReviewSummary, error) {
	workOrder, worksMap, err := s.loadWorks(ctx)
	if err != nil {
		return nil, ReviewSummary{}, err
	}
	decisions, decisionOrder, err := s.listDecisions(ctx)
	if err != nil {
		return nil, ReviewSummary{}, err
	}
	reviews, summary := buildReviews(workOrder, worksMap, decisions, decisionOrder)
	return reviews, summary, nil
}

func (s *Studio) Overview(ctx context.Context) (map[string]any, error) {
	projects, err := s.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	projectOrder := make([]string, 0, len(projects))
	projectMap := map[string]Project{}
	for _, p := range projects {
		projectOrder = append(projectOrder, p.ID)
		projectMap[p.ID] = p
	}
	workOrder, worksMap, err := s.loadWorks(ctx)
	if err != nil {
		return nil, err
	}
	decisions, decisionOrder, err := s.listDecisions(ctx)
	if err != nil {
		return nil, err
	}
	reviews, reviewSummary := buildReviews(workOrder, worksMap, decisions, decisionOrder)
	quality, err := s.qualityLedger(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"projects":          projectMap,
		"projectOrder":      projectOrder,
		"works":             worksMap,
		"workOrder":         workOrder,
		"decisions":         decisions,
		"decisionOrder":     decisionOrder,
		"decisionTemplates": decisionTemplates,
		"reviews":           reviews,
		"reviewSummary":     reviewSummary,
		"quality":           quality,
		"server": map[string]any{
			"scenario": "web-studio",
			"version":  "0.1.0",
			"capture":  s.capture.Status(),
		},
	}, nil
}

// ---------- snapshot / versions ----------

func hashDir(root, entry string) (string, int, int64, []string, error) {
	h := sha256.New()
	// Fold the entry into the hash so two versions that share a folder but declare different entry
	// points (e.g. direction A and direction B in one mockup folder) are distinct exact-version
	// snapshots instead of colliding on identical bytes.
	fmt.Fprintf(h, "entry\x00%s\x00", filepath.ToSlash(strings.TrimSpace(entry)))
	var files []string
	var total int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".studio" || name == ".git" || name == "node_modules" || name == "__pycache__" || name == ".cache" || name == ".next" {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > 512*1024*1024 {
			return fmt.Errorf("source folder exceeds 512 MiB snapshot limit")
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return "", 0, 0, nil, err
	}
	sort.Strings(files)
	for _, rel := range files {
		fmt.Fprintf(h, "%s\x00", rel)
		f, err := os.Open(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return "", 0, 0, nil, err
		}
		if _, err := io.Copy(h, f); err != nil {
			f.Close()
			return "", 0, 0, nil, err
		}
		f.Close()
	}
	return hex.EncodeToString(h.Sum(nil)), len(files), total, files, nil
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".studio" || name == ".git" || name == "node_modules" || name == "__pycache__" || name == ".cache" || name == ".next" {
				if rel != "." {
					return filepath.SkipDir
				}
			}
			return storage.EnsureDirectory(filepath.Join(dst, rel), 0o700)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		outPath := filepath.Join(dst, rel)
		if err := storage.EnsureDirectory(filepath.Dir(outPath), 0o700); err != nil {
			return err
		}
		out, err := storage.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".avif": true, ".svg": true}

type AddVersionInput struct {
	Revises   string
	WorkID    string
	Path      string
	Entry     string
	Label     string
	Notes     string
	Author    string
	Media     string
	ImageDims string
}

// resolveSource normalizes a version source (a folder or a single file) into a root directory, an entry
// path inside it and the media kind. It is the one place the "what is the entry point" best-guess lives,
// so registering and replacing a version detect the entry the same way.
func resolveSource(rawPath, entry, media string) (root, resolvedEntry, resolvedMedia string, err error) {
	absPath, err := filepath.Abs(strings.TrimSpace(rawPath))
	if err != nil {
		return "", "", "", err
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return "", "", "", fmt.Errorf("source path: %w", err)
	}
	root = absPath
	resolvedEntry = strings.TrimSpace(entry)
	if !info.IsDir() {
		root = filepath.Dir(absPath)
		if resolvedEntry == "" {
			resolvedEntry = filepath.Base(absPath)
		}
	}
	resolvedMedia = media
	if resolvedMedia == "" {
		ext := strings.ToLower(filepath.Ext(resolvedEntry))
		if ext == "" {
			// sniff the folder: index.html, else the first HTML, else the first image.
			if _, statErr := os.Stat(filepath.Join(root, "index.html")); statErr == nil {
				resolvedEntry = "index.html"
				resolvedMedia = "html"
			} else {
				entries, _ := os.ReadDir(root)
				for _, e := range entries {
					if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".html") {
						resolvedEntry = e.Name()
						resolvedMedia = "html"
						break
					}
				}
				if resolvedEntry == "" {
					for _, e := range entries {
						if !e.IsDir() && imageExts[strings.ToLower(filepath.Ext(e.Name()))] {
							resolvedEntry = e.Name()
							resolvedMedia = "image"
							break
						}
					}
				}
			}
		} else if imageExts[ext] {
			resolvedMedia = "image"
		} else {
			resolvedMedia = "html"
		}
	}
	if resolvedEntry == "" {
		return "", "", "", fmt.Errorf("could not find an HTML entry or image in %s; pass entry explicitly", absPath)
	}
	resolvedEntry = filepath.ToSlash(resolvedEntry)
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(resolvedEntry))); err != nil {
		return "", "", "", fmt.Errorf("entry %q not found under %s", resolvedEntry, root)
	}
	return root, resolvedEntry, resolvedMedia, nil
}

// wsRegionRe matches the review-shell convention markers an agent may place on its own HTML layers
// (data-ws-region="topbar|sidebar|stage"). Web Studio keeps those layers as the agent's HTML and only
// overrides colors/typography, so it needs to know which regions a snapshot declares.
var wsRegionRe = regexp.MustCompile(`(?i)(?:^|\s)data-ws-region\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'<>=\x60]+))`)

// detectRegions returns the distinct data-ws-region values declared in an HTML file, in document order.
func detectRegions(entryPath string) []string {
	data, err := os.ReadFile(entryPath)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range wsRegionRe.FindAllStringSubmatch(string(data), -1) {
		// Only one of the double-quoted, single-quoted or bare values is populated.
		name := strings.ToLower(strings.TrimSpace(m[1] + m[2] + m[3]))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func splitRegions(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *Studio) AddVersion(ctx context.Context, in AddVersionInput) (Version, error) {
	if in.WorkID == "" {
		return Version{}, fmt.Errorf("work id is required")
	}
	w, err := s.GetWork(ctx, in.WorkID)
	if err != nil {
		return Version{}, err
	}
	root, entry, media, err := resolveSource(in.Path, in.Entry, in.Media)
	if err != nil {
		return Version{}, err
	}
	absPath, _ := filepath.Abs(strings.TrimSpace(in.Path))
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = fmt.Sprintf("v%d", len(w.Versions)+1)
	}
	if !strings.HasPrefix(label, "v") {
		if _, err := strconv.Atoi(label); err == nil {
			label = "v" + label
		}
	}
	base, err := revisionBase(w, label, strings.TrimSpace(in.Revises))
	if err != nil {
		return Version{}, err
	}
	var dup int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM versions WHERE work_id=? AND label=?`, in.WorkID, label).Scan(&dup); err != nil {
		return Version{}, err
	}
	if dup > 0 {
		return Version{}, fmt.Errorf("version %s already exists on %s", label, in.WorkID)
	}
	hash, fileCount, totalBytes, _, err := hashDir(root, entry)
	if err != nil {
		return Version{}, err
	}
	versionID := in.WorkID + "--" + label
	dest := filepath.Join(s.dataDir, "versions", versionID)
	if err := storage.RemoveTree(dest); err != nil {
		return Version{}, err
	}
	if err := copyDir(root, dest); err != nil {
		return Version{}, err
	}
	author := strings.TrimSpace(in.Author)
	if author == "" {
		author = "operator"
	}
	now := time.Now().UTC()
	imageDims := in.ImageDims
	if media == "image" && imageDims == "" {
		imageDims = s.imageDimensions(filepath.Join(dest, filepath.FromSlash(entry)))
	}
	status := "in_review"
	if len(w.Versions) == 0 {
		status = "in_review"
	}
	notes := strings.TrimSpace(in.Notes)
	if notes == "" {
		if media == "image" {
			notes = "Image asset registered from " + filepath.Base(absPath) + "."
		} else {
			notes = "Exact snapshot registered from " + filepath.Base(absPath) + "."
		}
	}
	regions := ""
	if media == "html" {
		regions = strings.Join(detectRegions(filepath.Join(dest, filepath.FromSlash(entry))), ",")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO versions (id,work_id,label,media,status,notes,author,date_label,source_path,source_hash,entry_path,source_dir,image_dims,regions,revises,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		versionID, in.WorkID, label, media, status, notes, author, dateLabel(now), absPath, hash, entry, root, imageDims, regions, base, now.Format(time.RFC3339)); err != nil {
		return Version{}, err
	}
	// default feedback
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO feedback (version_id,verdict,scores_json,notes,recorded,recorded_at,markups_json,attachments_json) VALUES (?,?,?,?,0,'','[]','[]')`,
		versionID, "Needs work", `{}`, ""); err != nil {
		return Version{}, err
	}
	if err := carryOpen(ctx, tx, in.WorkID, base, versionID); err != nil {
		return Version{}, err
	}
	if err := tx.Commit(); err != nil {
		return Version{}, err
	}
	// default provenance trace from the actual import
	trace := s.buildImportTrace(ctx, w, label, root, entry, media, hash, fileCount, totalBytes, notes, imageDims)
	if err := s.SaveInputs(ctx, versionID, trace); err != nil {
		return Version{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE works SET updated_at=?, primary_label=COALESCE(NULLIF(primary_label,''), ?) WHERE id=?`, nowISO(), label, in.WorkID); err != nil {
		return Version{}, err
	}
	s.notifyWork(ctx, w.ID, "Version added · "+label, false)
	v, _, err := s.GetVersionByID(ctx, versionID)
	return v, err
}

// ReplaceVersionInput re-snapshots an existing version in place.
type ReplaceVersionInput struct {
	WorkID string
	Label  string
	Path   string
	Entry  string
	Notes  string
	Media  string
}

// ReplaceVersion re-snapshots an existing version under the same id and label from a new source path. It is
// the amend path: an agent that submitted a version and needs to fix it before anyone reviewed it updates
// the same version instead of inventing a v1.1. It refuses once an operator verdict or a bound decision
// exists, because a reviewed version is immutable evidence — add a new version instead.
func (s *Studio) ReplaceVersion(ctx context.Context, in ReplaceVersionInput) (Version, error) {
	workID := strings.TrimSpace(in.WorkID)
	label := strings.TrimSpace(in.Label)
	if workID == "" || label == "" {
		return Version{}, fmt.Errorf("work id and label are required")
	}
	w, err := s.GetWork(ctx, workID)
	if err != nil {
		return Version{}, err
	}
	versionID := workID + "--" + label
	existing, _, err := s.GetVersionByID(ctx, versionID)
	if err != nil {
		return Version{}, err
	}
	if err := s.checkAmendable(ctx, workID, existing); err != nil {
		return Version{}, err
	}
	root, entry, media, err := resolveSource(in.Path, in.Entry, in.Media)
	if err != nil {
		return Version{}, err
	}
	absPath, _ := filepath.Abs(strings.TrimSpace(in.Path))
	hash, fileCount, totalBytes, _, err := hashDir(root, entry)
	if err != nil {
		return Version{}, err
	}
	dest := filepath.Join(s.dataDir, "versions", versionID)
	// Stage on the destination filesystem. A failed copy must leave the existing preview intact.
	stage, err := storage.CreateTempDir(filepath.Dir(dest), ".amend-*")
	if err != nil {
		return Version{}, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = storage.RemoveTree(stage)
		}
	}()
	next, previous := filepath.Join(stage, "next"), filepath.Join(stage, "previous")
	if err = copyDir(root, next); err != nil {
		return Version{}, err
	}
	stagedHash, _, _, _, err := hashDir(next, entry)
	if err != nil {
		return Version{}, err
	}
	if stagedHash != hash {
		return Version{}, fmt.Errorf("source changed during amendment, retry sync")
	}
	var imageDims string
	if media == "image" {
		imageDims = s.imageDimensions(filepath.Join(next, filepath.FromSlash(entry)))
	}
	notes := strings.TrimSpace(in.Notes)
	if notes == "" {
		notes = existing.Notes
	}
	regions := ""
	if media == "html" {
		regions = strings.Join(detectRegions(filepath.Join(next, filepath.FromSlash(entry))), ",")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE versions SET media=?, status='in_review', notes=?, source_path=?, source_hash=?, entry_path=?, source_dir=?, image_dims=?, regions=? WHERE id=?`,
		media, notes, absPath, hash, entry, root, imageDims, regions, versionID); err != nil {
		return Version{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE findings SET state='open',resolved_at=NULL,evidence='Amended snapshot · recheck required' WHERE version_id=? AND check_key IS NOT NULL`, versionID); err != nil {
		return Version{}, err
	}
	// stale evidence: a capture described the old bytes, so drop it rather than mislabel it.
	if _, err := tx.ExecContext(ctx, `DELETE FROM captures WHERE version_id=?`, versionID); err != nil {
		return Version{}, err
	}
	if err = storage.RenameFile(dest, previous); err != nil {
		return Version{}, err
	}
	if err = storage.RenameFile(next, dest); err == nil {
		err = tx.Commit()
		if err != nil {
			_ = storage.RenameFile(dest, next)
		}
	}
	if err != nil {
		if restore := storage.RenameFile(previous, dest); restore != nil {
			cleanup = false
			return Version{}, fmt.Errorf("amendment failed: %w, previous snapshot at %s: %v", err, previous, restore)
		}
		return Version{}, err
	}
	_ = storage.RemoveTree(filepath.Join(s.dataDir, "captures", versionID))
	trace := s.buildImportTrace(ctx, w, label, root, entry, media, hash, fileCount, totalBytes, notes, imageDims)
	if err := s.SaveInputs(ctx, versionID, trace); err != nil {
		return Version{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE works SET updated_at=? WHERE id=?`, nowISO(), workID); err != nil {
		return Version{}, err
	}
	s.notifyWork(ctx, w.ID, "Version replaced · "+label, false)
	v, _, err := s.GetVersionByID(ctx, versionID)
	return v, err
}

func (s *Studio) buildImportTrace(ctx context.Context, w Work, label, root, entry, media, hash string, files int, bytes int64, notes, dims string) map[string]any {
	stack := "static HTML"
	if strings.Contains(strings.ToLower(root), "rive") {
		stack = "HTML + Rive runtime"
	}
	var fileList []string
	if entries, err := os.ReadDir(root); err == nil {
		for _, e := range entries {
			if len(fileList) < 12 {
				fileList = append(fileList, e.Name())
			}
		}
	}
	provenance := fmt.Sprintf("Source: %s\nEntry: %s\nMedia: %s\nFiles: %d\nSnapshot bytes: %d\nSHA-256: %s\nDetected stack: %s\nTop-level files: %s",
		root, entry, media, files, bytes, hash, stack, strings.Join(fileList, ", "))
	blocks := []map[string]any{
		{
			"id": "policy", "kind": "policy", "title": "Studio instructions & guardrails", "source": "web-studio/policy/studio.md", "tokens": 210,
			"contribution": "Review invariants applied to imported design work; no generation prompt was replayed for a direct import.",
			"prompt":       "Bind every finding, capture, markup and decision to one exact version snapshot. Never invent proof, metrics or Lighthouse scores. Missing capture evidence is reported as unavailable, not as a zero score.",
			"linked":       []string{},
		},
		{
			"id": "source", "kind": "facts", "title": "Imported source manifest", "source": root, "tokens": int(bytes/4096) + 120,
			"contribution": "The exact source tree that was hashed and copied into this version snapshot.",
			"prompt":       provenance, "linked": []string{},
		},
		{
			"id": "brief", "kind": "brief", "title": "Version notes", "source": "version notes", "tokens": 40,
			"contribution": "What changed in this snapshot as recorded at registration time.",
			"prompt":       notes, "linked": []string{},
		},
	}
	if dims != "" {
		blocks = append(blocks, map[string]any{
			"id": "config", "kind": "config", "title": "Asset configuration", "source": "asset metadata", "tokens": 30,
			"contribution": "Noninteractive image asset; browser capture does not apply.", "prompt": "Media: image\nDimensions: " + dims, "linked": []string{},
		})
	} else {
		blocks = append(blocks, map[string]any{
			"id": "config", "kind": "config", "title": "Import configuration", "source": "web-studio import", "tokens": 30,
			"contribution": "Capture and review defaults for this snapshot.", "prompt": "Capture viewports: 1440×900, 390×844, 320×568\nGuidance posture: adaptive", "linked": []string{},
		})
	}
	if len(w.Concept) > 0 {
		var c struct {
			Brief     [][]string `json:"brief"`
			Direction struct {
				Name string `json:"name"`
			} `json:"direction"`
		}
		if json.Unmarshal(w.Concept, &c) == nil && len(c.Brief) > 0 {
			var lines []string
			for _, b := range c.Brief {
				if len(b) >= 2 {
					lines = append(lines, b[0]+": "+b[1])
				}
			}
			blocks = append(blocks, map[string]any{
				"id": "brief-doc", "kind": "brief", "title": "Recorded work brief", "source": "works/" + w.ID + "/concept", "tokens": 160,
				"contribution": "Brief recorded on the work before this snapshot was reviewed.", "prompt": strings.Join(lines, "\n"), "linked": []string{},
			})
		}
	}
	return map[string]any{
		"kind": "import", "sourceHash": hash,
		"runId":        "import-" + shortHash(hash),
		"generatedAt":  dateLabel(time.Now()),
		"agent":        "web-studio import",
		"posture":      "Adaptive",
		"seed":         "not recorded (direct import)",
		"derivedFrom":  nil,
		"contextLimit": 12000,
		"blocks":       blocks,
		"changes":      []string{notes},
		"excluded":     [][]string{{"Generation prompt & RNG seed", "This version was registered from an existing folder/asset, not generated by web-studio."}},
	}
}

func (s *Studio) checkAmendable(ctx context.Context, workID string, existing Version) error {
	versionID, label := existing.ID, existing.Label
	var recorded int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(recorded,0) FROM feedback WHERE version_id=?`, versionID).Scan(&recorded); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var bound int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM decisions WHERE work_id=? AND (version_label=? OR compare_label=?)`, workID, label, label).Scan(&bound); err != nil {
		return err
	}
	for _, f := range existing.Findings {
		if (f.CheckKey == "" && f.CarriedFrom == "") || f.State != "open" && (f.CheckKey == "" || f.State == "dismissed") {
			return fmt.Errorf("version %s has reviewed findings; add a new version", label)
		}
	}
	var assessed bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM resource_evidence WHERE version_id=? AND context='work' AND source='operator')", versionID).Scan(&assessed); err != nil {
		return err
	}
	if assessed || recorded == 1 || bound > 0 || len(existing.Feedback.Entries) > 0 {
		return fmt.Errorf("version %s is reviewed (feedback, an assessment or a bound decision exists); add a new version instead of replacing it", label)
	}
	return nil
}

func (s *Studio) SaveInputs(ctx context.Context, versionID string, trace map[string]any) error {
	raw, err := json.Marshal(trace)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO inputs (version_id,payload_json,recorded_at) VALUES (?,?,?) ON CONFLICT(version_id) DO UPDATE SET payload_json=excluded.payload_json, recorded_at=excluded.recorded_at`, versionID, string(raw), nowISO())
	return err
}

func (s *Studio) AddFinding(ctx context.Context, versionID string, f Finding) (Finding, error) {
	if strings.HasPrefix(f.ID, "check-") || f.CheckKey != "" || f.CarriedFrom != "" {
		return Finding{}, fmt.Errorf("reserved finding metadata")
	}
	if f.Severity == "" {
		f.Severity = "medium"
	}
	if f.State == "" {
		f.State = "open"
	}
	if f.Facet == "" {
		f.Facet = "Craft"
	}
	if f.Title == "" {
		return Finding{}, fmt.Errorf("finding title is required")
	}
	if f.ID == "" {
		var maxSeq int
		_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM findings WHERE version_id=?`, versionID).Scan(&maxSeq)
		f.ID = fmt.Sprintf("F-%02d", maxSeq+1)
	}
	var existing int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM findings WHERE version_id=? AND id=?`, versionID, f.ID).Scan(&existing)
	if existing > 0 {
		return Finding{}, fmt.Errorf("finding %s already exists", f.ID)
	}
	var maxSeq int
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM findings WHERE version_id=?`, versionID).Scan(&maxSeq)
	_, err := s.db.ExecContext(ctx, `INSERT INTO findings (version_id,id,seq,severity,facet,title,detail,evidence,fix,skill,state,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		versionID, f.ID, maxSeq+1, f.Severity, f.Facet, f.Title, f.Detail, f.Evidence, f.Fix, f.Skill, f.State, nowISO())
	return f, err
}

func (s *Studio) UpdateFindingState(ctx context.Context, versionID, id, state string) (Finding, error) {
	if state != "open" && state != "resolved" && state != "dismissed" {
		return Finding{}, fmt.Errorf("invalid finding state %q", state)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE findings SET state=?, resolved_at=? WHERE version_id=? AND id=?`, state, nowISO(), versionID, id)
	if err != nil {
		return Finding{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Finding{}, ErrNotFound
	}
	return s.finding(ctx, versionID, id)
}

func (s *Studio) finding(ctx context.Context, versionID, id string) (Finding, error) {
	var f Finding
	err := s.db.QueryRowContext(ctx, `SELECT id,COALESCE(severity,'medium'),COALESCE(facet,''),COALESCE(state,'open'),COALESCE(skill,''),COALESCE(title,''),COALESCE(detail,''),COALESCE(evidence,''),COALESCE(fix,''),COALESCE(carried_from,''),COALESCE(check_key,'') FROM findings WHERE version_id=? AND id=?`, versionID, id).
		Scan(&f.ID, &f.Severity, &f.Facet, &f.State, &f.Skill, &f.Title, &f.Detail, &f.Evidence, &f.Fix, &f.CarriedFrom, &f.CheckKey)
	return f, err
}

type FeedbackInput struct {
	Verdict     string           `json:"verdict"`
	Scores      map[string]int   `json:"scores"`
	Notes       string           `json:"notes"`
	Recorded    bool             `json:"recorded"`
	Markups     []map[string]any `json:"markups"`
	Attachments []map[string]any `json:"attachments"`
}

func (s *Studio) SaveFeedback(ctx context.Context, versionID string, in FeedbackInput) (Feedback, error) {
	if in.Verdict == "" {
		in.Verdict = "Needs work"
	}
	if in.Verdict != "Needs work" && in.Verdict != "Promising" && in.Verdict != "Approve" {
		return Feedback{}, fmt.Errorf("invalid verdict %q", in.Verdict)
	}
	if in.Scores == nil {
		in.Scores = map[string]int{}
	}
	if in.Markups == nil {
		in.Markups = []map[string]any{}
	}
	if in.Attachments == nil {
		in.Attachments = []map[string]any{}
	}
	scores, _ := json.Marshal(in.Scores)
	markups, _ := json.Marshal(in.Markups)
	atts, _ := json.Marshal(in.Attachments)
	recordedAt := ""
	if in.Recorded {
		recordedAt = nowISO()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO feedback (version_id,verdict,scores_json,notes,recorded,recorded_at,markups_json,attachments_json) VALUES (?,?,?,?,?,?,?,?) ON CONFLICT(version_id) DO UPDATE SET verdict=excluded.verdict, scores_json=excluded.scores_json, notes=excluded.notes, recorded=excluded.recorded, recorded_at=CASE WHEN excluded.recorded=1 THEN excluded.recorded_at ELSE feedback.recorded_at END, markups_json=excluded.markups_json, attachments_json=excluded.attachments_json`,
		versionID, in.Verdict, string(scores), in.Notes, boolInt(in.Recorded), recordedAt, string(markups), string(atts))
	if err != nil {
		return Feedback{}, err
	}
	if in.Recorded {
		_, _ = s.db.ExecContext(ctx, `UPDATE versions SET status='reviewed' WHERE id=? AND status!='draft'`, versionID)
	}
	return Feedback{Verdict: in.Verdict, Recorded: in.Recorded, RecordedAt: recordedAt, Scores: in.Scores, Notes: in.Notes, Markups: in.Markups, Attachments: in.Attachments}, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UploadAttachment stores a file for a version without appending it to the
// feedback summary yet; the composer includes the returned descriptor in the
// feedback entry that references it.
func (s *Studio) UploadAttachment(ctx context.Context, versionID, name string, data []byte) (map[string]any, error) {
	if _, _, err := s.GetVersionByID(ctx, versionID); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.dataDir, "attachments", versionID)
	if err := storage.EnsureDirectory(dir, 0o700); err != nil {
		return nil, err
	}
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." {
		base = "upload.bin"
	}
	safe := slugify(strings.TrimSuffix(base, filepath.Ext(base))) + filepath.Ext(base)
	id := fmt.Sprintf("att_%d", time.Now().UnixNano())
	path := filepath.Join(dir, id+"-"+safe)
	if err := storage.WriteFileAtomic(path, data, 0o600); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "kind": "file", "name": base, "size": len(data), "stored": id + "-" + safe}, nil
}

func (s *Studio) AttachFile(ctx context.Context, versionID, name string, data []byte) (map[string]any, error) {
	att, err := s.UploadAttachment(ctx, versionID, name, data)
	if err != nil {
		return nil, err
	}
	v, _, err := s.GetVersionByID(ctx, versionID)
	if err != nil {
		return nil, err
	}
	atts := append(v.Feedback.Attachments, att)
	_, err = s.SaveFeedback(ctx, versionID, FeedbackInput{Verdict: v.Feedback.Verdict, Scores: v.Feedback.Scores, Notes: v.Feedback.Notes, Recorded: v.Feedback.Recorded, Markups: v.Feedback.Markups, Attachments: atts})
	if err != nil {
		return nil, err
	}
	return att, nil
}

func (s *Studio) AttachmentFile(ctx context.Context, versionID, attachmentID string) (string, string, error) {
	v, _, err := s.GetVersionByID(ctx, versionID)
	if err != nil {
		return "", "", err
	}
	for _, att := range v.Feedback.Attachments {
		if att["kind"] == "link" || att["id"] != attachmentID {
			continue
		}
		stored, _ := att["stored"].(string)
		if stored == "" {
			continue
		}
		full, ok := safeJoin(filepath.Join(s.dataDir, "attachments", versionID), stored)
		if !ok {
			return "", "", fmt.Errorf("invalid attachment path")
		}
		if st, statErr := os.Stat(full); statErr != nil || st.IsDir() {
			return "", "", ErrNotFound
		}
		name, _ := att["name"].(string)
		return full, name, nil
	}
	return "", "", ErrNotFound
}

// ---------- decisions ----------

func (s *Studio) listDecisions(ctx context.Context) (map[string]Decision, []string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,work_id,version_label,COALESCE(compare_label,''),template,status,COALESCE(hub_ask,''),COALESCE(hub_state,''),COALESCE(sent_at,''),COALESCE(packet,''),COALESCE(fidelity,'captured'),question,recommendation,COALESCE(rationale,''),COALESCE(approve_effect,''),COALESCE(form,''),options_json,COALESCE(answer,''),COALESCE(answer_note,''),COALESCE(answer_summary,''),COALESCE(answered_at,''),created_at FROM decisions ORDER BY created_at DESC, rowid DESC`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := map[string]Decision{}
	var order []string
	for rows.Next() {
		var d Decision
		var optionsJSON, created string
		if err := rows.Scan(&d.ID, &d.WorkID, &d.VersionLabel, &d.CompareLabel, &d.Template, &d.Status, &d.HubAsk, &d.HubState, &d.SentAt, &d.Packet, &d.Fidelity, &d.Question, &d.Recommendation, &d.Rationale, &d.ApproveEffect, &d.Form, &optionsJSON, &d.Answer, &d.AnswerNote, &d.AnswerSummary, &d.AnsweredAt, &created); err != nil {
			return nil, nil, err
		}
		_ = json.Unmarshal([]byte(optionsJSON), &d.Options)
		if d.Options == nil {
			d.Options = []DecisionOption{}
		}
		out[d.ID] = d
		order = append(order, d.ID)
	}
	return out, order, rows.Err()
}

func (s *Studio) GetDecision(ctx context.Context, id string) (Decision, error) {
	m, order, err := s.listDecisions(ctx)
	if err != nil {
		return Decision{}, err
	}
	for _, did := range order {
		if did == id {
			return m[id], nil
		}
	}
	return Decision{}, ErrNotFound
}

type DecisionInput struct {
	RecordOnly     bool             `json:"recordOnly"`
	WorkID         string           `json:"workId"`
	VersionLabel   string           `json:"versionLabel"`
	CompareLabel   string           `json:"compareLabel"`
	Template       string           `json:"template"`
	Question       string           `json:"question"`
	Recommendation string           `json:"recommendation"`
	Rationale      string           `json:"rationale"`
	Packet         string           `json:"packet"`
	Fidelity       string           `json:"fidelity"`
	ApproveEffect  string           `json:"approveEffect"`
	Form           string           `json:"form"`
	Options        []DecisionOption `json:"options"`
	Send           bool             `json:"send"`
	DryRun         bool             `json:"dryRun"`
}

func (s *Studio) CreateDecision(ctx context.Context, in DecisionInput) (Decision, error) {
	if in.WorkID == "" || in.VersionLabel == "" {
		return Decision{}, fmt.Errorf("work and version are required")
	}
	w, err := s.GetWork(ctx, in.WorkID)
	if err != nil {
		return Decision{}, err
	}
	var target *Version
	for i := range w.Versions {
		if w.Versions[i].Label == in.VersionLabel {
			target = &w.Versions[i]
			break
		}
	}
	if target == nil {
		return Decision{}, fmt.Errorf("version %s not found on %s", in.VersionLabel, in.WorkID)
	}
	if strings.TrimSpace(in.Question) == "" || strings.TrimSpace(in.Recommendation) == "" {
		return Decision{}, fmt.Errorf("question and recommendation are required")
	}
	if in.Template == "" {
		in.Template = "ux-redesign"
	}
	if in.Fidelity == "" {
		in.Fidelity = "captured"
	}
	if in.CompareLabel == "" {
		in.CompareLabel = comparisonBase(w, target.Label)
	}
	if in.Packet == "" {
		in.Packet = fmt.Sprintf("work/%s/%s/BRIEF.md", w.ID, target.Label)
	}
	if in.Rationale == "" {
		in.Rationale = "The exact version and its capture evidence make the trade-off visible."
	}
	if in.ApproveEffect == "" {
		in.ApproveEffect = fmt.Sprintf("%s is marked approved and the packet is handed to the owning agent.", target.Label)
	}
	if len(in.Options) == 0 {
		in.Options = []DecisionOption{
			{Key: "approve", Label: "Approve direction", Effect: fmt.Sprintf("Marks %s approved; the packet goes to the owner.", target.Label)},
			{Key: "promising", Label: "Promising — fix first", Effect: fmt.Sprintf("Keeps %s in review; open findings route for fixes.", target.Label)},
			{Key: "needs-work", Label: "Needs work — keep as draft", Effect: fmt.Sprintf("Leaves %s as a draft; no downstream handoff.", target.Label)},
		}
	}
	id := fmt.Sprintf("dec_%d", time.Now().UnixNano())
	options, _ := json.Marshal(in.Options)
	status := "waiting"
	sentAt, hubAsk, hubState := "", "", ""
	if in.Send || in.DryRun {
		askID, sendErr := s.sendToHub(ctx, in, w, *target, id)
		if sendErr != nil {
			return Decision{}, sendErr
		}
		if in.DryRun {
			return Decision{Status: "dry-run", WorkID: w.ID, VersionLabel: target.Label, CompareLabel: in.CompareLabel, Question: in.Question, Recommendation: in.Recommendation, Rationale: in.Rationale, Options: in.Options, Template: in.Template, Fidelity: in.Fidelity, ApproveEffect: in.ApproveEffect}, nil
		}
		hubAsk, hubState, sentAt = askID, "pending", time.Now().UTC().Format("Jan 2 · 15:04")
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO decisions (id,work_id,version_label,compare_label,template,status,hub_ask,hub_state,sent_at,packet,fidelity,question,recommendation,rationale,approve_effect,form,options_json,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, in.WorkID, in.VersionLabel, in.CompareLabel, in.Template, status, hubAsk, hubState, sentAt, in.Packet, in.Fidelity, in.Question, in.Recommendation, in.Rationale, in.ApproveEffect, in.Form, string(options), nowISO())
	if err != nil {
		return Decision{}, err
	}
	if !in.Send && !in.RecordOnly && s.automatic(ctx).Decisions {
		// Send the original input so request-time extras (a decision form) survive; the
		// stored-decision path rebuilds the input from the row and would drop them.
		if askID, sendErr := s.sendToHub(ctx, in, w, *target, id); sendErr != nil {
			if _, err = s.db.ExecContext(ctx, "UPDATE decisions SET hub_state='failed' WHERE id=?", id); err != nil {
				return Decision{}, err
			}
		} else if _, err = s.db.ExecContext(ctx, "UPDATE decisions SET hub_ask=?, hub_state='pending', sent_at=? WHERE id=?", askID, time.Now().UTC().Format("Jan 2 · 15:04"), id); err != nil {
			return Decision{}, err
		}
	}
	return s.GetDecision(ctx, id)
}

// Only a declared or semantic predecessor represents a revision. For an
// unlinked option, a sibling can still be used for side-by-side comparison.
func comparisonBase(w Work, label string) string {
	sibling := ""
	for _, v := range w.Versions {
		if v.Label == label {
			if v.Revises != "" {
				return v.Revises
			}
		} else if sibling == "" {
			sibling = v.Label
		}
	}
	if prior, _ := revisionBase(w, label, ""); prior != "" {
		return prior
	}
	return sibling
}

func (s *Studio) AnswerDecision(ctx context.Context, id, answer string) (Decision, error) {
	return s.answerDecision(ctx, id, answer, answerMeta{})
}

type workPatch struct {
	Title        *string         `json:"title"`
	Target       *string         `json:"target"`
	Concept      json.RawMessage `json:"concept"`
	ProjectID    *string         `json:"projectId"`
	FormatLabel  *string         `json:"formatLabel"`
	ScopeLabel   *string         `json:"scopeLabel"`
	PrimaryLabel *string         `json:"primaryLabel"`
	Lifecycle    *string         `json:"lifecycle"`
	Archived     *bool           `json:"archived"`
}

func (s *Studio) versionEntry(ctx context.Context, id string) (string, string, error) {
	var media, entry string
	err := s.db.QueryRowContext(ctx, `SELECT media, COALESCE(entry_path,'') FROM versions WHERE id=?`, id).Scan(&media, &entry)
	return media, entry, err
}

func (s *Studio) workIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM works ORDER BY updated_at DESC, rowid DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Studio) workByTitle(ctx context.Context, title string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM works WHERE lower(trim(title))=lower(trim(?)) LIMIT 1`, title).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s *Studio) patchWork(ctx context.Context, id string, in workPatch) (Work, error) {
	if in.Lifecycle != nil {
		switch *in.Lifecycle {
		case "draft", "in_review", "revising", "implementing", "partially_delivered", "complete":
		default:
			return Work{}, errors.New("invalid work lifecycle")
		}
	}
	for _, v := range []*string{in.Title, in.Target, in.PrimaryLabel} {
		if v != nil {
			*v = strings.TrimSpace(*v)
		}
	}
	var concept *string
	if len(in.Concept) > 0 && string(in.Concept) != "null" {
		c := string(in.Concept)
		concept = &c
	}
	_, err := s.db.ExecContext(ctx, `UPDATE works SET title=COALESCE(?,title),target=COALESCE(?,target),
concept_json=COALESCE(?,concept_json), project_id=COALESCE(?,project_id),
format_label=COALESCE(?,format_label),scope_label=COALESCE(?,scope_label),
primary_label=COALESCE(?,primary_label), archived=COALESCE(?,archived), lifecycle=COALESCE(?,lifecycle),updated_at=? WHERE id=?`,
		in.Title, in.Target, concept, in.ProjectID, in.FormatLabel, in.ScopeLabel, in.PrimaryLabel, in.Archived, in.Lifecycle, nowISO(), id)
	if err != nil {
		return Work{}, err
	}
	s.notifyWork(ctx, id, "Work updated", false)
	return s.GetWork(ctx, id)
}

func (s *Studio) updateFindingDetails(ctx context.Context, id, fid, detail, fix, severity string) (Finding, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE findings SET detail=COALESCE(NULLIF(?,''),detail), fix=COALESCE(NULLIF(?,''),fix), severity=COALESCE(NULLIF(?,''),severity) WHERE version_id=? AND id=?`, detail, fix, severity, id, fid)
	if err != nil {
		return Finding{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Finding{}, ErrNotFound
	}
	return s.finding(ctx, id, fid)
}
