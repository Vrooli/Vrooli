package database

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/repository"
	"agent-manager/internal/runmodel"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/jmoiron/sqlx/reflectx"
	"github.com/sirupsen/logrus"
	eventdomain "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain"
)

// ============================================================================
// RunRepository Implementation
// ============================================================================

type runRepository struct {
	terminalReceiptScope *runmodel.TerminalReceiptScope
	db                   *DB
	log                  *logrus.Logger
}

func nullableTimesEqual(left, right NullableTime) bool {
	if left.Valid != right.Valid {
		return false
	}
	return !left.Valid || left.Time.Equal(right.Time)
}

var _ repository.RunRepository = (*runRepository)(nil)

// runRow is the database row representation for runs.
type runRow struct {
	ExpectedInteractiveStatus       string             `db:"expected_interactive_status"`
	ExpectedInteractiveInvocationAt NullableTime       `db:"expected_interactive_invocation_at"`
	LifecycleVersion                int64              `db:"lifecycle_version"`
	OwnerIdentity                   string             `db:"owner_identity"`
	OwnerEpoch                      int64              `db:"owner_epoch"`
	ID                              uuid.UUID          `db:"id"`
	TaskID                          sql.NullString     `db:"task_id"`
	AgentProfileID                  NullableUUID       `db:"agent_profile_id"`
	Tag                             string             `db:"tag"`
	Label                           string             `db:"label"`
	LabelSource                     string             `db:"label_source"`
	Subject                         sql.NullString     `db:"subject"`
	OwnerSubject                    sql.NullString     `db:"owner_subject"`
	OwnerExpiresAt                  NullableTime       `db:"owner_expires_at"`
	OwnerScopes                     sql.NullString     `db:"owner_scopes"`
	RequestedScopes                 sql.NullString     `db:"requested_scopes"`
	WorkReferences                  sql.NullString     `db:"work_references"`
	WorkloadKind                    string             `db:"workload_kind"`
	WorkloadKey                     string             `db:"workload_key"`
	WorkloadInstance                string             `db:"workload_instance"`
	BillingSnapshot                 sql.NullString     `db:"billing_snapshot"`
	SandboxID                       NullableUUID       `db:"sandbox_id"`
	RunMode                         string             `db:"run_mode"`
	ExecutionMode                   sql.NullString     `db:"execution_mode"`
	HarnessKind                     sql.NullString     `db:"harness_kind"`
	HarnessSessionID                sql.NullString     `db:"harness_session_id"`
	GoalDelivery                    sql.NullString     `db:"goal_delivery"`
	TerminalClass                   sql.NullString     `db:"terminal_class"`
	StopReason                      sql.NullString     `db:"stop_reason"`
	LastHandoff                     sql.NullString     `db:"last_handoff"`
	WebConsoleSessionID             sql.NullString     `db:"web_console_session_id"`
	Status                          string             `db:"status"`
	StartedAt                       NullableTime       `db:"started_at"`
	InteractiveInvocationStartedAt  NullableTime       `db:"interactive_invocation_started_at"`
	EndedAt                         NullableTime       `db:"ended_at"`
	CancelRequestedAt               NullableTime       `db:"cancel_requested_at"`
	GoalID                          sql.NullString     `db:"goal_id"`
	Phase                           string             `db:"phase"`
	LastCheckpointID                NullableUUID       `db:"last_checkpoint_id"`
	LastHeartbeat                   NullableTime       `db:"last_heartbeat"`
	ProgressPercent                 int                `db:"progress_percent"`
	IdempotencyKey                  sql.NullString     `db:"idempotency_key"`
	Summary                         NullableRunSummary `db:"summary"`
	RunResult                       NullableRunResult  `db:"run_result"`
	ErrorMsg                        string             `db:"error_msg"`
	ExitCode                        sql.NullInt32      `db:"exit_code"`
	ApprovalState                   string             `db:"approval_state"`
	ApprovedBy                      string             `db:"approved_by"`
	ApprovedAt                      NullableTime       `db:"approved_at"`
	FinalizationStatus              string             `db:"finalization_status"`
	FinalizationError               string             `db:"finalization_error"`
	FinalizedAt                     NullableTime       `db:"finalized_at"`
	ResolvedConfig                  NullableRunConfig  `db:"resolved_config"`
	DiffPath                        string             `db:"diff_path"`
	LogPath                         string             `db:"log_path"`
	ChangedFiles                    int                `db:"changed_files"`
	TotalSizeBytes                  int64              `db:"total_size_bytes"`
	// CommitHash became additive after the original runs table shipped. SQLite
	// leaves pre-migration rows NULL even though the migration declares a
	// default, so it must remain nullable at the repository boundary.
	CommitHash               sql.NullString        `db:"commit_hash"`
	SandboxConfig            NullableSandboxConfig `db:"sandbox_config"`
	SessionID                sql.NullString        `db:"session_id"`
	RunnerPID                int                   `db:"runner_pid"`
	RunnerPGID               int                   `db:"runner_pgid"`
	TranscriptPath           sql.NullString        `db:"transcript_path"`
	TranscriptCursor         int64                 `db:"transcript_cursor"`
	TranscriptLastSeq        int64                 `db:"transcript_last_seq"`
	ImportSourceHarness      sql.NullString        `db:"import_source_harness"`
	ImportSourceSessionID    sql.NullString        `db:"import_source_session_id"`
	ImportedAt               NullableTime          `db:"imported_at"`
	SourceRunIDs             sql.NullString        `db:"source_run_ids"`
	SourceInvestigationRunID NullableUUID          `db:"source_investigation_run_id"`
	ParentRunID              NullableUUID          `db:"parent_run_id"`
	Depth                    int                   `db:"depth"`
	CharterPath              string                `db:"charter_path"`
	AdmissionContracts       sql.NullString        `db:"admission_contracts"`
	AdmissionContractBinding sql.NullString        `db:"admission_contract_binding"`
	ConversationID           sql.NullString        `db:"conversation_id"`
	// Identity token fields
	IdentityTokenHash         sql.NullString `db:"identity_token_hash"`
	IdentityTokenRevokedAt    NullableTime   `db:"identity_token_revoked_at"`
	IdentityRenewalAnchorHash string         `db:"identity_renewal_anchor_hash"`
	IdentityTokenIssuedAt     NullableTime   `db:"identity_token_issued_at"`
	// Caller-supplied custom env (JSON object), re-injected on continue/wake
	CustomEnv sql.NullString `db:"custom_env"`
	// Await-handle (JSON object) for a parked run; NULL for non-parked runs
	AwaitHandle sql.NullString `db:"await_handle"`
	// Per-effort same-run signal positions are returned for owner check-ins.
	EffortSignalCursors sql.NullString `db:"effort_signal_cursors"`
	// Last-resolved await (re-fetch SSOT) + re-park guard bookkeeping
	LastAwaitKey        sql.NullString `db:"last_await_key"`
	LastAwaitResult     sql.NullString `db:"last_await_result"`
	LastAwaitResolvedAt NullableTime   `db:"last_await_resolved_at"`
	LastWakeSeq         int64          `db:"last_wake_seq"`
	SameKeyParkStreak   int            `db:"same_key_park_streak"`
	// Model provenance
	RequestedModel sql.NullString `db:"requested_model"`
	ActualModel    sql.NullString `db:"actual_model"`
	CanaryArm      sql.NullString `db:"canary_arm"`
	CreatedAt      SQLiteTime     `db:"created_at"`
	UpdatedAt      SQLiteTime     `db:"updated_at"`
}

func (row *runRow) toDomain() *domain.Run {
	sourceRunIDs := parseUUIDSliceJSON(row.SourceRunIDs)
	run := &domain.Run{
		LifecycleVersion:               row.LifecycleVersion,
		OwnerIdentity:                  row.OwnerIdentity,
		OwnerEpoch:                     row.OwnerEpoch,
		ID:                             row.ID,
		TaskID:                         parseNullableUUID(row.TaskID),
		AgentProfileID:                 row.AgentProfileID.ToPtr(),
		Tag:                            row.Tag,
		Label:                          row.Label,
		LabelSource:                    domain.RunLabelSource(row.LabelSource),
		Subject:                        parseStringSliceJSON(row.Subject),
		OwnerSubject:                   row.OwnerSubject.String,
		OwnerExpiresAt:                 row.OwnerExpiresAt.ToPtr(),
		OwnerScopes:                    parseStringSliceJSON(row.OwnerScopes),
		RequestedScopes:                parseStringSliceJSON(row.RequestedScopes),
		WorkReferences:                 parseWorkReferencesJSON(row.WorkReferences),
		Workload:                       domain.WorkloadRef{Kind: domain.WorkloadKind(row.WorkloadKind), Key: row.WorkloadKey, Instance: row.WorkloadInstance},
		Billing:                        decodeBillingSnapshot(row.BillingSnapshot),
		SandboxID:                      row.SandboxID.ToPtr(),
		RunMode:                        domain.RunMode(row.RunMode),
		ExecutionMode:                  domain.ExecutionMode(row.ExecutionMode.String).Normalized(),
		HarnessKind:                    row.HarnessKind.String,
		HarnessSessionID:               row.HarnessSessionID.String,
		GoalDelivery:                   row.GoalDelivery.String,
		TerminalClass:                  domain.RunTerminalClass(row.TerminalClass.String),
		StopReason:                     domain.RunStopReason(row.StopReason.String),
		LastHandoff:                    row.LastHandoff.String,
		WebConsoleSessionID:            row.WebConsoleSessionID.String,
		Status:                         domain.RunStatus(row.Status),
		StartedAt:                      row.StartedAt.ToPtr(),
		InteractiveInvocationStartedAt: row.InteractiveInvocationStartedAt.ToPtr(),
		EndedAt:                        row.EndedAt.ToPtr(),
		CancelRequestedAt:              row.CancelRequestedAt.ToPtr(),
		GoalID:                         row.GoalID.String,
		Phase:                          domain.RunPhase(row.Phase),
		LastCheckpointID:               row.LastCheckpointID.ToPtr(),
		LastHeartbeat:                  row.LastHeartbeat.ToPtr(),
		ProgressPercent:                row.ProgressPercent,
		IdempotencyKey:                 row.IdempotencyKey.String, // Empty string if NULL
		Summary:                        row.Summary.V,
		Result:                         row.RunResult.V,
		ErrorMsg:                       row.ErrorMsg,
		ApprovalState:                  domain.ApprovalState(row.ApprovalState),
		ApprovedBy:                     row.ApprovedBy,
		ApprovedAt:                     row.ApprovedAt.ToPtr(),
		FinalizationStatus:             domain.RunFinalizationStatus(row.FinalizationStatus),
		FinalizationError:              row.FinalizationError,
		FinalizedAt:                    row.FinalizedAt.ToPtr(),
		ResolvedConfig:                 row.ResolvedConfig.V,
		DiffPath:                       row.DiffPath,
		LogPath:                        row.LogPath,
		ChangedFiles:                   row.ChangedFiles,
		TotalSizeBytes:                 row.TotalSizeBytes,
		CommitHash:                     row.CommitHash.String,
		SandboxConfig:                  row.SandboxConfig.V,
		SessionID:                      row.SessionID.String,
		RunnerPID:                      row.RunnerPID,
		RunnerPGID:                     row.RunnerPGID,
		TranscriptPath:                 row.TranscriptPath.String,
		TranscriptCursor:               row.TranscriptCursor,
		TranscriptLastSeq:              row.TranscriptLastSeq,
		ImportSourceHarness:            row.ImportSourceHarness.String,
		ImportSourceSessionID:          row.ImportSourceSessionID.String,
		ImportedAt:                     row.ImportedAt.ToPtr(),
		SourceRunIDs:                   sourceRunIDs,
		SourceInvestigationRunID:       row.SourceInvestigationRunID.ToPtr(),
		ParentRunID:                    row.ParentRunID.ToPtr(),
		Depth:                          row.Depth,
		CharterPath:                    row.CharterPath,
		AdmissionContracts:             parseAdmissionContractsJSON(row.AdmissionContracts),
		AdmissionContractBinding:       parseAdmissionContractBindingJSON(row.AdmissionContractBinding),
		ConversationID:                 row.ConversationID.String,
		// Identity token fields
		IdentityTokenHash:         row.IdentityTokenHash.String,
		IdentityTokenRevokedAt:    row.IdentityTokenRevokedAt.ToPtr(),
		IdentityRenewalAnchorHash: row.IdentityRenewalAnchorHash,
		IdentityTokenIssuedAt:     row.IdentityTokenIssuedAt.ToPtr(),
		CustomEnv:                 parseStringMapJSON(row.CustomEnv),
		AwaitHandle:               parseAwaitHandleJSON(row.AwaitHandle),
		EffortSignalCursors:       parseEffortSignalCursorsJSON(row.EffortSignalCursors),
		LastAwaitKey:              row.LastAwaitKey.String,
		LastAwaitResult:           row.LastAwaitResult.String,
		LastAwaitResolvedAt:       row.LastAwaitResolvedAt.ToPtr(),
		LastWakeSeq:               row.LastWakeSeq,
		SameKeyParkStreak:         row.SameKeyParkStreak,
		// Model provenance
		RequestedModel: row.RequestedModel.String,
		ActualModel:    row.ActualModel.String,
		CanaryArm:      row.CanaryArm.String,
		CreatedAt:      row.CreatedAt.Time(),
		UpdatedAt:      row.UpdatedAt.Time(),
	}
	if row.ExitCode.Valid {
		exitCode := int(row.ExitCode.Int32)
		run.ExitCode = &exitCode
	}
	return run
}

func runFromDomain(r *domain.Run) *runRow {
	finalizationStatus := r.FinalizationStatus
	if finalizationStatus == "" {
		finalizationStatus = domain.RunFinalizationStatusNone
	}
	sourceRunIDs := marshalUUIDSliceJSON(r.SourceRunIDs)
	row := &runRow{
		ID:                             r.ID,
		TaskID:                         nullableUUID(r.TaskID),
		AgentProfileID:                 NewNullableUUID(r.AgentProfileID),
		Tag:                            r.Tag,
		Label:                          r.Label,
		LabelSource:                    string(r.LabelSource),
		Subject:                        sql.NullString{String: marshalStringSliceJSON(r.Subject), Valid: true},
		OwnerSubject:                   sql.NullString{String: r.OwnerSubject, Valid: true},
		OwnerExpiresAt:                 NewNullableTime(r.OwnerExpiresAt),
		OwnerScopes:                    sql.NullString{String: marshalStringSliceJSON(r.OwnerScopes), Valid: true},
		RequestedScopes:                sql.NullString{String: marshalRequestedScopesJSON(r.RequestedScopes), Valid: true},
		WorkReferences:                 sql.NullString{String: marshalWorkReferencesJSON(r.WorkReferences), Valid: true},
		WorkloadKind:                   string(r.Workload.Kind),
		WorkloadKey:                    r.Workload.Key,
		WorkloadInstance:               r.Workload.Instance,
		BillingSnapshot:                sql.NullString{String: marshalBillingSnapshot(r.Billing), Valid: true},
		SandboxID:                      NewNullableUUID(r.SandboxID),
		RunMode:                        string(r.RunMode),
		ExecutionMode:                  sql.NullString{String: string(r.ExecutionMode.Normalized()), Valid: true},
		HarnessKind:                    sql.NullString{String: r.HarnessKind, Valid: r.HarnessKind != ""},
		HarnessSessionID:               sql.NullString{String: r.HarnessSessionID, Valid: r.HarnessSessionID != ""},
		GoalDelivery:                   sql.NullString{String: r.GoalDelivery, Valid: r.GoalDelivery != ""},
		TerminalClass:                  sql.NullString{String: string(r.TerminalClass), Valid: r.TerminalClass != ""},
		StopReason:                     sql.NullString{String: string(r.StopReason), Valid: r.StopReason != ""},
		LastHandoff:                    sql.NullString{String: r.LastHandoff, Valid: r.LastHandoff != ""},
		WebConsoleSessionID:            sql.NullString{String: r.WebConsoleSessionID, Valid: r.WebConsoleSessionID != ""},
		Status:                         string(r.Status),
		LifecycleVersion:               r.LifecycleVersion,
		OwnerIdentity:                  r.OwnerIdentity,
		OwnerEpoch:                     r.OwnerEpoch,
		StartedAt:                      NewNullableTime(r.StartedAt),
		InteractiveInvocationStartedAt: NewNullableTime(r.InteractiveInvocationStartedAt),
		EndedAt:                        NewNullableTime(r.EndedAt),
		CancelRequestedAt:              NewNullableTime(r.CancelRequestedAt),
		GoalID:                         sql.NullString{String: r.GoalID, Valid: true},
		Phase:                          string(r.Phase),
		LastCheckpointID:               NewNullableUUID(r.LastCheckpointID),
		LastHeartbeat:                  NewNullableTime(r.LastHeartbeat),
		ProgressPercent:                r.ProgressPercent,
		IdempotencyKey:                 sql.NullString{String: r.IdempotencyKey, Valid: r.IdempotencyKey != ""},
		Summary:                        NullableRunSummary{V: r.Summary},
		RunResult:                      NullableRunResult{V: r.Result},
		ErrorMsg:                       r.ErrorMsg,
		ApprovalState:                  string(r.ApprovalState),
		ApprovedBy:                     r.ApprovedBy,
		ApprovedAt:                     NewNullableTime(r.ApprovedAt),
		FinalizationStatus:             string(finalizationStatus),
		FinalizationError:              r.FinalizationError,
		FinalizedAt:                    NewNullableTime(r.FinalizedAt),
		ResolvedConfig:                 NullableRunConfig{V: r.ResolvedConfig},
		DiffPath:                       r.DiffPath,
		LogPath:                        r.LogPath,
		ChangedFiles:                   r.ChangedFiles,
		TotalSizeBytes:                 r.TotalSizeBytes,
		CommitHash:                     sql.NullString{String: r.CommitHash, Valid: r.CommitHash != ""},
		SandboxConfig:                  NullableSandboxConfig{V: r.SandboxConfig},
		SessionID:                      sql.NullString{String: r.SessionID, Valid: r.SessionID != ""},
		RunnerPID:                      r.RunnerPID,
		RunnerPGID:                     r.RunnerPGID,
		TranscriptPath:                 sql.NullString{String: r.TranscriptPath, Valid: r.TranscriptPath != ""},
		TranscriptCursor:               r.TranscriptCursor,
		TranscriptLastSeq:              r.TranscriptLastSeq,
		ImportSourceHarness:            sql.NullString{String: r.ImportSourceHarness, Valid: r.ImportSourceHarness != ""},
		ImportSourceSessionID:          sql.NullString{String: r.ImportSourceSessionID, Valid: r.ImportSourceSessionID != ""},
		ImportedAt:                     NewNullableTime(r.ImportedAt),
		SourceRunIDs:                   sql.NullString{String: sourceRunIDs, Valid: sourceRunIDs != ""},
		SourceInvestigationRunID:       NewNullableUUID(r.SourceInvestigationRunID),
		ParentRunID:                    NewNullableUUID(r.ParentRunID),
		Depth:                          r.Depth,
		CharterPath:                    r.CharterPath,
		AdmissionContracts:             sql.NullString{String: marshalAdmissionContractsJSON(r.AdmissionContracts), Valid: true},
		AdmissionContractBinding:       sql.NullString{String: marshalAdmissionContractBindingJSON(r.AdmissionContractBinding), Valid: true},
		ConversationID:                 sql.NullString{String: r.ConversationID, Valid: r.ConversationID != ""},
		// Identity token fields
		IdentityTokenHash:         sql.NullString{String: r.IdentityTokenHash, Valid: r.IdentityTokenHash != ""},
		IdentityTokenRevokedAt:    NewNullableTime(r.IdentityTokenRevokedAt),
		IdentityRenewalAnchorHash: r.IdentityRenewalAnchorHash,
		IdentityTokenIssuedAt:     NewNullableTime(r.IdentityTokenIssuedAt),
		CustomEnv:                 marshalStringMapJSON(r.CustomEnv),
		AwaitHandle:               marshalAwaitHandleJSON(r.AwaitHandle),
		LastAwaitKey:              sql.NullString{String: r.LastAwaitKey, Valid: r.LastAwaitKey != ""},
		LastAwaitResult:           sql.NullString{String: r.LastAwaitResult, Valid: r.LastAwaitResult != ""},
		LastAwaitResolvedAt:       NewNullableTime(r.LastAwaitResolvedAt),
		LastWakeSeq:               r.LastWakeSeq,
		SameKeyParkStreak:         r.SameKeyParkStreak,
		// Model provenance
		RequestedModel: sql.NullString{String: r.RequestedModel, Valid: r.RequestedModel != ""},
		ActualModel:    sql.NullString{String: r.ActualModel, Valid: r.ActualModel != ""},
		// The additive migration makes canary_arm NOT NULL. Bind the empty
		// value explicitly for historical/imported runs instead of sending
		// SQL NULL and making every external transcript adoption fail.
		CanaryArm: sql.NullString{String: r.CanaryArm, Valid: true},
		CreatedAt: SQLiteTime(r.CreatedAt),
		UpdatedAt: SQLiteTime(r.UpdatedAt),
	}
	if r.ExitCode != nil {
		row.ExitCode = sql.NullInt32{Int32: int32(*r.ExitCode), Valid: true}
	}
	return row
}

func parseUUIDSliceJSON(raw sql.NullString) []uuid.UUID {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw.String), &ids); err != nil {
		return nil
	}
	out := make([]uuid.UUID, 0, len(ids))
	for _, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil {
			continue
		}
		out = append(out, id)
	}
	return out
}

func parseNullableUUID(raw sql.NullString) uuid.UUID {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return uuid.Nil
	}
	id, err := uuid.Parse(raw.String)
	if err != nil {
		return uuid.Nil
	}
	return id
}

func nullableUUID(id uuid.UUID) sql.NullString {
	if id == uuid.Nil {
		return sql.NullString{}
	}
	return sql.NullString{String: id.String(), Valid: true}
}

func parseStringSliceJSON(raw sql.NullString) []string {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw.String), &values); err != nil {
		return nil
	}
	return values
}

func parseWorkReferencesJSON(raw sql.NullString) []*eventdomain.WorkReference {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil
	}
	var values []*eventdomain.WorkReference
	if err := json.Unmarshal([]byte(raw.String), &values); err != nil {
		return nil
	}
	return values
}

func marshalWorkReferencesJSON(values []*eventdomain.WorkReference) string {
	if len(values) == 0 {
		return "[]"
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func marshalStringSliceJSON(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

// Preserve absent versus explicitly empty narrowing across durable run reads.
func marshalRequestedScopesJSON(values []string) string {
	if values == nil {
		return "null"
	}
	return marshalStringSliceJSON(values)
}

func marshalBillingSnapshot(value domain.BillingSnapshot) string {
	data, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func decodeBillingSnapshot(raw sql.NullString) domain.BillingSnapshot {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return domain.BillingSnapshot{Mode: domain.BillingModeUnknown}
	}
	var value domain.BillingSnapshot
	if err := json.Unmarshal([]byte(raw.String), &value); err != nil || value.Mode == "" {
		value.Mode = domain.BillingModeUnknown
	}
	return value
}

// parseStringMapJSON decodes a JSON object column into a string map, returning
// nil for NULL / empty / malformed values so callers can merge unconditionally.
func parseStringMapJSON(raw sql.NullString) map[string]string {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(raw.String), &m); err != nil {
		return nil
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// marshalStringMapJSON encodes a string map as a JSON object column, storing
// NULL (Valid=false) for empty maps so existing rows decode unchanged.
func marshalStringMapJSON(m map[string]string) sql.NullString {
	if len(m) == 0 {
		return sql.NullString{}
	}
	data, err := json.Marshal(m)
	if err != nil {
		return sql.NullString{}
	}
	return sql.NullString{String: string(data), Valid: true}
}

func marshalUUIDSliceJSON(ids []uuid.UUID) string {
	if len(ids) == 0 {
		return "[]"
	}
	values := make([]string, 0, len(ids))
	for _, id := range ids {
		values = append(values, id.String())
	}
	data, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(data)
}

const runColumns = `id, lifecycle_version, owner_identity, owner_epoch, task_id, agent_profile_id, tag, label, label_source, subject, owner_subject, owner_expires_at, owner_scopes, requested_scopes, work_references, workload_kind, workload_key, workload_instance, billing_snapshot, sandbox_id, run_mode,
	execution_mode, harness_kind, harness_session_id, goal_delivery, terminal_class, stop_reason, last_handoff, web_console_session_id, status,
	started_at, interactive_invocation_started_at, ended_at, cancel_requested_at, goal_id, phase, last_checkpoint_id, last_heartbeat, progress_percent,
	idempotency_key, summary, run_result, error_msg, exit_code, approval_state, approved_by, approved_at,
	finalization_status, finalization_error, finalized_at,
	resolved_config, diff_path, log_path, changed_files, total_size_bytes, commit_hash, sandbox_config, session_id,
	runner_pid, runner_pgid, transcript_path, transcript_cursor, transcript_last_seq, import_source_harness, import_source_session_id, imported_at,
	source_run_ids, source_investigation_run_id, parent_run_id, depth, charter_path, conversation_id, admission_contracts, admission_contract_binding,
	identity_token_hash, identity_token_revoked_at, identity_renewal_anchor_hash, identity_token_issued_at, custom_env, await_handle,
	effort_signal_cursors,
	last_await_key, last_await_result, last_await_resolved_at, last_wake_seq, same_key_park_streak,
	requested_model, actual_model, canary_arm,
	created_at, updated_at`

// listRunColumns contains the pruned column set for List() queries.
// Omits heavy fields: summary, resolved_config, sandbox_config,
// idempotency_key, last_checkpoint_id, diff_path, log_path,
// approved_by, approved_at.
// NOTE: last_heartbeat MUST be included — the reconciler depends on it
// to detect stale runs. Without it, every run appears stale after creation.
const listRunColumns = `id, lifecycle_version, owner_identity, owner_epoch, task_id, agent_profile_id, tag, label, label_source, subject, owner_subject, owner_expires_at, owner_scopes, requested_scopes, work_references, workload_kind, workload_key, workload_instance, billing_snapshot, sandbox_id, run_mode,
	execution_mode, harness_kind, harness_session_id, goal_delivery, terminal_class, stop_reason, last_handoff, web_console_session_id, status,
	started_at, interactive_invocation_started_at, ended_at, phase, last_heartbeat, progress_percent,
	error_msg, exit_code, approval_state, finalization_status, finalization_error, finalized_at,
	changed_files, total_size_bytes, commit_hash, session_id,
	runner_pid, runner_pgid, transcript_path, transcript_cursor, transcript_last_seq, import_source_harness, import_source_session_id, imported_at,
	source_run_ids, source_investigation_run_id, parent_run_id, depth, charter_path, conversation_id,
	requested_model, actual_model, canary_arm,
	created_at, updated_at`

// listRunLiteRow is the database row representation for the pruned list query.
type listRunLiteRow struct {
	SubAgentCount                  int            `db:"sub_agent_count"`
	LifecycleVersion               int64          `db:"lifecycle_version"`
	OwnerIdentity                  string         `db:"owner_identity"`
	OwnerEpoch                     int64          `db:"owner_epoch"`
	ID                             uuid.UUID      `db:"id"`
	TaskID                         sql.NullString `db:"task_id"`
	AgentProfileID                 NullableUUID   `db:"agent_profile_id"`
	Tag                            string         `db:"tag"`
	Label                          string         `db:"label"`
	LabelSource                    string         `db:"label_source"`
	Subject                        sql.NullString `db:"subject"`
	OwnerSubject                   sql.NullString `db:"owner_subject"`
	OwnerExpiresAt                 NullableTime   `db:"owner_expires_at"`
	OwnerScopes                    sql.NullString `db:"owner_scopes"`
	RequestedScopes                sql.NullString `db:"requested_scopes"`
	WorkReferences                 sql.NullString `db:"work_references"`
	WorkloadKind                   string         `db:"workload_kind"`
	WorkloadKey                    string         `db:"workload_key"`
	WorkloadInstance               string         `db:"workload_instance"`
	BillingSnapshot                sql.NullString `db:"billing_snapshot"`
	SandboxID                      NullableUUID   `db:"sandbox_id"`
	RunMode                        string         `db:"run_mode"`
	ExecutionMode                  sql.NullString `db:"execution_mode"`
	HarnessKind                    sql.NullString `db:"harness_kind"`
	HarnessSessionID               sql.NullString `db:"harness_session_id"`
	GoalDelivery                   sql.NullString `db:"goal_delivery"`
	TerminalClass                  sql.NullString `db:"terminal_class"`
	StopReason                     sql.NullString `db:"stop_reason"`
	LastHandoff                    sql.NullString `db:"last_handoff"`
	WebConsoleSessionID            sql.NullString `db:"web_console_session_id"`
	Status                         string         `db:"status"`
	StartedAt                      NullableTime   `db:"started_at"`
	InteractiveInvocationStartedAt NullableTime   `db:"interactive_invocation_started_at"`
	EndedAt                        NullableTime   `db:"ended_at"`
	Phase                          string         `db:"phase"`
	LastHeartbeat                  NullableTime   `db:"last_heartbeat"`
	ProgressPercent                int            `db:"progress_percent"`
	ErrorMsg                       string         `db:"error_msg"`
	ExitCode                       sql.NullInt32  `db:"exit_code"`
	ApprovalState                  string         `db:"approval_state"`
	FinalizationStatus             string         `db:"finalization_status"`
	FinalizationError              string         `db:"finalization_error"`
	FinalizedAt                    NullableTime   `db:"finalized_at"`
	ChangedFiles                   int            `db:"changed_files"`
	TotalSizeBytes                 int64          `db:"total_size_bytes"`
	// See runRow.CommitHash: legacy rows can contain NULL after the additive
	// migration, while the domain contract represents no commit as an empty
	// string.
	CommitHash               sql.NullString `db:"commit_hash"`
	SessionID                sql.NullString `db:"session_id"`
	RunnerPID                int            `db:"runner_pid"`
	RunnerPGID               int            `db:"runner_pgid"`
	TranscriptPath           sql.NullString `db:"transcript_path"`
	TranscriptCursor         int64          `db:"transcript_cursor"`
	TranscriptLastSeq        int64          `db:"transcript_last_seq"`
	ImportSourceHarness      sql.NullString `db:"import_source_harness"`
	ImportSourceSessionID    sql.NullString `db:"import_source_session_id"`
	ImportedAt               NullableTime   `db:"imported_at"`
	SourceRunIDs             sql.NullString `db:"source_run_ids"`
	SourceInvestigationRunID NullableUUID   `db:"source_investigation_run_id"`
	ParentRunID              NullableUUID   `db:"parent_run_id"`
	Depth                    int            `db:"depth"`
	CharterPath              string         `db:"charter_path"`
	ConversationID           sql.NullString `db:"conversation_id"`
	RequestedModel           sql.NullString `db:"requested_model"`
	ActualModel              sql.NullString `db:"actual_model"`
	CanaryArm                sql.NullString `db:"canary_arm"`
	CreatedAt                SQLiteTime     `db:"created_at"`
	UpdatedAt                SQLiteTime     `db:"updated_at"`
	// Computed field from JOIN
	PromptPreview sql.NullString `db:"prompt_preview"`
}

func marshalAdmissionContractsJSON(value []domain.AdmissionContractSnapshot) string {
	if len(value) == 0 {
		return "[]"
	}
	type storedContract struct {
		ContractID     string `json:"contract_id"`
		SnapshotBase64 string `json:"snapshot_base64"`
		SHA256         string `json:"sha256"`
	}
	stored := make([]storedContract, 0, len(value))
	for _, contract := range value {
		stored = append(stored, storedContract{ContractID: contract.ContractID, SnapshotBase64: base64.StdEncoding.EncodeToString(contract.JSONSnapshot), SHA256: contract.SHA256})
	}
	raw, err := json.Marshal(stored)
	if err != nil {
		return "[]"
	}
	return string(raw)
}
func parseAdmissionContractsJSON(value sql.NullString) []domain.AdmissionContractSnapshot {
	type storedContract struct {
		ContractID     string `json:"contract_id"`
		SnapshotBase64 string `json:"snapshot_base64"`
		SHA256         string `json:"sha256"`
	}
	var stored []storedContract
	if !value.Valid || json.Unmarshal([]byte(value.String), &stored) != nil {
		return nil
	}
	result := make([]domain.AdmissionContractSnapshot, 0, len(stored))
	for _, contract := range stored {
		snapshot, err := base64.StdEncoding.DecodeString(contract.SnapshotBase64)
		if err != nil {
			continue
		}
		result = append(result, domain.AdmissionContractSnapshot{ContractID: contract.ContractID, JSONSnapshot: snapshot, SHA256: contract.SHA256})
	}
	return result
}
func marshalAdmissionContractBindingJSON(value *domain.AdmissionContractBinding) string {
	if value == nil {
		return ""
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}
func parseAdmissionContractBindingJSON(value sql.NullString) *domain.AdmissionContractBinding {
	if !value.Valid || value.String == "" {
		return nil
	}
	var result domain.AdmissionContractBinding
	if json.Unmarshal([]byte(value.String), &result) != nil {
		return nil
	}
	return &result
}

func (row *listRunLiteRow) toDomain() *domain.Run {
	sourceRunIDs := parseUUIDSliceJSON(row.SourceRunIDs)
	run := &domain.Run{
		SubAgentCount:                  row.SubAgentCount,
		LifecycleVersion:               row.LifecycleVersion,
		OwnerIdentity:                  row.OwnerIdentity,
		OwnerEpoch:                     row.OwnerEpoch,
		ID:                             row.ID,
		TaskID:                         parseNullableUUID(row.TaskID),
		AgentProfileID:                 row.AgentProfileID.ToPtr(),
		Tag:                            row.Tag,
		Label:                          row.Label,
		LabelSource:                    domain.RunLabelSource(row.LabelSource),
		Subject:                        parseStringSliceJSON(row.Subject),
		OwnerSubject:                   row.OwnerSubject.String,
		OwnerScopes:                    parseStringSliceJSON(row.OwnerScopes),
		OwnerExpiresAt:                 row.OwnerExpiresAt.ToPtr(),
		RequestedScopes:                parseStringSliceJSON(row.RequestedScopes),
		WorkReferences:                 parseWorkReferencesJSON(row.WorkReferences),
		Workload:                       domain.WorkloadRef{Kind: domain.WorkloadKind(row.WorkloadKind), Key: row.WorkloadKey, Instance: row.WorkloadInstance},
		Billing:                        decodeBillingSnapshot(row.BillingSnapshot),
		SandboxID:                      row.SandboxID.ToPtr(),
		RunMode:                        domain.RunMode(row.RunMode),
		ExecutionMode:                  domain.ExecutionMode(row.ExecutionMode.String).Normalized(),
		HarnessKind:                    row.HarnessKind.String,
		HarnessSessionID:               row.HarnessSessionID.String,
		GoalDelivery:                   row.GoalDelivery.String,
		TerminalClass:                  domain.RunTerminalClass(row.TerminalClass.String),
		StopReason:                     domain.RunStopReason(row.StopReason.String),
		LastHandoff:                    row.LastHandoff.String,
		WebConsoleSessionID:            row.WebConsoleSessionID.String,
		Status:                         domain.RunStatus(row.Status),
		StartedAt:                      row.StartedAt.ToPtr(),
		InteractiveInvocationStartedAt: row.InteractiveInvocationStartedAt.ToPtr(),
		EndedAt:                        row.EndedAt.ToPtr(),
		Phase:                          domain.RunPhase(row.Phase),
		LastHeartbeat:                  row.LastHeartbeat.ToPtr(),
		ProgressPercent:                row.ProgressPercent,
		ErrorMsg:                       row.ErrorMsg,
		ApprovalState:                  domain.ApprovalState(row.ApprovalState),
		FinalizationStatus:             domain.RunFinalizationStatus(row.FinalizationStatus),
		FinalizationError:              row.FinalizationError,
		FinalizedAt:                    row.FinalizedAt.ToPtr(),
		ChangedFiles:                   row.ChangedFiles,
		TotalSizeBytes:                 row.TotalSizeBytes,
		CommitHash:                     row.CommitHash.String,
		SessionID:                      row.SessionID.String,
		RunnerPID:                      row.RunnerPID,
		RunnerPGID:                     row.RunnerPGID,
		TranscriptPath:                 row.TranscriptPath.String,
		TranscriptCursor:               row.TranscriptCursor,
		TranscriptLastSeq:              row.TranscriptLastSeq,
		ImportSourceHarness:            row.ImportSourceHarness.String,
		ImportSourceSessionID:          row.ImportSourceSessionID.String,
		ImportedAt:                     row.ImportedAt.ToPtr(),
		SourceRunIDs:                   sourceRunIDs,
		SourceInvestigationRunID:       row.SourceInvestigationRunID.ToPtr(),
		ParentRunID:                    row.ParentRunID.ToPtr(),
		Depth:                          row.Depth,
		CharterPath:                    row.CharterPath,
		ConversationID:                 row.ConversationID.String,
		RequestedModel:                 row.RequestedModel.String,
		ActualModel:                    row.ActualModel.String,
		CanaryArm:                      row.CanaryArm.String,
		PromptPreview:                  row.PromptPreview.String,
		CreatedAt:                      row.CreatedAt.Time(),
		UpdatedAt:                      row.UpdatedAt.Time(),
	}
	if row.ExitCode.Valid {
		exitCode := int(row.ExitCode.Int32)
		run.ExitCode = &exitCode
	}
	return run
}

func (r *runRepository) Create(ctx context.Context, run *domain.Run) error {
	prepareRunForInsert(run)
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return wrapDBError("create", "Run", run.ID.String(), err)
	}
	defer tx.Rollback()
	if err := r.insertRun(ctx, tx, run); err != nil {
		return err
	}
	return tx.Commit()
}

func prepareRunForInsert(run *domain.Run) {
	if run.ID == uuid.Nil {
		run.ID = uuid.New()
	}
	now := time.Now()
	run.CreatedAt = now
	run.UpdatedAt = now
}

// derivedRunDepthSQL is the single derivation of runs.depth: a root is 0 and a
// child is its parent's depth + 1, read in the writing transaction. A child
// whose parent row is gone still has a parent, so it is at least 1.
const derivedRunDepthSQL = `COALESCE((SELECT parent.depth + 1 FROM runs parent WHERE parent.id = :parent_run_id), CASE WHEN :parent_run_id IS NULL THEN 0 ELSE 1 END)`

func (r *runRepository) insertRun(ctx context.Context, tx *Tx, run *domain.Run) error {
	row := runFromDomain(run)
	query := `INSERT INTO runs (id, lifecycle_version, owner_identity, owner_epoch, task_id, agent_profile_id, tag, label, label_source, subject, owner_subject, owner_expires_at, owner_scopes, requested_scopes, work_references, workload_kind, workload_key, workload_instance, billing_snapshot, sandbox_id, run_mode,
			execution_mode, harness_kind, harness_session_id, goal_delivery, terminal_class, stop_reason, last_handoff, web_console_session_id, status,
			started_at, interactive_invocation_started_at, ended_at, cancel_requested_at, goal_id, phase, last_checkpoint_id, last_heartbeat, progress_percent,
			idempotency_key, summary, run_result, error_msg, exit_code, approval_state, approved_by, approved_at,
			finalization_status, finalization_error, finalized_at,
			resolved_config, diff_path, log_path, changed_files, total_size_bytes, commit_hash, sandbox_config, session_id,
			runner_pid, runner_pgid, transcript_path, transcript_cursor, transcript_last_seq, import_source_harness, import_source_session_id, imported_at,
			source_run_ids, source_investigation_run_id, parent_run_id, depth, charter_path, conversation_id, admission_contracts, admission_contract_binding,
			identity_token_hash, identity_token_revoked_at, identity_renewal_anchor_hash, identity_token_issued_at, custom_env, await_handle,
			last_await_key, last_await_result, last_await_resolved_at, last_wake_seq, same_key_park_streak,
			requested_model, actual_model, canary_arm,
			created_at, updated_at)
			VALUES (:id, :lifecycle_version, :owner_identity, :owner_epoch, :task_id, :agent_profile_id, :tag, :label, :label_source, :subject, :owner_subject, :owner_expires_at, :owner_scopes, :requested_scopes, :work_references, :workload_kind, :workload_key, :workload_instance, :billing_snapshot, :sandbox_id, :run_mode,
			:execution_mode, :harness_kind, :harness_session_id, :goal_delivery, :terminal_class, :stop_reason, :last_handoff, :web_console_session_id, :status,
			:started_at, :interactive_invocation_started_at, :ended_at, :cancel_requested_at, :goal_id, :phase, :last_checkpoint_id, :last_heartbeat, :progress_percent,
			:idempotency_key, :summary, :run_result, :error_msg, :exit_code, :approval_state, :approved_by, :approved_at,
			:finalization_status, :finalization_error, :finalized_at,
			:resolved_config, :diff_path, :log_path, :changed_files, :total_size_bytes, :commit_hash, :sandbox_config, :session_id,
			:runner_pid, :runner_pgid, :transcript_path, :transcript_cursor, :transcript_last_seq, :import_source_harness, :import_source_session_id, :imported_at,
			:source_run_ids, :source_investigation_run_id, :parent_run_id, ` + derivedRunDepthSQL + `, :charter_path, :conversation_id, :admission_contracts, :admission_contract_binding,
			:identity_token_hash, :identity_token_revoked_at, :identity_renewal_anchor_hash, :identity_token_issued_at, :custom_env, :await_handle,
			:last_await_key, :last_await_result, :last_await_resolved_at, :last_wake_seq, :same_key_park_streak,
			:requested_model, :actual_model, :canary_arm,
			:created_at, :updated_at)`
	_, err := tx.NamedExecContext(ctx, query, row)
	if err != nil {
		r.log.WithError(err).Error("Failed to create run")
		return wrapDBError("create", "Run", run.ID.String(), err)
	}
	if run.IdempotencyKey != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO run_creation_receipts (idempotency_key, run_id, task_id, owner_subject, created_at) VALUES (?, ?, ?, ?, ?)`, run.IdempotencyKey, run.ID, row.TaskID, row.OwnerSubject, row.CreatedAt); err != nil {
			return wrapDBError("record_creation", "Run", run.ID.String(), err)
		}
	}
	return nil
}

func (r *runRepository) Get(ctx context.Context, id uuid.UUID) (*domain.Run, error) {
	query := fmt.Sprintf("SELECT %s FROM runs WHERE id = ?", runColumns)
	var row runRow
	if err := r.db.GetContext(ctx, &row, query, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("get", "Run", id.String(), err)
	}
	return row.toDomain(), nil
}

// GetMany loads full run snapshots with one owner query. Missing identities are
// omitted from the result; callers retain the requested set when deciding
// whether missing evidence is partial.
func (r *runRepository) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*domain.Run, error) {
	result := make(map[uuid.UUID]*domain.Run, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	const batchSize = 500
	for start := 0; start < len(ids); start += batchSize {
		end := start + batchSize
		if end > len(ids) {
			end = len(ids)
		}
		batch := ids[start:end]
		marks := strings.TrimSuffix(strings.Repeat("?,", len(batch)), ",")
		args := make([]interface{}, len(batch))
		for i, id := range batch {
			args[i] = id
		}
		query := fmt.Sprintf("SELECT %s FROM runs WHERE id IN (%s)", runColumns, marks)
		var rows []runRow
		if err := r.db.SelectContext(ctx, &rows, query, args...); err != nil {
			return nil, wrapDBError("get_many", "Run", "", err)
		}
		for i := range rows {
			run := rows[i].toDomain()
			result[run.ID] = run
		}
	}
	return result, nil
}

// getTx reads the current canonical run within an existing owner transaction.
func (r *runRepository) getTx(ctx context.Context, tx *Tx, id uuid.UUID) (*domain.Run, error) {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM runs WHERE id = ?", runColumns), id)
	if err != nil {
		return nil, wrapDBError("get", "Run", id.String(), err)
	}
	defer rows.Close()
	mapper := r.db.mapper
	if mapper == nil {
		mapper = reflectx.NewMapper("db")
	}
	xrows := &sqlx.Rows{Rows: rows, Mapper: mapper}
	if !xrows.Next() {
		if err := xrows.Err(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	var row runRow
	if err := xrows.StructScan(&row); err != nil {
		return nil, wrapDBError("get", "Run", id.String(), err)
	}
	return row.toDomain(), nil
}

func (r *runRepository) ListByTask(ctx context.Context, taskID uuid.UUID, filter repository.ListFilter) ([]*domain.Run, error) {
	return r.List(ctx, repository.RunListFilter{
		ListFilter: filter,
		TaskID:     &taskID,
	})
}

func (r *runRepository) UpdateRunLabel(ctx context.Context, id uuid.UUID, label string, source domain.RunLabelSource) error {
	label = strings.TrimSpace(label)
	if label == "" {
		return fmt.Errorf("run label is required")
	}
	if source == "" {
		return fmt.Errorf("run label source is required")
	}
	const query = `UPDATE runs SET label = ?, label_source = ?, updated_at = ? WHERE id = ?`
	if _, err := r.db.ExecContext(ctx, query, label, string(source), SQLiteTime(time.Now()), id); err != nil {
		return wrapDBError("update_label", "Run", id.String(), err)
	}
	return nil
}

// UpdateRunSubject updates only the derived subject projection.
func (r *runRepository) UpdateRunSubject(ctx context.Context, id uuid.UUID, subject []string) error {
	encoded, err := json.Marshal(subject)
	if err != nil {
		return fmt.Errorf("marshal run subject: %w", err)
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE runs SET subject = ?, updated_at = ? WHERE id = ?`, string(encoded), SQLiteTime(time.Now()), id); err != nil {
		return wrapDBError("update_subject", "Run", id.String(), err)
	}
	return nil
}

// UpdateResolvedConfig rewrites only resolved_config, and only while the run
// still has expectedStatus, so it cannot clobber a transition that raced it.
func (r *runRepository) UpdateResolvedConfig(ctx context.Context, id uuid.UUID, cfg *domain.RunConfig, expectedStatus domain.RunStatus) (bool, error) {
	value, err := NullableRunConfig{V: cfg}.Value()
	if err != nil {
		return false, fmt.Errorf("marshal resolved config: %w", err)
	}
	result, err := r.db.ExecContext(ctx, `UPDATE runs SET resolved_config = ?, updated_at = ? WHERE id = ? AND status = ?`,
		value, SQLiteTime(time.Now()), id, string(expectedStatus))
	if err != nil {
		return false, wrapDBError("update_resolved_config", "Run", id.String(), err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return rows == 1, nil
}

// TouchHeartbeat atomically updates only last_heartbeat (and updated_at) and
// only while the run is still actively executing (running or starting). The
// status guard in the WHERE clause means a heartbeat that races a park/stop
// transition is a no-op (0 rows) rather than a clobber: it can never rewrite a
// parked/terminal status back to running. Returns true when a row matched.
func (r *runRepository) TouchHeartbeat(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	const query = `UPDATE runs SET last_heartbeat = ?, updated_at = ?
		WHERE id = ? AND status IN (?, ?)`
	hb, err := NullableTime{Time: at, Valid: true}.Value()
	if err != nil {
		return false, wrapDBError("touch_heartbeat", "Run", id.String(), err)
	}
	now, err := NullableTime{Time: time.Now(), Valid: true}.Value()
	if err != nil {
		return false, wrapDBError("touch_heartbeat", "Run", id.String(), err)
	}
	res, err := r.db.ExecContext(ctx, query, hb, now, id,
		string(domain.RunStatusRunning), string(domain.RunStatusStarting))
	if err != nil {
		return false, wrapDBError("touch_heartbeat", "Run", id.String(), err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, wrapDBError("touch_heartbeat", "Run", id.String(), err)
	}
	return affected > 0, nil
}

// BeginInteractiveInvocation advances only the retained-session invocation
// fence for the exact active run owner. Keeping this as a single-column update
// prevents a concurrent transcript callback from replacing its cursor with a
// stale full Run snapshot.
func (r *runRepository) BeginInteractiveInvocation(ctx context.Context, run *domain.Run, expectedStatus domain.RunStatus, expectedStartedAt *time.Time, at time.Time) (bool, error) {
	if run == nil || run.ID == uuid.Nil || run.TaskID == uuid.Nil || run.Status != domain.RunStatusRunning ||
		run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive || expectedStatus != domain.RunStatusStarting && expectedStatus != domain.RunStatusRunning ||
		(expectedStatus == domain.RunStatusRunning && (run.SessionID == "" || run.WebConsoleSessionID == "")) ||
		(expectedStartedAt != nil && !at.After(*expectedStartedAt)) {
		return false, fmt.Errorf("begin interactive invocation requires the exact starting or running interactive owner")
	}
	priorInvocation := NullableTime{}
	if expectedStartedAt != nil {
		priorInvocation = NewNullableTime(expectedStartedAt)
	}
	query := `UPDATE runs SET interactive_invocation_started_at = ?, updated_at = ?
		WHERE id = ? AND task_id = ? AND status = ? AND execution_mode = ? AND lifecycle_version = ?
		AND interactive_invocation_started_at IS ? AND cancel_requested_at IS NULL
		AND EXISTS (SELECT 1 FROM tasks WHERE tasks.id = runs.task_id AND tasks.current_run_id = runs.id
			AND tasks.status NOT IN (?, ?, ?))`
	args := []any{
		NewNullableTime(&at), NewNullableTime(&at), run.ID, run.TaskID, string(expectedStatus), string(domain.ExecutionModeInteractive), run.LifecycleVersion, priorInvocation,
		string(domain.TaskStatusCancelled), string(domain.TaskStatusApproved), string(domain.TaskStatusRejected),
	}
	if expectedStatus == domain.RunStatusRunning {
		query += ` AND session_id = ? AND web_console_session_id = ?`
		args = append(args, run.SessionID, run.WebConsoleSessionID)
	}
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, wrapDBError("begin_interactive_invocation", "Run", run.ID.String(), err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return false, wrapDBError("begin_interactive_invocation", "Run", run.ID.String(), err)
	}
	if changed != 1 {
		return false, nil
	}
	stamp := at
	run.InteractiveInvocationStartedAt = &stamp
	run.UpdatedAt = at
	return true, nil
}

// RequestCancellation atomically stamps the durable cancellation intent
// (cancel_requested_at) on a pending or actively executing run. The first stamp
// also advances lifecycle_version, fencing full-row writers that read the run
// before cancellation was requested. It returns true when the intent was newly
// recorded and false when it was already stamped or the run is no longer
// cancellable. The status guard is applied in SQL so a stale caller cannot stamp
// a run that has already reached a terminal state. A repeated stop request is a
// no-op and does not consume another lifecycle version.
func (r *runRepository) RequestCancellation(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	const query = `UPDATE runs SET cancel_requested_at = ?, updated_at = ?, lifecycle_version = lifecycle_version + 1
		WHERE id = ? AND cancel_requested_at IS NULL AND status IN (?, ?, ?)`
	stamp, err := NullableTime{Time: at, Valid: true}.Value()
	if err != nil {
		return false, wrapDBError("request_cancellation", "Run", id.String(), err)
	}
	now, err := NullableTime{Time: time.Now(), Valid: true}.Value()
	if err != nil {
		return false, wrapDBError("request_cancellation", "Run", id.String(), err)
	}
	res, err := r.db.ExecContext(ctx, query, stamp, now, id,
		string(domain.RunStatusPending), string(domain.RunStatusRunning), string(domain.RunStatusStarting))
	if err != nil {
		return false, wrapDBError("request_cancellation", "Run", id.String(), err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, wrapDBError("request_cancellation", "Run", id.String(), err)
	}
	return affected > 0, nil
}

// UpdateRunnerStreamState persists ONLY the managed-run runner streaming columns (session
// id, runner pid/pgid, transcript path/cursor/seq) and ONLY while the run is
// still actively executing (running or starting). Once an attached root has a
// renewal anchor, its process/session fields are proof inputs and this stream
// writer is excluded; unanchored attached rows retain their legacy behavior.
// The status guard means an
// in-flight transcript callback (OnAdvance/OnProcessStart/OnSessionID) that
// races a park/stop/terminal transition is a no-op rather than a clobber: it
// can never rewrite a parked/terminal status back to running. This exclusion
// is limited to attached rows with a renewal anchor; legacy rows keep their
// prior stream-writer behavior.
//
// Returns true when a row matched. The status literals mirror domain.RunStatus{Running,Starting}
// (the status column is free-text).
func (r *runRepository) UpdateRunnerStreamState(ctx context.Context, run *domain.Run) (bool, error) {
	run.UpdatedAt = time.Now()
	row := runFromDomain(run)
	const query = `UPDATE runs SET
		session_id = ?, runner_pid = ?, runner_pgid = ?,
		transcript_path = ?, transcript_cursor = MAX(transcript_cursor, ?), transcript_last_seq = MAX(transcript_last_seq, ?), updated_at = ?
		WHERE id = ? AND status IN (?, ?) AND lifecycle_version = ?
		  AND interactive_invocation_started_at IS ?
		  AND (execution_mode IS NULL OR execution_mode <> 'attached' OR identity_renewal_anchor_hash = '')
		  AND owner_epoch = ?`
	res, err := r.db.ExecContext(ctx, query,
		row.SessionID, row.RunnerPID, row.RunnerPGID,
		row.TranscriptPath, row.TranscriptCursor, row.TranscriptLastSeq, row.UpdatedAt,
		run.ID, string(domain.RunStatusRunning), string(domain.RunStatusStarting), run.LifecycleVersion,
		NewNullableTime(run.InteractiveInvocationStartedAt), run.OwnerEpoch)
	if err != nil {
		return false, wrapDBError("update_runner_stream_state", "Run", run.ID.String(), err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, wrapDBError("update_runner_stream_state", "Run", run.ID.String(), err)
	}
	return affected > 0, nil
}

// AttachRecovery repairs legacy current-turn terminal fields and records the
// actual attachment heartbeat. Neither liveness nor attachment proves progress:
// phase, result, accounting, start time and transcript columns stay untouched.
func (r *runRepository) AttachRecovery(ctx context.Context, id uuid.UUID, lifecycleVersion int64, at time.Time) (bool, error) {
	const query = `UPDATE runs SET ended_at = NULL, error_msg = '', exit_code = NULL,
		terminal_class = '', stop_reason = '',
		last_heartbeat = CASE WHEN last_heartbeat IS NULL OR last_heartbeat < ? THEN ? ELSE last_heartbeat END,
		updated_at = ?
		WHERE id = ? AND lifecycle_version = ? AND status IN (?, ?) AND cancel_requested_at IS NULL`
	stamp := NewNullableTime(&at)
	res, err := r.db.ExecContext(ctx, query, stamp, stamp, SQLiteTime(time.Now().UTC()), id, lifecycleVersion,
		string(domain.RunStatusRunning), string(domain.RunStatusStarting))
	if err != nil {
		return false, wrapDBError("attach_recovery", "Run", id.String(), err)
	}
	count, err := res.RowsAffected()
	if err != nil {
		return false, wrapDBError("attach_recovery", "Run", id.String(), err)
	}
	return count == 1, nil
}

// RestoreAttachedRun repairs a false startup interruption without changing
// credentials, owner, transcript, result or start time. This is a lifecycle CAS,
// not a generic transition from review to running.
func (r *runRepository) RestoreAttachedRun(ctx context.Context, expected *domain.Run, at time.Time) (bool, error) {
	if expected == nil || expected.ExecutionMode.Normalized() != domain.ExecutionModeAttached || expected.Status != domain.RunStatusNeedsReview || expected.RunnerPID <= 1 || expected.ErrorMsg == "" || expected.IdentityTokenHash == "" {
		return false, nil
	}
	if allowed, reason := domain.RunStatusNeedsReview.CanTransitionTo(domain.RunStatusRunning); !allowed {
		return false, domain.NewStateErrorWithID("Run", expected.ID.String(), "invalid_status_transition", "restore attached", reason)
	}
	const query = `UPDATE runs SET status = ?, ended_at = NULL, error_msg = '',
  terminal_class = '', stop_reason = '', last_handoff = '', exit_code = NULL,
  updated_at = ?, lifecycle_version = lifecycle_version + 1
  WHERE id = ? AND lifecycle_version = ? AND owner_epoch = ? AND COALESCE(owner_identity, '') = ?
   AND execution_mode = ? AND status = ? AND runner_pid = ? AND runner_pgid = ?
   AND harness_kind = ? AND harness_session_id = ? AND web_console_session_id = ?
   AND error_msg = ? AND terminal_class = ? AND stop_reason = ?
   AND identity_token_hash = ? AND COALESCE(identity_renewal_anchor_hash, '') = ?
   AND cancel_requested_at IS NULL AND identity_token_revoked_at IS NULL AND parent_run_id IS NULL`
	result, err := r.db.ExecContext(ctx, query, string(domain.RunStatusRunning), SQLiteTime(at), expected.ID, expected.LifecycleVersion, expected.OwnerEpoch, expected.OwnerIdentity,
		string(domain.ExecutionModeAttached), string(domain.RunStatusNeedsReview), expected.RunnerPID, expected.RunnerPGID,
		expected.HarnessKind, expected.HarnessSessionID, expected.WebConsoleSessionID, expected.ErrorMsg, string(domain.RunTerminalClassInterruption), string(domain.RunStopReasonCrash), expected.IdentityTokenHash, expected.IdentityRenewalAnchorHash)
	if err != nil {
		return false, wrapDBError("restore_attached_run", "Run", expected.ID.String(), err)
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

// ClearTerminalRunnerProcessIdentity retires only the process identity from a
// terminal run. Transcript/session identity and all outcome evidence remain
// intact. The exact PID/PGID and owner epoch fence a stale observation from
// clearing a replacement executor that raced the recovery check.
func (r *runRepository) ClearTerminalRunnerProcessIdentity(ctx context.Context, id uuid.UUID, lifecycleVersion, ownerEpoch, runnerPID, runnerPGID int64) (bool, error) {
	const query = `UPDATE runs SET runner_pid = 0, runner_pgid = 0, updated_at = ?
		WHERE id = ? AND lifecycle_version = ? AND owner_epoch = ?
		  AND runner_pid = ? AND runner_pgid = ?
		  AND status IN (?, ?, ?)`
	res, err := r.db.ExecContext(ctx, query, SQLiteTime(time.Now().UTC()), id, lifecycleVersion, ownerEpoch,
		runnerPID, runnerPGID, string(domain.RunStatusComplete), string(domain.RunStatusFailed), string(domain.RunStatusCancelled))
	if err != nil {
		return false, wrapDBError("clear_terminal_runner_process_identity", "Run", id.String(), err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, wrapDBError("clear_terminal_runner_process_identity", "Run", id.String(), err)
	}
	return affected == 1, nil
}

// ClaimRecoveryOwnership advances the durable owner epoch before recovery
// attaches a transcript tailer. A previous owner may still have a stale
// in-memory snapshot, but every guarded writer using its old epoch will now
// be rejected by the database.
func (r *runRepository) ClaimRecoveryOwnership(ctx context.Context, id uuid.UUID, lifecycleVersion int64, ownerIdentity string, at time.Time) (int64, bool, error) {
	ownerIdentity = strings.TrimSpace(ownerIdentity)
	if ownerIdentity == "" {
		return 0, false, domain.NewValidationError("ownerIdentity", "owner identity is required")
	}
	const query = `UPDATE runs SET owner_identity = ?, owner_epoch = owner_epoch + 1,
		ended_at = NULL, error_msg = '', exit_code = NULL, terminal_class = '', stop_reason = '',
		last_heartbeat = CASE WHEN last_heartbeat IS NULL OR last_heartbeat < ? THEN ? ELSE last_heartbeat END,
		updated_at = ?
		WHERE id = ? AND lifecycle_version = ? AND status IN (?, ?) AND cancel_requested_at IS NULL
		RETURNING owner_epoch`
	stamp := NewNullableTime(&at)
	var epoch int64
	err := r.db.QueryRowContext(ctx, query, ownerIdentity, stamp, stamp, SQLiteTime(time.Now().UTC()), id, lifecycleVersion,
		string(domain.RunStatusRunning), string(domain.RunStatusStarting)).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, wrapDBError("claim_recovery_ownership", "Run", id.String(), err)
	}
	return epoch, true, nil
}

// ClaimFreshRecovery fences both stale continuation writers and continuations
// that read after the claim. Update cannot reactivate a consumed source even
// when its caller holds the new lifecycle version. No expiring cache is involved.
func (r *runRepository) ClaimFreshRecovery(ctx context.Context, sourceID uuid.UUID, lifecycleVersion int64, requestHash string, allowCancelled bool) (bool, error) {
	if sourceID == uuid.Nil || len(requestHash) != 64 {
		return false, domain.NewValidationError("freshRecovery", "source identity and SHA-256 request hash are required")
	}
	const query = `UPDATE runs SET fresh_recovery_request_hash = ?, lifecycle_version = lifecycle_version + 1, updated_at = ?
		WHERE id = ? AND lifecycle_version = ? AND fresh_recovery_request_hash = ''
		AND (status = 'failed' OR (? AND status = 'cancelled'))
		AND (? OR cancel_requested_at IS NULL)
		AND execution_mode <> 'imported' AND (? OR execution_mode <> 'interactive')
		AND NOT EXISTS (SELECT 1 FROM runs AS replacement WHERE replacement.idempotency_key = ?)
		AND NOT EXISTS (SELECT 1 FROM run_creation_receipts AS receipt WHERE receipt.idempotency_key = ?)`
	result, err := r.db.ExecContext(ctx, query, requestHash, SQLiteTime(time.Now().UTC()), sourceID, lifecycleVersion,
		allowCancelled, allowCancelled, allowCancelled, "resume-from-failed:"+sourceID.String(), "resume-from-failed:"+sourceID.String())
	if err != nil {
		return false, wrapDBError("claim_fresh_recovery", "Run", sourceID.String(), err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, wrapDBError("claim_fresh_recovery", "Run", sourceID.String(), err)
	}
	return count == 1, nil
}

func (r *runRepository) GetFreshRecoveryClaim(ctx context.Context, sourceID uuid.UUID) (string, error) {
	var hash string
	err := r.db.GetContext(ctx, &hash, `SELECT fresh_recovery_request_hash FROM runs WHERE id = ?`, sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.NewNotFoundErrorWithID("Run", sourceID.String())
	}
	if err != nil {
		return "", wrapDBError("get_fresh_recovery_claim", "Run", sourceID.String(), err)
	}
	return hash, nil
}

// ReleaseFreshRecoveryClaim is only for an owner-proven pre-effect refusal.
// Neither a missing result nor an expired cache establishes that precondition.
// Advance the version again so an old claimant cannot regain writer authority.
func (r *runRepository) ReleaseFreshRecoveryClaim(ctx context.Context, sourceID uuid.UUID, claimedLifecycleVersion int64, requestHash string) (bool, error) {
	if sourceID == uuid.Nil || len(requestHash) != 64 {
		return false, domain.NewValidationError("freshRecovery", "source identity and SHA-256 request hash are required")
	}
	const query = `UPDATE runs SET fresh_recovery_request_hash = '', lifecycle_version = lifecycle_version + 1, updated_at = ?
		WHERE id = ? AND lifecycle_version = ? AND fresh_recovery_request_hash = ? AND status IN ('failed', 'cancelled')
		AND NOT EXISTS (SELECT 1 FROM runs AS replacement WHERE replacement.idempotency_key = ?)
		AND NOT EXISTS (SELECT 1 FROM run_creation_receipts AS receipt WHERE receipt.idempotency_key = ?)`
	key := "resume-from-failed:" + sourceID.String()
	result, err := r.db.ExecContext(ctx, query, SQLiteTime(time.Now().UTC()), sourceID, claimedLifecycleVersion, requestHash, key, key)
	if err != nil {
		return false, wrapDBError("release_fresh_recovery_claim", "Run", sourceID.String(), err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, wrapDBError("release_fresh_recovery_claim", "Run", sourceID.String(), err)
	}
	return count == 1, nil
}

// GetByIdempotencyKey resolves the single run durably created under a creation
// idempotency key. The runs table keeps the key UNIQUE, so at most one row can
// match. An empty key identifies nothing and resolves to no match.
func (r *runRepository) GetByIdempotencyKey(ctx context.Context, key string) (*domain.Run, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	query := fmt.Sprintf("SELECT %s FROM runs WHERE idempotency_key = ?", runColumns)
	var row runRow
	if err := r.db.GetContext(ctx, &row, query, key); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			receipt, err := r.GetCreationReceipt(ctx, key)
			if err != nil {
				return nil, err
			}
			if receipt != nil {
				return nil, domain.NewStateError("Run", "accepted-result-unavailable", "replay", "original creation was accepted but its run is unavailable; inspect the retained creation receipt; replacement is forbidden")
			}
			return nil, nil
		}
		return nil, wrapDBError("get_by_idempotency_key", "Run", key, err)
	}
	return row.toDomain(), nil
}

func (r *runRepository) GetCreationReceipt(ctx context.Context, key string) (*domain.RunCreationReceipt, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	var row struct {
		Key          string         `db:"idempotency_key"`
		RunID        uuid.UUID      `db:"run_id"`
		TaskID       NullableUUID   `db:"task_id"`
		OwnerSubject sql.NullString `db:"owner_subject"`
		CreatedAt    SQLiteTime     `db:"created_at"`
	}
	if err := r.db.GetContext(ctx, &row, `SELECT idempotency_key, run_id, task_id, owner_subject, created_at FROM run_creation_receipts WHERE idempotency_key = ?`, key); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("get_creation_receipt", "Run", key, err)
	}
	return &domain.RunCreationReceipt{IdempotencyKey: row.Key, RunID: row.RunID, TaskID: row.TaskID.UUID, OwnerSubject: row.OwnerSubject.String, CreatedAt: row.CreatedAt.Time()}, nil
}

func (r *runRepository) GetByTokenHash(ctx context.Context, tokenHash string) (*domain.Run, error) {
	query := fmt.Sprintf("SELECT %s FROM runs WHERE identity_token_hash = ?", runColumns)
	var row runRow
	if err := r.db.GetContext(ctx, &row, query, tokenHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("get_by_token_hash", "Run", tokenHash, err)
	}
	return row.toDomain(), nil
}

// GetByIdentityRenewalAnchorHash resolves only the broker-held original
// attached identity. API verification continues to look up IdentityTokenHash.
func (r *runRepository) GetByIdentityRenewalAnchorHash(ctx context.Context, anchorHash string) (*domain.Run, error) {
	query := fmt.Sprintf("SELECT %s FROM runs WHERE identity_renewal_anchor_hash = ? AND identity_renewal_anchor_hash <> ''", runColumns)
	var row runRow
	if err := r.db.GetContext(ctx, &row, query, anchorHash); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("get_by_identity_renewal_anchor_hash", "Run", anchorHash, err)
	}
	return row.toDomain(), nil
}

// RenewAttachedIdentity atomically rotates an active attached root's ordinary
// baseline without changing its retained owner delegation. The expected snapshot fences lifecycle/recovery
// races; the SQL predicate is the linearization point against completion,
// revocation and competing renewals.
func (r *runRepository) RenewAttachedIdentity(ctx context.Context, expected *domain.Run, anchorHash, activeHash string, issuedAt time.Time) (bool, error) {
	if expected == nil || expected.ID == uuid.Nil || anchorHash == "" || activeHash == "" || issuedAt.IsZero() {
		return false, fmt.Errorf("renew attached identity: incomplete compare-and-swap input")
	}
	query := `UPDATE runs
		SET identity_token_hash = ?,
		    identity_renewal_anchor_hash = CASE WHEN identity_renewal_anchor_hash = '' THEN ? ELSE identity_renewal_anchor_hash END,
		    identity_token_issued_at = ?, updated_at = ?
		WHERE id = ? AND identity_token_hash = ?
		  AND lifecycle_version = ? AND owner_identity = ? AND owner_epoch = ?
		  AND runner_pid = ? AND harness_kind = ? AND harness_session_id = ?
		  AND web_console_session_id = ? AND owner_expires_at IS ?
		  AND (identity_renewal_anchor_hash = '' OR identity_renewal_anchor_hash = ?)
		  AND execution_mode = ? AND parent_run_id IS NULL
		  AND status IN (?, ?) AND identity_token_revoked_at IS NULL AND cancel_requested_at IS NULL
		  AND COALESCE(owner_subject, '') = ?
		  AND COALESCE(NULLIF(NULLIF(owner_scopes, ''), 'null'), '[]') = ?`
	ownerScopes := marshalStringSliceJSON(expected.OwnerScopes)
	ownerExpiresAt := NewNullableTime(expected.OwnerExpiresAt)
	result, err := r.db.ExecContext(ctx, query, activeHash, anchorHash, SQLiteTime(issuedAt), SQLiteTime(time.Now()),
		expected.ID, expected.IdentityTokenHash, expected.LifecycleVersion, expected.OwnerIdentity, expected.OwnerEpoch,
		expected.RunnerPID, expected.HarnessKind, expected.HarnessSessionID, expected.WebConsoleSessionID, ownerExpiresAt,
		anchorHash, string(domain.ExecutionModeAttached), string(domain.RunStatusStarting), string(domain.RunStatusRunning), expected.OwnerSubject, ownerScopes)
	if err != nil {
		return false, wrapDBError("renew_attached_identity", "Run", expected.ID.String(), err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return rows == 1, nil
}

// GetByImportProvenance resolves the run that already adopted a harness
// session. The harness is matched through domain.NormalizeImportHarness rather
// than by raw string: import paths label the same store differently, and
// treating the label as part of the identity made each path adopt sessions the
// other had already imported, duplicating runs on every sweep.
//
// An empty session id identifies nothing — every non-imported run shares it —
// so it resolves to no match instead of an arbitrary row.
func (r *runRepository) GetByImportProvenance(ctx context.Context, sourceHarness, sourceSessionID string) (*domain.Run, error) {
	if strings.TrimSpace(sourceSessionID) == "" {
		return nil, nil
	}
	query := fmt.Sprintf("SELECT %s FROM runs WHERE import_source_session_id = ? ORDER BY created_at ASC, id ASC", runColumns)
	var rows []runRow
	if err := r.db.SelectContext(ctx, &rows, query, sourceSessionID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, wrapDBError("get_by_import_provenance", "Run", sourceHarness+":"+sourceSessionID, err)
	}
	wanted := domain.NormalizeImportHarness(sourceHarness)
	for index := range rows {
		run := rows[index].toDomain()
		if run == nil {
			continue
		}
		if domain.NormalizeImportHarness(run.ImportSourceHarness) == wanted {
			return run, nil
		}
	}
	return nil, nil
}

// FindImportProvenance is a bounded identity read, independent of the run-list
// page. It retains duplicate identities as ambiguity instead of choosing one.
func (r *runRepository) FindImportProvenance(ctx context.Context, sourceHarness, sourceSessionID string) ([]uuid.UUID, error) {
	if strings.TrimSpace(sourceHarness) == "" || strings.TrimSpace(sourceSessionID) == "" {
		return nil, fmt.Errorf("harness and session ID are required")
	}
	rows, err := r.db.QueryxContext(ctx, `SELECT id, import_source_harness FROM runs WHERE import_source_session_id = ? AND import_source_session_id <> '' ORDER BY created_at ASC, id ASC`, sourceSessionID)
	if err != nil {
		return nil, wrapDBError("find_import_provenance", "Run", sourceHarness+":"+sourceSessionID, err)
	}
	defer rows.Close()
	wanted := domain.NormalizeImportHarness(sourceHarness)
	ids := make([]uuid.UUID, 0, 2)
	for rows.Next() {
		var id string
		var harness sql.NullString
		if err := rows.Scan(&id, &harness); err != nil {
			return nil, err
		}
		if domain.NormalizeImportHarness(harness.String) != wanted {
			continue
		}
		parsed, err := uuid.Parse(id)
		if err != nil {
			return nil, err
		}
		ids = append(ids, parsed)
		if len(ids) == 2 {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// webConsoleSessionLookupChunk keeps each IN list well under SQLite's bound
// on host parameters.
const webConsoleSessionLookupChunk = 500

func (r *runRepository) ListByWebConsoleSessionIDs(ctx context.Context, sessionIDs []string) ([]*domain.Run, error) {
	ids := make([]string, 0, len(sessionIDs))
	seen := make(map[string]struct{}, len(sessionIDs))
	for _, id := range sessionIDs {
		id = strings.TrimSpace(id)
		if _, dup := seen[id]; id == "" || dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	var runs []*domain.Run
	for start := 0; start < len(ids); start += webConsoleSessionLookupChunk {
		chunk := ids[start:min(start+webConsoleSessionLookupChunk, len(ids))]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		query := fmt.Sprintf("SELECT %s FROM runs WHERE web_console_session_id IN (%s) ORDER BY created_at ASC, id ASC", runColumns, placeholders)
		var rows []runRow
		if err := r.db.SelectContext(ctx, &rows, query, args...); err != nil {
			return nil, wrapDBError("list_by_web_console_session", "Run", strings.Join(chunk, ","), err)
		}
		for index := range rows {
			if run := rows[index].toDomain(); run != nil {
				runs = append(runs, run)
			}
		}
	}
	return runs, nil
}

// ListRunTranscriptPaths maps each transcript path an Agent Manager run reads
// itself (interactive and codec-pipe runs) to that run. The Transcript Indexer
// registers these files as run-owned: the run records their events and the
// indexer only their usage summaries, keyed to the run (D-16).
func (r *runRepository) ListRunTranscriptPaths(ctx context.Context) (map[string]uuid.UUID, error) {
	var rows []struct {
		ID   string `db:"id"`
		Path string `db:"transcript_path"`
	}
	query := `SELECT id, transcript_path FROM runs
		WHERE COALESCE(transcript_path, '') <> ''
		  AND COALESCE(execution_mode, '') NOT IN ('imported', 'attached')`
	if err := r.db.SelectContext(ctx, &rows, query); err != nil {
		return nil, wrapDBError("list_run_transcript_paths", "Run", "", err)
	}
	out := make(map[string]uuid.UUID, len(rows))
	for _, row := range rows {
		if id, err := uuid.Parse(strings.TrimSpace(row.ID)); err == nil {
			out[row.Path] = id
		}
	}
	return out, nil
}

func (r *runRepository) Delete(ctx context.Context, id uuid.UUID, expectedStatus domain.RunStatus, expectedLifecycleVersion int64) error {
	if expectedStatus != domain.RunStatusComplete && expectedStatus != domain.RunStatusFailed && expectedStatus != domain.RunStatusCancelled {
		return domain.NewValidationError("status", "only complete, failed, or cancelled runs can be deleted")
	}
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return wrapDBError("delete", "Run", id.String(), err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET current_run_id = NULL, updated_at = ? WHERE current_run_id = ?`, SQLiteTime(time.Now()), id.String()); err != nil {
		return wrapDBError("clear_task_attempt", "Run", id.String(), err)
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM runs WHERE id = ? AND status = ? AND lifecycle_version = ?`, id, string(expectedStatus), expectedLifecycleVersion)
	if err != nil {
		return wrapDBError("delete", "Run", id.String(), err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return wrapDBError("delete_rows", "Run", id.String(), err)
	}
	if deleted != 1 {
		return domain.NewStateErrorWithID("Run", id.String(), string(expectedStatus), "delete", "run lifecycle changed before deletion; reload and retry")
	}
	if err := deleteRunDerivedRowsTx(ctx, tx, id.String()); err != nil {
		return wrapDBError("delete_derived", "Run", id.String(), err)
	}
	if err := tx.Commit(); err != nil {
		return wrapDBError("delete", "Run", id.String(), err)
	}
	return nil
}

// deleteRunDerivedRowsTx removes the rows other owners derived from runIDs
// (read-model projection, transcript registry) in the deleting transaction.
func deleteRunDerivedRowsTx(ctx context.Context, executor sqlExecutor, runIDs ...string) error {
	if err := deleteRunProjectionsTx(ctx, executor, runIDs...); err != nil {
		return err
	}
	return deleteRunTranscriptFilesTx(ctx, executor, runIDs...)
}

func (r *runRepository) CountByStatus(ctx context.Context, status domain.RunStatus) (int, error) {
	query := `SELECT COUNT(*) FROM runs WHERE status = ?`
	var count int
	if err := r.db.GetContext(ctx, &count, query, string(status)); err != nil {
		return 0, wrapDBError("count_by_status", "Run", string(status), err)
	}
	return count, nil
}

func (r *runRepository) CountCapacityByStatus(ctx context.Context, status domain.RunStatus) (int, error) {
	query := `SELECT COUNT(*) FROM runs WHERE status = ? AND COALESCE(execution_mode, '') NOT IN (?, ?)`
	var count int
	if err := r.db.GetContext(ctx, &count, query, string(status), string(domain.ExecutionModeAttached), string(domain.ExecutionModeImported)); err != nil {
		return 0, wrapDBError("count_capacity_by_status", "Run", string(status), err)
	}
	return count, nil
}
