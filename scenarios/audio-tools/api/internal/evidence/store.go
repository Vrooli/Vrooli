package evidence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

type reader struct {
	db interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	}
}

// Recorder is the write surface used for both individual and batched producer imports.
type Recorder struct {
	db interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
}

// Store is the single SQLite evidence store. It is safe to open against the
// product database or an isolated proof database using the same schema.
type Store struct {
	reader
	Recorder
	db *sql.DB
}

// Open opens a SQLite database at path and ensures the evidence schema.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("evidence store requires a database path")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open evidence store: %w", err)
	}
	store := &Store{reader: reader{db}, Recorder: Recorder{db}, db: db}
	if err := store.EnsureSchema(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// Wrap adapts an existing database handle to the evidence store and ensures
// the schema is present.
func Wrap(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("evidence store requires a database handle")
	}
	store := &Store{reader: reader{db}, Recorder: Recorder{db}, db: db}
	if err := store.EnsureSchema(ctx); err != nil {
		return nil, err
	}
	return store, nil
}

// Close releases the underlying database handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DB exposes the handle for producer-record joins and read-only proofs.
func (s *Store) DB() *sql.DB { return s.db }

// EnsureSchema applies the declarative schema idempotently.
func (s *Store) EnsureSchema(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("evidence store is not open")
	}
	for _, stmt := range schemaStatements() {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("apply evidence schema: %w", err)
		}
	}
	return nil
}

// UpsertCase preserves the first source of a frozen case keyed by (job, case_key).
func (s Recorder) UpsertCase(ctx context.Context, c Case) (Case, error) {
	if c.Job == "" || strings.TrimSpace(c.CaseKey) == "" {
		return Case{}, errors.New("evidence case requires job and case_key")
	}
	if c.ID == "" {
		c.ID = "case-" + stableID(string(c.Job), c.CaseKey)
	}
	if c.CreatedAt == "" {
		c.CreatedAt = nowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO evidence_cases(id, job, case_key, source_ref, frozen, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(job, case_key) DO NOTHING`,
		c.ID, string(c.Job), c.CaseKey, c.SourceRef, boolInt(c.Frozen), c.CreatedAt)
	if err != nil {
		return Case{}, fmt.Errorf("upsert evidence case: %w", err)
	}
	return s.GetCase(ctx, c.Job, c.CaseKey)
}

// GetCase returns the case for a job and key.
func (s Recorder) GetCase(ctx context.Context, job Job, key string) (Case, error) {
	var c Case
	var frozen int
	err := s.db.QueryRowContext(ctx, `SELECT id, job, case_key, source_ref, frozen, created_at
		FROM evidence_cases WHERE job = ? AND case_key = ?`, string(job), key).
		Scan(&c.ID, &c.Job, &c.CaseKey, &c.SourceRef, &frozen, &c.CreatedAt)
	if err != nil {
		return Case{}, err
	}
	c.Frozen = frozen != 0
	return c, nil
}

// InsertTake stores one take idempotently by producer_ref. If the producer_ref
// already exists, the existing take is returned so re-ingesting producer
// records never duplicates evidence.
func (s Recorder) InsertTake(ctx context.Context, t Take) (Take, error) {
	if t.CaseID == "" || t.Job == "" || t.RouteID == "" || t.ProducerRef == "" {
		return Take{}, errors.New("evidence take requires case_id, job, route_id and producer_ref")
	}
	if t.ID == "" {
		t.ID = "take-" + stableID(t.ProducerRef)
	}
	if t.Platform == "" {
		t.Platform = "linux/amd64"
	}
	if t.Condition == "" {
		t.Condition = "unknown"
	}
	if t.CreatedAt == "" {
		t.CreatedAt = nowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO evidence_takes(
		id, case_id, job, route_id, platform, condition, fingerprint, producer_ref, latency_ms, audio_path, metadata_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(producer_ref) DO NOTHING`,
		t.ID, t.CaseID, string(t.Job), t.RouteID, t.Platform, t.Condition, t.Fingerprint,
		t.ProducerRef, t.LatencyMs, t.AudioPath, marshalJSON(t.Metadata), t.CreatedAt)
	if err != nil {
		return Take{}, fmt.Errorf("insert evidence take: %w", err)
	}
	return s.GetTakeByProducerRef(ctx, t.ProducerRef)
}

// GetTakeByProducerRef returns one take by its producer identity.
func (s Recorder) GetTakeByProducerRef(ctx context.Context, producerRef string) (Take, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, case_id, job, route_id, platform, condition, fingerprint,
		producer_ref, latency_ms, audio_path, metadata_json, created_at
		FROM evidence_takes WHERE producer_ref = ?`, producerRef)
	return scanTake(row)
}

func scanTake(row interface{ Scan(...any) error }) (Take, error) {
	var t Take
	var job, metadata string
	err := row.Scan(&t.ID, &t.CaseID, &job, &t.RouteID, &t.Platform, &t.Condition, &t.Fingerprint,
		&t.ProducerRef, &t.LatencyMs, &t.AudioPath, &metadata, &t.CreatedAt)
	if err != nil {
		return Take{}, err
	}
	t.Job = Job(job)
	t.Metadata = unmarshalJSONObject(metadata)
	return t, nil
}

// Record commits a group of cases, takes and readings together. No partial
// cohort becomes visible, even if the last producer fails validation.
func (s *Store) Record(ctx context.Context, write func(Recorder) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := write(Recorder{tx}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ReplaceReadings(ctx context.Context, takeID string, readings []Reading) error {
	return s.Record(ctx, func(batch Recorder) error {
		return batch.ReplaceReadings(ctx, takeID, readings)
	})
}

func (s Recorder) ReplaceReadings(ctx context.Context, takeID string, readings []Reading) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM evidence_readings WHERE take_id = ?`, takeID); err != nil {
		return fmt.Errorf("clear readings: %w", err)
	}
	for _, r := range readings {
		if r.ObservedAt == "" {
			r.ObservedAt = nowRFC3339()
		}
		if r.ID == "" {
			r.ID = "reading-" + stableID(takeID, r.SensorID, r.Metric)
		}
		if _, err := s.db.ExecContext(ctx, `INSERT INTO evidence_readings(
			id, take_id, sensor_id, metric, value, passed, kind, detail_json, observed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.ID, takeID, r.SensorID, r.Metric, r.Value, boolInt(r.Passed), r.Kind, marshalJSON(r.Detail), r.ObservedAt); err != nil {
			return fmt.Errorf("insert reading %s/%s: %w", r.SensorID, r.Metric, err)
		}
	}
	return nil
}

// ListReadings returns all readings for a take ordered by sensor and metric.
func (s reader) ListReadings(ctx context.Context, takeID string) ([]Reading, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, take_id, sensor_id, metric, value, passed, kind, detail_json, observed_at
		FROM evidence_readings WHERE take_id = ? ORDER BY sensor_id, metric`, takeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Reading
	for rows.Next() {
		var r Reading
		var passed int
		var detail string
		if err := rows.Scan(&r.ID, &r.TakeID, &r.SensorID, &r.Metric, &r.Value, &passed, &r.Kind, &detail, &r.ObservedAt); err != nil {
			return nil, err
		}
		r.Passed = passed != 0
		r.Detail = unmarshalJSONObject(detail)
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteRouteReadings removes a route's readings for a job, leaving takes and
// cases intact. The next selection demotes the route with no code change.
func (s *Store) DeleteRouteReadings(ctx context.Context, job Job, routeID string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM evidence_readings WHERE take_id IN
		(SELECT id FROM evidence_takes WHERE job = ? AND route_id = ?)`, string(job), routeID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListTakes returns takes filtered by job/platform/condition (empty filters
// match every value), ordered by observed time then insertion order.
func (s reader) ListTakes(ctx context.Context, job Job, platform, condition string) ([]Take, error) {
	q := `SELECT id, case_id, job, route_id, platform, condition, fingerprint, producer_ref,
		latency_ms, audio_path, metadata_json, created_at FROM evidence_takes WHERE 1=1`
	var args []any
	if job != "" {
		q += ` AND job = ?`
		args = append(args, string(job))
	}
	if platform != "" {
		q += ` AND platform = ?`
		args = append(args, platform)
	}
	if condition != "" {
		q += ` AND condition = ?`
		args = append(args, condition)
	}
	q += ` ORDER BY julianday(created_at), rowid`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Take
	for rows.Next() {
		t, err := scanTake(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RecordPick stores one operator blind-pair preference. Route ids are copied
// from the takes so the choice formula can read them without a join.
func (s *Store) RecordPick(ctx context.Context, pick OperatorPick) (OperatorPick, error) {
	if pick.Job == "" || pick.WinnerTakeID == "" || pick.LoserTakeID == "" || pick.Operator == "" {
		return OperatorPick{}, errors.New("operator pick requires job, winner/loser takes and operator")
	}
	if pick.WinnerTakeID == pick.LoserTakeID {
		return OperatorPick{}, errors.New("operator pick cannot choose the same take twice")
	}
	winner, err := s.getTakeByID(ctx, pick.WinnerTakeID)
	if err != nil {
		return OperatorPick{}, fmt.Errorf("winner take: %w", err)
	}
	loser, err := s.getTakeByID(ctx, pick.LoserTakeID)
	if err != nil {
		return OperatorPick{}, fmt.Errorf("loser take: %w", err)
	}
	if winner.Platform != loser.Platform || winner.Condition != loser.Condition || winner.CaseID != loser.CaseID || winner.RouteID == loser.RouteID {
		return OperatorPick{}, errors.New("operator pick requires matched takes on different routes")
	}
	if winner.Job != pick.Job || loser.Job != pick.Job {
		return OperatorPick{}, errors.New("operator pick takes must belong to the picked job")
	}
	pick.WinnerRouteID = winner.RouteID
	pick.LoserRouteID = loser.RouteID
	if pick.PickedAt == "" {
		pick.PickedAt = nowRFC3339()
	}
	if pick.ID == "" {
		pick.ID = "pick-" + stableID(string(pick.Job), pick.WinnerTakeID, pick.LoserTakeID, pick.Operator, pick.PickedAt)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO evidence_operator_picks(
		id, job, winner_take_id, loser_take_id, winner_route_id, loser_route_id, note, operator, picked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pick.ID, string(pick.Job), pick.WinnerTakeID, pick.LoserTakeID, pick.WinnerRouteID, pick.LoserRouteID,
		pick.Note, pick.Operator, pick.PickedAt)
	if err != nil {
		return OperatorPick{}, fmt.Errorf("record operator pick: %w", err)
	}
	return pick, nil
}

func (s *Store) getTakeByID(ctx context.Context, id string) (Take, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, case_id, job, route_id, platform, condition, fingerprint,
		producer_ref, latency_ms, audio_path, metadata_json, created_at FROM evidence_takes WHERE id = ?`, id)
	return scanTake(row)
}

// ListPicks returns operator picks for a job.
func (s reader) ListPicks(ctx context.Context, job Job) ([]OperatorPick, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, job, winner_take_id, loser_take_id, winner_route_id,
		loser_route_id, note, operator, picked_at FROM evidence_operator_picks WHERE job = ? ORDER BY picked_at, id`, string(job))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OperatorPick
	for rows.Next() {
		var p OperatorPick
		var jobName string
		if err := rows.Scan(&p.ID, &jobName, &p.WinnerTakeID, &p.LoserTakeID, &p.WinnerRouteID,
			&p.LoserRouteID, &p.Note, &p.Operator, &p.PickedAt); err != nil {
			return nil, err
		}
		p.Job = Job(jobName)
		out = append(out, p)
	}
	return out, rows.Err()
}

// RecordFallback counts each live decision. An explicit event reference
// (e.g. a usage row) keeps imports idempotent across retries.
func (s *Store) RecordFallback(ctx context.Context, f Fallback) (Fallback, error) {
	if f.Job == "" || strings.TrimSpace(f.Cause) == "" || strings.TrimSpace(f.Source) == "" {
		return Fallback{}, errors.New("fallback requires job, cause and source")
	}
	if f.Platform == "" {
		f.Platform = "linux/amd64"
	}
	if f.Condition == "" {
		f.Condition = "unknown"
	}
	if f.SourceRef == "" {
		f.SourceRef = f.ID
		if f.SourceRef == "" {
			f.SourceRef = uuid.NewString()
		}
	}
	if f.CreatedAt == "" {
		f.CreatedAt = nowRFC3339()
	}
	if f.ID == "" {
		f.ID = "fallback-" + stableID(string(f.Job), f.Platform, f.Condition, f.RequestedRouteID, f.FallbackRouteID, f.Cause, f.Source, f.SourceRef)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO evidence_fallbacks(
		id, job, platform, condition, requested_route_id, fallback_route_id, cause, source, source_ref, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(source, source_ref, fallback_route_id, cause) DO NOTHING`,
		f.ID, string(f.Job), f.Platform, f.Condition, f.RequestedRouteID, f.FallbackRouteID, f.Cause,
		f.Source, f.SourceRef, f.CreatedAt)
	if err != nil {
		return Fallback{}, fmt.Errorf("record fallback: %w", err)
	}
	row := s.db.QueryRowContext(ctx, `SELECT id, job, platform, condition, requested_route_id, fallback_route_id,
		cause, source, source_ref, created_at FROM evidence_fallbacks
		WHERE source = ? AND source_ref = ? AND fallback_route_id = ? AND cause = ?`,
		f.Source, f.SourceRef, f.FallbackRouteID, f.Cause)
	var out Fallback
	var jobName string
	if err := row.Scan(&out.ID, &jobName, &out.Platform, &out.Condition, &out.RequestedRouteID, &out.FallbackRouteID,
		&out.Cause, &out.Source, &out.SourceRef, &out.CreatedAt); err != nil {
		return Fallback{}, err
	}
	out.Job = Job(jobName)
	return out, nil
}

// ListFallbacks returns recorded fallbacks for a job (empty job matches all).
func (s *Store) ListFallbacks(ctx context.Context, job Job) ([]Fallback, error) {
	q := `SELECT id, job, platform, condition, requested_route_id, fallback_route_id, cause, source, source_ref, created_at
		FROM evidence_fallbacks`
	var args []any
	if job != "" {
		q += ` WHERE job = ?`
		args = append(args, string(job))
	}
	q += ` ORDER BY created_at, id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Fallback
	for rows.Next() {
		var f Fallback
		var jobName string
		if err := rows.Scan(&f.ID, &jobName, &f.Platform, &f.Condition, &f.RequestedRouteID, &f.FallbackRouteID,
			&f.Cause, &f.Source, &f.SourceRef, &f.CreatedAt); err != nil {
			return nil, err
		}
		f.Job = Job(jobName)
		out = append(out, f)
	}
	return out, rows.Err()
}

// RecordCanaryRun stores one canary evaluation.
func (s *Store) RecordCanaryRun(ctx context.Context, run CanaryRun) (CanaryRun, error) {
	if run.Job == "" || run.Platform == "" || run.Condition == "" || run.Status == "" {
		return CanaryRun{}, errors.New("canary run requires job, platform, condition and status")
	}
	if run.RunAt == "" {
		run.RunAt = nowRFC3339()
	}
	if run.ID == "" {
		run.ID = "canary-" + stableID(string(run.Job), run.Platform, run.Condition, run.Trigger, run.RunAt)
	}
	table, _ := json.Marshal(run.Table)
	if len(table) == 0 || string(table) == "null" {
		table = []byte("{}")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO evidence_canary_runs(
		id, job, platform, condition, previous_condition, device_class, trigger, status, changed, table_json, reason, run_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, string(run.Job), run.Platform, run.Condition, run.PreviousCondition, run.DeviceClass,
		run.Trigger, run.Status, boolInt(run.Changed), string(table), run.Reason, run.RunAt)
	if err != nil {
		return CanaryRun{}, fmt.Errorf("record canary run: %w", err)
	}
	return run, nil
}

// LatestCanaryRun returns the most recent canary run for a job and platform.
func (s *Store) LatestCanaryRun(ctx context.Context, job Job, platform string) (*CanaryRun, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, job, platform, condition, previous_condition, device_class,
		trigger, status, changed, table_json, reason, run_at
		FROM evidence_canary_runs WHERE job = ? AND platform = ? ORDER BY run_at DESC, id DESC LIMIT 1`,
		string(job), platform)
	var run CanaryRun
	var jobName, table string
	var changed int
	if err := row.Scan(&run.ID, &jobName, &run.Platform, &run.Condition, &run.PreviousCondition, &run.DeviceClass,
		&run.Trigger, &run.Status, &changed, &table, &run.Reason, &run.RunAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	run.Job = Job(jobName)
	run.Changed = changed != 0
	run.Table = unmarshalJSONObject(table)
	return &run, nil
}

// ListCanaryRuns returns canary runs for a job ordered oldest first.
func (s *Store) ListCanaryRuns(ctx context.Context, job Job, platform string) ([]CanaryRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, job, platform, condition, previous_condition, device_class,
		trigger, status, changed, table_json, reason, run_at
		FROM evidence_canary_runs WHERE job = ? AND platform = ? ORDER BY run_at, id`, string(job), platform)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CanaryRun
	for rows.Next() {
		var run CanaryRun
		var jobName, table string
		var changed int
		if err := rows.Scan(&run.ID, &jobName, &run.Platform, &run.Condition, &run.PreviousCondition, &run.DeviceClass,
			&run.Trigger, &run.Status, &changed, &table, &run.Reason, &run.RunAt); err != nil {
			return nil, err
		}
		run.Job = Job(jobName)
		run.Changed = changed != 0
		run.Table = unmarshalJSONObject(table)
		out = append(out, run)
	}
	return out, rows.Err()
}

// UpsertRouteProfile stores a measured cold/warm/peak profile row.
func (s *Store) UpsertRouteProfile(ctx context.Context, p RouteProfile) error {
	return s.UpsertRouteProfiles(ctx, []RouteProfile{p})
}

// UpsertRouteProfiles commits one measurement run without mixing phases
// from an interrupted refresh with earlier measurements.
func (s *Store) UpsertRouteProfiles(ctx context.Context, profiles []RouteProfile) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range profiles {
		if strings.TrimSpace(p.Platform) == "" || strings.TrimSpace(p.Condition) == "" {
			return errors.New("route profile requires route_id, platform, condition and phase")
		}
		if p.MeasuredAt == "" {
			p.MeasuredAt = nowRFC3339()
		}
		if err := p.validate(); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO evidence_route_profiles(
		route_id, platform, condition, phase, latency_ms, memory_mb, disk_mb, cost_micros, source, measured_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(route_id, platform, condition, phase) DO UPDATE SET
			latency_ms=excluded.latency_ms, memory_mb=excluded.memory_mb, disk_mb=excluded.disk_mb,
			cost_micros=excluded.cost_micros, source=excluded.source, measured_at=excluded.measured_at`,
			p.RouteID, p.Platform, p.Condition, p.Phase, p.LatencyMs, p.MemoryMB, p.DiskMB, p.CostMicros, p.Source, p.MeasuredAt)
		if err != nil {
			return fmt.Errorf("upsert route profile: %w", err)
		}
	}
	return tx.Commit()
}

// ListRouteProfiles returns profile rows ordered deterministically.
func (s *Store) ListRouteProfiles(ctx context.Context) ([]RouteProfile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT route_id, platform, condition, phase, latency_ms, memory_mb,
		disk_mb, cost_micros, source, measured_at FROM evidence_route_profiles
		ORDER BY route_id, platform, condition, phase`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RouteProfile
	for rows.Next() {
		var p RouteProfile
		if err := rows.Scan(&p.RouteID, &p.Platform, &p.Condition, &p.Phase, &p.LatencyMs, &p.MemoryMB,
			&p.DiskMB, &p.CostMicros, &p.Source, &p.MeasuredAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// TakeWithReadings bundles a take with its current readings.
type TakeWithReadings struct {
	CaseKey  string    `json:"case_key"`
	Take     Take      `json:"take"`
	Readings []Reading `json:"readings"`
}

// RouteEvidence aggregates the latest take per case for one route in one
// job/platform/condition cell.
type RouteEvidence struct {
	RouteID        string               `json:"route_id"`
	Platform       string               `json:"platform"`
	Condition      string               `json:"condition"`
	HasReadings    bool                 `json:"has_readings"`
	DefectPassed   bool                 `json:"defect_passed"`
	DefectFailures []string             `json:"defect_failures,omitempty"`
	Takes          []TakeWithReadings   `json:"takes"`
	MetricValues   map[string][]float64 `json:"-"`
}

// RouteEvidence builds the candidate evidence for a job/platform/condition
// cell. For each route, only the newest take per case contributes.
func (s reader) RouteEvidence(ctx context.Context, job Job, platform, condition string) ([]RouteEvidence, error) {
	takes, err := s.ListTakes(ctx, job, platform, condition)
	if err != nil {
		return nil, err
	}
	latest := map[string]map[string]Take{}
	for _, t := range takes {
		if latest[t.RouteID] == nil {
			latest[t.RouteID] = map[string]Take{}
		}
		// RFC3339 offsets and variable-length fractions do not sort as
		// text. SQLite orders by instant and insertion, at millisecond
		// precision. Preserve nanoseconds inside the same millisecond.
		if prev, ok := latest[t.RouteID][t.CaseID]; ok {
			when, _ := time.Parse(time.RFC3339Nano, t.CreatedAt)
			prior, _ := time.Parse(time.RFC3339Nano, prev.CreatedAt)
			if when.Before(prior) {
				continue
			}
		}
		latest[t.RouteID][t.CaseID] = t
	}
	byTake := map[string]*TakeWithReadings{}
	out := make([]RouteEvidence, 0, len(latest))
	for route, cases := range latest {
		ev := RouteEvidence{RouteID: route, Platform: platform, Condition: condition, DefectPassed: true, MetricValues: map[string][]float64{}, Takes: make([]TakeWithReadings, 0, len(cases))}
		for _, t := range cases {
			ev.Takes = append(ev.Takes, TakeWithReadings{Take: t})
		}
		sort.Slice(ev.Takes, func(i, j int) bool { return ev.Takes[i].Take.CaseID < ev.Takes[j].Take.CaseID })
		for i := range ev.Takes {
			tr := &ev.Takes[i]
			byTake[tr.Take.ID] = tr
		}
		out = append(out, ev)
	}
	// One scan for the cell instead of a round trip per clip. A missing case
	// or changed frozen flag invalidates the qualification as well.
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,coalesce(c.case_key,''),coalesce(c.frozen,0),r.id,r.sensor_id,r.metric,r.value,r.passed,r.kind,r.detail_json,r.observed_at
      FROM evidence_takes t LEFT JOIN evidence_cases c ON t.case_id=c.id AND t.job=c.job
      JOIN evidence_readings r ON r.take_id=t.id
      WHERE t.job=? AND t.platform=? AND t.condition=? ORDER BY t.id,r.sensor_id,r.metric`, job, platform, condition)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Reading
		var detail, key string
		var frozen bool
		if err := rows.Scan(&r.TakeID, &key, &frozen, &r.ID, &r.SensorID, &r.Metric, &r.Value, &r.Passed, &r.Kind, &detail, &r.ObservedAt); err != nil {
			return nil, err
		}
		if tr := byTake[r.TakeID]; tr != nil {
			if frozen {
				tr.CaseKey = key
			}
			r.Detail = unmarshalJSONObject(detail)
			tr.Readings = append(tr.Readings, r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		ev := &out[i]
		for _, tr := range ev.Takes {
			for _, r := range tr.Readings {
				ev.HasReadings = true
				ev.MetricValues[r.Metric] = append(ev.MetricValues[r.Metric], r.Value)
				if r.Kind == "defect_floor" && !r.Passed {
					ev.DefectPassed = false
					ev.DefectFailures = append(ev.DefectFailures, r.Metric)
				}
			}
		}
		sort.Strings(ev.DefectFailures)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RouteID < out[j].RouteID })
	return out, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// Ping verifies the store is reachable.
func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Now returns the store's time helper for callers recording consistent rows.
func Now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// RouteRejection applies across cells for a versioned route ID. A new take
// or operator preference cannot undo a failed qualification.
type RouteRejection struct {
	Job          Job    `json:"job"`
	RouteID      string `json:"route_id"`
	Version      string `json:"version"`
	ResultSHA256 string `json:"result_sha256"`
	Reason       string `json:"reason"`
}

func (s reader) ListRouteRejections(ctx context.Context, job Job) ([]RouteRejection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT job,route_id,version,result_sha256,reason FROM evidence_route_rejections WHERE ?='' OR job=? ORDER BY job,route_id,version,result_sha256`, job, job)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RouteRejection
	for rows.Next() {
		var r RouteRejection
		if err := rows.Scan(&r.Job, &r.RouteID, &r.Version, &r.ResultSHA256, &r.Reason); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
