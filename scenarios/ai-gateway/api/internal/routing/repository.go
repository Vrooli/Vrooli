package routing

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"ai-gateway/internal/caller"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"
)

type Repository interface {
	Create(ctx context.Context, ev *routingv1.RouteEvidence) error
	List(ctx context.Context, filter EvidenceFilter) ([]*routingv1.RouteEvidence, error)
	Get(ctx context.Context, eventID string) (*routingv1.RouteEvidence, error)
}

type EvidenceFilter struct {
	Scenario string
	Limit    int
}

// ModelEvalRouteModel is a privacy-safe aggregate from the complete route
// ledger. It records selected runtime models independently of installed model
// tags and policy preferences.
type ModelEvalRouteModel struct {
	Scenario, Role, Provider, Locality, Model, Status string
	SampleCount                                       int64
	LatestObservedAt                                  string
}

// ModelEvalConsumers returns every scenario recorded by the real route ledger.
// It is intentionally separate from configured roles: consumers are an
// observed denominator and may include callers that have not been classified
// into an accepted evaluation case yet.
func (r *SQLRepository) ModelEvalConsumers(ctx context.Context) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("route evidence repository is not configured")
	}
	rows, err := r.db.QueryContext(ctx, `SELECT DISTINCT scenario FROM route_events WHERE TRIM(scenario) <> '' ORDER BY scenario`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var consumers []string
	for rows.Next() {
		var consumer string
		if err := rows.Scan(&consumer); err != nil {
			return nil, err
		}
		consumers = append(consumers, consumer)
	}
	return consumers, rows.Err()
}

// ModelEvalRuntimeModels aggregates observed effective runtime choices over
// all route events; unlike List it has no 100-event window.
func (r *SQLRepository) ModelEvalRuntimeModels(ctx context.Context) ([]ModelEvalRouteModel, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("route evidence repository is not configured")
	}
	rows, err := r.db.QueryContext(ctx, `SELECT scenario, role, selected_provider, selected_locality, selected_model, status, COUNT(*), MAX(created_at)
FROM route_events
WHERE TRIM(selected_model) <> ''
GROUP BY scenario, role, selected_provider, selected_locality, selected_model, status
ORDER BY scenario, role, selected_model, status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var observed []ModelEvalRouteModel
	for rows.Next() {
		var item ModelEvalRouteModel
		if err := rows.Scan(&item.Scenario, &item.Role, &item.Provider, &item.Locality, &item.Model, &item.Status, &item.SampleCount, &item.LatestObservedAt); err != nil {
			return nil, err
		}
		observed = append(observed, item)
	}
	return observed, rows.Err()
}

type SQLRepository struct {
	db *sql.DB
}

func NewSQLRepository(db *sql.DB) *SQLRepository {
	return &SQLRepository{db: db}
}

func (r *SQLRepository) Create(ctx context.Context, ev *routingv1.RouteEvidence) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("route evidence repository is not configured")
	}
	pending := stampCaller(ctx, ev)
	policyReasons, err := json.Marshal(ev.GetPolicyReasons())
	if err != nil {
		return err
	}
	failureReasons, err := json.Marshal(ev.GetFailureReasons())
	if err != nil {
		return err
	}
	dimensions, err := json.Marshal(ev.GetAttachmentDimensions())
	if err != nil {
		return err
	}
	resourceAttemptsValue := ev.GetResourceAttempts()
	if resourceAttemptsValue == nil {
		resourceAttemptsValue = []*routingv1.ResourceAttemptTelemetry{}
	}
	resourceAttempts, err := json.Marshal(resourceAttemptsValue)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO route_events (
event_id, request_id, scenario, operation, role, profile, privacy_class, privacy_provenance, task_role, selected_resource_role,
selected_provider, selected_locality, status, policy_reasons_json,
failure_reasons_json, fallback_used, prompt_redacted, response_redacted,
latency_ms, created_at,
breaker_state, failure_class, rejection_reason, capacity_verdict,
capacity_claim_id, capacity_required_bytes, capacity_granted_bytes,
capacity_reclaim_required, input_tokens, output_tokens, cost_estimate,
selected_model, selected_artifact_id, selected_artifact_revision,
selected_artifact_digest_kind, selected_artifact_digest,
image_count, attachment_bytes, attachment_sha256,
attachments_redacted, attachment_dimensions_json,
sampling_temperature, sampling_temperature_support,
preparation_duration_ns, route_plan_duration_ns, role_resolution_duration_ns,
eligibility_duration_ns, capacity_admission_duration_ns, provider_execution_duration_ns,
provider_runtime_duration_ns, provider_admission_wait_ns, total_duration_ns, overhead_duration_ns, caller, resource_attempts_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.GetEventId(),
		ev.GetRequestId(),
		ev.GetScenario(),
		ev.GetOperation(),
		ev.GetRole(),
		int32(ev.GetProfile()),
		int32(ev.GetPrivacyClass()),
		ev.GetPrivacyProvenance(),
		ev.GetTaskRole(),
		ev.GetSelectedResourceRole(),
		ev.GetSelectedProvider(),
		ev.GetSelectedLocality(),
		ev.GetStatus(),
		string(policyReasons),
		string(failureReasons),
		boolInt(ev.GetFallbackUsed()),
		boolInt(ev.GetPromptRedacted()),
		boolInt(ev.GetResponseRedacted()),
		ev.GetLatencyMs(),
		ev.GetCreatedAt(),
		ev.GetBreakerState(),
		ev.GetFailureClass(),
		ev.GetRejectionReason(),
		ev.GetCapacityVerdict(),
		ev.GetCapacityClaimId(),
		ev.GetCapacityRequiredBytes(),
		ev.GetCapacityGrantedBytes(),
		boolInt(ev.GetCapacityReclaimRequired()),
		ev.GetInputTokens(),
		ev.GetOutputTokens(),
		ev.GetCostEstimate(),
		ev.GetSelectedModel(),
		ev.GetSelectedArtifactId(),
		ev.GetSelectedArtifactRevision(),
		ev.GetSelectedArtifactDigestKind(),
		ev.GetSelectedArtifactDigest(),
		ev.GetImageCount(),
		ev.GetAttachmentBytes(),
		ev.GetAttachmentSha256(),
		boolInt(ev.GetAttachmentsRedacted()),
		string(dimensions),
		nullableFloat(ev.SamplingTemperature),
		samplingSupportText(ev.GetSamplingTemperatureSupport()),
		ev.GetPreparationDurationNs(),
		ev.GetRoutePlanDurationNs(),
		ev.GetRoleResolutionDurationNs(),
		ev.GetEligibilityDurationNs(),
		ev.GetCapacityAdmissionDurationNs(),
		ev.GetProviderExecutionDurationNs(),
		ev.GetProviderRuntimeDurationNs(),
		ev.GetProviderAdmissionWaitNs(),
		ev.GetTotalDurationNs(),
		ev.GetOverheadDurationNs(),
		ev.GetCaller(),
		string(resourceAttempts),
	)
	if err == nil && pending {
		go r.fillCaller(context.WithoutCancel(ctx), ev.GetEventId())
	}
	return err
}

// callerWait bounds how long a recorded event waits for its caller's
// identification after the event itself is written. A process scan takes
// tens of milliseconds; the bound only matters when /proc is unreadable.
const callerWait = 5 * time.Second

// stampCaller sets the event's observed caller when the request's
// identification has finished. It reports true when the identification is
// still running, in which case the row is written now and its caller filled
// in once known, so recording never waits on it.
func stampCaller(ctx context.Context, ev *routingv1.RouteEvidence) bool {
	if ev.GetCaller() != "" {
		return false
	}
	if label, ok := caller.Ready(ctx); ok {
		ev.Caller = label
		return false
	}
	return caller.Pending(ctx)
}

func (r *SQLRepository) fillCaller(ctx context.Context, eventID string) {
	label := caller.Await(ctx, callerWait)
	if _, err := r.db.ExecContext(ctx, `UPDATE route_events SET caller = ? WHERE event_id = ? AND caller = ''`, label, eventID); err != nil {
		log.Printf("route evidence %s: record caller %s: %v", eventID, label, err)
	}
}

// nullableFloat preserves the difference between "no temperature was sent" and
// "0 was sent". Collapsing them would make an omitted control read as a
// deterministic one in every later query.
func nullableFloat(value *float64) any {
	if value == nil {
		return nil
	}
	return *value
}

func (r *SQLRepository) List(ctx context.Context, filter EvidenceFilter) ([]*routingv1.RouteEvidence, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("route evidence repository is not configured")
	}
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if filter.Scenario == "" {
		rows, err = r.db.QueryContext(ctx, listEvidenceSQL+" ORDER BY created_at DESC LIMIT ?", limit)
	} else {
		rows, err = r.db.QueryContext(ctx, listEvidenceSQL+" WHERE scenario = ? ORDER BY created_at DESC LIMIT ?", filter.Scenario, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*routingv1.RouteEvidence
	for rows.Next() {
		ev, err := scanEvidence(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (r *SQLRepository) Get(ctx context.Context, eventID string) (*routingv1.RouteEvidence, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("route evidence repository is not configured")
	}
	row := r.db.QueryRowContext(ctx, listEvidenceSQL+" WHERE event_id = ?", eventID)
	return scanEvidence(row)
}

const listEvidenceSQL = `SELECT event_id, request_id, scenario, operation, role, profile, privacy_class, privacy_provenance, task_role, selected_resource_role,
selected_provider, selected_locality, status, policy_reasons_json, failure_reasons_json,
fallback_used, prompt_redacted, response_redacted, latency_ms, created_at,
breaker_state, failure_class, rejection_reason, capacity_verdict, capacity_claim_id,
capacity_required_bytes, capacity_granted_bytes, capacity_reclaim_required,
input_tokens, output_tokens, cost_estimate, selected_model,
selected_artifact_id, selected_artifact_revision, selected_artifact_digest_kind,
selected_artifact_digest, image_count,
attachment_bytes, attachment_sha256, attachments_redacted,
attachment_dimensions_json, sampling_temperature, sampling_temperature_support,
preparation_duration_ns, route_plan_duration_ns, role_resolution_duration_ns,
eligibility_duration_ns, capacity_admission_duration_ns, provider_execution_duration_ns,
provider_runtime_duration_ns, provider_admission_wait_ns, total_duration_ns, overhead_duration_ns, caller, resource_attempts_json
FROM route_events`

type scanner interface {
	Scan(dest ...any) error
}

func scanEvidence(s scanner) (*routingv1.RouteEvidence, error) {
	var ev routingv1.RouteEvidence
	var policyJSON, failureJSON, resourceAttemptsJSON string
	var profile, privacy int32
	var privacyProvenance string
	var fallbackUsed, promptRedacted, responseRedacted, capacityReclaimRequired, attachmentsRedacted int
	var dimensionsJSON string
	var samplingTemperature sql.NullFloat64
	var samplingSupport string
	err := s.Scan(
		&ev.EventId,
		&ev.RequestId,
		&ev.Scenario,
		&ev.Operation,
		&ev.Role,
		&profile,
		&privacy,
		&privacyProvenance,
		&ev.TaskRole,
		&ev.SelectedResourceRole,
		&ev.SelectedProvider,
		&ev.SelectedLocality,
		&ev.Status,
		&policyJSON,
		&failureJSON,
		&fallbackUsed,
		&promptRedacted,
		&responseRedacted,
		&ev.LatencyMs,
		&ev.CreatedAt,
		&ev.BreakerState,
		&ev.FailureClass,
		&ev.RejectionReason,
		&ev.CapacityVerdict,
		&ev.CapacityClaimId,
		&ev.CapacityRequiredBytes,
		&ev.CapacityGrantedBytes,
		&capacityReclaimRequired,
		&ev.InputTokens,
		&ev.OutputTokens,
		&ev.CostEstimate,
		&ev.SelectedModel,
		&ev.SelectedArtifactId,
		&ev.SelectedArtifactRevision,
		&ev.SelectedArtifactDigestKind,
		&ev.SelectedArtifactDigest,
		&ev.ImageCount,
		&ev.AttachmentBytes,
		&ev.AttachmentSha256,
		&attachmentsRedacted,
		&dimensionsJSON,
		&samplingTemperature,
		&samplingSupport,
		&ev.PreparationDurationNs,
		&ev.RoutePlanDurationNs,
		&ev.RoleResolutionDurationNs,
		&ev.EligibilityDurationNs,
		&ev.CapacityAdmissionDurationNs,
		&ev.ProviderExecutionDurationNs,
		&ev.ProviderRuntimeDurationNs,
		&ev.ProviderAdmissionWaitNs,
		&ev.TotalDurationNs,
		&ev.OverheadDurationNs,
		&ev.Caller,
		&resourceAttemptsJSON,
	)
	if err != nil {
		return nil, err
	}
	if samplingTemperature.Valid {
		ev.SamplingTemperature = &samplingTemperature.Float64
	}
	ev.SamplingTemperatureSupport = samplingSupportEnum(samplingSupport)
	ev.Profile = profileEnum(profile)
	ev.PrivacyClass = privacyEnum(privacy)
	ev.PrivacyProvenance = privacyProvenance
	ev.FallbackUsed = fallbackUsed != 0
	ev.PromptRedacted = promptRedacted != 0
	ev.ResponseRedacted = responseRedacted != 0
	ev.CapacityReclaimRequired = capacityReclaimRequired != 0
	ev.AttachmentsRedacted = attachmentsRedacted != 0
	_ = json.Unmarshal([]byte(policyJSON), &ev.PolicyReasons)
	_ = json.Unmarshal([]byte(failureJSON), &ev.FailureReasons)
	_ = json.Unmarshal([]byte(dimensionsJSON), &ev.AttachmentDimensions)
	if err := json.Unmarshal([]byte(resourceAttemptsJSON), &ev.ResourceAttempts); err != nil {
		return nil, fmt.Errorf("decode route resource attempts: %w", err)
	}
	return &ev, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
