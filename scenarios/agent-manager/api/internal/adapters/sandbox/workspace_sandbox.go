// Package sandbox provides sandbox provider implementations.
//
// This file implements the workspace-sandbox integration that provides
// isolated execution environments for agent runs.
package sandbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
)

// =============================================================================
// Workspace Sandbox Provider Implementation
// =============================================================================

// WorkspaceSandboxProvider implements the Provider interface using workspace-sandbox.
type WorkspaceSandboxProvider struct {
	baseURL string
	// httpClient is used for short, request/response endpoints (sandbox
	// CRUD, process spawn, apply-at-run-end). Has a 30s overall timeout
	// because those endpoints should be fast.
	httpClient *http.Client
	// streamClient is used for long-lived SSE log streams. The default
	// http.Client.Timeout is a *total* deadline including body read, so
	// the same 30s limit would kill any agent run that exceeds 30 wall-
	// clock seconds — exactly the silent failure observed 2026-04-28
	// after the home-overlay refactor surfaced runs that actually run.
	// We use Transport-level header/handshake timeouts instead so the
	// request must connect quickly but can stream indefinitely.
	streamClient *http.Client
}

// IncarnationID returns the unique identity of the currently running
// workspace-sandbox process. An empty value means an older provider does not
// expose the identity contract; callers must preserve that uncertainty.
func (p *WorkspaceSandboxProvider) IncarnationID(ctx context.Context) (string, error) {
	resp, err := p.doRequest(ctx, http.MethodGet, "/api/v1/identity", nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("identity: HTTP %d", resp.StatusCode)
	}
	var result struct {
		IncarnationID string `json:"incarnationId"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("identity: decode: %w", err)
	}
	return strings.TrimSpace(result.IncarnationID), nil
}

// NewWorkspaceSandboxProvider creates a new workspace-sandbox provider.
func NewWorkspaceSandboxProvider(baseURL string) *WorkspaceSandboxProvider {
	return &WorkspaceSandboxProvider{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		streamClient: &http.Client{
			// No total Timeout — the body is the SSE stream. Connection
			// and TLS handshake have explicit short timeouts; the
			// per-request context (passed by callers) controls overall
			// cancellation.
			Transport: &http.Transport{
				DialContext: (&net.Dialer{
					Timeout:   10 * time.Second,
					KeepAlive: 30 * time.Second,
				}).DialContext,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
				ExpectContinueTimeout: 1 * time.Second,
				MaxIdleConns:          10,
				IdleConnTimeout:       90 * time.Second,
			},
		},
	}
}

// Create creates a new sandbox for the given scope.
func (p *WorkspaceSandboxProvider) Create(ctx context.Context, req CreateRequest) (*Sandbox, error) {
	body := map[string]interface{}{
		"scopePath":      req.ScopePath,
		"projectRoot":    req.ProjectRoot,
		"auxiliaryRoots": req.AuxiliaryRoots,
		"owner":          req.Owner,
		"ownerType":      req.OwnerType,
		"metadata":       req.Metadata,
	}
	if req.Name != "" {
		body["name"] = req.Name
	}
	if req.NoLock != nil {
		body["noLock"] = *req.NoLock
	}
	if req.Behavior != nil {
		body["behavior"] = encodeBehaviorForWire(req.Behavior)
	}
	if req.IdempotencyKey != "" {
		body["idempotencyKey"] = req.IdempotencyKey
	}

	resp, err := p.doRequest(ctx, "POST", "/api/v1/sandboxes", body)
	if err != nil {
		return nil, &domain.SandboxError{
			Operation:   "create",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, p.parseError("create", nil, resp)
	}

	var result wsSandboxResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			Operation: "create",
			Cause:     err,
		}
	}

	return result.toSandbox(), nil
}

// Get retrieves a sandbox by ID.
func (p *WorkspaceSandboxProvider) Get(ctx context.Context, id uuid.UUID) (*Sandbox, error) {
	resp, err := p.doRequest(ctx, "GET", fmt.Sprintf("/api/v1/sandboxes/%s", id), nil)
	if err != nil {
		return nil, &domain.SandboxError{
			SandboxID:   &id,
			Operation:   "get",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, domain.NewNotFoundErrorWithID("Sandbox", id.String())
	}
	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("get", &id, resp)
	}

	var result wsSandboxResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			SandboxID: &id,
			Operation: "get",
			Cause:     err,
		}
	}

	return result.toSandbox(), nil
}

// ListProcesses returns workspace-sandbox's tracked process observations. It
// is intentionally a read-only reconciliation path: callers must not infer a
// terminal result when the provider cannot return the process identity.
func (p *WorkspaceSandboxProvider) ListProcesses(ctx context.Context, id uuid.UUID) ([]ProcessSnapshot, error) {
	resp, err := p.doRequest(ctx, "GET", fmt.Sprintf("/api/v1/sandboxes/%s/processes", id), nil)
	if err != nil {
		return nil, &domain.SandboxError{SandboxID: &id, Operation: "list_processes", Cause: err, IsTransient: true, CanRetry: true}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("list_processes", &id, resp)
	}
	var wire struct {
		Processes []struct {
			PID       int   `json:"pid"`
			ExitCode  *int  `json:"exitCode,omitempty"`
			Signal    *int  `json:"signal,omitempty"`
			OOMKilled *bool `json:"oomKilled,omitempty"`
		} `json:"processes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return nil, &domain.SandboxError{SandboxID: &id, Operation: "list_processes", Cause: err}
	}
	result := make([]ProcessSnapshot, 0, len(wire.Processes))
	for _, process := range wire.Processes {
		result = append(result, ProcessSnapshot{PID: process.PID, ExitCode: process.ExitCode, Signal: process.Signal, OOMKilled: process.OOMKilled})
	}
	return result, nil
}

// Delete removes a sandbox and its resources.
func (p *WorkspaceSandboxProvider) Delete(ctx context.Context, id uuid.UUID) error {
	resp, err := p.doRequest(ctx, "DELETE", fmt.Sprintf("/api/v1/sandboxes/%s", id), nil)
	if err != nil {
		return &domain.SandboxError{
			SandboxID:   &id,
			Operation:   "delete",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return p.parseError("delete", &id, resp)
	}

	return nil
}

// GetWorkspacePath returns the host-side overlay merged dir for the
// sandbox. This is the working-dir base the orchestration layer records
// and feeds to BOTH launch paths: host-routed (tracking-mode) launches
// chdir into it directly, while the SandboxLauncher translates it onto the
// server-reported in-namespace WorkspacePath. It therefore returns the
// host path (WorkDir), never the "/workspace" illusion — a host launch
// that chdir'd into "/workspace" would fail. Sandbox-routed callers that
// need the agent-visible path read Sandbox.WorkspacePath instead (see the
// launcher's resolveReportedLayout).
func (p *WorkspaceSandboxProvider) GetWorkspacePath(ctx context.Context, id uuid.UUID) (string, error) {
	sandbox, err := p.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return sandbox.WorkDir, nil
}

// ContainmentFor reports the containment a sandbox actually enforces,
// satisfying runner.SandboxContainmentReporter so the launcher selector can
// reject unqualified protected-mode runs. Returns ok=false when the sandbox
// cannot be fetched or the server did not report containment (older
// workspace-sandbox); protected callers must refuse launch in that case.
func (p *WorkspaceSandboxProvider) ContainmentFor(ctx context.Context, sandboxID uuid.UUID) (*runner.Containment, bool) {
	sb, err := p.Get(ctx, sandboxID)
	if err != nil || sb == nil || sb.Containment == nil {
		return nil, false
	}
	return sb.Containment, true
}

// GetDiff generates a diff of changes made in the sandbox.
func (p *WorkspaceSandboxProvider) GetDiff(ctx context.Context, id uuid.UUID) (*DiffResult, error) {
	resp, err := p.doRequest(ctx, "GET", fmt.Sprintf("/api/v1/sandboxes/%s/diff", id), nil)
	if err != nil {
		return nil, &domain.SandboxError{
			SandboxID:   &id,
			Operation:   "diff",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("diff", &id, resp)
	}

	var result wsDiffResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			SandboxID: &id,
			Operation: "diff",
			Cause:     err,
		}
	}

	if result.SandboxID != "" {
		responseID, parseErr := uuid.Parse(result.SandboxID)
		if parseErr != nil || responseID != id {
			return nil, &domain.SandboxError{SandboxID: &id, Operation: "diff", Cause: errors.New("workspace-sandbox diff response identifies a different sandbox")}
		}
	}
	patchDigest := sha256.Sum256([]byte(result.UnifiedDiff))
	expectedPatchSHA256 := hex.EncodeToString(patchDigest[:])
	if result.PatchSHA256 != "" && result.PatchSHA256 != expectedPatchSHA256 {
		return nil, &domain.SandboxError{SandboxID: &id, Operation: "diff", Cause: errors.New("workspace-sandbox diff patch digest does not match its diff bytes")}
	}
	result.evidenceComplete = result.evidenceComplete && result.SandboxID != "" &&
		result.PatchSHA256 == expectedPatchSHA256 &&
		(result.ArchiveState == "" || result.ArchiveState == "complete")
	return result.toDiffResult(id), nil
}

// Approve applies sandbox changes to the canonical repository.
func (p *WorkspaceSandboxProvider) Approve(ctx context.Context, req ApproveRequest) (*ApproveResult, error) {
	body := map[string]interface{}{
		"actor":         req.Actor,
		"commitMessage": req.CommitMsg,
		"force":         req.Force,
	}
	if req.ExpectedPatchSHA256 != "" {
		body["expectedPatchSha256"] = req.ExpectedPatchSHA256
	}

	resp, err := p.doRequest(ctx, "POST", fmt.Sprintf("/api/v1/sandboxes/%s/approve", req.SandboxID), body)
	if err != nil {
		return nil, &domain.SandboxError{
			SandboxID:   &req.SandboxID,
			Operation:   "approve",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("approve", &req.SandboxID, resp)
	}

	var result wsApproveResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			SandboxID: &req.SandboxID,
			Operation: "approve",
			Cause:     err,
		}
	}

	if result.Success && req.ExpectedPatchSHA256 != "" && result.AppliedPatchSHA256 != req.ExpectedPatchSHA256 {
		return nil, &domain.SandboxError{
			SandboxID: &req.SandboxID, Operation: "approve",
			Cause: errors.New("workspace-sandbox did not confirm the reviewed patch"),
		}
	}
	return result.toApproveResult(), nil
}

// Reject marks sandbox changes as rejected without applying.
func (p *WorkspaceSandboxProvider) Reject(ctx context.Context, id uuid.UUID, actor string) error {
	return p.reject(ctx, RejectRequest{SandboxID: id, Actor: actor})
}

// RejectReviewed sends a conditional rejection. Empty expected digests are not
// accepted here; callers that intentionally request legacy/manual semantics use
// Reject instead.
func (p *WorkspaceSandboxProvider) RejectReviewed(ctx context.Context, req RejectRequest) error {
	if strings.TrimSpace(req.ExpectedPatchSHA256) == "" {
		return errors.New("reviewed reject requires expected patch SHA-256")
	}
	return p.reject(ctx, req)
}

func (p *WorkspaceSandboxProvider) reject(ctx context.Context, req RejectRequest) error {
	body := map[string]interface{}{"actor": req.Actor}
	if req.ExpectedPatchSHA256 != "" {
		body["expectedPatchSha256"] = req.ExpectedPatchSHA256
	}
	path := fmt.Sprintf("/api/v1/sandboxes/%s/reject", req.SandboxID)
	if req.ExpectedPatchSHA256 != "" {
		path = fmt.Sprintf("/api/v1/sandboxes/%s/reject-reviewed", req.SandboxID)
	}
	resp, err := p.doRequest(ctx, "POST", path, body)
	if err != nil {
		return &domain.SandboxError{SandboxID: &req.SandboxID, Operation: "reject", Cause: err, IsTransient: true, CanRetry: true}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return p.parseError("reject", &req.SandboxID, resp)
	}
	return nil
}

// PartialApprove approves only selected files from the sandbox.
func (p *WorkspaceSandboxProvider) PartialApprove(ctx context.Context, req PartialApproveRequest) (*ApproveResult, error) {
	// Convert UUIDs to strings for the API
	fileIDs := make([]string, len(req.FileIDs))
	for i, id := range req.FileIDs {
		fileIDs[i] = id.String()
	}

	body := map[string]interface{}{
		"actor":         req.Actor,
		"commitMessage": req.CommitMsg,
		"fileIds":       fileIDs,
	}

	resp, err := p.doRequest(ctx, "POST", fmt.Sprintf("/api/v1/sandboxes/%s/partial-approve", req.SandboxID), body)
	if err != nil {
		return nil, &domain.SandboxError{
			SandboxID:   &req.SandboxID,
			Operation:   "partial_approve",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("partial_approve", &req.SandboxID, resp)
	}

	var result wsApproveResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			SandboxID: &req.SandboxID,
			Operation: "partial_approve",
			Cause:     err,
		}
	}

	return result.toApproveResult(), nil
}

// ApplyAtRunEnd invokes the workspace-sandbox final run-end apply path. The
// continuable-turn path is TurnCheckpoint; callers choose explicitly from
// lifecycle policy instead of this adapter hiding the transition.
func (p *WorkspaceSandboxProvider) ApplyAtRunEnd(ctx context.Context, req ApplyAtRunEndRequest) (*ApplyAtRunEndResult, error) {
	actor := req.Actor
	if actor == "" {
		actor = "applyAtRunEnd"
	}

	body := map[string]interface{}{
		"sandboxId":         req.SandboxID.String(),
		"agentManagerRunId": req.RunID,
		"source":            "agent-manager-auto-apply",
		"actor":             actor,
		"createCommit":      req.CreateCommit,
		"force":             req.Force,
	}
	if req.ConversationID != "" {
		body["conversationId"] = req.ConversationID
	}
	if req.Cost != 0 {
		body["cost"] = req.Cost
	}
	if req.RunOutcome != "" {
		body["runOutcome"] = req.RunOutcome
	}
	if req.CommitMsg != "" {
		body["commitMessage"] = req.CommitMsg
	}

	resp, err := p.doRequest(ctx, "POST", fmt.Sprintf("/api/v1/sandboxes/%s/apply-at-run-end", req.SandboxID), body)
	if err != nil {
		return nil, &domain.SandboxError{
			SandboxID:   &req.SandboxID,
			Operation:   "apply_at_run_end",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, domain.NewNotFoundErrorWithID("Sandbox", req.SandboxID.String())
	}
	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("apply_at_run_end", &req.SandboxID, resp)
	}

	var result wsApproveResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			SandboxID: &req.SandboxID,
			Operation: "apply_at_run_end",
			Cause:     err,
		}
	}

	return &ApplyAtRunEndResult{
		Success:        result.Success,
		Applied:        result.Applied,
		Remaining:      result.Remaining,
		IsPartial:      result.IsPartial,
		CommitHash:     result.CommitHash,
		AppliedAt:      result.AppliedAt,
		ErrorMsg:       result.ErrorMsg,
		TotalSizeBytes: result.TotalSizeBytes,
		DiffPath:       result.DiffPath,
	}, nil
}

func (p *WorkspaceSandboxProvider) TurnCheckpoint(ctx context.Context, req TurnCheckpointRequest) (*TurnCheckpointResult, error) {
	actor := req.Actor
	if actor == "" {
		actor = "applyAtRunEnd"
	}

	body := map[string]interface{}{
		"sandboxId":         req.SandboxID.String(),
		"agentManagerRunId": req.RunID,
		"source":            "agent-manager-auto-apply",
		"actor":             actor,
		"createCommit":      req.CreateCommit,
		"force":             req.Force,
	}
	if req.TurnID != "" {
		body["turnId"] = req.TurnID
	}
	if req.TurnSequence != 0 {
		body["turnSequence"] = req.TurnSequence
	}
	if req.ConversationID != "" {
		body["conversationId"] = req.ConversationID
	}
	if req.Cost != 0 {
		body["cost"] = req.Cost
	}
	if req.RunOutcome != "" {
		body["runOutcome"] = req.RunOutcome
	}
	if req.CommitMsg != "" {
		body["commitMessage"] = req.CommitMsg
	}

	resp, err := p.doRequest(ctx, "POST", fmt.Sprintf("/api/v1/sandboxes/%s/turn-checkpoint", req.SandboxID), body)
	if err != nil {
		return nil, &domain.SandboxError{
			SandboxID:   &req.SandboxID,
			Operation:   "turn_checkpoint",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, domain.NewNotFoundErrorWithID("Sandbox", req.SandboxID.String())
	}
	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("turn_checkpoint", &req.SandboxID, resp)
	}

	var result wsTurnCheckpointResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			SandboxID: &req.SandboxID,
			Operation: "turn_checkpoint",
			Cause:     err,
		}
	}

	return result.toTurnCheckpointResult(), nil
}

// Stop suspends a sandbox (keeps data but releases mount).
func (p *WorkspaceSandboxProvider) Stop(ctx context.Context, id uuid.UUID) error {
	resp, err := p.doRequest(ctx, "POST", fmt.Sprintf("/api/v1/sandboxes/%s/stop", id), nil)
	if err != nil {
		return &domain.SandboxError{
			SandboxID:   &id,
			Operation:   "stop",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return p.parseError("stop", &id, resp)
	}

	return nil
}

// Start resumes a stopped sandbox.
func (p *WorkspaceSandboxProvider) Start(ctx context.Context, id uuid.UUID) error {
	resp, err := p.doRequest(ctx, "POST", fmt.Sprintf("/api/v1/sandboxes/%s/start", id), nil)
	if err != nil {
		return &domain.SandboxError{
			SandboxID:   &id,
			Operation:   "start",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return p.parseError("start", &id, resp)
	}

	return nil
}

// Resume remounts a checkpointed sandbox for the next turn.
func (p *WorkspaceSandboxProvider) Resume(ctx context.Context, id uuid.UUID) (*Sandbox, error) {
	resp, err := p.doRequest(ctx, "POST", fmt.Sprintf("/api/v1/sandboxes/%s/resume", id), nil)
	if err != nil {
		return nil, &domain.SandboxError{
			SandboxID:   &id,
			Operation:   "resume",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("resume", &id, resp)
	}

	var result wsSandboxResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			SandboxID: &id,
			Operation: "resume",
			Cause:     err,
		}
	}
	return result.toSandbox(), nil
}

// IsAvailable checks if the sandbox provider is operational.
func (p *WorkspaceSandboxProvider) IsAvailable(ctx context.Context) (bool, string) {
	if p == nil || strings.TrimSpace(p.baseURL) == "" {
		return false, "workspace-sandbox provider unavailable: endpoint is not configured"
	}
	resp, err := p.doRequest(ctx, "GET", "/health", nil)
	if err != nil {
		return false, fmt.Sprintf("workspace-sandbox unreachable: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, fmt.Sprintf("workspace-sandbox unhealthy: status %d", resp.StatusCode)
	}

	var health struct {
		Status    string `json:"status"`
		Readiness bool   `json:"readiness"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		return false, "failed to parse health response"
	}

	if !health.Readiness {
		return false, "workspace-sandbox not ready"
	}

	return true, "workspace-sandbox is available"
}

// ValidatePath checks whether a path exists, is a directory, and is within the
// project root by proxying to the workspace-sandbox /validate-path endpoint.
func (p *WorkspaceSandboxProvider) ValidatePath(ctx context.Context, path string, projectRoot string) (*PathValidationResult, error) {
	endpoint := "/validate-path?path=" + path
	if projectRoot != "" {
		endpoint += "&projectRoot=" + projectRoot
	}

	resp, err := p.doRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("validate path request failed: %w", err)
	}
	defer resp.Body.Close()

	var result PathValidationResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode validate path response: %w", err)
	}

	return &result, nil
}

// =============================================================================
// HTTP Helpers
// =============================================================================

func (p *WorkspaceSandboxProvider) doRequest(ctx context.Context, method, path string, body interface{}) (*http.Response, error) {
	var bodyReader io.Reader
	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	return p.httpClient.Do(req)
}

// doRawRequest sends a request with a caller-supplied body reader and
// content-type. Used by the SandboxLauncher to stream raw stdin bytes
// to /processes/{pid}/stdin. Uses the short-deadline httpClient because
// stdin uploads are bounded and should fail fast on transport hiccups.
// For long-lived SSE responses use doStreamRequest instead.
func (p *WorkspaceSandboxProvider) doRawRequest(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return p.httpClient.Do(req)
}

// doStreamRequest opens a long-lived response (typically SSE) using the
// streamClient. Unlike doRawRequest's 30s total-deadline client, this
// uses Transport-level connect/handshake/header timeouts so the body
// can stream for the lifetime of the underlying agent process. Cancel
// via the supplied ctx to terminate the stream cleanly.
func (p *WorkspaceSandboxProvider) doStreamRequest(ctx context.Context, method, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, p.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	return p.streamClient.Do(req)
}

// SandboxAPIError represents a structured error response from the workspace-sandbox API.
type SandboxAPIError struct {
	ErrorMsg  string                 `json:"error"`
	Code      int                    `json:"code"`
	Hint      string                 `json:"hint,omitempty"`
	Retryable bool                   `json:"retryable,omitempty"`
	Details   map[string]interface{} `json:"details,omitempty"`
}

func (e *SandboxAPIError) Error() string {
	return e.ErrorMsg
}

// ConflictingSandbox represents a sandbox that conflicts with a requested operation.
type ConflictingSandbox struct {
	SandboxID    string `json:"sandboxId"`
	Scope        string `json:"scope"`
	ConflictType string `json:"conflictType"`
}

// GetConflicts extracts conflict details if this is a scope conflict error.
func (e *SandboxAPIError) GetConflicts() []ConflictingSandbox {
	if e.Details == nil {
		return nil
	}
	conflictsRaw, ok := e.Details["conflicts"]
	if !ok {
		return nil
	}
	conflictsSlice, ok := conflictsRaw.([]interface{})
	if !ok {
		return nil
	}

	conflicts := make([]ConflictingSandbox, 0, len(conflictsSlice))
	for _, c := range conflictsSlice {
		cMap, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		conflict := ConflictingSandbox{}
		if id, ok := cMap["sandboxId"].(string); ok {
			conflict.SandboxID = id
		}
		if scope, ok := cMap["scope"].(string); ok {
			conflict.Scope = scope
		}
		if ct, ok := cMap["conflictType"].(string); ok {
			conflict.ConflictType = ct
		}
		conflicts = append(conflicts, conflict)
	}
	return conflicts
}

func (p *WorkspaceSandboxProvider) parseError(operation string, sandboxID *uuid.UUID, resp *http.Response) error {
	body, _ := io.ReadAll(resp.Body)
	var errResp SandboxAPIError
	if err := json.Unmarshal(body, &errResp); err != nil {
		return &domain.SandboxError{
			SandboxID: sandboxID,
			Operation: operation,
			Cause:     domain.NewInternalError("failed to parse sandbox error response", err),
		}
	}
	errResp.Code = resp.StatusCode
	if errResp.ErrorMsg != "" {
		details := map[string]interface{}{}
		for k, v := range errResp.Details {
			details[k] = v
		}
		if errResp.Hint != "" {
			details["hint"] = errResp.Hint
		}
		return &domain.SandboxError{
			SandboxID:    sandboxID,
			Operation:    operation,
			Cause:        errors.New(errResp.ErrorMsg),
			IsTransient:  errResp.Retryable || resp.StatusCode >= http.StatusInternalServerError,
			CanRetry:     errResp.Retryable,
			ExtraDetails: details,
		}
	}
	return &domain.SandboxError{
		SandboxID:   sandboxID,
		Operation:   operation,
		Cause:       fmt.Errorf("request failed with status %d", resp.StatusCode),
		IsTransient: resp.StatusCode >= http.StatusInternalServerError,
	}
}

// =============================================================================
// Response Types (map workspace-sandbox API responses to our types)
// =============================================================================

type wsSandboxResponse struct {
	Behavior struct {
		WritePolicy *domain.WorkspaceWritePolicy `json:"writePolicy"`
	} `json:"behavior"`
	ID               string            `json:"id"`
	ScopePath        string            `json:"scopePath"`
	ProjectRoot      string            `json:"projectRoot"`
	Status           string            `json:"status"`
	MergedDir        string            `json:"mergedDir"`
	WorkspacePath    string            `json:"workspacePath"`
	PathIllusion     bool              `json:"pathIllusion"`
	Containment      *wsContainment    `json:"containment,omitempty"`
	HomeOverlayState string            `json:"homeOverlayState"`
	CreatedAt        time.Time         `json:"createdAt"`
	Metadata         map[string]string `json:"metadata,omitempty"`
}

// wsContainment decodes the workspace-sandbox containment report
// (SandboxContainment on the server). Mapped onto runner.Containment so the
// launcher selector reads it without importing this package.
type wsContainment struct {
	Level        string   `json:"level"`
	Backend      string   `json:"backend"`
	Enforcements []string `json:"enforcements"`
}

func (r *wsSandboxResponse) toSandbox() *Sandbox {
	id, _ := uuid.Parse(r.ID)
	state := HomeOverlayState(r.HomeOverlayState)
	if state == "" {
		// Older workspace-sandbox versions (pre-2026-04-29) may not set
		// the field. Default to Absent so the launcher's command-translation
		// guard fails fast rather than silently exec'ing into a missing path.
		state = HomeOverlayAbsent
	}
	// Older workspace-sandbox versions do not report workspacePath; fall
	// back to the host merged dir (identity layout) so path handling stays
	// well-defined rather than empty.
	workspacePath := r.WorkspacePath
	if workspacePath == "" {
		workspacePath = r.MergedDir
	}
	var containment *runner.Containment
	if r.Containment != nil {
		containment = &runner.Containment{
			Level:        r.Containment.Level,
			Backend:      r.Containment.Backend,
			Enforcements: r.Containment.Enforcements,
			WritePolicy:  r.Behavior.WritePolicy,
		}
	}
	return &Sandbox{
		ID:               id,
		ScopePath:        r.ScopePath,
		ProjectRoot:      r.ProjectRoot,
		Status:           SandboxStatus(r.Status),
		WorkDir:          r.MergedDir,
		WorkspacePath:    workspacePath,
		PathIllusion:     r.PathIllusion,
		Containment:      containment,
		CreatedAt:        r.CreatedAt,
		Metadata:         r.Metadata,
		HomeOverlayState: state,
	}
}

type wsDiffResponse struct {
	SandboxID        string         `json:"sandboxId"`
	Files            []wsFileChange `json:"files"`
	UnifiedDiff      string         `json:"unifiedDiff"`
	PatchSHA256      string         `json:"patchSha256"`
	Stats            wsDiffStats    `json:"stats"`
	ArchiveState     string         `json:"archiveState,omitempty"`
	evidenceComplete bool
}

func (r *wsDiffResponse) UnmarshalJSON(data []byte) error {
	type response wsDiffResponse
	var decoded response
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	nonNull := func(raw json.RawMessage) bool {
		trimmed := bytes.TrimSpace(raw)
		return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
	}
	requiredScalars := []string{"sandboxId", "unifiedDiff", "patchSha256"}
	complete := true
	for _, key := range requiredScalars {
		raw, ok := fields[key]
		if !ok || !nonNull(raw) {
			complete = false
		}
	}
	if raw := fields["files"]; len(raw) == 0 || !nonNull(raw) || bytes.TrimSpace(raw)[0] != '[' {
		complete = false
	}
	if raw, ok := fields["stats"]; !ok || !nonNull(raw) {
		complete = false
	} else {
		var stats map[string]json.RawMessage
		if err := json.Unmarshal(raw, &stats); err != nil {
			return err
		}
		for _, key := range []string{"filesChanged", "filesAdded", "filesModified", "filesDeleted", "linesAdded", "linesRemoved", "totalBytes"} {
			value, ok := stats[key]
			if !ok || !nonNull(value) {
				complete = false
			}
		}
	}
	if raw, ok := fields["archiveState"]; ok && !nonNull(raw) {
		complete = false
	}
	decoded.evidenceComplete = complete
	*r = wsDiffResponse(decoded)
	return nil
}

type wsFileChange struct {
	ID           string `json:"id"`
	FilePath     string `json:"filePath"`
	ChangeType   string `json:"changeType"`
	FileSize     int64  `json:"fileSize"`
	LinesAdded   int    `json:"linesAdded"`
	LinesRemoved int    `json:"linesRemoved"`
}

type wsDiffStats struct {
	FilesChanged  int   `json:"filesChanged"`
	FilesAdded    int   `json:"filesAdded"`
	FilesModified int   `json:"filesModified"`
	FilesDeleted  int   `json:"filesDeleted"`
	TotalLines    int   `json:"totalLines"`
	LinesAdded    int   `json:"linesAdded"`
	LinesRemoved  int   `json:"linesRemoved"`
	TotalBytes    int64 `json:"totalBytes"`
}

func (r *wsDiffResponse) toDiffResult(sandboxID uuid.UUID) *DiffResult {
	files := make([]FileChange, len(r.Files))
	for i, f := range r.Files {
		id, _ := uuid.Parse(f.ID)
		files[i] = FileChange{
			ID:           id,
			FilePath:     f.FilePath,
			ChangeType:   FileChangeType(f.ChangeType),
			FileSize:     f.FileSize,
			LinesAdded:   f.LinesAdded,
			LinesRemoved: f.LinesRemoved,
		}
	}

	return &DiffResult{
		SandboxID:        sandboxID,
		Files:            files,
		UnifiedDiff:      filterUnifiedDiff(r.UnifiedDiff),
		PatchSHA256:      r.PatchSHA256,
		Generated:        time.Now(),
		EvidenceComplete: r.evidenceComplete,
		Stats: DiffStats{
			FilesChanged:  r.Stats.FilesChanged,
			FilesAdded:    r.Stats.FilesAdded,
			FilesModified: r.Stats.FilesModified,
			FilesDeleted:  r.Stats.FilesDeleted,
			TotalLines:    r.Stats.TotalLines,
			LinesAdded:    r.Stats.LinesAdded,
			LinesRemoved:  r.Stats.LinesRemoved,
			TotalBytes:    r.Stats.TotalBytes,
		},
		ArchiveState: ArchiveState(r.ArchiveState),
	}
}

func filterUnifiedDiff(diff string) string {
	trimmed := strings.TrimSpace(diff)
	if trimmed == "" {
		return diff
	}

	sections := strings.Split(diff, "diff --git ")
	if len(sections) <= 1 {
		return diff
	}

	var output strings.Builder
	prefix := sections[0]
	if prefix != "" {
		output.WriteString(prefix)
	}

	for _, section := range sections[1:] {
		lines := strings.Split(section, "\n")
		if isDirectoryDiff(lines) {
			continue
		}
		if output.Len() > 0 && !strings.HasSuffix(output.String(), "\n") {
			output.WriteString("\n")
		}
		output.WriteString("diff --git ")
		output.WriteString(section)
	}

	return output.String()
}

func isDirectoryDiff(lines []string) bool {
	hasHunk := false
	for _, line := range lines {
		if strings.HasPrefix(line, "@@") {
			hasHunk = true
			break
		}
	}
	if hasHunk {
		return false
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "new file mode 040") || strings.HasPrefix(line, "deleted file mode 040") {
			return true
		}
	}
	return false
}

type wsApproveResponse struct {
	AppliedPatchSHA256 string    `json:"appliedPatchSha256"`
	Success            bool      `json:"success"`
	Applied            int       `json:"applied"`
	Remaining          int       `json:"remaining"`
	IsPartial          bool      `json:"isPartial"`
	CommitHash         string    `json:"commitHash"`
	AppliedAt          time.Time `json:"appliedAt"`
	ErrorMsg           string    `json:"errorMsg"`
	TotalSizeBytes     int64     `json:"appliedSizeBytes"`
	DiffPath           string    `json:"diffPath"`
}

type wsTurnCheckpointResponse struct {
	SandboxID      string    `json:"sandboxId"`
	Status         string    `json:"status"`
	Success        bool      `json:"success"`
	Applied        int       `json:"applied"`
	Failed         int       `json:"failed"`
	Remaining      int       `json:"remaining"`
	IsPartial      bool      `json:"isPartial"`
	CommitHash     string    `json:"commitHash"`
	BaseCommitHash string    `json:"baseCommitHash"`
	CheckpointID   string    `json:"checkpointId"`
	AppliedAt      time.Time `json:"appliedAt"`
	ErrorMsg       string    `json:"error"`
	TotalSizeBytes int64     `json:"appliedSizeBytes"`
	DiffPath       string    `json:"diffPath"`
}

func (r *wsTurnCheckpointResponse) toTurnCheckpointResult() *TurnCheckpointResult {
	id, _ := uuid.Parse(r.SandboxID)
	return &TurnCheckpointResult{
		SandboxID:      id,
		Status:         SandboxStatus(r.Status),
		Success:        r.Success,
		Applied:        r.Applied,
		Failed:         r.Failed,
		Remaining:      r.Remaining,
		IsPartial:      r.IsPartial,
		CommitHash:     r.CommitHash,
		BaseCommitHash: r.BaseCommitHash,
		CheckpointID:   r.CheckpointID,
		AppliedAt:      r.AppliedAt,
		ErrorMsg:       r.ErrorMsg,
		TotalSizeBytes: r.TotalSizeBytes,
		DiffPath:       r.DiffPath,
	}
}

func (r *wsApproveResponse) toApproveResult() *ApproveResult {
	return &ApproveResult{
		Success:        r.Success,
		Applied:        r.Applied,
		Remaining:      r.Remaining,
		IsPartial:      r.IsPartial,
		CommitHash:     r.CommitHash,
		AppliedAt:      r.AppliedAt,
		ErrorMsg:       r.ErrorMsg,
		TotalSizeBytes: r.TotalSizeBytes,
		DiffPath:       r.DiffPath,
	}
}

// =============================================================================
// Conflict Detection and Cleanup
// =============================================================================

// CheckConflicts checks if a scope path would conflict with existing sandboxes.
// Returns any conflicting sandboxes without attempting to create a new one.
func (p *WorkspaceSandboxProvider) CheckConflicts(ctx context.Context, scopePath string) ([]ConflictingSandbox, error) {
	resp, err := p.doRequest(ctx, "GET", "/api/v1/sandboxes", nil)
	if err != nil {
		return nil, &domain.SandboxError{
			Operation:   "check_conflicts",
			Cause:       err,
			IsTransient: true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("check_conflicts", nil, resp)
	}

	var result struct {
		Sandboxes []wsSandboxResponse `json:"sandboxes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			Operation:   "check_conflicts",
			Cause:       err,
			IsTransient: false,
		}
	}

	// Check for overlapping scopes
	var conflicts []ConflictingSandbox
	for _, sb := range result.Sandboxes {
		// Skip deleted/rejected sandboxes
		if sb.Status == "deleted" || sb.Status == "rejected" {
			continue
		}
		// Check for overlap (simple prefix matching)
		if pathsOverlap(scopePath, sb.ScopePath) {
			conflicts = append(conflicts, ConflictingSandbox{
				SandboxID:    sb.ID,
				Scope:        sb.ScopePath,
				ConflictType: "scope_overlap",
			})
		}
	}

	return conflicts, nil
}

// pathsOverlap checks if two paths would conflict (one is prefix of other).
func pathsOverlap(path1, path2 string) bool {
	// Normalize paths
	if path1 == path2 {
		return true
	}
	// Check if one is a prefix of the other
	if len(path1) > len(path2) {
		return len(path2) > 0 && (path1[:len(path2)] == path2 && (len(path1) == len(path2) || path1[len(path2)] == '/'))
	}
	return len(path1) > 0 && (path2[:len(path1)] == path1 && (len(path2) == len(path1) || path2[len(path1)] == '/'))
}

// FormatConflictError creates a user-friendly error message for scope conflicts.
func FormatConflictError(conflicts []ConflictingSandbox) string {
	if len(conflicts) == 0 {
		return ""
	}

	var msg string
	msg = fmt.Sprintf("Cannot create sandbox - scope conflicts detected with %d existing sandbox(es):\n", len(conflicts))
	for _, c := range conflicts {
		shortID := c.SandboxID
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		msg += fmt.Sprintf("  - Sandbox %s manages scope: %s\n", shortID, c.Scope)
	}
	msg += "\nHint: Delete conflicting sandboxes or choose a different scope path.\n"
	msg += "Use 'vrooli sandbox list' to see all sandboxes and 'vrooli sandbox delete <id>' to remove conflicts."
	return msg
}

// List returns all sandboxes, optionally filtered by status.
func (p *WorkspaceSandboxProvider) List(ctx context.Context, status string) ([]*Sandbox, error) {
	path := "/api/v1/sandboxes"
	if status != "" {
		path += "?status=" + status
	}

	resp, err := p.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, &domain.SandboxError{
			Operation:   "list",
			Cause:       err,
			IsTransient: true,
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("list", nil, resp)
	}

	var result struct {
		Sandboxes []wsSandboxResponse `json:"sandboxes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, &domain.SandboxError{
			Operation:   "list",
			Cause:       err,
			IsTransient: false,
		}
	}

	sandboxes := make([]*Sandbox, len(result.Sandboxes))
	for i, sb := range result.Sandboxes {
		sandboxes[i] = sb.toSandbox()
	}
	return sandboxes, nil
}

// CleanupStaleSandboxes deletes sandboxes that haven't been used within the given duration.
// Returns the number of sandboxes deleted and any errors encountered.
func (p *WorkspaceSandboxProvider) CleanupStaleSandboxes(ctx context.Context, olderThan time.Duration) (int, error) {
	sandboxes, err := p.List(ctx, "")
	if err != nil {
		return 0, err
	}

	cutoff := time.Now().Add(-olderThan)
	deleted := 0

	for _, sb := range sandboxes {
		// Skip recently used sandboxes
		if sb.CreatedAt.After(cutoff) {
			continue
		}
		// Skip already deleted sandboxes
		if sb.Status == SandboxStatusDeleted {
			continue
		}
		// Delete stale sandbox
		if err := p.Delete(ctx, sb.ID); err != nil {
			// Log but continue with other deletions
			continue
		}
		deleted++
	}

	return deleted, nil
}

// Verify interface compliance
var _ Provider = (*WorkspaceSandboxProvider)(nil)

// encodeBehaviorForWire converts the agent-manager domain SandboxConfig into
// the JSON payload workspace-sandbox expects on /api/v1/sandboxes. The two
// types share most field names (lifecycle, acceptance, manualReview), but
// the domain side carries levers (mode, autoApply, applyOnFailure,
// networkMode, noLock) that workspace-sandbox interprets at higher layers
// (apply-at-run-end, sandbox creation flags). The protected-mode git
// allowlist is materialized here so workspace-sandbox can enforce it on
// /exec when the run is protected.
func encodeBehaviorForWire(cfg *domain.SandboxConfig) map[string]interface{} {
	if cfg == nil {
		return nil
	}
	wire := map[string]interface{}{
		"manualReview": cfg.ManualReview,
		"lifecycle":    cfg.Lifecycle,
		"acceptance":   cfg.Acceptance,
	}
	if cfg.WritePolicy != nil {
		wire["writePolicy"] = cfg.WritePolicy
	}
	if cfg.Mode.Effective() == domain.SandboxModeProtected {
		// Per the protected-agent-sandboxing contract, agent-manager owns
		// the policy decision (which verbs are allowed) and workspace-sandbox
		// enforces it. Default to the locked read-only set; future operator
		// overrides flow through SandboxConfig once the contract grows a
		// per-profile override knob.
		wire["protected"] = map[string]interface{}{
			"gitAllowlist": defaultProtectedGitAllowlist(),
		}
	}
	return wire
}

// defaultProtectedGitAllowlist mirrors workspace-sandbox's
// types.DefaultProtectedGitAllowlist so the agent-manager adapter does not
// have to import workspace-sandbox just to know the contract default.
func defaultProtectedGitAllowlist() []string {
	return []string{"status", "diff", "log", "show", "rev-parse"}
}

// ExecProcess runs a command synchronously inside a sandbox via
// workspace-sandbox /exec. The sandbox enforces protected-mode guardrails
// (git allowlist, network mode, resource limits) configured via
// Behavior.Protected and the bwrap profile.
func (p *WorkspaceSandboxProvider) ExecProcess(ctx context.Context, req ExecProcessRequest) (*ExecProcessResult, error) {
	body := map[string]interface{}{
		"command": req.Command,
	}
	if len(req.Args) > 0 {
		body["args"] = req.Args
	}
	if len(req.Env) > 0 {
		body["env"] = req.Env
	}
	if req.WorkingDir != "" {
		body["workingDir"] = req.WorkingDir
	}
	if len(req.WritableMounts) > 0 {
		body["writableMounts"] = req.WritableMounts
	}
	switch req.NetworkMode {
	case "full":
		body["allowNetwork"] = true
		body["isolationLevel"] = "full"
	case "localhost":
		body["isolationLevel"] = "vrooli-aware"
	case "none", "":
		// default: full isolation, no network
	}
	if req.MemoryLimitMB > 0 {
		body["memoryLimitMB"] = req.MemoryLimitMB
	}
	if req.CPUTimeSec > 0 {
		body["cpuTimeSec"] = req.CPUTimeSec
	}
	if req.TimeoutSec > 0 {
		body["timeoutSec"] = req.TimeoutSec
	}
	if req.MaxProcesses > 0 {
		body["maxProcesses"] = req.MaxProcesses
	}
	if req.MaxOpenFiles > 0 {
		body["maxOpenFiles"] = req.MaxOpenFiles
	}

	resp, err := p.doRequest(ctx, "POST", fmt.Sprintf("/api/v1/sandboxes/%s/exec", req.SandboxID), body)
	if err != nil {
		return nil, &domain.SandboxError{
			SandboxID:   &req.SandboxID,
			Operation:   "exec",
			Cause:       err,
			IsTransient: true,
			CanRetry:    true,
		}
	}
	defer resp.Body.Close()

	// Structured guardrail denial — agent-manager surfaces this as a typed
	// tool.blocked event in the run timeline.
	if resp.StatusCode == http.StatusForbidden {
		var denial struct {
			Error   string `json:"error"`
			Verb    string `json:"verb"`
			Message string `json:"message"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&denial); err != nil {
			return nil, &domain.SandboxError{
				SandboxID: &req.SandboxID,
				Operation: "exec",
				Cause:     fmt.Errorf("decode 403 body: %w", err),
			}
		}
		return &ExecProcessResult{
			Blocked: &ExecBlocked{
				Error:   denial.Error,
				Verb:    denial.Verb,
				Message: denial.Message,
			},
		}, nil
	}

	if resp.StatusCode != http.StatusOK {
		return nil, p.parseError("exec", &req.SandboxID, resp)
	}

	var wire struct {
		ExitCode int    `json:"exitCode"`
		Stdout   string `json:"stdout"`
		Stderr   string `json:"stderr"`
		PID      int    `json:"pid,omitempty"`
		TimedOut bool   `json:"timedOut,omitempty"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&wire); err != nil {
		return nil, &domain.SandboxError{
			SandboxID: &req.SandboxID,
			Operation: "exec",
			Cause:     err,
		}
	}
	return &ExecProcessResult{
		ExitCode: wire.ExitCode,
		Stdout:   wire.Stdout,
		Stderr:   wire.Stderr,
		PID:      wire.PID,
		TimedOut: wire.TimedOut,
	}, nil
}
