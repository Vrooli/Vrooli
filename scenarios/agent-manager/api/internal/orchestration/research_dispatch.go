// This file defines and validates the governed Research Desk dispatch request.
package orchestration

import (
	"context"
	"encoding/base64"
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

// ResearchDispatchRequest identifies an existing Desk admission. The runner
// must match the frozen packet on every reverse owner check.
type ResearchDispatchRequest struct {
	HandoffContract string `json:"handoff_contract,omitempty"`
	Runner          string `json:"manager_runner,omitempty"`
	CommissionID    string `json:"commission_id"`
	Revision        string `json:"packet_revision"`
}

func (r ResearchDispatchRequest) Validate() error {
	if r.HandoffContract != "" && r.HandoffContract != handoffContractID {
		return errors.New("unsupported research handoff contract")
	}
	if r.Runner != "" && r.Runner != "opencode" {
		return errors.New("unsupported managed runner")
	}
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
	AllowanceHours     int                                `json:"allowance_hours,omitempty"`
	ManagerRuntime     string                             `json:"manager_runtime"`
	Operation          string                             `json:"operation"`
	Target             string                             `json:"target"`
	Source             identity.AuthSource                `json:"source"`
	ActorKind          identity.ActorKind                 `json:"actor_kind"`
	ActorID            string                             `json:"actor_id"`
	OwnerSubject       string                             `json:"owner_subject"`
	ApprovalPolicy     string                             `json:"approval_policy,omitempty"`
	GrantID            string                             `json:"grant_id,omitempty"`
	CheckedAt          time.Time                          `json:"checked_at"`
	ExpiresAt          time.Time                          `json:"expires_at"`
	Stance             string                             `json:"stance"`
	Kernel             string                             `json:"kernel"`
	AdmissionContracts []ResearchDispatchContractSnapshot `json:"admission_contracts"`
}

// ResearchDispatchContractSnapshot is the callback wire shape. Base64 keeps
// every source byte, including whitespace, intact through JSON transport.
type ResearchDispatchContractSnapshot struct {
	ContractID         string `json:"contract_id"`
	JSONSnapshotBase64 string `json:"json_snapshot_base64"`
	SHA256             string `json:"sha256"`
}

func (approval ResearchDispatchApproval) admissionContractSnapshots() ([]domain.AdmissionContractSnapshot, error) {
	if len(approval.AdmissionContracts) > maxResearchContracts {
		return nil, fmt.Errorf("at most %d admission contracts are allowed", maxResearchContracts)
	}
	contracts := make([]domain.AdmissionContractSnapshot, 0, len(approval.AdmissionContracts))
	for _, contract := range approval.AdmissionContracts {
		if len(contract.JSONSnapshotBase64) > base64.StdEncoding.EncodedLen(maxAdmissionContractBytes) {
			return nil, fmt.Errorf("admission contract %q exceeds the encoded size bound", contract.ContractID)
		}
		raw, err := base64.StdEncoding.DecodeString(contract.JSONSnapshotBase64)
		if err != nil || base64.StdEncoding.EncodeToString(raw) != contract.JSONSnapshotBase64 {
			return nil, fmt.Errorf("admission contract %q snapshot is not canonical base64", contract.ContractID)
		}
		contracts = append(contracts, domain.AdmissionContractSnapshot{ContractID: contract.ContractID, JSONSnapshot: raw, SHA256: contract.SHA256})
	}
	return contracts, nil
}

// ResearchDispatchApprover must obtain the response from the authenticated
// Research Desk owner. The Desk owns current authorization and packet bytes.
type ResearchDispatchApprover interface {
	CheckResearchDispatch(context.Context, ResearchDispatchRequest) (ResearchDispatchApproval, error)
}

// ResearchDispatchConfig is trusted Agent Manager configuration, not request
// data. ProfileKey is the source-stable identity of the reviewed manager profile.
type ResearchDispatchConfig struct {
	HandoffContract string
	ResearchHome    string
	ProjectRoot     string
	ProfileKey      string
	Runner          string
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
	if approver == nil || !filepath.IsAbs(cfg.ResearchHome) || !filepath.IsAbs(cfg.ProjectRoot) || strings.TrimSpace(cfg.ProfileKey) == "" {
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
		// The authenticated Desk callback attests exactly one admission basis.
		delegated := approval.ApprovalPolicy == "owner-delegation/v1" && approval.GrantID == ""
		deskOwned := approval.ApprovalPolicy == "desk-window/v1" && approval.GrantID == "" && approval.OwnerSubject == target
		granted := approval.ApprovalPolicy == "" && grantErr == nil && grant != uuid.Nil
		if approval.Source != identity.SourceAgentProvenance || actorErr != nil || (!delegated && !granted && !deskOwned) ||
			actor == uuid.Nil || strings.TrimSpace(approval.OwnerSubject) == "" {
			return empty, errors.New("delegated research dispatch requires an approving owner, live actor and valid approval basis")
		}
	case identity.ActorHuman:
		if approval.Source == "" || approval.Source == identity.SourceUnknown || approval.Source == identity.SourceUIFailOpen ||
			approval.Source == identity.SourceAgentProvenance || approval.ActorID == "" || approval.OwnerSubject != approval.ActorID || approval.ApprovalPolicy != "" || approval.GrantID != "" {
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
		return empty, errors.New("approved research launch inputs must retain the exact charter in a one-line goal")
	}
	contracts, err := approval.admissionContractSnapshots()
	if err != nil {
		return empty, err
	}
	if len(contracts) == 0 {
		return empty, errors.New("approved managed research dispatch must declare at least one child admission contract")
	}
	if err := validateContractEnvelope(contracts, maxResearchContracts); err != nil {
		return empty, fmt.Errorf("approved admission contracts are invalid: %w", err)
	}
	handoff, err := researchHandoffPlan(contracts, request.CommissionID)
	if err != nil {
		return empty, err
	}
	if request.HandoffContract != "" && handoff == nil {
		return empty, errors.New("required research handoff contract missing from approved plan")
	}
	mode, preferred := domain.ExecutionModeInteractive, domain.RunnerTypeCodex
	prompt := stance + "\n\nBegin the manager unit defined by the charter and installed completion goal."
	if request.Runner == "opencode" {
		if approval.AllowanceHours < 1 || approval.AllowanceHours > 72 {
			return empty, errors.New("OpenCode dispatch needs a Desk allowance of 1 to 72 hours")
		}
		mode, preferred = domain.ExecutionModeCodecPipe, domain.RunnerTypeOpenCode
		prompt = stance + "\n\nThe engine has supplied the completion contract below. Begin now without waiting for another message or a native /goal. Use the retained review schedule and continue across turns."
	}
	return ResearchDispatchPlan{
		Approval: approval,
		Task: domain.Task{
			Title:       "Manage research commission " + request.CommissionID,
			ProjectRoot: cfg.ProjectRoot,
		},
		Run: CreateRunRequest{
			PreferredRunner:    string(preferred),
			ExecutionMode:      mode,
			CharterPath:        charter,
			Until:              kernel,
			Prompt:             prompt,
			IdempotencyKey:     "research-desk/commission/" + request.CommissionID,
			AdmissionContracts: contracts,
		},
	}, nil
}
