package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"git-control-tower/internal/dbschema"
	sourcemirrorflow "git-control-tower/internal/source-mirror/flow"
	"git-control-tower/internal/sourceexport"
)

var ErrMirrorOperationNotFound = errors.New("source mirror operation not found")
var ErrMirrorOperationState = errors.New("source mirror operation state changed")
var ErrMirrorOperationTransition = errors.New("invalid source mirror operation transition")

const (
	mirrorPrepared = string(sourcemirrorflow.StatusPrepared)
	mirrorApplying = string(sourcemirrorflow.StatusApplying)
	mirrorUnknown  = string(sourcemirrorflow.StatusUnknown)
	mirrorApplied  = string(sourcemirrorflow.StatusApplied)
)

func mirrorTransitionAllowed(from, to string) bool {
	return sourcemirrorflow.CanTransitionTo(from, to)
}

type MirrorOperationRecord struct {
	ID                  string
	DistributionID      string
	RepositoryID        string
	TargetIdentity      string
	DestinationPrefix   string
	Plan                sourceexport.DestinationPlan
	Unresolved          []string
	RuntimeRequirements []string
	ArtifactDigest      string
	SourceScenario      string
	SourceTargetKind    string
	SourceTargetID      string
	SourceDigest        string
	ClosureDigest       string
	RecipeDigest        string
	PolicyDigest        string
	ArtifactID          string
	ApprovalDigest      string
	State               string
	ManifestDigest      string
	AppliedPaths        []string
	ErrorCategory       string
	SafeError           string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

type MirrorOperationSummary struct {
	ID, State, DistributionID, RepositoryID, DestinationPrefix string
	ArtifactDigest, ErrorCategory, SafeError                   string
	SourceTargetKind, SourceTargetID                           string
	CreatedAt, UpdatedAt                                       time.Time
	CreatedAtNS                                                int64
}

type MirrorOperationPage struct {
	Operations []MirrorOperationSummary
}

type SourceMirrorStore struct{ db dbschema.DB }

func NewSourceMirrorStore(db dbschema.DB) *SourceMirrorStore { return &SourceMirrorStore{db: db} }

func (s *SourceMirrorStore) Create(ctx context.Context, record MirrorOperationRecord) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("source mirror operation store is unavailable")
	}
	if record.State != mirrorPrepared {
		return fmt.Errorf("source mirror operations must be created prepared: %w", ErrMirrorOperationTransition)
	}
	planJSON, err := json.Marshal(record.Plan)
	if err != nil {
		return err
	}
	unresolved, err := json.Marshal(record.Unresolved)
	if err != nil {
		return err
	}
	runtime, err := json.Marshal(record.RuntimeRequirements)
	if err != nil {
		return err
	}
	created := record.CreatedAt.UTC().Format(time.RFC3339Nano)
	updated := record.UpdatedAt.UTC().Format(time.RFC3339Nano)
	_, err = s.db.ExecContext(ctx, `INSERT INTO git_source_mirror_operations
		(operation_id, distribution_id, repository_id, target_identity, destination_prefix, plan_json, unresolved_json, runtime_json, artifact_digest, source_scenario, source_target_kind, source_target_id, source_digest, closure_digest, recipe_digest, policy_digest, artifact_id, approval_digest, state, manifest_digest, applied_paths_json, error_category, safe_error, created_at, updated_at, created_at_ns)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, record.ID, record.DistributionID, record.RepositoryID, record.TargetIdentity, record.DestinationPrefix, string(planJSON), string(unresolved), string(runtime), record.ArtifactDigest, record.SourceScenario, record.SourceTargetKind, record.SourceTargetID, record.SourceDigest, record.ClosureDigest, record.RecipeDigest, record.PolicyDigest, record.ArtifactID, record.ApprovalDigest, record.State, record.ManifestDigest, jsonString(record.AppliedPaths), record.ErrorCategory, record.SafeError, created, updated, record.CreatedAt.UnixNano())
	return err
}

// ListSummaries returns a bounded newest-first page without loading the stored
// file plans. The immutable creation timestamp and operation id form a stable
// cursor even while later operations are inserted or earlier ones are updated.
func (s *SourceMirrorStore) ListSummaries(ctx context.Context, distributionID, repositoryID string, afterCreatedAtNS int64, afterID string, limit int) (MirrorOperationPage, error) {
	if s == nil || s.db == nil {
		return MirrorOperationPage{}, fmt.Errorf("source mirror operation store is unavailable")
	}
	if strings.TrimSpace(distributionID) == "" || limit < 1 || limit > 101 || (afterCreatedAtNS == 0) != (strings.TrimSpace(afterID) == "") {
		return MirrorOperationPage{}, fmt.Errorf("valid source distribution, page limit, and cursor are required")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT operation_id, state, distribution_id, repository_id, destination_prefix, artifact_digest, error_category, safe_error, created_at, updated_at, created_at_ns, source_target_kind, source_target_id
		FROM git_source_mirror_operations
		WHERE distribution_id = ? AND (? = '' OR repository_id = ?)
		AND (? = 0 OR created_at_ns < ? OR (created_at_ns = ? AND operation_id < ?))
		ORDER BY created_at_ns DESC, operation_id DESC LIMIT ?`, strings.TrimSpace(distributionID), strings.TrimSpace(repositoryID), strings.TrimSpace(repositoryID), afterCreatedAtNS, afterCreatedAtNS, afterCreatedAtNS, strings.TrimSpace(afterID), limit)
	if err != nil {
		return MirrorOperationPage{}, err
	}
	defer rows.Close()
	page := MirrorOperationPage{Operations: make([]MirrorOperationSummary, 0, limit)}
	for rows.Next() {
		var item MirrorOperationSummary
		var createdAt, updatedAt string
		if err := rows.Scan(&item.ID, &item.State, &item.DistributionID, &item.RepositoryID, &item.DestinationPrefix, &item.ArtifactDigest, &item.ErrorCategory, &item.SafeError, &createdAt, &updatedAt, &item.CreatedAtNS, &item.SourceTargetKind, &item.SourceTargetID); err != nil {
			return MirrorOperationPage{}, err
		}
		item.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return MirrorOperationPage{}, fmt.Errorf("parse source mirror creation time: %w", err)
		}
		item.UpdatedAt, err = time.Parse(time.RFC3339Nano, updatedAt)
		if err != nil {
			return MirrorOperationPage{}, fmt.Errorf("parse source mirror update time: %w", err)
		}
		page.Operations = append(page.Operations, item)
	}
	if err := rows.Err(); err != nil {
		return MirrorOperationPage{}, err
	}
	return page, nil
}

func (s *SourceMirrorStore) Get(ctx context.Context, id string) (MirrorOperationRecord, error) {
	if s == nil || s.db == nil {
		return MirrorOperationRecord{}, fmt.Errorf("source mirror operation store is unavailable")
	}
	var record MirrorOperationRecord
	var planJSON, unresolved, runtime, applied, created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT operation_id, distribution_id, repository_id, target_identity, destination_prefix, plan_json, unresolved_json, runtime_json, artifact_digest, source_scenario, source_target_kind, source_target_id, source_digest, closure_digest, recipe_digest, policy_digest, artifact_id, approval_digest, state, manifest_digest, applied_paths_json, error_category, safe_error, created_at, updated_at FROM git_source_mirror_operations WHERE operation_id = ?`, strings.TrimSpace(id)).Scan(
		&record.ID, &record.DistributionID, &record.RepositoryID, &record.TargetIdentity, &record.DestinationPrefix, &planJSON, &unresolved, &runtime, &record.ArtifactDigest, &record.SourceScenario, &record.SourceTargetKind, &record.SourceTargetID, &record.SourceDigest, &record.ClosureDigest, &record.RecipeDigest, &record.PolicyDigest, &record.ArtifactID, &record.ApprovalDigest, &record.State, &record.ManifestDigest, &applied, &record.ErrorCategory, &record.SafeError, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return MirrorOperationRecord{}, ErrMirrorOperationNotFound
	}
	if err != nil {
		return MirrorOperationRecord{}, err
	}
	for _, item := range []struct {
		raw    string
		target any
	}{{planJSON, &record.Plan}, {unresolved, &record.Unresolved}, {runtime, &record.RuntimeRequirements}, {applied, &record.AppliedPaths}} {
		if err := json.Unmarshal([]byte(item.raw), item.target); err != nil {
			return MirrorOperationRecord{}, fmt.Errorf("decode persisted source mirror operation: %w", err)
		}
	}
	record.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	record.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return record, nil
}

// Transition is a compare-and-swap over persisted state. A concurrent retry
// cannot silently claim the same operation state transition.
func (s *SourceMirrorStore) Transition(ctx context.Context, id string, from []string, to string, receipt sourceexport.ApplyReceipt, category, safeError string, now time.Time) error {
	if s == nil || s.db == nil || len(from) == 0 || strings.TrimSpace(to) == "" {
		return fmt.Errorf("valid source mirror transition is required")
	}
	seen := make(map[string]struct{}, len(from))
	for _, state := range from {
		state = strings.TrimSpace(state)
		if _, duplicate := seen[state]; duplicate || !mirrorTransitionAllowed(state, strings.TrimSpace(to)) {
			return fmt.Errorf("source mirror transition %q to %q is not allowed: %w", state, strings.TrimSpace(to), ErrMirrorOperationTransition)
		}
		seen[state] = struct{}{}
	}
	paths, err := json.Marshal(receipt.AppliedPaths)
	if err != nil {
		return err
	}
	manifest := receipt.ManifestDigest
	placeholders := make([]string, len(from))
	args := []any{to, manifest, string(paths), category, safeError, now.UTC().Format(time.RFC3339Nano), strings.TrimSpace(id)}
	for i, state := range from {
		placeholders[i] = "?"
		args = append(args, state)
	}
	query := `UPDATE git_source_mirror_operations SET state = ?, manifest_digest = ?, applied_paths_json = ?, error_category = ?, safe_error = ?, updated_at = ? WHERE operation_id = ? AND state IN (` + strings.Join(placeholders, ",") + `)`
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ErrMirrorOperationState
	}
	return nil
}

func jsonString(values []string) string {
	encoded, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}
