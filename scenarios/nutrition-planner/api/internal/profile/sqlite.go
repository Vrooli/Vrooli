package profile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/vrooli/api-core/schedule"
)

type (
	SQLExecutor interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
	sqliteRepository struct {
		db      SQLExecutor
		clock   schedule.Clock
		initErr error
	}
)

func NewSQLiteRepository(db SQLExecutor, clock schedule.Clock) Repository {
	r := &sqliteRepository{db: db, clock: clock}
	r.initErr = r.ensureOptionalColumns(context.Background())
	return r
}

func (r *sqliteRepository) ensureOptionalColumns(ctx context.Context) error {
	rows, err := r.db.QueryContext(ctx, `PRAGMA table_info(profiles)`)
	if err != nil {
		return fmt.Errorf("inspect profile schema: %w", err)
	}
	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, kind string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read profile schema: %w", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("read profile schema: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close profile schema: %w", err)
	}
	for _, column := range []string{"cookware_json", "tools_json", "kitchen_devices_json", "temporary_priorities_json"} {
		if columns[column] {
			continue
		}
		if _, err := r.db.ExecContext(ctx, `ALTER TABLE profiles ADD COLUMN `+column+` TEXT NOT NULL DEFAULT 'null'`); err != nil {
			return fmt.Errorf("add profile column %s: %w", column, err)
		}
	}
	if !columns["household_servings"] {
		if _, err := r.db.ExecContext(ctx, `ALTER TABLE profiles ADD COLUMN household_servings INTEGER NOT NULL DEFAULT 1 CHECK (household_servings > 0)`); err != nil {
			return fmt.Errorf("add profile household servings: %w", err)
		}
	}
	return nil
}

func (r *sqliteRepository) Get(ctx context.Context, id string) (Profile, error) {
	snapshot, err := r.GetSnapshot(ctx, id)
	return snapshot.Profile, err
}

func (r *sqliteRepository) GetSnapshot(ctx context.Context, id string) (Snapshot, error) {
	if r.initErr != nil {
		return Snapshot{}, r.initErr
	}
	row := r.db.QueryRowContext(ctx, `SELECT workspace_id,revision,preset,preset_version,active_rules_json,excluded_groups_json,allergies_json,appliances_json,cookware_json,tools_json,kitchen_devices_json,cost_weight,effort_weight,variety_weight,draft_json,temporary_priorities_json,household_servings,updated_at FROM profiles WHERE workspace_id=?`, id)
	snapshot, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrNotFound{WorkspaceID: id}
	}
	return snapshot, err
}

func (r *sqliteRepository) SaveDraft(ctx context.Context, id, draft string, expected *int64) (Profile, error) {
	cur, err := r.getOrDefault(ctx, id)
	if err != nil {
		return Profile{}, err
	}
	if expected != nil && cur.Revision != *expected {
		return Profile{}, ErrStaleRevision
	}
	cur.Revision++
	cur.DraftJSON = draft
	if err := r.write(ctx, cur); err != nil {
		return Profile{}, err
	}
	return cur, nil
}

func (r *sqliteRepository) SetTemporaryPriorities(ctx context.Context, id string, expected int64, priorities *TemporaryPriorities) (Profile, error) {
	if err := priorities.Validate(); err != nil {
		return Profile{}, err
	}
	cur, err := r.getOrDefault(ctx, id)
	if err != nil {
		return Profile{}, err
	}
	if expected != cur.Revision {
		return Profile{}, ErrStaleRevision
	}
	cur.Revision++
	cur.TemporaryPriorities = priorities
	if err := r.write(ctx, cur); err != nil {
		return Profile{}, err
	}
	return cur, nil
}

func (r *sqliteRepository) getOrDefault(ctx context.Context, id string) (Profile, error) {
	cur, err := r.Get(ctx, id)
	var missing ErrNotFound
	if errors.As(err, &missing) {
		return Profile{WorkspaceID: id, Preset: DefaultPreset, PresetVersion: CurrentPresetVersion, ActiveRules: ExpandPreset(DefaultPreset), HouseholdServings: 1, CostWeight: .34, EffortWeight: .33, VarietyWeight: .33}, nil
	}
	return cur, err
}

func (r *sqliteRepository) Apply(ctx context.Context, in ApplyInput) (Profile, error) {
	cur, err := r.getOrDefault(ctx, in.WorkspaceID)
	if err != nil {
		return Profile{}, err
	}
	next, err := Propose(cur, in)
	if err != nil {
		return Profile{}, err
	}
	next.Revision++
	if err := r.write(ctx, next); err != nil {
		return Profile{}, err
	}
	return next, nil
}

// Propose evaluates a profile edit against its current revision without storage effects.
func Propose(cur Profile, in ApplyInput) (Profile, error) {
	if in.HouseholdServings != nil && (*in.HouseholdServings < 1 || in.ExpectedRevision == nil) {
		return Profile{}, errors.New("household servings require a positive whole number and an expected profile revision")
	}
	if in.ExpectedRevision != nil && *in.ExpectedRevision != cur.Revision {
		return Profile{}, ErrStaleRevision
	}
	if in.SetupDraftJSON != nil {
		if !in.CompleteSetup {
			return Profile{}, errors.New("a setup draft can only be applied while completing setup")
		}
		cur.DraftJSON = *in.SetupDraftJSON
	}
	if in.CompleteSetup {
		if in.ExpectedRevision == nil {
			return Profile{}, errors.New("completing setup requires an expected profile revision")
		}
		draft := make(map[string]json.RawMessage)
		if cur.DraftJSON != "" {
			if err := json.Unmarshal([]byte(cur.DraftJSON), &draft); err != nil || draft == nil {
				return Profile{}, errors.New("the saved setup draft must be a JSON object")
			}
		}
		draft["setupCompleted"] = json.RawMessage("true")
		raw, err := json.Marshal(draft)
		if err != nil {
			return Profile{}, err
		}
		cur.DraftJSON = string(raw)
	}
	preset := CanonicalPreset(in.Preset)
	if in.ExpectedRevision == nil || cur.Revision == 0 || cur.Preset != preset {
		cur.PresetVersion = CurrentPresetVersion
		cur.ActiveRules = ExpandPreset(preset)
	}
	if in.HouseholdServings != nil {
		cur.HouseholdServings = *in.HouseholdServings
	}
	cur.WorkspaceID = in.WorkspaceID
	cur.Preset = preset
	cur.ExcludedGroups = in.ExcludedGroups
	cur.Allergies = in.Allergies
	cur.Appliances = in.Appliances
	cur.Cookware = in.Cookware
	cur.Tools = in.Tools
	if in.KitchenDevices != nil {
		cur.KitchenDevices = in.KitchenDevices
	}
	emptyWeights := in.CostWeight == 0 && in.EffortWeight == 0 && in.VarietyWeight == 0
	if in.UseNeutralRanking && !emptyWeights {
		return Profile{}, errors.New("neutral ranking requires all three weights to be zero")
	}
	// Preserve an already neutral profile when older clients omit weights.
	wasNeutral := cur.Revision > 0 && cur.CostWeight == 0 && cur.EffortWeight == 0 && cur.VarietyWeight == 0
	if emptyWeights && !in.UseNeutralRanking && !wasNeutral {
		cur.CostWeight = .34
		cur.EffortWeight = .33
		cur.VarietyWeight = .33
	} else {
		cur.CostWeight = in.CostWeight
		cur.EffortWeight = in.EffortWeight
		cur.VarietyWeight = in.VarietyWeight
	}
	return cur, nil
}

func (r *sqliteRepository) write(ctx context.Context, p Profile) error {
	b := func(v []string) string { x, _ := json.Marshal(v); return string(x) }
	devices, _ := json.Marshal(p.KitchenDevices)
	priorities, err := json.Marshal(p.TemporaryPriorities)
	if err != nil {
		return fmt.Errorf("encode temporary priorities: %w", err)
	}
	expected := p.Revision - 1
	result, err := r.db.ExecContext(ctx, `INSERT INTO profiles
		(workspace_id,revision,preset,preset_version,active_rules_json,excluded_groups_json,allergies_json,appliances_json,cookware_json,tools_json,kitchen_devices_json,cost_weight,effort_weight,variety_weight,draft_json,updated_at,temporary_priorities_json,household_servings)
		SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?
		WHERE ?=0 OR EXISTS (SELECT 1 FROM profiles WHERE workspace_id=? AND revision=?)
		ON CONFLICT(workspace_id) DO UPDATE SET
		  revision=excluded.revision,preset=excluded.preset,preset_version=excluded.preset_version,
		  active_rules_json=excluded.active_rules_json,excluded_groups_json=excluded.excluded_groups_json,
		  allergies_json=excluded.allergies_json,appliances_json=excluded.appliances_json,
		  cookware_json=excluded.cookware_json,tools_json=excluded.tools_json,kitchen_devices_json=excluded.kitchen_devices_json,
		  cost_weight=excluded.cost_weight,effort_weight=excluded.effort_weight,variety_weight=excluded.variety_weight,
		  draft_json=excluded.draft_json,updated_at=excluded.updated_at,temporary_priorities_json=excluded.temporary_priorities_json,household_servings=excluded.household_servings
		WHERE profiles.revision=?`, p.WorkspaceID, p.Revision, p.Preset, p.PresetVersion, b(p.ActiveRules), b(p.ExcludedGroups),
		b(p.Allergies), b(p.Appliances), b(p.Cookware), b(p.Tools), string(devices),
		strconv.FormatFloat(p.CostWeight, 'f', -1, 64), strconv.FormatFloat(p.EffortWeight, 'f', -1, 64),
		strconv.FormatFloat(p.VarietyWeight, 'f', -1, 64), p.DraftJSON, r.clock.Now().UTC().Format(time.RFC3339Nano), string(priorities), p.HouseholdServings,
		expected, p.WorkspaceID, expected, expected)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return ErrStaleRevision
	}
	return err
}

func scan(s interface{ Scan(...any) error }) (Snapshot, error) {
	var p Profile
	var a, b, c, d, cookware, tools, devices, ew, vw, cw, priorities, updatedAt string
	err := s.Scan(&p.WorkspaceID, &p.Revision, &p.Preset, &p.PresetVersion, &a, &b, &c, &d, &cookware, &tools, &devices, &cw, &ew, &vw, &p.DraftJSON, &priorities, &p.HouseholdServings, &updatedAt)
	if err != nil {
		return Snapshot{}, err
	}
	if err = json.Unmarshal([]byte(devices), &p.KitchenDevices); err != nil {
		return Snapshot{}, fmt.Errorf("decode profile kitchen devices: %w", err)
	}
	if err = json.Unmarshal([]byte(priorities), &p.TemporaryPriorities); err != nil {
		return Snapshot{}, fmt.Errorf("decode temporary priorities: %w", err)
	}
	for _, item := range []struct {
		raw string
		out *[]string
	}{
		{a, &p.ActiveRules},
		{b, &p.ExcludedGroups},
		{c, &p.Allergies},
		{d, &p.Appliances},
		{cookware, &p.Cookware},
		{tools, &p.Tools},
	} {
		if err = json.Unmarshal([]byte(item.raw), item.out); err != nil {
			return Snapshot{}, fmt.Errorf("decode profile list: %w", err)
		}
	}
	p.CostWeight, _ = strconv.ParseFloat(cw, 64)
	p.EffortWeight, _ = strconv.ParseFloat(ew, 64)
	p.VarietyWeight, _ = strconv.ParseFloat(vw, 64)
	savedAt, _ := time.Parse(time.RFC3339Nano, updatedAt)
	return Snapshot{Profile: p, UpdatedAt: savedAt}, nil
}
