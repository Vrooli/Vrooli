package trustfloor

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
)

type evidenceSQL interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type SQLiteEvidenceRepository struct {
	db    evidenceSQL
	clock schedule.Clock
}

func NewSQLiteEvidenceRepository(db evidenceSQL, clock schedule.Clock) *SQLiteEvidenceRepository {
	return &SQLiteEvidenceRepository{db: db, clock: clock}
}

const (
	insertQualificationEvidenceSQL = `
INSERT INTO qualification_evidence (id, engine_id, model_id, strategy, policy_profile, kind, fault_profile, passed, artifact_ref, notes, machine_json, observed_at, provider_tier)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`
	selectQualificationEvidenceColumns = `id, engine_id, model_id, strategy, policy_profile, kind, fault_profile, passed, artifact_ref, notes, machine_json, observed_at, provider_tier`
)

func (s *SQLiteEvidenceRepository) CreateQualificationEvidence(ctx context.Context, evidence QualificationEvidence) (QualificationEvidence, error) {
	if evidence.ID == "" {
		evidence.ID = uuid.NewString()
	}
	if evidence.ObservedAt.IsZero() {
		evidence.ObservedAt = s.clock.Now().UTC()
	}
	if len(evidence.MachineJSON) == 0 {
		evidence.MachineJSON = []byte(`{}`)
	}
	if _, err := s.db.ExecContext(ctx, insertQualificationEvidenceSQL,
		evidence.ID, evidence.EngineID, evidence.ModelID, evidence.Strategy, evidence.PolicyProfile,
		evidence.Kind, evidence.FaultProfile, evidence.Passed, evidence.ArtifactRef,
		evidence.Notes, string(evidence.MachineJSON), evidence.ObservedAt.Format(time.RFC3339Nano), evidence.ProviderTier,
	); err != nil {
		return QualificationEvidence{}, fmt.Errorf("qualification: record qualification evidence %q: %w", evidence.ID, err)
	}
	return evidence, nil
}

func (s *SQLiteEvidenceRepository) ListQualificationEvidence(ctx context.Context, filter QualificationEvidenceFilter) ([]QualificationEvidence, error) {
	query := "SELECT " + selectQualificationEvidenceColumns + " FROM qualification_evidence"
	var clauses []string
	var args []any
	if filter.ID != "" {
		clauses = append(clauses, "id = ?")
		args = append(args, filter.ID)
	}
	if filter.EngineID != "" {
		clauses = append(clauses, "engine_id = ?")
		args = append(args, filter.EngineID)
	}
	if filter.ModelID != "" {
		clauses = append(clauses, "model_id = ?")
		args = append(args, filter.ModelID)
	}
	if filter.Strategy != "" {
		clauses = append(clauses, "strategy = ?")
		args = append(args, filter.Strategy)
	}
	if filter.PolicyProfile != "" {
		clauses = append(clauses, "policy_profile = ?")
		args = append(args, filter.PolicyProfile)
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY observed_at ASC, id ASC"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("qualification: list qualification evidence: %w", err)
	}
	defer rows.Close()
	var out []QualificationEvidence
	for rows.Next() {
		evidence, scanErr := scanQualificationEvidence(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, evidence)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("qualification: iterate qualification evidence: %w", err)
	}
	return out, nil
}

func scanQualificationEvidence(sc *sql.Rows) (QualificationEvidence, error) {
	var evidence QualificationEvidence
	var machine, observedAt string
	if err := sc.Scan(
		&evidence.ID, &evidence.EngineID, &evidence.ModelID, &evidence.Strategy, &evidence.PolicyProfile,
		&evidence.Kind, &evidence.FaultProfile, &evidence.Passed, &evidence.ArtifactRef,
		&evidence.Notes, &machine, &observedAt, &evidence.ProviderTier,
	); err != nil {
		return QualificationEvidence{}, err
	}
	evidence.MachineJSON = []byte(machine)
	observed, err := time.Parse(time.RFC3339Nano, observedAt)
	if err != nil {
		return QualificationEvidence{}, fmt.Errorf("qualification: parse qualification observed_at %q: %w", observedAt, err)
	}
	evidence.ObservedAt = observed
	return evidence, nil
}
