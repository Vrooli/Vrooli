package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/protoconv"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	requestidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/owneridentity"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	eventpb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-events/v1/domain"
)

// =============================================================================
// RUN HANDLERS
// =============================================================================

func bearerToken(value string) string {
	parts := strings.Fields(value)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}

// CreateRun creates a new run.
func (h *Handler) CreateRun(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("Authorization")) > 1 || len(r.Header.Values(cliutil.HeaderAgentIdentityToken)) > 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a single proof per identity channel is required"})
		return
	}
	// Credential absence is not operator authority. Reject before body parsing
	// or calling orchestration; localhost, parentRunId and profile labels are
	// not caller proof. Offered credentials still pass the existing verifiers.
	// AUTH-01 holds absence only while VROOLI_AUTH01_ENFORCE is on (P-18).
	principal, hasPrincipal := requestidentity.PrincipalFromContext(r.Context())
	verifiedHuman := hasPrincipal && principal.IsHuman()
	if owneridentity.CreateRunCallerEnforced() && !verifiedHuman && strings.TrimSpace(r.Header.Get("Authorization")) == "" && strings.TrimSpace(r.Header.Get(cliutil.HeaderAgentIdentityToken)) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error": "create-run requires verified caller identity: authenticated human, human Authorization or exact-parent X-Agent-Identity-Token",
		})
		return
	}
	if len(r.Header.Values(cliutil.HeaderAgentIdentityToken)) != 0 && strings.TrimSpace(r.Header.Get(cliutil.HeaderAgentIdentityToken)) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "offered run identity is blank"})
		return
	}
	if len(r.Header.Values("Authorization")) != 0 && bearerToken(r.Header.Get("Authorization")) == "" {
		writeSimpleError(w, r, "authorization", "a valid Bearer authorization header is required")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeSimpleError(w, r, "body", "failed to read request body")
		return
	}

	var protoReq apipb.CreateRunRequest
	if err := protoconv.UnmarshalJSON(body, &protoReq); err != nil {
		writeSimpleError(w, r, "body", "invalid JSON request body: "+err.Error())
		return
	}

	// Ordinary run identities cannot create arbitrary runs. A narrowly scoped
	// exception allows a verified parent to create a child only when the request
	// names that exact parent. The orchestration admission path then applies the
	// persisted dependent-delegation qualification gate before reserving the
	// child. This keeps child lineage useful without turning a run identity into
	// general lifecycle authority.
	delegatedChild := false
	createRunGuidance := ""
	identityToken := strings.TrimSpace(r.Header.Get(cliutil.HeaderAgentIdentityToken))
	if identityToken != "" && protoReq.ParentRunId == nil {
		// The guard below verifies any presented token before it emits this
		// guidance, so malformed or unverified credentials retain their existing
		// refusal and do not receive a misleading child-creation hint.
		createRunGuidance = "run identities may create only child runs; set parent_run_id (CLI: --parent-run-id) to the authenticated caller run ID"
	} else if identityToken != "" {
		verified, verifyErr := h.svc.VerifyIdentityToken(r.Context(), identityToken)
		if verifyErr == nil && verified != nil && verified.Valid && verified.Claims != nil {
			parentID, parseErr := uuid.Parse(protoReq.GetParentRunId())
			delegatedChild = parseErr == nil && parentID == verified.Claims.RunID
			if !delegatedChild {
				createRunGuidance = "parent_run_id (CLI: --parent-run-id) must match the authenticated caller run ID; foreign-parent creation is not permitted"
			}
		}
	}
	if !delegatedChild && h.denyRunInitiatedLifecycleOperationWithGuidance(w, r, "create-run", createRunGuidance) {
		return
	}
	if !h.validateProto(w, r, &protoReq) {
		return
	}
	if protoReq.TaskId == "" {
		writeSimpleError(w, r, "task_id", "task_id is required")
		return
	}

	taskID, err := uuid.Parse(protoReq.TaskId)
	if err != nil {
		writeSimpleError(w, r, "task_id", "invalid UUID format for task ID")
		return
	}

	req := orchestration.CreateRunRequest{
		TaskID:                  taskID,
		ExpectedProfileRevision: protoReq.GetExpectedProfileRevision(),
		Force:                   protoReq.Force,
		OwnerToken:              bearerToken(r.Header.Get("Authorization")),
		RunIdentityToken:        identityToken,
		WorkReferences:          protoReq.GetWorkReferences(),
		AdmissionContracts:      protoconv.AdmissionContractsFromProto(protoReq.GetAdmissionContracts()),
	}
	if protoReq.ParentContractId != nil {
		value := protoReq.GetParentContractId()
		req.ParentContractID = &value
	}
	if targets := protoReq.GetTargetInstances(); len(targets) > 0 {
		refs, refErr := orchestration.TargetInstanceReferences(targets)
		if refErr != nil {
			writeError(w, r, refErr)
			return
		}
		req.WorkReferences = append(append([]*eventpb.WorkReference(nil), req.WorkReferences...), refs...)
	}
	if narrowing := protoReq.GetRequestedScopes(); narrowing != nil {
		req.RequestedScopes = append([]string{}, narrowing.GetScopes()...)
		req.ExpectedOwnerSubject = narrowing.GetExpectedOwnerSubject()
	}
	if prefs := protoReq.GetExecutionPreferences(); prefs != nil {
		// Inline config below wins over these when both are set.
		req.PreferredRunner = strings.TrimSpace(prefs.GetPreferredRunner())
		if model := strings.TrimSpace(prefs.GetModel()); model != "" {
			req.Model = &model
		}
		if effort := strings.TrimSpace(prefs.GetEffort()); effort != "" {
			e := domain.Effort(effort)
			req.Effort = &e
		}
	}
	if protoReq.AgentProfileId != nil {
		agentProfileID, err := uuid.Parse(protoReq.GetAgentProfileId())
		if err != nil {
			writeSimpleError(w, r, "agent_profile_id", "invalid UUID format for agent profile ID")
			return
		}
		req.AgentProfileID = &agentProfileID
	}
	if protoReq.Tag != nil {
		req.Tag = protoReq.GetTag()
	}
	if protoReq.RunMode != nil {
		mode := protoconv.RunModeFromProto(*protoReq.RunMode)
		req.RunMode = &mode
	}
	if protoReq.ExecutionMode != nil {
		req.ExecutionMode = protoconv.ExecutionModeFromProto(protoReq.GetExecutionMode())
	}
	if protoReq.IdempotencyKey != nil {
		req.IdempotencyKey = protoReq.GetIdempotencyKey()
	}
	if protoReq.Prompt != nil {
		req.Prompt = protoReq.GetPrompt()
	}
	if protoReq.ExistingSandboxId != nil {
		existingSandboxID, err := uuid.Parse(protoReq.GetExistingSandboxId())
		if err != nil {
			writeSimpleError(w, r, "existing_sandbox_id", "invalid UUID format for existing sandbox ID")
			return
		}
		req.ExistingSandboxID = &existingSandboxID
	}
	if protoReq.ProfileRef != nil {
		req.ProfileRef = &orchestration.ProfileRef{
			ProfileKey:     protoReq.ProfileRef.ProfileKey,
			Defaults:       protoconv.AgentProfileFromProto(protoReq.ProfileRef.Defaults),
			UpdateExisting: protoReq.ProfileRef.UpdateExisting,
		}
	}
	if protoReq.InlineConfig != nil {
		inline := protoReq.InlineConfig
		if inline.ResultSpec != nil {
			req.ResultSpec = protoconv.ResultSpecFromProto(inline.ResultSpec)
		}
		if inline.RoleRef != nil {
			roleRef := inline.GetRoleRef()
			req.RoleRef = &roleRef
		}
		if inline.MaxTurns != nil {
			maxTurns := int(inline.GetMaxTurns())
			req.MaxTurns = &maxTurns
		}
		if inline.MaxWeightedTokens != nil {
			maxWeighted := inline.GetMaxWeightedTokens()
			req.MaxWeightedTokens = &maxWeighted
		}
		if inline.Timeout != nil {
			timeout := inline.Timeout.AsDuration()
			req.Timeout = &timeout
		}
		if inline.Effort != nil {
			effort := domain.Effort(inline.GetEffort())
			req.Effort = &effort
		}
		if inline.Model != nil {
			model := inline.GetModel()
			req.Model = &model
		}
		if strings.TrimSpace(inline.GetUntil()) != "" {
			req.Until = inline.GetUntil()
		}
		if len(inline.AllowedTools) > 0 || inline.ClearAllowedTools {
			req.AllowedTools = inline.AllowedTools
		}
		if len(inline.DeniedTools) > 0 || inline.ClearDeniedTools {
			req.DeniedTools = inline.DeniedTools
		}
		if inline.SkipPermissionPrompt != nil {
			skipPermissionPrompt := inline.GetSkipPermissionPrompt()
			req.SkipPermissionPrompt = &skipPermissionPrompt
		}
		if inline.Features != nil {
			f := protoconv.FeatureFlagsFromProto(inline.Features)
			req.EnableBrowser = &f.EnableBrowser
			if f.BrowserCapability != nil {
				capability := f.BrowserCapability.Clone()
				req.BrowserCapability = &capability
			}
		}
		if len(inline.ExtraFlags) > 0 || inline.ClearExtraFlags {
			req.ExtraFlags = protoconv.RunnerExtraFlagsFromProto(inline.ExtraFlags)
		}
		if len(inline.McpServers) > 0 || inline.ClearMcpServers {
			req.MCPServers = append([]string(nil), inline.McpServers...)
			req.ClearMCPServers = inline.ClearMcpServers
		}
		if inline.NetworkAccess != nil {
			na := protoconv.NetworkAccessFromProto(inline.GetNetworkAccess())
			req.NetworkAccess = &na
		}
		if inline.SandboxConfig != nil {
			req.SandboxConfig = protoconv.SandboxConfigFromProto(inline.SandboxConfig)
		}
		if len(inline.AllowedPaths) > 0 || inline.ClearAllowedPaths {
			req.AllowedPaths = inline.AllowedPaths
		}
		if len(inline.DeniedPaths) > 0 || inline.ClearDeniedPaths {
			req.DeniedPaths = inline.DeniedPaths
		}
	}

	if len(protoReq.Environment) > 0 {
		if err := validateCustomEnvironment(protoReq.Environment); err != nil {
			writeSimpleError(w, r, "environment", err.Error())
			return
		}
		req.Environment = protoReq.Environment
		req.WorkloadKey = protoReq.Environment["VROOLI_WORKLOAD_KEY"]
		req.WorkloadKind = domain.WorkloadKind(protoReq.Environment["VROOLI_WORKLOAD_KIND"])
		req.WorkloadInstance = protoReq.Environment["VROOLI_WORKLOAD_INSTANCE"]
	}
	if protoReq.ConversationId != nil {
		req.ConversationID = protoReq.GetConversationId()
	}
	if protoReq.ParentRunId != nil {
		parentRunID, err := uuid.Parse(protoReq.GetParentRunId())
		if err != nil {
			writeSimpleError(w, r, "parent_run_id", "invalid UUID format for parent run ID")
			return
		}
		req.ParentRunID = &parentRunID
	}
	if protoReq.CharterPath != nil {
		req.CharterPath = protoReq.GetCharterPath()
	}

	run, err := h.svc.CreateRun(r.Context(), req)
	if err != nil {
		writeError(w, r, err)
		return
	}

	writeProtoJSON(w, http.StatusCreated, h.newCreateRunResponse(run))
}

// validateCustomEnvironment validates that custom environment variables use
// the VROOLI_ prefix and don't exceed size limits.
func validateCustomEnvironment(env map[string]string) error {
	if len(env) > 20 {
		return fmt.Errorf("max 20 entries allowed, got %d", len(env))
	}
	totalSize := 0
	for k, v := range env {
		if !strings.HasPrefix(k, "VROOLI_") {
			return fmt.Errorf("key %q must start with VROOLI_ prefix", k)
		}
		totalSize += len(k) + len(v)
	}
	if totalSize > 4096 {
		return fmt.Errorf("total size %d exceeds 4096 byte limit", totalSize)
	}
	return nil
}

// optionalTrimmedString returns nil for an omitted override.
func optionalTrimmedString(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// ResumeFromFailedRun creates a new run that resumes the work of a failed
// or cancelled run, inheriting its task + profile and seeding the prior
// attempt's transcript and diff so the agent can complete the remaining work.
func (h *Handler) ResumeFromFailedRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RunID         string   `json:"runId"`
		CustomContext string   `json:"customContext,omitempty"`
		AttachmentIDs []string `json:"attachmentIds,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeSimpleError(w, r, "body", "invalid JSON")
		return
	}

	runID, err := uuid.Parse(req.RunID)
	if err != nil {
		writeSimpleError(w, r, "runId", "invalid UUID format")
		return
	}
	// Fresh recovery both manages the source and creates its replacement.
	if h.denyRunLifecycleOnTarget(w, r, "recover-run", runID.String(), "") {
		return
	}
	if p, ok := requestidentity.PrincipalFromContext(r.Context()); ok && p.Kind == requestidentity.ActorAgent {
		if _, err := authn.RequireOperation(r.Context(), "agent-manager:write", "run.create", RunCreationTarget); err != nil {
			writeOperationRefusal(w, err, "fresh recovery requires run.create authority")
			return
		}
	}

	run, err := h.svc.ResumeFromFailedRun(r.Context(), orchestration.ResumeFromFailedRunRequest{
		RunID:         runID,
		CustomContext: req.CustomContext,
		AttachmentIDs: req.AttachmentIDs,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}

	writeProtoJSON(w, http.StatusCreated, h.newCreateRunResponse(run))
}

// CreateInvestigationApplyRun creates a new run to apply investigation recommendations.
func (h *Handler) CreateInvestigationApplyRun(w http.ResponseWriter, r *http.Request) {
	if h.denyRunInitiatedLifecycleOperation(w, r, "investigation-apply") {
		return
	}
	var req struct {
		InvestigationRunID string            `json:"investigationRunId"`
		Decision           string            `json:"decision,omitempty"`
		Selected           []string          `json:"selected,omitempty"`
		CustomContext      string            `json:"customContext,omitempty"`
		AttachmentIDs      []string          `json:"attachmentIds,omitempty"`
		RoleRef            string            `json:"roleRef,omitempty"`
		Environment        map[string]string `json:"environment,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeSimpleError(w, r, "body", "invalid JSON")
		return
	}
	if err := validateCustomEnvironment(req.Environment); err != nil {
		writeSimpleError(w, r, "environment", err.Error())
		return
	}

	runID, err := uuid.Parse(req.InvestigationRunID)
	if err != nil {
		writeSimpleError(w, r, "investigationRunId", "invalid UUID format")
		return
	}

	run, err := h.svc.CreateInvestigationApplyRun(r.Context(), orchestration.CreateInvestigationApplyRequest{
		InvestigationRunID: runID,
		Decision:           req.Decision,
		Selected:           req.Selected,
		CustomContext:      req.CustomContext,
		AttachmentIDs:      req.AttachmentIDs,
		RoleRef:            optionalTrimmedString(req.RoleRef),
		Environment:        req.Environment,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}

	writeProtoJSON(w, http.StatusCreated, h.newCreateRunResponse(run))
}

// GetRun retrieves a run by ID.
func (h *Handler) GetRun(w http.ResponseWriter, r *http.Request) {
	idStr := mux.Vars(r)["id"]
	req := apipb.GetRunRequest{RunId: idStr}
	if !h.validateProto(w, r, &req) {
		return
	}
	id, err := uuid.Parse(req.RunId)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}

	run, err := h.svc.GetRun(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}

	pbRun := protoconv.RunToProto(run)
	h.attachObservedReceipts(r.Context(), id.String(), pbRun.Result)
	writeProtoJSON(w, http.StatusOK, &apipb.GetRunResponse{Run: pbRun})
}

// ListRuns returns all runs, with optional filtering.
// Query parameters:
//   - status: Filter by run status (e.g., "running", "pending", "complete")
//   - taskId: Filter by task ID
//   - profileId: Filter by agent profile ID
//   - tagPrefix: Filter by tag prefix (e.g., "ecosystem-" to get all swarm-manager runs)
//   - investigates_run_id: Filter investigation runs linked to a source run ID
//   - applies_investigation_run_id: Filter apply runs linked to an investigation run ID
//   - parent_run_id: Only direct child (sub-agent) runs of one parent run
//   - top_level: "true" lists only runs that are not sub-agents of another run
//   - origin: agent_manager | operator_sessions | workflows
func (h *Handler) ListRuns(w http.ResponseWriter, r *http.Request) {
	req := apipb.ListRunsRequest{}

	// Parse status filter
	if statusStr := queryFirst(r, "status"); statusStr != "" {
		if status, ok := parseRunStatus(statusStr); ok {
			converted := protoconv.RunStatusToProto(status)
			req.Status = &converted
		} else {
			writeSimpleError(w, r, "status", "invalid run status")
			return
		}
	}

	// Parse task ID filter
	if taskIDStr := queryFirst(r, "task_id", "taskId"); taskIDStr != "" {
		if _, err := uuid.Parse(taskIDStr); err == nil {
			req.TaskId = &taskIDStr
		} else {
			writeSimpleError(w, r, "task_id", "invalid UUID format for task ID")
			return
		}
	}

	// Parse profile ID filter
	if profileIDStr := queryFirst(r, "agent_profile_id", "profileId", "agentProfileId"); profileIDStr != "" {
		if _, err := uuid.Parse(profileIDStr); err == nil {
			req.AgentProfileId = &profileIDStr
		} else {
			writeSimpleError(w, r, "agent_profile_id", "invalid UUID format for agent profile ID")
			return
		}
	}

	// Parse tag prefix filter
	if tagPrefix := queryFirst(r, "tag_prefix", "tagPrefix"); tagPrefix != "" {
		req.TagPrefix = &tagPrefix
	}

	var investigatesRunID *uuid.UUID
	if value := queryFirst(r, "investigates_run_id", "investigatesRunId"); value != "" {
		parsed, err := uuid.Parse(value)
		if err != nil {
			writeSimpleError(w, r, "investigates_run_id", "invalid UUID format")
			return
		}
		investigatesRunID = &parsed
	}

	var appliesInvestigationRunID *uuid.UUID
	if value := queryFirst(r, "applies_investigation_run_id", "appliesInvestigationRunId"); value != "" {
		parsed, err := uuid.Parse(value)
		if err != nil {
			writeSimpleError(w, r, "applies_investigation_run_id", "invalid UUID format")
			return
		}
		appliesInvestigationRunID = &parsed
	}

	if value := queryFirst(r, "parent_run_id", "parentRunId"); value != "" {
		if _, err := uuid.Parse(value); err != nil {
			writeSimpleError(w, r, "parent_run_id", "invalid UUID format")
			return
		}
		req.ParentRunId = &value
	}

	if queryFirst(r, "top_level", "topLevel") == "true" {
		topLevel := true
		req.TopLevel = &topLevel
	}
	if origin := queryFirst(r, "origin"); origin != "" {
		req.Origin = &origin
	}

	// A missing limit used to reach SQLite as an unbounded projection. Keep
	// the public default bounded so CLI and Connect callers have identical,
	// predictable behavior.
	if req.Limit == nil {
		limit := int32(defaultRunListLimit)
		req.Limit = &limit
	}

	if limit, limitProvided, err := parseQueryIntStrict(r, "limit"); err != nil {
		writeSimpleError(w, r, "limit", "must be a number")
		return
	} else if limitProvided {
		if limit > 5000 {
			writeSimpleError(w, r, "limit", "maximum accepted limit is 5000")
			return
		}
		value := int32(limit)
		req.Limit = &value
	}
	if offset, offsetProvided, err := parseQueryIntStrict(r, "offset"); err != nil {
		writeSimpleError(w, r, "offset", "must be a number")
		return
	} else if offsetProvided {
		value := int32(offset)
		req.Offset = &value
	}

	if !h.validateProto(w, r, &req) {
		return
	}

	response, err := h.listRunsProto(r.Context(), &req, investigatesRunID, appliesInvestigationRunID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeProtoJSON(w, http.StatusOK, response)
}

const defaultRunListLimit = 100

func (h *Handler) listRunsProto(ctx context.Context, req *apipb.ListRunsRequest, investigatesRunID, appliesInvestigationRunID *uuid.UUID) (*apipb.ListRunsResponse, error) {
	opts := orchestration.RunListOptions{}
	if req.GetStatus() != domainpb.RunStatus_RUN_STATUS_UNSPECIFIED {
		status := protoconv.RunStatusFromProto(req.GetStatus())
		opts.Status = &status
	}
	if req.TaskId != nil {
		taskID, err := uuid.Parse(req.GetTaskId())
		if err != nil {
			return nil, domain.NewValidationError("task_id", "invalid UUID format")
		}
		opts.TaskID = &taskID
	}
	if req.AgentProfileId != nil {
		profileID, err := uuid.Parse(req.GetAgentProfileId())
		if err != nil {
			return nil, domain.NewValidationError("agent_profile_id", "invalid UUID format")
		}
		opts.AgentProfileID = &profileID
	}
	if req.TagPrefix != nil {
		opts.TagPrefix = req.GetTagPrefix()
	}
	opts.InvestigatesRunID = investigatesRunID
	opts.AppliesInvestigationRunID = appliesInvestigationRunID
	if req.ParentRunId != nil {
		parentID, err := uuid.Parse(req.GetParentRunId())
		if err != nil {
			return nil, domain.NewValidationError("parent_run_id", "invalid UUID format")
		}
		opts.ParentRunID = &parentID
	}
	opts.TopLevelOnly = req.GetTopLevel()
	opts.Origin = req.GetOrigin()
	if req.Limit != nil {
		opts.Limit = int(req.GetLimit())
	}
	if opts.Limit == 0 {
		opts.Limit = defaultRunListLimit
	}
	if req.Offset != nil {
		opts.Offset = int(req.GetOffset())
	}

	// The repository reads page and total in one SQLite snapshot, so a status
	// transition cannot splice rows from one population with a matching count
	// from a later population.
	runs, total, err := h.svc.ListRunsWithTotal(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &apipb.ListRunsResponse{Runs: protoconv.RunsToProto(runs), Total: int32(total), HasMore: opts.Offset+len(runs) < total}, nil
}

// DeleteRun permanently removes a run.
func (h *Handler) DeleteRun(w http.ResponseWriter, r *http.Request) {
	if h.denyRunInitiatedLifecycleOperation(w, r, "delete-run") {
		return
	}
	idStr := mux.Vars(r)["id"]
	req := apipb.DeleteRunRequest{RunId: idStr}
	if !h.validateProto(w, r, &req) {
		return
	}
	id, err := uuid.Parse(req.RunId)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}

	if err := h.svc.DeleteRun(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}

	writeProtoJSON(w, http.StatusOK, &apipb.DeleteRunResponse{Success: true})
}

// StopRun stops a running run.
func (h *Handler) StopRun(w http.ResponseWriter, r *http.Request) {
	idStr := mux.Vars(r)["id"]
	req := apipb.StopRunRequest{RunId: idStr}
	if !h.validateProto(w, r, &req) {
		return
	}
	id, err := uuid.Parse(req.RunId)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}
	if !h.lineageLifecycleAllowed(r, id, false) && h.denyRunInitiatedLifecycleOperation(w, r, "stop-run") {
		return
	}

	if err := h.svc.StopRun(r.Context(), id); err != nil {
		writeError(w, r, err)
		return
	}

	run, err := h.svc.GetRun(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}

	writeProtoJSON(w, http.StatusOK, &apipb.StopRunResponse{
		Status: "stopped",
		Run:    protoconv.RunToProto(run),
	})
}

// ContinueRun continues an existing run's conversation with a follow-up message.
// POST /api/v1/runs/{id}/continue
// Body: {"message": "Please also update the tests"}
func (h *Handler) ContinueRun(w http.ResponseWriter, r *http.Request) {
	idStr := mux.Vars(r)["id"]
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}
	// An orchestrator may continue (or type into) its own direct children.
	if !h.lineageLifecycleAllowed(r, id, false) && h.denyRunInitiatedLifecycleOperation(w, r, "continue-run") {
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeSimpleError(w, r, "body", "failed to read request body")
		return
	}

	var req domainpb.ContinueRunRequest
	if err := protoconv.UnmarshalJSON(body, &req); err != nil {
		writeSimpleError(w, r, "body", "invalid JSON request body")
		return
	}

	// Override run_id from path
	req.RunId = idStr
	if !h.validateProto(w, r, &req) {
		return
	}

	run, err := h.svc.ContinueRun(r.Context(), orchestration.ContinueRunRequest{
		RunID:          id,
		Message:        req.Message,
		AttachmentIDs:  req.AttachmentIds,
		IdempotencyKey: req.IdempotencyKey,
		ReinstallGoal:  req.ReinstallGoal,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}

	resp := &domainpb.ContinueRunResponse{
		Success:                true,
		Run:                    protoconv.RunToProto(run),
		TransportDisposition:   "continuation_started",
		ConsumptionDisposition: "unknown",
	}
	if run.ExecutionMode.Normalized() == domain.ExecutionModeInteractive && run.Status == domain.RunStatusRunning {
		resp.TransportDisposition = "accepted"
	}
	writeProtoJSON(w, http.StatusOK, resp)
}

// ParkRun suspends a running run on externally-owned async work (durable
// park/resume). Called from inside an agent-manager-controlled run; the caller
// authenticates with its VROOLI_AGENT_IDENTITY_TOKEN and may only park itself.
// On success the run transitions running→parked, agent-manager begins waiting on
// the producer, and the agent process group is terminated after a short grace so
// the suspended run burns zero tokens. The response carries the clean
// tool-result text the in-run command prints before its turn ends.
// POST /api/v1/runs/{id}/park
func (h *Handler) ParkRun(w http.ResponseWriter, r *http.Request) {
	idStr := mux.Vars(r)["id"]
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeSimpleError(w, r, "body", "failed to read request body")
		return
	}

	var req domainpb.ParkRunRequest
	if err := protoconv.UnmarshalJSON(body, &req); err != nil {
		writeSimpleError(w, r, "body", "invalid JSON request body")
		return
	}
	req.RunId = idStr
	if !h.validateProto(w, r, &req) {
		return
	}

	parkReq := orchestration.ParkRunFromAgentRequest{
		RunID:         id,
		Producer:      req.Producer,
		Key:           req.Key,
		IdentityToken: req.IdentityToken,
	}
	if req.DeadlineUnix > 0 {
		d := time.Unix(req.DeadlineUnix, 0)
		parkReq.Deadline = &d
	}

	result, err := h.svc.ParkRunFromAgent(r.Context(), parkReq)
	if err != nil {
		writeError(w, r, err)
		return
	}

	resp := &domainpb.ParkRunResponse{
		Success: !result.Refused,
		Message: result.Message,
		Refused: result.Refused,
		Result:  result.Result,
	}
	if result.Run != nil {
		resp.Run = protoconv.RunToProto(result.Run)
	}
	writeProtoJSON(w, http.StatusOK, resp)
}

// GetAwaitResult returns a run's most recently resolved await result — the
// non-blocking re-fetch path that lets a woken agent re-read what it parked on
// without re-running the blocking producer. Pure read.
// GET /api/v1/runs/{id}/await-result
func (h *Handler) GetAwaitResult(w http.ResponseWriter, r *http.Request) {
	idStr := mux.Vars(r)["id"]
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}

	res, err := h.svc.GetAwaitResult(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}

	resp := &domainpb.GetAwaitResultResponse{
		Found:  res.Found,
		Key:    res.Key,
		Result: res.Result,
	}
	if res.ResolvedAt != nil {
		resp.ResolvedAt = res.ResolvedAt.Format(time.RFC3339)
	}
	writeProtoJSON(w, http.StatusOK, resp)
}

// WakeRun resumes a parked run with the awaited result injected as the next
// turn. Wake is normally orchestrator-internal (the waiter goroutine drives it);
// this endpoint is for manual/ops recovery. It is idempotent: a run that is no
// longer parked is returned unchanged with success=false (not an error).
// POST /api/v1/runs/{id}/wake
func (h *Handler) WakeRun(w http.ResponseWriter, r *http.Request) {
	idStr := mux.Vars(r)["id"]
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}
	if !h.lineageLifecycleAllowed(r, id, true) && h.denyRunInitiatedLifecycleOperation(w, r, "wake-run") {
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeSimpleError(w, r, "body", "failed to read request body")
		return
	}

	var req domainpb.WakeRunRequest
	if len(body) > 0 {
		if err := protoconv.UnmarshalJSON(body, &req); err != nil {
			writeSimpleError(w, r, "body", "invalid JSON request body")
			return
		}
	}
	req.RunId = idStr
	if !h.validateProto(w, r, &req) {
		return
	}

	// Capture the pre-wake status so we can report whether this call actually
	// woke the run (parked→running) or was an idempotent no-op.
	before, err := h.svc.GetRun(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	wasParked := before != nil && before.Status == domain.RunStatusParked

	run, err := h.svc.WakeRun(r.Context(), orchestration.WakeRunInput{
		RunID:    id,
		Result:   req.Result,
		TimedOut: req.TimedOut,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}

	resp := &domainpb.WakeRunResponse{
		Success: wasParked,
	}
	if run != nil {
		resp.Run = protoconv.RunToProto(run)
	}
	writeProtoJSON(w, http.StatusOK, resp)
}

// WakeParkedRuns wakes every run parked on one producer/key await handle. A
// run identity may wake only runs its lineage permits (its parent, or its own
// children under the orchestrate scope), exactly as the single-run wake.
// POST /api/v1/runs/wake-by-key
func (h *Handler) WakeParkedRuns(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeSimpleError(w, r, "body", "failed to read request body")
		return
	}
	var req domainpb.WakeParkedRunsRequest
	if err := protoconv.UnmarshalJSON(body, &req); err != nil {
		writeSimpleError(w, r, "body", "invalid JSON request body")
		return
	}
	if !h.validateProto(w, r, &req) {
		return
	}
	parked, err := h.svc.ParkedRunsOnHandle(r.Context(), req.Producer, req.Key)
	if err != nil {
		writeError(w, r, err)
		return
	}
	for _, run := range parked {
		if h.lineageLifecycleAllowed(r, run.ID, true) || h.runLifecycleGrantAllowsTarget(r, "wake-run", run.ID) {
			continue
		}
		if h.denyRunInitiatedLifecycleOperation(w, r, "wake-run") {
			return
		}
	}
	resp := &domainpb.WakeParkedRunsResponse{WokenRunIds: []string{}}
	for _, run := range parked {
		woken, err := h.svc.WakeRun(r.Context(), orchestration.WakeRunInput{RunID: run.ID, Result: req.Result, TimedOut: req.TimedOut})
		if err != nil {
			writeError(w, r, err)
			return
		}
		if woken != nil && woken.Status != domain.RunStatusParked {
			resp.WokenRunIds = append(resp.WokenRunIds, run.ID.String())
		}
	}
	writeProtoJSON(w, http.StatusOK, resp)
}

func (h *Handler) RecoverRun(w http.ResponseWriter, r *http.Request) {
	if h.denyRunInitiatedLifecycleOperation(w, r, "recover-run") {
		return
	}
	idStr := mux.Vars(r)["id"]
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}

	var request apipb.RecoverRunRequest
	if r.Body != nil {
		body, readErr := io.ReadAll(io.LimitReader(r.Body, 4097))
		if readErr != nil || len(body) > 4096 {
			writeSimpleError(w, r, "body", "bounded recovery request required")
			return
		}
		if len(strings.TrimSpace(string(body))) > 0 {
			if err := protoconv.UnmarshalJSON(body, &request); err != nil {
				writeSimpleError(w, r, "body", "invalid recovery request: "+err.Error())
				return
			}
		}
	}
	if request.RunId != "" && request.RunId != id.String() {
		writeSimpleError(w, r, "run_id", "body and route run IDs must match")
		return
	}
	var replay []orchestration.TranscriptReplayRange
	if request.TranscriptFromByte != nil || request.TranscriptThroughByte != nil || request.TranscriptSha256 != "" {
		if request.TranscriptFromByte == nil || request.TranscriptThroughByte == nil {
			writeSimpleError(w, r, "transcriptRange", "both offsets are required")
			return
		}
		replay = []orchestration.TranscriptReplayRange{{FromByte: request.GetTranscriptFromByte(), ThroughByte: request.GetTranscriptThroughByte(), SHA256: request.GetTranscriptSha256()}}
	}
	result, err := h.svc.RecoverRun(r.Context(), id, replay...)
	if err != nil {
		writeError(w, r, err)
		return
	}

	resp := &apipb.RecoverRunResponse{}
	if result != nil {
		resp.Recovered = result.Recovered
		resp.Idempotent = result.Idempotent
		resp.Message = result.Message
		if receipt := result.TranscriptReplay; receipt != nil {
			resp.TranscriptReplay = &apipb.TranscriptEvidenceReplayReceipt{FromByte: receipt.FromByte, ThroughByte: receipt.ThroughByte, SourceSha256: receipt.SourceSHA256, RecordsParsed: receipt.RecordsParsed, EventsInserted: receipt.EventsInserted, EventsReplayed: receipt.EventsReplayed, EventsIgnored: receipt.EventsIgnored, EventsWithPublicationTime: receipt.EventsWithPublicationTime, InsertedEventIds: receipt.InsertedEventIDs}
		}
		if result.Run != nil {
			resp.Run = protoconv.RunToProto(result.Run)
		}
	}
	writeProtoJSON(w, http.StatusOK, resp)
}

// DeleteRunMessage marks a message event as deleted.
// POST /api/v1/runs/{id}/messages/{event_id}/delete
func (h *Handler) DeleteRunMessage(w http.ResponseWriter, r *http.Request) {
	if h.denyRunInitiatedLifecycleOperation(w, r, "delete-run-message") {
		return
	}
	runIDStr := mux.Vars(r)["id"]
	runID, err := uuid.Parse(runIDStr)
	if err != nil {
		writeSimpleError(w, r, "run_id", "invalid UUID format for run ID")
		return
	}

	eventIDStr := mux.Vars(r)["event_id"]
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		writeSimpleError(w, r, "event_id", "invalid UUID format for event ID")
		return
	}

	req := domainpb.DeleteRunMessageRequest{
		RunId:   runIDStr,
		EventId: eventIDStr,
	}
	if !h.validateProto(w, r, &req) {
		return
	}

	if _, err := h.svc.DeleteRunMessage(r.Context(), runID, eventID); err != nil {
		writeError(w, r, err)
		return
	}

	writeProtoJSON(w, http.StatusOK, &domainpb.DeleteRunMessageResponse{
		Success: true,
	})
}
