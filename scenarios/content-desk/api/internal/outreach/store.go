package outreach

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Paths locates the scenario-owned outreach surfaces.
type Paths struct {
	Dir          string
	DBPath       string
	RulesPath    string
	SourcesPath  string
	ManifestPath string
}

// DefaultPaths resolves the outreach directory from the environment or the
// conventional scenario-relative location. The API process normally runs from
// scenarios/content-desk/api, where ../outreach is the canonical tree.
func DefaultPaths() Paths {
	dir := strings.TrimSpace(os.Getenv("CONTENT_DESK_OUTREACH_DIR"))
	if dir == "" {
		candidates := []string{
			filepath.Join("..", "outreach"),
			"outreach",
			filepath.Join("scenarios", "content-desk", "outreach"),
			filepath.Join("..", "..", "outreach"),
			filepath.Join("..", "..", "scenarios", "content-desk", "outreach"),
		}
		for _, candidate := range candidates {
			if _, err := os.Stat(filepath.Join(candidate, "outreach.db")); err == nil {
				dir = candidate
				break
			}
		}
		if dir == "" {
			dir = filepath.Join("..", "outreach")
		}
	}
	return Paths{
		Dir:          dir,
		DBPath:       filepath.Join(dir, "outreach.db"),
		RulesPath:    filepath.Join(dir, "rules", "register.json"),
		SourcesPath:  filepath.Join(dir, "sources", "registry.json"),
		ManifestPath: filepath.Join(dir, "manifest.json"),
	}
}

// RulesMeta is the dated policy register summary exposed on the overview.
type RulesMeta struct {
	Updated      string
	ReviewStatus string
}

// SourcesMeta is the dated source-family register summary exposed on the overview.
type SourcesMeta struct {
	Updated      string
	ReviewStatus string
	FamilyCount  int
}

// Store is the seam the handler reads through. Tests substitute a fake or a
// fixture SQLite store; production wires the real scenario-owned store.
type Store interface {
	Load(ctx context.Context) (Snapshot, RulesMeta, SourcesMeta, error)
}

// SQLiteStore reads the operational outreach SQLite store and adjacent policy
// registers. It performs read-only queries and never mutates the store.
type SQLiteStore struct {
	paths Paths
}

// NewSQLiteStore builds a store over explicit paths.
func NewSQLiteStore(paths Paths) *SQLiteStore {
	return &SQLiteStore{paths: paths}
}

// Paths returns the configured store paths.
func (s *SQLiteStore) Paths() Paths { return s.paths }

// Load reads the campaign/lead/gate/packet/experiment state and the dated
// policy registers. Register-file absence is reported as unknown metadata and
// is never turned into a fabricated policy pass.
func (s *SQLiteStore) Load(ctx context.Context) (Snapshot, RulesMeta, SourcesMeta, error) {
	db, err := sql.Open("sqlite", s.paths.DBPath)
	if err != nil {
		return Snapshot{}, RulesMeta{}, SourcesMeta{}, fmt.Errorf("open outreach store: %w", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return Snapshot{}, RulesMeta{}, SourcesMeta{}, fmt.Errorf("reach outreach store %s: %w", s.paths.DBPath, err)
	}

	snapshot, err := loadSnapshot(ctx, db)
	if err != nil {
		return Snapshot{}, RulesMeta{}, SourcesMeta{}, err
	}
	rules := loadRulesMeta(s.paths.RulesPath)
	sources := loadSourcesMeta(s.paths.SourcesPath)
	return snapshot, rules, sources, nil
}

func loadSnapshot(ctx context.Context, db *sql.DB) (Snapshot, error) {
	var snapshot Snapshot
	var err error
	if snapshot.Campaigns, err = loadCampaigns(ctx, db); err != nil {
		return Snapshot{}, err
	}
	if snapshot.Leads, err = loadLeads(ctx, db); err != nil {
		return Snapshot{}, err
	}
	if snapshot.Gates, err = loadGates(ctx, db); err != nil {
		return Snapshot{}, err
	}
	if snapshot.Packets, err = loadPackets(ctx, db); err != nil {
		return Snapshot{}, err
	}
	if snapshot.Experiments, err = loadExperiments(ctx, db); err != nil {
		return Snapshot{}, err
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sequences`).Scan(&snapshot.SequenceCount); err != nil {
		return Snapshot{}, fmt.Errorf("count sequences: %w", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM suppressions`).Scan(&snapshot.SuppressionCount); err != nil {
		return Snapshot{}, fmt.Errorf("count suppressions: %w", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM response_drafts`).Scan(&snapshot.ResponseDraftCount); err != nil {
		return Snapshot{}, fmt.Errorf("count response drafts: %w", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM experiments`).Scan(&snapshot.ExperimentsCount); err != nil {
		return Snapshot{}, fmt.Errorf("count experiments: %w", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM experiment_assignments`).Scan(&snapshot.ExperimentAssignmentCount); err != nil {
		return Snapshot{}, fmt.Errorf("count experiment assignments: %w", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deliveries WHERE state = 'delivered'`).Scan(&snapshot.DeliveredCount); err != nil {
		return Snapshot{}, fmt.Errorf("count delivered: %w", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deliveries WHERE state = 'uncertain'`).Scan(&snapshot.UncertainCount); err != nil {
		return Snapshot{}, fmt.Errorf("count uncertain deliveries: %w", err)
	}
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deliveries WHERE state = 'failed'`).Scan(&snapshot.FailedDeliveryCount); err != nil {
		return Snapshot{}, fmt.Errorf("count failed deliveries: %w", err)
	}
	return snapshot, nil
}

func loadCampaigns(ctx context.Context, db *sql.DB) ([]CampaignRecord, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, COALESCE(line,''), COALESCE(project,''), COALESCE(title,''), status,
		       COALESCE(offer_json,''), COALESCE(audience_json,''), COALESCE(sequence_ids_json,'[]'),
		       COALESCE(proof_assets_json,'[]'), COALESCE(evidence_refs_json,'[]'), COALESCE(qualification_json,'{}')
		FROM campaigns ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query campaigns: %w", err)
	}
	defer rows.Close()
	var result []CampaignRecord
	for rows.Next() {
		var item CampaignRecord
		if err := rows.Scan(&item.ID, &item.Line, &item.Project, &item.Title, &item.Status,
			&item.OfferJSON, &item.AudienceJSON, &item.SequenceIDsJSON, &item.ProofAssetsJSON,
			&item.EvidenceRefsJSON, &item.QualificationJSON); err != nil {
			return nil, fmt.Errorf("scan campaign: %w", err)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func loadLeads(ctx context.Context, db *sql.DB) ([]LeadRecord, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT campaign_id, lead_id, COALESCE(display_label,''), COALESCE(organization,''), COALESCE(county,''),
		       COALESCE(tier,''), COALESCE(score,0), COALESCE(strategy,''), status, COALESCE(origin,''),
		       COALESCE(source_family,''), COALESCE(source_date,'')
		FROM leads ORDER BY campaign_id, lead_id`)
	if err != nil {
		return nil, fmt.Errorf("query leads: %w", err)
	}
	defer rows.Close()
	var result []LeadRecord
	for rows.Next() {
		var item LeadRecord
		if err := rows.Scan(&item.CampaignID, &item.LeadID, &item.DisplayLabel, &item.Organization, &item.County,
			&item.Tier, &item.Score, &item.Strategy, &item.Status, &item.Origin, &item.SourceFamily, &item.SourceDate); err != nil {
			return nil, fmt.Errorf("scan lead: %w", err)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func loadGates(ctx context.Context, db *sql.DB) ([]GateRecord, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT campaign_id, lead_id, gate, status, COALESCE(evidence_ref,''), COALESCE(evidence_date,'')
		FROM lead_gate_evidence ORDER BY campaign_id, lead_id, gate`)
	if err != nil {
		return nil, fmt.Errorf("query lead gate evidence: %w", err)
	}
	defer rows.Close()
	var result []GateRecord
	for rows.Next() {
		var item GateRecord
		if err := rows.Scan(&item.CampaignID, &item.LeadID, &item.Gate, &item.Status, &item.EvidenceRef, &item.EvidenceDate); err != nil {
			return nil, fmt.Errorf("scan lead gate evidence: %w", err)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func loadPackets(ctx context.Context, db *sql.DB) ([]Packet, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT proposal_id, campaign_id, lead_id, COALESCE(draft_id,''), COALESCE(draft_revision,''),
		       state, COALESCE(kind,''), created_at, updated_at
		FROM approvals ORDER BY campaign_id, lead_id, proposal_id`)
	if err != nil {
		return nil, fmt.Errorf("query approvals: %w", err)
	}
	defer rows.Close()
	var result []Packet
	for rows.Next() {
		var item Packet
		if err := rows.Scan(&item.ProposalID, &item.CampaignID, &item.LeadID, &item.DraftID, &item.DraftRevision,
			&item.State, &item.Kind, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan approval: %w", err)
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

type experimentArmJSON struct {
	Arm        string `json:"arm"`
	Strategy   string `json:"strategy"`
	SequenceID string `json:"sequence_id"`
	Weight     int    `json:"weight"`
}

func loadExperiments(ctx context.Context, db *sql.DB) ([]Experiment, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, campaign_id, COALESCE(name,''), mode, COALESCE(arms_json,'[]'), status, created_at, updated_at
		FROM experiments ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query experiments: %w", err)
	}
	defer rows.Close()
	var experiments []Experiment
	for rows.Next() {
		var item Experiment
		var armsRaw string
		if err := rows.Scan(&item.ID, &item.CampaignID, &item.Name, &item.Mode, &armsRaw, &item.Status, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan experiment: %w", err)
		}
		var arms []experimentArmJSON
		if err := json.Unmarshal([]byte(armsRaw), &arms); err != nil {
			return nil, fmt.Errorf("decode experiment %s arms: %w", item.ID, err)
		}
		item.Arms = make([]ExperimentArm, 0, len(arms))
		for _, arm := range arms {
			item.Arms = append(item.Arms, ExperimentArm{
				Arm: arm.Arm, Strategy: arm.Strategy, SequenceID: arm.SequenceID, Weight: arm.Weight,
			})
		}
		experiments = append(experiments, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	counts, err := loadAssignmentCounts(ctx, db)
	if err != nil {
		return nil, err
	}
	for i := range experiments {
		experiments[i].AssignmentCount = counts[experiments[i].ID]
		for j := range experiments[i].Arms {
			armKey := experiments[i].Arms[j].Arm
			experiments[i].Arms[j].LeadCount = counts[experiments[i].ID+"\x00"+armKey]
		}
	}
	return experiments, nil
}

func loadAssignmentCounts(ctx context.Context, db *sql.DB) (map[string]int, error) {
	rows, err := db.QueryContext(ctx, `SELECT experiment_id, arm, COUNT(*) FROM experiment_assignments GROUP BY experiment_id, arm`)
	if err != nil {
		return nil, fmt.Errorf("count experiment assignments by arm: %w", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var experimentID, arm string
		var count int
		if err := rows.Scan(&experimentID, &arm, &count); err != nil {
			return nil, fmt.Errorf("scan assignment count: %w", err)
		}
		counts[experimentID] += count
		counts[experimentID+"\x00"+arm] = count
	}
	return counts, rows.Err()
}

func loadRulesMeta(path string) RulesMeta {
	raw, err := os.ReadFile(path)
	if err != nil {
		return RulesMeta{}
	}
	var doc struct {
		Updated      string `json:"updated"`
		ReviewStatus string `json:"review_status"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return RulesMeta{}
	}
	return RulesMeta{Updated: doc.Updated, ReviewStatus: doc.ReviewStatus}
}

func loadSourcesMeta(path string) SourcesMeta {
	raw, err := os.ReadFile(path)
	if err != nil {
		return SourcesMeta{}
	}
	var doc struct {
		Updated      string                     `json:"updated"`
		ReviewStatus string                     `json:"review_status"`
		Families     map[string]json.RawMessage `json:"families"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return SourcesMeta{}
	}
	return SourcesMeta{Updated: doc.Updated, ReviewStatus: doc.ReviewStatus, FamilyCount: len(doc.Families)}
}

// ErrStoreUnavailable is returned when the outreach store cannot be read.
var ErrStoreUnavailable = errors.New("outreach store unavailable")
