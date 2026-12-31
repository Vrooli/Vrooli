// Package setups owns operator-facing device type setup tasks. A task is a
// fixed, reviewed grant submitted to Agent Manager's capability-setup workflow;
// this package records the task, validates the pinned declaration, polls the
// exact execution and cancels it. It never runs an agent itself.
package setups

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	agent "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

// Pinned reviewed declarations. Change these only with the declaration files.
const (
	WorkflowOwner   = "device-control"
	WorkflowKey     = "device-control/capability-setup"
	workflowSource  = "e480861ef14a5ac1731f9e878eed937e12e1e01692925f1d32ffcd3e4c5f884e"
	profileSource   = "dd20bbb6002c38f3ac2c0e8e9840caa9772f9ffcdcc72cbed5d0acd6897fe552"
	profileKey      = "device-control/capability-setup"
	profileName     = "device-control-capability-setup"
	defaultMaxTurns = 80
)

// ErrNotFound means the owner has no task with that id.
var ErrNotFound = errors.New("setup task not found")
var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Grants is the fixed reviewed access for one setup run.
type Grants struct {
	Investigation  bool   `json:"investigation"`
	DraftTools     bool   `json:"draft_tools"`
	NetworkRead    bool   `json:"network_read"`
	PhysicalPolicy string `json:"physical_policy"`
	SignInHandoff  bool   `json:"sign_in_handoff"`
	MaxMinutes     int    `json:"max_minutes"`
	MaxTurns       int    `json:"max_turns"`
}

// Request is one operator setup submission.
type Request struct {
	Name       string   `json:"name"`
	Maker      string   `json:"maker"`
	Model      string   `json:"model,omitempty"`
	Transports []string `json:"transports,omitempty"`
	Goals      []string `json:"goals,omitempty"`
	Notes      string   `json:"notes,omitempty"`
	Grants     Grants   `json:"grants"`
}

// Result is the agent's structured outcome.
type Result struct {
	PackID            string   `json:"pack_id"`
	Status            string   `json:"status"`
	Capabilities      []string `json:"capabilities"`
	FixturesReplayed  int      `json:"fixtures_replayed"`
	RemainingUnknowns []string `json:"remaining_unknowns"`
	Note              string   `json:"note"`
}

// Phase is one stage in the setup stepper. While an execution runs the stages
// are pending; completion is reported only from the execution status/result.
type Phase struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// Task is the operator-facing setup record.
type Task struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Maker       string    `json:"maker"`
	Model       string    `json:"model,omitempty"`
	Status      string    `json:"status"`
	ExecutionID string    `json:"execution_id,omitempty"`
	Phases      []Phase   `json:"phases"`
	Result      *Result   `json:"result,omitempty"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type taskRow struct {
	Task
	Owner       string
	Description string
	Grants      Grants
}

// Manager is the Agent Manager boundary used by setup tasks.
type Manager interface {
	VerifyDeclaration(ctx context.Context, human *http.Request) (string, error)
	Start(ctx context.Context, human *http.Request, input *structpb.Value, grant *domain.WorkflowEngagementGrant, grantDigest, idempotencyKey, digest string) (string, error)
	Execution(ctx context.Context, human *http.Request, executionID string) (*domain.WorkflowExecution, error)
	Result(ctx context.Context, human *http.Request, executionID string) (*structpb.Value, error)
	Cancel(ctx context.Context, human *http.Request, executionID, idempotencyKey string) error
}

// Database mirrors the small SQL surface the task store needs.
type Database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Service records and reconciles setup tasks.
type Service struct {
	db      Database
	manager Manager
	now     func() time.Time
}

// New returns the setup service. manager may be nil in tests that only inspect validation.
func New(db Database, manager Manager) *Service {
	return &Service{db: db, manager: manager, now: func() time.Time { return time.Now().UTC() }}
}

// Validate checks one submission against the fixed grant vocabulary.
func Validate(request Request) []string {
	var problems []string
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	if strings.TrimSpace(request.Name) == "" || len(request.Name) > 120 {
		bad("name is required and must be at most 120 characters")
	}
	if strings.TrimSpace(request.Maker) == "" || len(request.Maker) > 120 {
		bad("maker is required and must be at most 120 characters")
	}
	if len(request.Model) > 120 {
		bad("model must be at most 120 characters")
	}
	if len(request.Notes) > 4000 {
		bad("notes must be at most 4000 characters")
	}
	if len(request.Transports) > 12 || len(request.Goals) > 20 {
		bad("too many transports or goals")
	}
	for _, value := range append(append([]string(nil), request.Transports...), request.Goals...) {
		if len(value) > 80 {
			bad("transport and goal values must be at most 80 characters")
			break
		}
	}
	g := request.Grants
	switch g.PhysicalPolicy {
	case "ask", "free-while-idle", "never":
	default:
		bad("physical_policy must be ask, free-while-idle or never")
	}
	if g.MaxMinutes < 1 || g.MaxMinutes > 60 {
		bad("max_minutes must be between 1 and 60")
	}
	if g.MaxTurns < 1 || g.MaxTurns > defaultMaxTurns {
		bad("max_turns must be between 1 and %d", defaultMaxTurns)
	}
	if !g.Investigation {
		bad("investigation must be allowed for setup")
	}
	return problems
}

func description(request Request) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Name: %s\nMaker: %s\n", strings.TrimSpace(request.Name), strings.TrimSpace(request.Maker))
	if model := strings.TrimSpace(request.Model); model != "" {
		fmt.Fprintf(&b, "Model: %s\n", model)
	}
	if len(request.Transports) > 0 {
		fmt.Fprintf(&b, "How it connects: %s\n", strings.Join(request.Transports, ", "))
	}
	if len(request.Goals) > 0 {
		fmt.Fprintf(&b, "What the operator wants to do: %s\n", strings.Join(request.Goals, ", "))
	}
	if notes := strings.TrimSpace(request.Notes); notes != "" {
		fmt.Fprintf(&b, "Anything else:\n%s\n", notes)
	}
	return b.String()
}

// Create validates, starts the exact Agent Manager workflow and records the task.
func (s *Service) Create(ctx context.Context, owner string, human *http.Request, request Request) (Task, error) {
	if problems := Validate(request); len(problems) > 0 {
		return Task{}, fmt.Errorf("invalid setup request: %s", strings.Join(problems, "; "))
	}
	if s.manager == nil {
		return Task{}, errors.New("Agent Manager is unavailable")
	}
	digest, err := s.manager.VerifyDeclaration(ctx, human)
	if err != nil {
		return Task{}, err
	}
	id := uuid.NewString()
	inputMap := map[string]any{
		"device_description": description(request),
		"grants": map[string]any{
			"investigation": request.Grants.Investigation, "draft_tools": request.Grants.DraftTools,
			"network_read": request.Grants.NetworkRead, "physical_policy": request.Grants.PhysicalPolicy,
			"sign_in_handoff": request.Grants.SignInHandoff, "max_minutes": request.Grants.MaxMinutes,
			"max_turns": request.Grants.MaxTurns,
		},
	}
	input, err := structpb.NewValue(inputMap)
	if err != nil {
		return Task{}, err
	}
	grant := &domain.WorkflowEngagementGrant{
		MaxTurns: int32(request.Grants.MaxTurns), MaxTokens: 400000, MaxChargeMicroUsd: 5_000_000,
		MaxWallTimeSeconds: int32(request.Grants.MaxMinutes * 60), MaxNodeAttempts: 1,
		MaxChildren: 1, MaxConcurrency: 1, MaxRecursion: 1, MaxRetries: proto.Int32(0), MaxWaitSeconds: 60,
	}
	encoded, err := proto.MarshalOptions{Deterministic: true}.Marshal(grant)
	if err != nil {
		return Task{}, err
	}
	grantHash := sha256.Sum256(encoded)
	grantDigest := "sha256:" + hex.EncodeToString(grantHash[:])
	idempotencyKey := "device-control/setup/" + id
	executionID, err := s.manager.Start(ctx, human, input, grant, grantDigest, idempotencyKey, digest)
	if err != nil {
		return Task{}, err
	}
	now := s.now()
	storedGrants, _ := json.Marshal(request.Grants)
	_, err = s.db.ExecContext(ctx, `INSERT INTO device_type_setups
		(owner, id, description, grants, status, execution_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		owner, id, fmt.Sprintf("%s\t%s\t%s", request.Name, request.Maker, request.Model), string(storedGrants),
		"running", executionID, now.UnixMilli(), now.UnixMilli())
	if err != nil {
		return Task{}, err
	}
	return Task{
		ID: id, Name: request.Name, Maker: request.Maker, Model: request.Model,
		Status: "running", ExecutionID: executionID, Phases: phases("running"),
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

func phases(status string) []Phase {
	order := []struct{ id, title string }{
		{"discover", "Discover"}, {"understand", "Understand"}, {"build", "Build tools"},
		{"validate", "Validate"}, {"ready", "Ready to finish"},
	}
	out := make([]Phase, 0, len(order))
	for _, phase := range order {
		state := "pending"
		if status == "ready" || status == "failed" || status == "cancelled" {
			if status == "ready" {
				state = "done"
			} else if phase.id == "discover" && status == "failed" {
				state = "done"
			}
		}
		out = append(out, Phase{ID: phase.id, Title: phase.title, Status: state})
	}
	return out
}

func (s *Service) row(ctx context.Context, owner, id string) (taskRow, error) {
	var row taskRow
	var description, grantsRaw, resultRaw string
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT owner, description, grants, status, execution_id, result, error, created_at, updated_at
		FROM device_type_setups WHERE owner = ? AND id = ?`, owner, id).
		Scan(&row.Owner, &description, &grantsRaw, &row.Status, &row.ExecutionID, &resultRaw, &row.Error, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return taskRow{}, ErrNotFound
	}
	if err != nil {
		return taskRow{}, err
	}
	row.ID = id
	parts := strings.Split(description, "\t")
	if len(parts) > 0 {
		row.Name = parts[0]
	}
	if len(parts) > 1 {
		row.Maker = parts[1]
	}
	if len(parts) > 2 {
		row.Model = parts[2]
	}
	_ = json.Unmarshal([]byte(grantsRaw), &row.Grants)
	if resultRaw != "" {
		var result Result
		if json.Unmarshal([]byte(resultRaw), &result) == nil {
			row.Result = &result
		}
	}
	row.CreatedAt = time.UnixMilli(created).UTC()
	row.UpdatedAt = time.UnixMilli(updated).UTC()
	row.Phases = phases(row.Status)
	return row, nil
}

// Get reads a task and, while it is active, refreshes its state from Agent Manager.
func (s *Service) Get(ctx context.Context, owner string, human *http.Request, id string) (Task, error) {
	row, err := s.row(ctx, owner, id)
	if err != nil {
		return Task{}, err
	}
	if row.Status == "running" && row.ExecutionID != "" && s.manager != nil {
		row, err = s.refresh(ctx, owner, human, row)
		if err != nil {
			// Keep the recorded state; report the refresh gap without losing the task.
			row.Error = err.Error()
		}
	}
	return row.Task, nil
}

func (s *Service) refresh(ctx context.Context, owner string, human *http.Request, row taskRow) (taskRow, error) {
	execution, err := s.manager.Execution(ctx, human, row.ExecutionID)
	if err != nil {
		return row, err
	}
	status, result, errorText := s.mapExecution(ctx, human, row.ExecutionID, execution)
	if status == row.Status && result == nil && errorText == row.Error {
		return row, nil
	}
	resultRaw := ""
	if result != nil {
		raw, _ := json.Marshal(result)
		resultRaw = string(raw)
	}
	now := s.now()
	_, err = s.db.ExecContext(ctx, `UPDATE device_type_setups SET status = ?, result = ?, error = ?, updated_at = ? WHERE owner = ? AND id = ?`,
		status, resultRaw, errorText, now.UnixMilli(), owner, row.ID)
	if err != nil {
		return row, err
	}
	row.Status, row.Error, row.UpdatedAt = status, errorText, now
	row.Result = result
	row.Phases = phases(status)
	return row, nil
}

func (s *Service) mapExecution(ctx context.Context, human *http.Request, executionID string, execution *domain.WorkflowExecution) (string, *Result, string) {
	if execution == nil {
		return "running", nil, ""
	}
	switch execution.Status {
	case domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_PENDING,
		domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING,
		domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_WAITING,
		domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLING:
		return "running", nil, ""
	case domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED:
		output, err := s.manager.Result(ctx, human, executionID)
		if err != nil {
			return "ready", nil, ""
		}
		result := decodeResult(output)
		if result == nil {
			return "ready", nil, ""
		}
		switch result.Status {
		case "needs_person":
			return "needs_person", result, ""
		case "failed":
			return "failed", result, result.Note
		default:
			return "ready", result, ""
		}
	case domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BLOCKED:
		return "needs_person", nil, ""
	case domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED:
		return "cancelled", nil, ""
	default:
		message := ""
		if execution.TerminalReason != nil {
			message = execution.TerminalReason.Message
			if message == "" {
				message = execution.TerminalReason.Code
			}
		}
		return "failed", nil, message
	}
}

func decodeResult(value *structpb.Value) *Result {
	if value == nil {
		return nil
	}
	raw, err := value.MarshalJSON()
	if err != nil {
		return nil
	}
	var envelope struct {
		Result *Result `json:"result"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || envelope.Result == nil {
		return nil
	}
	result := envelope.Result
	if result.Capabilities == nil {
		result.Capabilities = []string{}
	}
	if result.RemainingUnknowns == nil {
		result.RemainingUnknowns = []string{}
	}
	return result
}

// List returns the owner's tasks newest first.
func (s *Service) List(ctx context.Context, owner string) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM device_type_setups WHERE owner = ? ORDER BY created_at DESC LIMIT 50`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(ids))
	for _, id := range ids {
		row, err := s.row(ctx, owner, id)
		if err != nil {
			return nil, err
		}
		out = append(out, row.Task)
	}
	return out, nil
}

// Cancel stops the Agent Manager execution and marks the task cancelled.
func (s *Service) Cancel(ctx context.Context, owner string, human *http.Request, id string) error {
	row, err := s.row(ctx, owner, id)
	if err != nil {
		return err
	}
	if row.Status == "running" && row.ExecutionID != "" && s.manager != nil {
		if err := s.manager.Cancel(ctx, human, row.ExecutionID, "device-control/setup/"+id+"/cancel"); err != nil {
			return err
		}
	}
	now := s.now()
	_, err = s.db.ExecContext(ctx, `UPDATE device_type_setups SET status = 'cancelled', updated_at = ? WHERE owner = ? AND id = ?`, now.UnixMilli(), owner, id)
	return err
}

// ManagerClient uses the request's verified human operator proof to reach the
// local Agent Manager over Connect. It never exchanges a broader credential.
type ManagerClient struct {
	auth            authn.Config
	resolveScenario func(context.Context, string) (string, error)
}

// NewManagerClient returns the real Agent Manager boundary.
func NewManagerClient(auth authn.Config, resolve func(context.Context, string) (string, error)) *ManagerClient {
	return &ManagerClient{auth: auth, resolveScenario: resolve}
}

type managerTransport struct {
	auth   authn.Config
	human  *http.Request
	origin string
}

func (t managerTransport) Do(req *http.Request) (*http.Response, error) {
	switch req.URL.Path {
	case rpc.AgentManagerServiceGetWorkflowRevisionProcedure,
		rpc.AgentManagerServiceListProfilesProcedure,
		rpc.AgentManagerServiceStartWorkflowExecutionProcedure,
		rpc.AgentManagerServiceGetWorkflowExecutionProcedure,
		rpc.AgentManagerServiceGetWorkflowExecutionResultProcedure,
		rpc.AgentManagerServiceCancelWorkflowExecutionProcedure:
	default:
		return nil, authn.ErrCapability
	}
	c, err := t.auth.LocalClientFor(t.human.WithContext(req.Context()), "agent-manager", req.URL.Path, "agent-manager:write", func(context.Context, string) (string, error) { return t.origin, nil })
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

func (c *ManagerClient) client(ctx context.Context, human *http.Request) (rpc.AgentManagerServiceClient, error) {
	if c == nil || human == nil {
		return nil, errors.New("a verified operator request is required")
	}
	principal, err := authn.RequireIndependentHuman(human.Context())
	if err != nil || !principal.IsVerified() || (!principal.ExpiresAt.IsZero() && !time.Now().Before(principal.ExpiresAt)) {
		return nil, errors.New("a verified operator is required to run a setup agent")
	}
	if principal.Source != identity.SourceScenarioAuthenticator && principal.Source != identity.SourcePersonalLocal {
		return nil, errors.New("a verified operator is required to run a setup agent")
	}
	callCtx, cancel := context.WithTimeout(human.Context(), 15*time.Second)
	defer cancel()
	local, err := c.auth.LocalClientFor(human.WithContext(callCtx), "agent-manager", rpc.AgentManagerServiceGetWorkflowRevisionProcedure, "agent-manager:write", c.resolveScenario)
	if err != nil {
		return nil, err
	}
	client := rpc.NewAgentManagerServiceClient(managerTransport{c.auth, human, local.BaseURL()}, local.BaseURL(), connect.WithReadMaxBytes(2<<20))
	_ = ctx
	return client, nil
}

// VerifyDeclaration pins the exact reviewed workflow and profile declarations.
func (c *ManagerClient) VerifyDeclaration(ctx context.Context, human *http.Request) (string, error) {
	client, err := c.client(ctx, human)
	if err != nil {
		return "", err
	}
	reqCtx, cancel := context.WithTimeout(human.Context(), 8*time.Second)
	defer cancel()
	response, err := client.GetWorkflowRevision(reqCtx, connect.NewRequest(&agent.GetWorkflowRevisionRequest{Owner: WorkflowOwner, Key: WorkflowKey}))
	if err != nil {
		return "", fmt.Errorf("verify setup workflow: %w", err)
	}
	rev := response.Msg.GetRevision()
	if !rev.GetActive() || rev.PromptStale || rev.Owner != WorkflowOwner || rev.Key != WorkflowKey ||
		rev.SourceHash != workflowSource || !digestPattern.MatchString(rev.Digest) {
		return "", errors.New("the capability-setup workflow declaration does not match its reviewed source")
	}
	for offset := int32(0); offset < 5000; {
		page, err := client.ListProfiles(reqCtx, connect.NewRequest(&agent.ListProfilesRequest{Limit: proto.Int32(128), Offset: &offset}))
		if err != nil {
			return "", fmt.Errorf("verify setup profile: %w", err)
		}
		for _, profile := range page.Msg.Profiles {
			if profile.GetProfileKey() != profileKey {
				continue
			}
			box := profile.GetSandboxConfig()
			if profile.GetName() != profileName || profile.OwnerScenario != WorkflowOwner || profile.LocalOverride ||
				profile.SourceHash != profileSource || profile.LastAppliedHash != profileSource ||
				profile.RoleRef != "code.smart" || profile.MaxTurns != defaultMaxTurns || profile.SkipPermissionPrompt ||
				profile.NetworkAccess != domain.NetworkAccess_NETWORK_ACCESS_LOCALHOST ||
				profile.ToolRestrictionPolicy != "enforced" || box.GetMode() != domain.SandboxMode_SANDBOX_MODE_PROTECTED ||
				box.GetNetworkMode() != domain.NetworkAccess_NETWORK_ACCESS_LOCALHOST || box.GetWritePolicy() == nil ||
				len(box.GetWritePolicy().Paths) != 1 || box.GetWritePolicy().Paths[0] != "packs" ||
				box.GetAutoApply() || box.GetApplyOnFailure() {
				return "", errors.New("the capability-setup profile does not match its reviewed source")
			}
			return rev.Digest, nil
		}
		if !page.Msg.HasMore || len(page.Msg.Profiles) == 0 {
			break
		}
		offset += int32(len(page.Msg.Profiles))
	}
	return "", errors.New("the capability-setup profile is not reconciled")
}

func boundExecution(execution *domain.WorkflowExecution, idempotencyKey, digest string, grant *domain.WorkflowEngagementGrant, grantDigest string) bool {
	if execution == nil {
		return false
	}
	id, err := uuid.Parse(execution.Id)
	if err != nil || id == uuid.Nil || id.String() != execution.Id {
		return false
	}
	return execution.Owner == WorkflowOwner && execution.WorkflowKey == WorkflowKey &&
		execution.DefinitionDigest == digest && execution.IdempotencyKey == idempotencyKey &&
		execution.ParentExecutionId == "" && execution.GrantDigest == grantDigest && proto.Equal(execution.EngagementGrant, grant)
}

// Start submits the reviewed execution and returns its id.
func (c *ManagerClient) Start(ctx context.Context, human *http.Request, input *structpb.Value, grant *domain.WorkflowEngagementGrant, grantDigest, idempotencyKey, digest string) (string, error) {
	client, err := c.client(ctx, human)
	if err != nil {
		return "", err
	}
	reqCtx, cancel := context.WithTimeout(human.Context(), 15*time.Second)
	defer cancel()
	started, err := client.StartWorkflowExecution(reqCtx, connect.NewRequest(&agent.StartWorkflowExecutionRequest{
		Owner: WorkflowOwner, WorkflowKey: WorkflowKey, DefinitionDigest: digest, Input: input,
		IdempotencyKey: idempotencyKey, EngagementGrant: grant, GrantDigest: grantDigest,
	}))
	if err != nil {
		return "", fmt.Errorf("start setup workflow: %w", err)
	}
	if !boundExecution(started.Msg.Execution, idempotencyKey, digest, grant, grantDigest) {
		return "", errors.New("Agent Manager returned an unexpected execution binding")
	}
	return started.Msg.Execution.Id, nil
}

// Execution reads the bound workflow execution.
func (c *ManagerClient) Execution(ctx context.Context, human *http.Request, executionID string) (*domain.WorkflowExecution, error) {
	client, err := c.client(ctx, human)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(human.Context(), 8*time.Second)
	defer cancel()
	response, err := client.GetWorkflowExecution(reqCtx, connect.NewRequest(&agent.GetWorkflowExecutionRequest{ExecutionId: executionID}))
	if err != nil {
		return nil, fmt.Errorf("read setup execution: %w", err)
	}
	execution := response.Msg.Execution
	if execution == nil || execution.Owner != WorkflowOwner || execution.WorkflowKey != WorkflowKey {
		return nil, errors.New("Agent Manager returned an unexpected execution")
	}
	return execution, nil
}

// Result reads the explicitly authorized terminal result.
func (c *ManagerClient) Result(ctx context.Context, human *http.Request, executionID string) (*structpb.Value, error) {
	client, err := c.client(ctx, human)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(human.Context(), 8*time.Second)
	defer cancel()
	response, err := client.GetWorkflowExecutionResult(reqCtx, connect.NewRequest(&agent.GetWorkflowExecutionResultRequest{ExecutionId: executionID, ExplicitlyAuthorized: true}))
	if err != nil {
		return nil, fmt.Errorf("read setup result: %w", err)
	}
	execution := response.Msg.Execution
	if execution == nil || execution.Owner != WorkflowOwner || execution.WorkflowKey != WorkflowKey {
		return nil, errors.New("Agent Manager returned an unexpected execution result")
	}
	return execution.Output, nil
}

// Cancel stops the bound execution.
func (c *ManagerClient) Cancel(ctx context.Context, human *http.Request, executionID, idempotencyKey string) error {
	client, err := c.client(ctx, human)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(human.Context(), 8*time.Second)
	defer cancel()
	_, err = client.CancelWorkflowExecution(reqCtx, connect.NewRequest(&agent.WorkflowExecutionOperationRequest{
		ExecutionId: executionID, IdempotencyKey: idempotencyKey, Reason: "Operator stopped the device setup run",
	}))
	if err != nil {
		return fmt.Errorf("cancel setup execution: %w", err)
	}
	return nil
}
