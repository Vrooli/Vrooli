package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type StageCheck struct {
	Type              string   `json:"type"`
	Path              string   `json:"path,omitempty"`
	VersionPath       string   `json:"version_path,omitempty"`
	RatingPath        string   `json:"rating_path,omitempty"`
	DecisionPath      string   `json:"decision_path,omitempty"`
	Message           string   `json:"message,omitempty"`
	MinRating         *float64 `json:"min_rating,omitempty"`
	AllowedDecisions  []string `json:"allowed_decisions,omitempty"`
	FlagshipMinRating *float64 `json:"flagship_min_rating,omitempty"`
	FlagshipDecisions []string `json:"flagship_decisions,omitempty"`
}

type StageDef struct {
	ID          string       `json:"id"`
	Order       int          `json:"order"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Gate        string       `json:"gate"`
	Required    []string     `json:"required"`
	Checks      []StageCheck `json:"checks"`
	Outputs     []string     `json:"outputs"`
	UpdatedAt   string       `json:"updated_at,omitempty"`
}

type StyleDimensionRecord struct {
	Kind        string         `json:"kind"`
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Guidance    string         `json:"guidance,omitempty"`
	Mechanism   string         `json:"mechanism,omitempty"`
	Suits       []string       `json:"suits,omitempty"`
	Payload     map[string]any `json:"payload,omitempty"`
	UpdatedAt   string         `json:"updated_at,omitempty"`
}

type OutcomeRecord struct {
	ProductionID    string         `json:"production_id"`
	ProductionTitle string         `json:"production_title"`
	Campaign        string         `json:"campaign"`
	FormatKey       string         `json:"format_key"`
	VariantID       string         `json:"variant_id"`
	Axis            string         `json:"axis"`
	Value           string         `json:"value"`
	Status          string         `json:"status"`
	Outcome         map[string]any `json:"outcome"`
	UpdatedAt       string         `json:"updated_at"`
}

type HookRecord struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Mechanism     string   `json:"mechanism"`
	Template      string   `json:"template"`
	Steps         []string `json:"steps"`
	UseFor        []string `json:"use_for"`
	Evidence      string   `json:"evidence"`
	EvidenceGrade string   `json:"evidence_grade"`
	Source        string   `json:"source"`
	UpdatedAt     string   `json:"updated_at,omitempty"`
}

type AdFormatSample struct {
	Analysed      int       `json:"analysed,omitempty"`
	Timed         int       `json:"timed,omitempty"`
	MedianLengthS float64   `json:"median_length_s,omitempty"`
	QuartilesS    []float64 `json:"quartiles_s,omitempty"`
	SpokenHookPct int       `json:"spoken_hook_pct,omitempty"`
	NoCTAPct      int       `json:"no_cta_pct,omitempty"`
}

type AdFormatRecord struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Family          string         `json:"family"`
	Medium          []string       `json:"medium"`
	MediumStated    *bool          `json:"medium_stated,omitempty"`
	Funnel          string         `json:"funnel"`
	Description     string         `json:"description"`
	UseWhen         string         `json:"use_when"`
	Mechanics       []string       `json:"mechanics"`
	Evidence        string         `json:"evidence"`
	EvidenceGrade   string         `json:"evidence_grade,omitempty"`
	HitRatePct      float64        `json:"hit_rate_pct,omitempty"`
	LeaderboardRank int            `json:"leaderboard_rank,omitempty"`
	SpendUse        float64        `json:"spend_use,omitempty"`
	Sample          AdFormatSample `json:"sample,omitempty"`
	PolicyNote      string         `json:"policy_note,omitempty"`
	Source          string         `json:"source"`
	UpdatedAt       string         `json:"updated_at,omitempty"`
}

type VariantAxis struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Values      []string `json:"values"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

type Production struct {
	ID            string              `json:"id"`
	Title         string              `json:"title"`
	Summary       string              `json:"summary"`
	Campaign      string              `json:"campaign"`
	Product       string              `json:"product"`
	Category      string              `json:"category"`
	Lane          string              `json:"lane"`
	FormatKey     string              `json:"format_key"`
	AdFormat      string              `json:"ad_format"`
	HookArchetype string              `json:"hook_archetype"`
	Objective     string              `json:"objective"`
	Audience      string              `json:"audience"`
	Offer         string              `json:"offer"`
	SuccessMetric string              `json:"success_metric"`
	Status        string              `json:"status"`
	Stage         string              `json:"stage"`
	Seed          int64               `json:"seed"`
	Posture       string              `json:"posture"`
	Guidance      map[string]any      `json:"guidance"`
	StyleCard     map[string]any      `json:"style_card"`
	Brief         map[string]any      `json:"brief"`
	Plan          map[string]any      `json:"plan"`
	CreatedAt     string              `json:"created_at"`
	UpdatedAt     string              `json:"updated_at"`
	Stages        []ProductionStage   `json:"stages,omitempty"`
	Variants      []ProductionVariant `json:"variants,omitempty"`
}

// AutomaticStyle marks a draw until the producer selects a direction.
// Passing a stage says nothing about acceptance of individual suggestions.
func (p *Production) AutomaticStyle() bool {
	return p.StyleCard["draw_seed"] != nil && p.Plan["selected_direction"] == nil
}

// ChosenHook distinguishes a requested opening from a generated one retained
// on the production for replay and display.
func (p *Production) ChosenHook() string {
	pins, _ := p.StyleCard["pins"].(map[string]any)
	if p.AutomaticStyle() && p.StyleCard["hook_archetype"] == p.HookArchetype && pins["hook_archetype"] == nil {
		return ""
	}
	return p.HookArchetype
}

type ProductionStage struct {
	ProductionID string         `json:"production_id"`
	Stage        string         `json:"stage"`
	Status       string         `json:"status"`
	Artifact     map[string]any `json:"artifact"`
	Gate         map[string]any `json:"gate"`
	UpdatedAt    string         `json:"updated_at"`
}

type ProductionVariant struct {
	ID           string         `json:"id"`
	ProductionID string         `json:"production_id"`
	Axis         string         `json:"axis"`
	Value        string         `json:"value"`
	Notes        string         `json:"notes"`
	Status       string         `json:"status"`
	Outcome      map[string]any `json:"outcome"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
}

type CapabilityRecord struct {
	ID          string         `json:"id"`
	Skill       string         `json:"skill"`
	Name        string         `json:"name"`
	Concern     string         `json:"concern"`
	Description string         `json:"description"`
	Purpose     string         `json:"purpose"`
	Selection   map[string]any `json:"selection,omitempty"`
	Routes      []any          `json:"routes,omitempty"`
	Record      map[string]any `json:"-"`
	UpdatedAt   string         `json:"updated_at,omitempty"`
}

type AdapterRecord struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Kind                string   `json:"kind"`
	OwnerType           string   `json:"owner_type"`
	Owner               string   `json:"owner"`
	Description         string   `json:"description"`
	Capabilities        []string `json:"capabilities"`
	Inputs              []string `json:"inputs"`
	Outputs             []string `json:"outputs"`
	AspectRatios        []string `json:"aspect_ratios"`
	DeterministicSeed   bool     `json:"deterministic_seed"`
	SourceProjectExport bool     `json:"source_project_export"`
	RenderReceipts      bool     `json:"render_receipts"`
	Cost                string   `json:"cost"`
	Status              string   `json:"status"`
	Notes               string   `json:"notes"`
	UpdatedAt           string   `json:"updated_at,omitempty"`
}

func (s *Store) initProductions(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS pipeline_stages (
			id TEXT PRIMARY KEY,
			order_num INTEGER NOT NULL,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			gate TEXT NOT NULL DEFAULT '',
			required_json TEXT NOT NULL DEFAULT '[]',
			checks_json TEXT NOT NULL DEFAULT '[]',
			outputs_json TEXT NOT NULL DEFAULT '[]',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS style_dimensions (
			kind TEXT NOT NULL,
			id TEXT NOT NULL,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			guidance TEXT NOT NULL DEFAULT '',
			mechanism TEXT NOT NULL DEFAULT '',
			suits_json TEXT NOT NULL DEFAULT '[]',
			payload_json TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL,
			PRIMARY KEY (kind, id)
		);`,
		`CREATE TABLE IF NOT EXISTS hooks (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			mechanism TEXT NOT NULL DEFAULT '',
			template TEXT NOT NULL DEFAULT '',
			steps_json TEXT NOT NULL DEFAULT '[]',
			use_for_json TEXT NOT NULL DEFAULT '[]',
			evidence TEXT NOT NULL DEFAULT '',
			evidence_grade TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS ad_formats (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			family TEXT NOT NULL DEFAULT '',
			medium_json TEXT NOT NULL DEFAULT '[]',
			medium_stated INTEGER NOT NULL DEFAULT 0,
			funnel TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			use_when TEXT NOT NULL DEFAULT '',
			mechanics_json TEXT NOT NULL DEFAULT '[]',
			evidence TEXT NOT NULL DEFAULT '',
			evidence_grade TEXT NOT NULL DEFAULT '',
			hit_rate_pct REAL NOT NULL DEFAULT 0,
			leaderboard_rank INTEGER NOT NULL DEFAULT 0,
			spend_use REAL NOT NULL DEFAULT 0,
			sample_json TEXT NOT NULL DEFAULT '{}',
			policy_note TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS variant_axes (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			values_json TEXT NOT NULL DEFAULT '[]',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS adapters (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT '',
			owner_type TEXT NOT NULL DEFAULT '',
			owner TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			capabilities_json TEXT NOT NULL DEFAULT '[]',
			inputs_json TEXT NOT NULL DEFAULT '[]',
			outputs_json TEXT NOT NULL DEFAULT '[]',
			aspect_ratios_json TEXT NOT NULL DEFAULT '[]',
			deterministic_seed INTEGER NOT NULL DEFAULT 0,
			source_project_export INTEGER NOT NULL DEFAULT 0,
			render_receipts INTEGER NOT NULL DEFAULT 0,
			cost TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			notes TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS capabilities (
			id TEXT PRIMARY KEY,
			skill TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			concern TEXT NOT NULL DEFAULT '',
			description TEXT NOT NULL DEFAULT '',
			purpose TEXT NOT NULL DEFAULT '',
			record_json TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS channels (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			record_json TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS production_kits (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			record_json TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS productions (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			campaign TEXT NOT NULL DEFAULT '',
			product TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT '',
			lane TEXT NOT NULL DEFAULT '',
			format_key TEXT NOT NULL DEFAULT '',
			ad_format TEXT NOT NULL DEFAULT '',
			hook_archetype TEXT NOT NULL DEFAULT '',
			objective TEXT NOT NULL DEFAULT '',
			audience TEXT NOT NULL DEFAULT '',
			offer TEXT NOT NULL DEFAULT '',
			success_metric TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			stage TEXT NOT NULL DEFAULT 'brief',
			seed INTEGER NOT NULL DEFAULT 1,
			posture TEXT NOT NULL DEFAULT '',
			guidance_json TEXT NOT NULL DEFAULT '{}',
			style_card_json TEXT NOT NULL DEFAULT '{}',
			brief_json TEXT NOT NULL DEFAULT '{}',
			plan_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_productions_campaign ON productions(campaign);`,
		`CREATE TABLE IF NOT EXISTS production_stages (
			production_id TEXT NOT NULL REFERENCES productions(id) ON DELETE CASCADE,
			stage TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			artifact_json TEXT NOT NULL DEFAULT '{}',
			gate_json TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL,
			PRIMARY KEY (production_id, stage)
		);`,
		`CREATE TABLE IF NOT EXISTS production_variants (
			id TEXT PRIMARY KEY,
			production_id TEXT NOT NULL REFERENCES productions(id) ON DELETE CASCADE,
			axis TEXT NOT NULL,
			value TEXT NOT NULL,
			notes TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'planned',
			outcome_json TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(production_id, axis, value)
		);`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("init production schema: %w", err)
		}
	}
	if err := s.ensureColumn(ctx, "pipeline_stages", "checks_json", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return fmt.Errorf("ensure pipeline_stages.checks_json: %w", err)
	}
	for _, col := range [][2]string{
		{"posture", "TEXT NOT NULL DEFAULT ''"},
		{"guidance_json", "TEXT NOT NULL DEFAULT '{}'"},
	} {
		if err := s.ensureColumn(ctx, "productions", col[0], col[1]); err != nil {
			return fmt.Errorf("ensure productions.%s: %w", col[0], err)
		}
	}
	for _, col := range [][2]string{
		{"medium_stated", "INTEGER NOT NULL DEFAULT 0"},
		{"evidence_grade", "TEXT NOT NULL DEFAULT ''"},
		{"hit_rate_pct", "REAL NOT NULL DEFAULT 0"},
		{"leaderboard_rank", "INTEGER NOT NULL DEFAULT 0"},
		{"spend_use", "REAL NOT NULL DEFAULT 0"},
		{"sample_json", "TEXT NOT NULL DEFAULT '{}'"},
	} {
		if err := s.ensureColumn(ctx, "ad_formats", col[0], col[1]); err != nil {
			return fmt.Errorf("ensure ad_formats.%s: %w", col[0], err)
		}
	}
	return nil
}

func (s *Store) ensureColumn(ctx context.Context, table, column, definition string) error {
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `ALTER TABLE `+table+` ADD COLUMN `+column+` `+definition)
	return err
}

func (s *Store) UpsertStageDef(ctx context.Context, d StageDef) error {
	req, _ := json.Marshal(d.Required)
	checks := d.Checks
	if checks == nil {
		checks = []StageCheck{}
	}
	checksJSON, _ := json.Marshal(checks)
	out, _ := json.Marshal(d.Outputs)
	d.UpdatedAt = now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO pipeline_stages(id,order_num,name,description,gate,required_json,checks_json,outputs_json,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET order_num=excluded.order_num, name=excluded.name, description=excluded.description,
			gate=excluded.gate, required_json=excluded.required_json, checks_json=excluded.checks_json,
			outputs_json=excluded.outputs_json, updated_at=excluded.updated_at`,
		d.ID, d.Order, d.Name, d.Description, d.Gate, string(req), string(checksJSON), string(out), d.UpdatedAt)
	return err
}

func (s *Store) ListStageDefs(ctx context.Context) ([]StageDef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,order_num,name,description,gate,required_json,checks_json,outputs_json,updated_at FROM pipeline_stages ORDER BY order_num, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StageDef{}
	for rows.Next() {
		var d StageDef
		var req, checks, outputs string
		if err := rows.Scan(&d.ID, &d.Order, &d.Name, &d.Description, &d.Gate, &req, &checks, &outputs, &d.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(req), &d.Required)
		_ = json.Unmarshal([]byte(checks), &d.Checks)
		if d.Checks == nil {
			d.Checks = []StageCheck{}
		}
		_ = json.Unmarshal([]byte(outputs), &d.Outputs)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) UpsertStyleDimension(ctx context.Context, d StyleDimensionRecord) error {
	suits, _ := json.Marshal(d.Suits)
	if d.Suits == nil {
		suits, _ = json.Marshal([]string{})
	}
	payload := d.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	payloadJSON, _ := json.Marshal(payload)
	d.UpdatedAt = now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO style_dimensions(kind,id,name,description,guidance,mechanism,suits_json,payload_json,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(kind,id) DO UPDATE SET name=excluded.name, description=excluded.description, guidance=excluded.guidance,
			mechanism=excluded.mechanism, suits_json=excluded.suits_json, payload_json=excluded.payload_json, updated_at=excluded.updated_at`,
		d.Kind, d.ID, d.Name, d.Description, d.Guidance, d.Mechanism, string(suits), string(payloadJSON), d.UpdatedAt)
	return err
}

func (s *Store) ListStyleDimensions(ctx context.Context, kind string) ([]StyleDimensionRecord, error) {
	query := `SELECT kind,id,name,description,guidance,mechanism,suits_json,payload_json,updated_at FROM style_dimensions`
	args := []any{}
	if strings.TrimSpace(kind) != "" {
		query += ` WHERE kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY kind, name, id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StyleDimensionRecord{}
	for rows.Next() {
		var d StyleDimensionRecord
		var suits, payload string
		if err := rows.Scan(&d.Kind, &d.ID, &d.Name, &d.Description, &d.Guidance, &d.Mechanism, &suits, &payload, &d.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(suits), &d.Suits)
		_ = json.Unmarshal([]byte(payload), &d.Payload)
		if d.Payload == nil {
			d.Payload = map[string]any{}
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// A planning note, target, review or future date is not a reported result.
// Keep original payloads on their variants, including unsupported measurements.
func reportedMeasurement(outcome map[string]any, now time.Time) bool {
	when, _ := outcome["measured_at"].(string)
	date, err := time.Parse(time.RFC3339, when)
	if err != nil {
		date, err = time.Parse(time.DateOnly, when)
	}
	if err != nil || date.After(now) {
		return false
	}
	seen := false
	for key, raw := range outcome {
		switch {
		case strings.HasSuffix(key, "_rate"):
			v, ok := raw.(float64)
			if !ok || v < 0 || v > 1 {
				return false
			}
		case strings.HasSuffix(key, "_count") || key == "views" || key == "clicks" || key == "impressions" || key == "signups" || key == "activations" || key == "purchases":
			v, ok := raw.(float64)
			if !ok || v < 0 || v != float64(int64(v)) {
				return false
			}
		case key == "metrics":
			metrics, _ := raw.(map[string]any)
			for name, value := range metrics {
				if _, ok := value.(float64); !ok || strings.TrimSpace(name) == "" {
					return false
				}
			}
			if len(metrics) == 0 {
				continue
			}
		default:
			continue
		}
		seen = true
	}
	return seen
}

func (s *Store) ListOutcomes(ctx context.Context, formatKey, campaign string) ([]OutcomeRecord, error) {
	query := `SELECT p.id,p.title,p.campaign,p.format_key,v.id,v.axis,v.value,v.status,v.outcome_json,v.updated_at
		FROM production_variants v JOIN productions p ON p.id = v.production_id
		WHERE v.status IN ('produced','published') AND v.outcome_json IS NOT NULL AND v.outcome_json NOT IN ('', '{}', 'null')`
	args := []any{}
	if strings.TrimSpace(formatKey) != "" {
		query += ` AND p.format_key = ?`
		args = append(args, formatKey)
	}
	if strings.TrimSpace(campaign) != "" {
		query += ` AND p.campaign = ?`
		args = append(args, campaign)
	}
	query += ` ORDER BY v.updated_at DESC, v.id`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OutcomeRecord{}
	for rows.Next() {
		var o OutcomeRecord
		var outcome string
		if err := rows.Scan(&o.ProductionID, &o.ProductionTitle, &o.Campaign, &o.FormatKey, &o.VariantID, &o.Axis, &o.Value, &o.Status, &outcome, &o.UpdatedAt); err != nil {
			return nil, err
		}
		o.Outcome = unmarshalMap(outcome)
		if !reportedMeasurement(o.Outcome, time.Now()) {
			continue
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) UpsertHook(ctx context.Context, h HookRecord) error {
	steps, _ := json.Marshal(h.Steps)
	useFor, _ := json.Marshal(h.UseFor)
	h.UpdatedAt = now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO hooks(id,name,mechanism,template,steps_json,use_for_json,evidence,evidence_grade,source,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, mechanism=excluded.mechanism, template=excluded.template,
			steps_json=excluded.steps_json, use_for_json=excluded.use_for_json, evidence=excluded.evidence,
			evidence_grade=excluded.evidence_grade, source=excluded.source, updated_at=excluded.updated_at`,
		h.ID, h.Name, h.Mechanism, h.Template, string(steps), string(useFor), h.Evidence, h.EvidenceGrade, h.Source, h.UpdatedAt)
	return err
}

func (s *Store) ListHooks(ctx context.Context) ([]HookRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,mechanism,template,steps_json,use_for_json,evidence,evidence_grade,source,updated_at FROM hooks ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HookRecord{}
	for rows.Next() {
		var h HookRecord
		var steps, useFor string
		if err := rows.Scan(&h.ID, &h.Name, &h.Mechanism, &h.Template, &steps, &useFor, &h.Evidence, &h.EvidenceGrade, &h.Source, &h.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(steps), &h.Steps)
		_ = json.Unmarshal([]byte(useFor), &h.UseFor)
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) UpsertAdFormat(ctx context.Context, f AdFormatRecord) error {
	medium, _ := json.Marshal(f.Medium)
	mechanics, _ := json.Marshal(f.Mechanics)
	sampleJSON, _ := json.Marshal(f.Sample)
	stated := 0
	if f.MediumStated == nil || *f.MediumStated {
		stated = 1
	}
	f.UpdatedAt = now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO ad_formats(id,name,family,medium_json,medium_stated,funnel,description,use_when,mechanics_json,evidence,evidence_grade,hit_rate_pct,leaderboard_rank,spend_use,sample_json,policy_note,source,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, family=excluded.family, medium_json=excluded.medium_json, medium_stated=excluded.medium_stated,
			funnel=excluded.funnel, description=excluded.description, use_when=excluded.use_when, mechanics_json=excluded.mechanics_json,
			evidence=excluded.evidence, evidence_grade=excluded.evidence_grade, hit_rate_pct=excluded.hit_rate_pct,
			leaderboard_rank=excluded.leaderboard_rank, spend_use=excluded.spend_use, sample_json=excluded.sample_json,
			policy_note=excluded.policy_note, source=excluded.source, updated_at=excluded.updated_at`,
		f.ID, f.Name, f.Family, string(medium), stated, f.Funnel, f.Description, f.UseWhen, string(mechanics),
		f.Evidence, f.EvidenceGrade, f.HitRatePct, f.LeaderboardRank, f.SpendUse, string(sampleJSON), f.PolicyNote, f.Source, f.UpdatedAt)
	return err
}

func (s *Store) ListAdFormats(ctx context.Context) ([]AdFormatRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,family,medium_json,medium_stated,funnel,description,use_when,mechanics_json,evidence,evidence_grade,hit_rate_pct,leaderboard_rank,spend_use,sample_json,policy_note,source,updated_at FROM ad_formats ORDER BY family, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdFormatRecord{}
	for rows.Next() {
		var f AdFormatRecord
		var medium, mechanics, sampleJSON string
		var stated int
		if err := rows.Scan(&f.ID, &f.Name, &f.Family, &medium, &stated, &f.Funnel, &f.Description, &f.UseWhen, &mechanics,
			&f.Evidence, &f.EvidenceGrade, &f.HitRatePct, &f.LeaderboardRank, &f.SpendUse, &sampleJSON, &f.PolicyNote, &f.Source, &f.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(medium), &f.Medium)
		_ = json.Unmarshal([]byte(mechanics), &f.Mechanics)
		_ = json.Unmarshal([]byte(sampleJSON), &f.Sample)
		v := stated != 0
		f.MediumStated = &v
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) GetAdFormat(ctx context.Context, id string) (AdFormatRecord, error) {
	list, err := s.ListAdFormats(ctx)
	if err != nil {
		return AdFormatRecord{}, err
	}
	for _, f := range list {
		if f.ID == id {
			return f, nil
		}
	}
	return AdFormatRecord{}, ErrNotFound
}

func (s *Store) UpsertVariantAxis(ctx context.Context, a VariantAxis) error {
	values, _ := json.Marshal(a.Values)
	a.UpdatedAt = now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO variant_axes(id,name,description,values_json,updated_at) VALUES(?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, description=excluded.description, values_json=excluded.values_json, updated_at=excluded.updated_at`,
		a.ID, a.Name, a.Description, string(values), a.UpdatedAt)
	return err
}

func (s *Store) ListVariantAxes(ctx context.Context) ([]VariantAxis, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,description,values_json,updated_at FROM variant_axes ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VariantAxis{}
	for rows.Next() {
		var a VariantAxis
		var values string
		if err := rows.Scan(&a.ID, &a.Name, &a.Description, &values, &a.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(values), &a.Values)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetVariantAxis(ctx context.Context, id string) (VariantAxis, error) {
	axes, err := s.ListVariantAxes(ctx)
	if err != nil {
		return VariantAxis{}, err
	}
	for _, axis := range axes {
		if axis.ID == id {
			return axis, nil
		}
	}
	return VariantAxis{}, ErrNotFound
}

func marshalMap(m map[string]any) string {
	if m == nil {
		return "{}"
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func unmarshalMap(raw string) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func (s *Store) CreateProduction(ctx context.Context, p Production) (Production, error) {
	if p.ID == "" {
		p.ID = newID("prod")
	}
	if strings.TrimSpace(p.Title) == "" {
		return Production{}, errors.New("title is required")
	}
	defs, err := s.ListStageDefs(ctx)
	if err != nil {
		return Production{}, err
	}
	if len(defs) == 0 {
		return Production{}, errors.New("pipeline stages are not synced; run `video-studio registries sync` first")
	}
	if p.Status == "" {
		p.Status = "active"
	}
	if p.Stage == "" {
		p.Stage = defs[0].ID
	}
	if p.Seed == 0 {
		p.Seed = 1
	}
	ts := now()
	if p.CreatedAt == "" {
		p.CreatedAt = ts
	}
	p.UpdatedAt = ts
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Production{}, err
	}
	defer tx.Rollback()
	if p.Guidance == nil {
		p.Guidance = map[string]any{}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO productions(id,title,summary,campaign,product,category,lane,format_key,ad_format,hook_archetype,
		objective,audience,offer,success_metric,status,stage,seed,posture,guidance_json,style_card_json,brief_json,plan_json,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.ID, p.Title, p.Summary, p.Campaign, p.Product, p.Category, p.Lane, p.FormatKey, p.AdFormat, p.HookArchetype,
		p.Objective, p.Audience, p.Offer, p.SuccessMetric, p.Status, p.Stage, p.Seed, p.Posture, marshalMap(p.Guidance),
		marshalMap(p.StyleCard), marshalMap(p.Brief), marshalMap(p.Plan), p.CreatedAt, p.UpdatedAt)
	if err != nil {
		return Production{}, fmt.Errorf("insert production: %w", err)
	}
	for index, d := range defs {
		status := "pending"
		if d.ID == p.Stage {
			status = "in_progress"
		} else if index == 0 && p.Stage == "" {
			status = "in_progress"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO production_stages(production_id,stage,status,artifact_json,gate_json,updated_at) VALUES(?,?,?,?,?,?)`,
			p.ID, d.ID, status, "{}", "{}", ts); err != nil {
			return Production{}, fmt.Errorf("insert production stage: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return Production{}, err
	}
	return s.GetProduction(ctx, p.ID)
}

// ProductionOwner resolves a work or a legacy cut ID directly. A master may
// identify a separately named work by version and digest. A mere mention in a
// reference, script, review or other artifact never transfers credit.
func (s *Store) ProductionOwner(ctx context.Context, workID, versionID, digest string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM productions WHERE id IN (?,?) ORDER BY id=? DESC LIMIT 1`, workID, versionID, workID).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	if digest == "" {
		return "", nil
	}
	err = s.db.QueryRowContext(ctx, `SELECT min(production_id) FROM production_stages
		WHERE stage='master' AND json_extract(artifact_json,'$.master.version_id')=?
		AND json_extract(artifact_json,'$.master.sha256')=? COLLATE NOCASE HAVING count(*)=1`, versionID, digest).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s *Store) GetProduction(ctx context.Context, id string) (Production, error) {
	var p Production
	var style, brief, plan, guidance string
	err := s.db.QueryRowContext(ctx, `SELECT id,title,summary,campaign,product,category,lane,format_key,ad_format,hook_archetype,
		objective,audience,offer,success_metric,status,stage,seed,posture,guidance_json,style_card_json,brief_json,plan_json,created_at,updated_at
		FROM productions WHERE id = ?`, id).Scan(
		&p.ID, &p.Title, &p.Summary, &p.Campaign, &p.Product, &p.Category, &p.Lane, &p.FormatKey, &p.AdFormat, &p.HookArchetype,
		&p.Objective, &p.Audience, &p.Offer, &p.SuccessMetric, &p.Status, &p.Stage, &p.Seed, &p.Posture, &guidance,
		&style, &brief, &plan, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Production{}, ErrNotFound
	}
	if err != nil {
		return Production{}, err
	}
	p.StyleCard = unmarshalMap(style)
	p.Brief = unmarshalMap(brief)
	p.Plan = unmarshalMap(plan)
	p.Guidance = unmarshalMap(guidance)
	p.Stages = []ProductionStage{}
	stageRows, err := s.db.QueryContext(ctx, `SELECT production_id,stage,status,artifact_json,gate_json,updated_at FROM production_stages WHERE production_id = ? ORDER BY stage`, id)
	if err != nil {
		return Production{}, err
	}
	for stageRows.Next() {
		var st ProductionStage
		var artifact, gate string
		if err := stageRows.Scan(&st.ProductionID, &st.Stage, &st.Status, &artifact, &gate, &st.UpdatedAt); err != nil {
			stageRows.Close()
			return Production{}, err
		}
		st.Artifact = unmarshalMap(artifact)
		st.Gate = unmarshalMap(gate)
		p.Stages = append(p.Stages, st)
	}
	if err := stageRows.Close(); err != nil {
		return Production{}, err
	}
	// Stages are returned in definition order, not alphabetical.
	if defs, derr := s.ListStageDefs(ctx); derr == nil {
		order := map[string]int{}
		for _, d := range defs {
			order[d.ID] = d.Order
		}
		for i := 0; i < len(p.Stages); i++ {
			for j := i + 1; j < len(p.Stages); j++ {
				if order[p.Stages[j].Stage] < order[p.Stages[i].Stage] {
					p.Stages[i], p.Stages[j] = p.Stages[j], p.Stages[i]
				}
			}
		}
	}
	variants, err := s.ListVariants(ctx, id)
	if err != nil {
		return Production{}, err
	}
	p.Variants = variants
	return p, nil
}

func (s *Store) ListProductions(ctx context.Context, campaign, status, lane, formatKey, stage, query string, limit, offset int) ([]Production, int, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	var where []string
	var args []any
	if campaign != "" {
		where = append(where, "campaign = ?")
		args = append(args, campaign)
	}
	if status != "" {
		where = append(where, "status = ?")
		args = append(args, status)
	}
	if lane != "" {
		where = append(where, "lane = ?")
		args = append(args, lane)
	}
	if formatKey != "" {
		where = append(where, "format_key = ?")
		args = append(args, formatKey)
	}
	if stage != "" {
		where = append(where, "stage = ?")
		args = append(args, stage)
	}
	if q := strings.ToLower(strings.TrimSpace(query)); q != "" {
		like := "%" + q + "%"
		where = append(where, `(lower(id) LIKE ? OR lower(title) LIKE ? OR lower(summary) LIKE ? OR lower(campaign) LIKE ? OR lower(product) LIKE ? OR lower(audience) LIKE ?)`)
		args = append(args, like, like, like, like, like, like)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM productions`+whereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM productions`+whereSQL+` ORDER BY updated_at DESC, id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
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
	out := make([]Production, 0, len(ids))
	for _, id := range ids {
		p, err := s.GetProduction(ctx, id)
		if err != nil {
			return nil, 0, err
		}
		// List responses omit the full artifact bodies for compactness.
		for i := range p.Stages {
			if len(p.Stages[i].Artifact) > 0 {
				keys := make([]any, 0, len(p.Stages[i].Artifact))
				for k := range p.Stages[i].Artifact {
					keys = append(keys, k)
				}
				p.Stages[i].Artifact = map[string]any{"_keys": keys}
			}
		}
		out = append(out, p)
	}
	return out, total, nil
}

func (s *Store) UpdateProduction(ctx context.Context, p Production) (Production, error) {
	if _, err := s.GetProduction(ctx, p.ID); err != nil {
		return Production{}, err
	}
	p.UpdatedAt = now()
	if p.Guidance == nil {
		p.Guidance = map[string]any{}
	}
	_, err := s.db.ExecContext(ctx, `UPDATE productions SET title=?, summary=?, campaign=?, product=?, category=?, lane=?,
		format_key=?, ad_format=?, hook_archetype=?, objective=?, audience=?, offer=?, success_metric=?, status=?, stage=?, seed=?,
		posture=?, guidance_json=?, style_card_json=?, brief_json=?, plan_json=?, updated_at=? WHERE id=?`,
		p.Title, p.Summary, p.Campaign, p.Product, p.Category, p.Lane, p.FormatKey, p.AdFormat, p.HookArchetype,
		p.Objective, p.Audience, p.Offer, p.SuccessMetric, p.Status, p.Stage, p.Seed, p.Posture, marshalMap(p.Guidance),
		marshalMap(p.StyleCard), marshalMap(p.Brief), marshalMap(p.Plan), p.UpdatedAt, p.ID)
	if err != nil {
		return Production{}, err
	}
	return s.GetProduction(ctx, p.ID)
}

func (s *Store) UpdateProductionStage(ctx context.Context, productionID, stage, status string, artifact, gate map[string]any) (ProductionStage, error) {
	ts := now()
	res, err := s.db.ExecContext(ctx, `UPDATE production_stages SET status=?, artifact_json=?, gate_json=?, updated_at=? WHERE production_id=? AND stage=?`,
		status, marshalMap(artifact), marshalMap(gate), ts, productionID, stage)
	if err != nil {
		return ProductionStage{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ProductionStage{}, ErrNotFound
	}
	return ProductionStage{ProductionID: productionID, Stage: stage, Status: status, Artifact: artifact, Gate: gate, UpdatedAt: ts}, nil
}

func (s *Store) CreateVariant(ctx context.Context, v ProductionVariant) (ProductionVariant, error) {
	if v.ID == "" {
		v.ID = newID("var")
	}
	if v.Status == "" {
		v.Status = "planned"
	}
	ts := now()
	v.CreatedAt, v.UpdatedAt = ts, ts
	_, err := s.db.ExecContext(ctx, `INSERT INTO production_variants(id,production_id,axis,value,notes,status,outcome_json,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		v.ID, v.ProductionID, v.Axis, v.Value, v.Notes, v.Status, marshalMap(v.Outcome), ts, ts)
	if err != nil {
		return ProductionVariant{}, err
	}
	return v, nil
}

func (s *Store) UpdateVariant(ctx context.Context, id, status, notes string, outcome map[string]any) (ProductionVariant, error) {
	var v ProductionVariant
	var outcomeJSON string
	err := s.db.QueryRowContext(ctx, `SELECT id,production_id,axis,value,notes,status,outcome_json,created_at,updated_at FROM production_variants WHERE id=?`, id).
		Scan(&v.ID, &v.ProductionID, &v.Axis, &v.Value, &v.Notes, &v.Status, &outcomeJSON, &v.CreatedAt, &v.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ProductionVariant{}, ErrNotFound
	}
	if err != nil {
		return ProductionVariant{}, err
	}
	v.Outcome = unmarshalMap(outcomeJSON)
	if status != "" {
		v.Status = status
	}
	if notes != "" {
		v.Notes = notes
	}
	if outcome != nil {
		v.Outcome = outcome
	}
	v.UpdatedAt = now()
	_, err = s.db.ExecContext(ctx, `UPDATE production_variants SET status=?, notes=?, outcome_json=?, updated_at=? WHERE id=?`,
		v.Status, v.Notes, marshalMap(v.Outcome), v.UpdatedAt, id)
	if err != nil {
		return ProductionVariant{}, err
	}
	return v, nil
}

func (s *Store) ListVariants(ctx context.Context, productionID string) ([]ProductionVariant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,production_id,axis,value,notes,status,outcome_json,created_at,updated_at FROM production_variants WHERE production_id=? ORDER BY axis, value`, productionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProductionVariant{}
	for rows.Next() {
		var v ProductionVariant
		var outcome string
		if err := rows.Scan(&v.ID, &v.ProductionID, &v.Axis, &v.Value, &v.Notes, &v.Status, &outcome, &v.CreatedAt, &v.UpdatedAt); err != nil {
			return nil, err
		}
		v.Outcome = unmarshalMap(outcome)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) UpsertAdapter(ctx context.Context, a AdapterRecord) error {
	caps, _ := json.Marshal(a.Capabilities)
	inputs, _ := json.Marshal(a.Inputs)
	outputs, _ := json.Marshal(a.Outputs)
	aspects, _ := json.Marshal(a.AspectRatios)
	a.UpdatedAt = now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO adapters(id,name,kind,owner_type,owner,description,capabilities_json,inputs_json,outputs_json,aspect_ratios_json,
		deterministic_seed,source_project_export,render_receipts,cost,status,notes,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, kind=excluded.kind, owner_type=excluded.owner_type, owner=excluded.owner,
			description=excluded.description, capabilities_json=excluded.capabilities_json, inputs_json=excluded.inputs_json,
			outputs_json=excluded.outputs_json, aspect_ratios_json=excluded.aspect_ratios_json,
			deterministic_seed=excluded.deterministic_seed, source_project_export=excluded.source_project_export,
			render_receipts=excluded.render_receipts, cost=excluded.cost, status=excluded.status, notes=excluded.notes, updated_at=excluded.updated_at`,
		a.ID, a.Name, a.Kind, a.OwnerType, a.Owner, a.Description, string(caps), string(inputs), string(outputs), string(aspects),
		boolInt(a.DeterministicSeed), boolInt(a.SourceProjectExport), boolInt(a.RenderReceipts), a.Cost, a.Status, a.Notes, a.UpdatedAt)
	return err
}

func (s *Store) ListAdapters(ctx context.Context) ([]AdapterRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,kind,owner_type,owner,description,capabilities_json,inputs_json,outputs_json,aspect_ratios_json,
		deterministic_seed,source_project_export,render_receipts,cost,status,notes,updated_at FROM adapters ORDER BY kind, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdapterRecord{}
	for rows.Next() {
		var a AdapterRecord
		var caps, inputs, outputs, aspects string
		var seed, source, receipts int
		if err := rows.Scan(&a.ID, &a.Name, &a.Kind, &a.OwnerType, &a.Owner, &a.Description, &caps, &inputs, &outputs, &aspects,
			&seed, &source, &receipts, &a.Cost, &a.Status, &a.Notes, &a.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(caps), &a.Capabilities)
		_ = json.Unmarshal([]byte(inputs), &a.Inputs)
		_ = json.Unmarshal([]byte(outputs), &a.Outputs)
		_ = json.Unmarshal([]byte(aspects), &a.AspectRatios)
		a.DeterministicSeed = seed != 0
		a.SourceProjectExport = source != 0
		a.RenderReceipts = receipts != 0
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetAdapter(ctx context.Context, id string) (AdapterRecord, error) {
	list, err := s.ListAdapters(ctx)
	if err != nil {
		return AdapterRecord{}, err
	}
	for _, a := range list {
		if a.ID == id {
			return a, nil
		}
	}
	return AdapterRecord{}, ErrNotFound
}

func capabilityString(rec map[string]any, key string) string {
	if value, ok := rec[key].(string); ok {
		return value
	}
	return ""
}

func (s *Store) UpsertCapability(ctx context.Context, rec map[string]any) error {
	id := capabilityString(rec, "id")
	if id == "" {
		return errors.New("capability id required")
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	updated := now()
	_, err = s.db.ExecContext(ctx, `INSERT INTO capabilities(id,skill,name,concern,description,purpose,record_json,updated_at)
		VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET skill=excluded.skill, name=excluded.name, concern=excluded.concern,
			description=excluded.description, purpose=excluded.purpose, record_json=excluded.record_json, updated_at=excluded.updated_at`,
		id, capabilityString(rec, "skill"), capabilityString(rec, "name"), capabilityString(rec, "concern"),
		capabilityString(rec, "description"), capabilityString(rec, "purpose"), string(raw), updated)
	return err
}

func (s *Store) ListCapabilities(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT record_json FROM capabilities ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		rec := map[string]any{}
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) GetCapability(ctx context.Context, id string) (map[string]any, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT record_json FROM capabilities WHERE id=?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rec := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// --- Generic record registries (reference channels, production kits) ---

func (s *Store) upsertRecordJSON(ctx context.Context, table string, rec map[string]any) error {
	id := capabilityString(rec, "id")
	if id == "" {
		return errors.New("record id required")
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	updated := now()
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO `+table+`(id,kind,name,record_json,updated_at) VALUES(?,?,?,?,?)
		 ON CONFLICT(id) DO UPDATE SET kind=excluded.kind, name=excluded.name, record_json=excluded.record_json, updated_at=excluded.updated_at`,
		id, capabilityString(rec, "kind"), capabilityString(rec, "name"), string(raw), updated)
	return err
}

func (s *Store) listRecordJSON(ctx context.Context, table, orderBy string) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT record_json FROM `+table+` ORDER BY `+orderBy)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		rec := map[string]any{}
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) getRecordJSON(ctx context.Context, table, id string) (map[string]any, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT record_json FROM `+table+` WHERE id=?`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rec := map[string]any{}
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		return nil, err
	}
	return rec, nil
}

// UpsertChannel stores a reference-channel decomposition record.
func (s *Store) UpsertChannel(ctx context.Context, rec map[string]any) error {
	return s.upsertRecordJSON(ctx, "channels", rec)
}

// ListChannels returns all reference-channel records ordered by kind then id.
func (s *Store) ListChannels(ctx context.Context) ([]map[string]any, error) {
	return s.listRecordJSON(ctx, "channels", "kind, id")
}

// GetChannel returns one reference-channel record.
func (s *Store) GetChannel(ctx context.Context, id string) (map[string]any, error) {
	return s.getRecordJSON(ctx, "channels", id)
}

// UpsertProductionKit stores a production-kit record.
func (s *Store) UpsertProductionKit(ctx context.Context, rec map[string]any) error {
	return s.upsertRecordJSON(ctx, "production_kits", rec)
}

// ListProductionKits returns all production-kit records ordered by kind then id.
func (s *Store) ListProductionKits(ctx context.Context) ([]map[string]any, error) {
	return s.listRecordJSON(ctx, "production_kits", "kind, id")
}

// GetProductionKit returns one production-kit record.
func (s *Store) GetProductionKit(ctx context.Context, id string) (map[string]any, error) {
	return s.getRecordJSON(ctx, "production_kits", id)
}

func (s *Store) ListCampaignStyleCards(ctx context.Context, campaign, excludeID string) ([]map[string]any, error) {
	var rows *sql.Rows
	var err error
	if excludeID != "" {
		rows, err = s.db.QueryContext(ctx, `SELECT style_card_json FROM productions WHERE campaign=? AND id<>? AND status='active'`, campaign, excludeID)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT style_card_json FROM productions WHERE campaign=? AND status='active'`, campaign)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, unmarshalMap(raw))
	}
	return out, nil
}

// RecentCuts uses the same ownership as quality snapshots. Include direct
// work matches and the two legacy bindings, never a borrowed reference or
// a comparison baseline. Limit before loading locations and reviews.
func (s *Store) RecentCuts(ctx context.Context, p *Production, limit int) ([]Version, error) {
	var master string
	for _, stage := range p.Stages {
		if stage.Stage == "master" {
			ref, _ := stage.Artifact["master"].(map[string]any)
			master, _ = ref["version_id"].(string)
		}
	}
	rows, err := s.db.QueryContext(ctx, versionSelect+` WHERE work_id=? OR id IN (?,?)
   ORDER BY created_at DESC, id LIMIT ?`, p.ID, p.ID, master, limit+2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []Version
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var cuts []Version
	for _, v := range candidates {
		if v.WorkID != p.ID {
			owner, err := s.ProductionOwner(ctx, v.WorkID, v.ID, v.Sha256)
			if err != nil {
				return nil, err
			}
			if owner != p.ID {
				continue
			}
		}
		if err := s.hydrateVersion(ctx, &v); err != nil {
			return nil, err
		}
		cuts = append(cuts, v)
		if len(cuts) >= limit {
			break
		}
	}
	return cuts, nil
}
