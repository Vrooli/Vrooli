package orchestration

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scopecatalog"
)

const (
	researchDispatchSubject  = "research-desk-agent-manager"
	researchDispatchAudience = "scenario-authenticator:agent-manager"
	researchApprovalMaxAge   = time.Minute
)

var researchCommissionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// ResearchDispatchRequest identifies an existing Desk admission. Neither the
// initiating caller nor the callback request chooses execution settings.
type ResearchDispatchRequest struct {
	CommissionID string `json:"commission_id"`
	Revision     string `json:"packet_revision"`
}

func (r ResearchDispatchRequest) Validate() error {
	decoded, err := hex.DecodeString(r.Revision)
	if !researchCommissionID.MatchString(r.CommissionID) || err != nil || len(decoded) != 32 || strings.ToLower(r.Revision) != r.Revision {
		return errors.New("managed research dispatch requires a commission ID and canonical packet revision")
	}
	return nil
}

// AuthorizeResearchDispatchCaller admits only the named Research Desk service.
// A generic run grant or a local human cannot substitute for this peer.
func AuthorizeResearchDispatchCaller(ctx context.Context, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsVerified() || principal.Kind != identity.ActorService ||
		principal.Source != identity.SourceScenarioAuthenticator || principal.Subject != researchDispatchSubject ||
		principal.Audience != researchDispatchAudience || !principal.ExpiresAt.After(now) ||
		!scopecatalog.MatchCapability(principal.Scopes, "agent-manager:write") {
		return errors.New("managed research dispatch requires the verified Research Desk service")
	}
	return nil
}

// ResearchDispatchApproval is returned only by the authenticated Desk owner
// callback after a fresh authority and input-revision check. It is not an
// admissible inbound request body or a replay of a saved launch receipt.
type ResearchDispatchApproval struct {
	ResearchDispatchRequest
	ManagerRuntime string              `json:"manager_runtime"`
	Operation      string              `json:"operation"`
	Target         string              `json:"target"`
	Source         identity.AuthSource `json:"source"`
	ActorKind      identity.ActorKind  `json:"actor_kind"`
	ActorID        string              `json:"actor_id"`
	OwnerSubject   string              `json:"owner_subject"`
	GrantID        string              `json:"grant_id,omitempty"`
	CheckedAt      time.Time           `json:"checked_at"`
	ExpiresAt      time.Time           `json:"expires_at"`
	Stance         string              `json:"stance"`
	Kernel         string              `json:"kernel"`
}

// ResearchDispatchApprover must obtain the response from the authenticated
// Research Desk owner. The Desk owns current authorization and packet bytes.
type ResearchDispatchApprover interface {
	CheckResearchDispatch(context.Context, ResearchDispatchRequest) (ResearchDispatchApproval, error)
}

// ResearchDispatchConfig is trusted Agent Manager configuration, not request
// data. ProfileID must identify the reviewed research-manager Codex profile.
type ResearchDispatchConfig struct {
	ResearchHome string
	ProjectRoot  string
	ProfileID    uuid.UUID
}

// ResearchDispatchPlan covers only task and run construction. Consuming it
// still requires a durable dispatch reservation and the private run-admission
// path. General CreateRun never accepts the owner projection from this plan.
type ResearchDispatchPlan struct {
	Approval ResearchDispatchApproval
	// AcceptedAt is set by durable reservation. On retry, Approval is the
	// current live authorization and AcceptedAt is the original Desk check.
	AcceptedAt time.Time
	Task       domain.Task
	Run        CreateRunRequest
}

func (cfg ResearchDispatchConfig) Prepare(ctx context.Context, request ResearchDispatchRequest, approver ResearchDispatchApprover, now func() time.Time) (ResearchDispatchPlan, error) {
	var empty ResearchDispatchPlan
	if now == nil {
		return empty, errors.New("managed research dispatch clock is unavailable")
	}
	if err := AuthorizeResearchDispatchCaller(ctx, now()); err != nil {
		return empty, err
	}
	if err := request.Validate(); err != nil {
		return empty, err
	}
	if approver == nil || !filepath.IsAbs(cfg.ResearchHome) || !filepath.IsAbs(cfg.ProjectRoot) || cfg.ProfileID == uuid.Nil {
		return empty, errors.New("managed research dispatch owner callback and fixed profile are required")
	}

	approval, err := approver.CheckResearchDispatch(ctx, request)
	if err != nil {
		return empty, fmt.Errorf("verify current Research Desk dispatch approval: %w", err)
	}
	target := "research-desk:commission/" + request.CommissionID
	checked := now().UTC()
	if err := AuthorizeResearchDispatchCaller(ctx, checked); err != nil {
		return empty, err
	}
	if approval.ResearchDispatchRequest != request || approval.ManagerRuntime != "agent-manager" ||
		approval.Operation != "research.launch" || approval.Target != target ||
		approval.CheckedAt.After(checked) || checked.Sub(approval.CheckedAt) > researchApprovalMaxAge || !approval.ExpiresAt.After(checked) {
		return empty, errors.New("managed research dispatch approval is expired or bound to another operation, commission or revision")
	}
	switch approval.ActorKind {
	case identity.ActorAgent:
		actor, actorErr := uuid.Parse(approval.ActorID)
		grant, grantErr := uuid.Parse(approval.GrantID)
		if approval.Source != identity.SourceAgentProvenance || actorErr != nil || grantErr != nil ||
			actor == uuid.Nil || grant == uuid.Nil || strings.TrimSpace(approval.OwnerSubject) == "" {
			return empty, errors.New("delegated research dispatch requires an approving owner, live actor and grant")
		}
	case identity.ActorHuman:
		if approval.Source == "" || approval.Source == identity.SourceUnknown || approval.Source == identity.SourceUIFailOpen ||
			approval.Source == identity.SourceAgentProvenance || approval.ActorID == "" || approval.OwnerSubject != approval.ActorID || approval.GrantID != "" {
			return empty, errors.New("human research dispatch requires the same verified actor and owner")
		}
	default:
		return empty, errors.New("managed research dispatch requires an attributable Research Desk approval")
	}

	charter := filepath.Join(cfg.ResearchHome, "cohorts", request.CommissionID, "README.md")
	stance := strings.TrimSpace(approval.Stance)
	kernel := strings.TrimSpace(approval.Kernel)
	if stance == "" || len(stance) > 4<<20 || kernel == "" || strings.ContainsAny(kernel, "\r\n") ||
		utf8.RuneCountInString(kernel) > runner.NativeGoalVerbatimLimit(domain.RunnerTypeCodex) ||
		!strings.Contains(kernel, charter+":") {
		return empty, errors.New("approved research launch inputs must retain the exact charter in a one-line Codex goal")
	}
	return ResearchDispatchPlan{
		Approval: approval,
		Task: domain.Task{
			Title:       "Manage research commission " + request.CommissionID,
			ProjectRoot: cfg.ProjectRoot,
		},
		Run: CreateRunRequest{
			AgentProfileID:  &cfg.ProfileID,
			PreferredRunner: string(domain.RunnerTypeCodex),
			ExecutionMode:   domain.ExecutionModeInteractive,
			CharterPath:     charter,
			Until:           kernel,
			Prompt:          stance + "\n\nBegin the manager unit defined by the charter and installed completion goal.",
			IdempotencyKey:  "research-desk/commission/" + request.CommissionID,
		},
	}, nil
}
