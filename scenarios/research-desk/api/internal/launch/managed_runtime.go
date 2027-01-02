package launch

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scopecatalog"

	"research-desk/internal/home"
	"research-desk/internal/wire"
)

const agentManagerRuntime = "agent-manager"

// ManagedRequest identifies a launch already admitted by the Research Desk.
type ManagedRequest struct {
	HandoffContract string `json:"handoff_contract,omitempty"`
	Runner          string `json:"manager_runner,omitempty"`
	CommissionID    string `json:"commission_id"`
	Revision        string `json:"packet_revision"`
}

// ManagedApproval is produced only by the fresh reverse owner check.
type ManagedApproval struct {
	ManagedRequest
	AdmissionContracts []admissionContractWireSnapshot `json:"admission_contracts"`
	AllowanceHours     int                             `json:"allowance_hours,omitempty"`
	ManagerRuntime     string                          `json:"manager_runtime"`
	Source             string                          `json:"source"`
	Operation          string                          `json:"operation"`
	Target             string                          `json:"target"`
	ActorKind          string                          `json:"actor_kind"`
	ActorID            string                          `json:"actor_id"`
	OwnerSubject       string                          `json:"owner_subject"`
	ApprovalPolicy     string                          `json:"approval_policy,omitempty"`
	GrantID            string                          `json:"grant_id,omitempty"`
	CheckedAt          time.Time                       `json:"checked_at"`
	ExpiresAt          time.Time                       `json:"expires_at"`
	Stance             string                          `json:"stance"`
	Kernel             string                          `json:"kernel"`
}

type admissionContractWireSnapshot struct {
	ContractID         string `json:"contract_id"`
	JSONSnapshotBase64 string `json:"json_snapshot_base64"`
	SHA256             string `json:"sha256"`
}

func admissionContractWire(contracts []AdmissionContractSnapshot) []admissionContractWireSnapshot {
	wire := make([]admissionContractWireSnapshot, 0, len(contracts))
	for _, contract := range contracts {
		wire = append(wire, admissionContractWireSnapshot{
			ContractID: contract.ContractID, JSONSnapshotBase64: base64.StdEncoding.EncodeToString(contract.JSONSnapshot), SHA256: contract.SHA256,
		})
	}
	return wire
}

// ManagedReceipt is the verified native or engine goal binding returned
// by Agent Manager. A task reservation alone is not a launch receipt.
type ManagedReceipt struct {
	ManagedRequest
	RunID          string    `json:"run_id"`
	SessionID      string    `json:"session_id"`
	ThreadID       string    `json:"thread_id"`
	GoalDelivery   string    `json:"goal_delivery,omitempty"`
	GoalVerifiedAt time.Time `json:"goal_verified_at"`
	AcceptedAt     time.Time `json:"accepted_at"`
}

type ManagedLauncher interface {
	ReadyFor(context.Context, string, string) error
	Run(context.Context, ManagedRequest, func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error)
}

func isManagedPeer(ctx context.Context, now time.Time) bool {
	p, ok := identity.PrincipalFromContext(ctx)
	return ok && p.IsVerified() && p.Kind == identity.ActorService && p.Source == identity.SourceScenarioAuthenticator &&
		p.Subject == "agent-manager-research-desk" && p.Audience == "scenario-authenticator:research-desk" &&
		p.ExpiresAt.After(now) && scopecatalog.MatchCapability(p.Scopes, "research-desk:read")
}

func (s *Service) runManaged(ctx context.Context, record *home.LaunchRecord, inputs launchInputs, recovery *home.EffectAuthority) error {
	ctx, cancel := context.WithTimeout(ctx, controlTime)
	defer cancel()
	if inputs.packet == nil {
		return fmt.Errorf("%w: missing managed packet", home.ErrRefused)
	}
	_, spec := readSpec(inputs.packet.Spec)
	if spec.ManagerRunner != "" && spec.ManagerRunner != "opencode" {
		return fmt.Errorf("%w: unsupported manager runner", home.ErrRefused)
	}
	hours := 0
	if spec.ManagerRunner == "opencode" {
		hours = spec.AllowanceHours
		if hours < 1 || hours > 72 {
			return fmt.Errorf("%w: invalid OpenCode allowance", home.ErrRefused)
		}
	}
	request := ManagedRequest{HandoffContract: spec.HandoffContract, Runner: spec.ManagerRunner, CommissionID: record.CommissionID, Revision: inputs.revision}
	if len(inputs.contracts) == 0 {
		return fmt.Errorf("%w: managed launch has no frozen result contracts", home.ErrRefused)
	}
	var mu sync.Mutex
	var fresh *home.EffectAuthority
	check := func(peer context.Context, asked ManagedRequest) (ManagedApproval, error) {
		mu.Lock()
		defer mu.Unlock()
		if !isManagedPeer(peer, s.Clock.Now()) || asked != request || ctx.Err() != nil {
			return ManagedApproval{}, fmt.Errorf("%w: managed launch callback has no matching active request", home.ErrRefused)
		}
		if err := inputs.verify(); err != nil {
			fresh = nil
			return ManagedApproval{}, err
		}
		effect, owner, expires, err := wire.AdmitManagedResearchLaunch(ctx, request.CommissionID, s.Clock.Now)
		if err != nil {
			fresh = nil
			return ManagedApproval{}, err
		}
		if !slices.Contains(record.ManagedChecks, *effect) {
			record.ManagedChecks = append(record.ManagedChecks, *effect)
			if _, err := s.Writer.WriteLaunch(record.CommissionID, record); err != nil {
				fresh = nil
				return ManagedApproval{}, err
			}
		}
		fresh = effect
		return ManagedApproval{
			ManagedRequest: request, AllowanceHours: hours, AdmissionContracts: admissionContractWire(inputs.contracts),
			ManagerRuntime: agentManagerRuntime, Source: effect.Source, Operation: effect.Operation, Target: effect.Target,
			ActorKind: effect.ActorKind, ActorID: effect.ActorID, OwnerSubject: owner, GrantID: effect.GrantID, ApprovalPolicy: effect.ApprovalPolicy,
			CheckedAt: effect.CheckedAt, ExpiresAt: expires, Stance: inputs.messages.Stance, Kernel: inputs.messages.Kernel,
		}, nil
	}
	receipt, err := s.ManagedLauncher.Run(ctx, request, check)
	cancel()
	mu.Lock()
	defer mu.Unlock()
	if err != nil {
		return err
	}
	var approved *home.EffectAuthority
	for _, check := range record.ManagedChecks {
		if fresh != nil && matchingManagedAuthority(check, *fresh) && check.CheckedAt.Equal(receipt.AcceptedAt) {
			approved = &check
			break
		}
	}
	if approved == nil || receipt.ManagedRequest != request || receipt.RunID == "" || receipt.SessionID == "" ||
		(receipt.GoalDelivery == "prompt_carried") != (request.Runner == "opencode") || (receipt.ThreadID == "") != (request.Runner == "opencode") || receipt.GoalVerifiedAt.Before(approved.CheckedAt) ||
		receipt.GoalVerifiedAt.After(s.Clock.Now()) {
		return fmt.Errorf("%w: Agent Manager did not verify the exact managed goal", home.ErrUnavailable)
	}
	record.Authority = approved
	record.Failed = nil
	record.ManagedRunID, record.ManagerRunner = receipt.RunID, request.Runner
	if request.Runner == "opencode" {
		record.ManagedSessionID, record.GoalDelivery = receipt.SessionID, receipt.GoalDelivery
	} else {
		record.WebConsoleSessionID, record.ThreadID = receipt.SessionID, receipt.ThreadID
	}
	// The original Desk check marks handoff to the managed dispatcher, including after a lost reply.
	record.Steps = append(record.Steps, home.LaunchStep{Step: StepGoalSent, At: receipt.AcceptedAt}, home.LaunchStep{Step: StepGoalVerified, At: receipt.GoalVerifiedAt})
	if recovery != nil {
		record.Controls = append(record.Controls, home.ControlEntry{Action: ActRetryGoal, At: s.Clock.Now().UTC(),
			Outcome: "verified the existing or newly admitted managed goal through Agent Manager", Authority: recovery})
	}
	_, err = s.Writer.WriteLaunch(record.CommissionID, record)
	return err
}

func matchingManagedAuthority(before, fresh home.EffectAuthority) bool {
	before.CheckedAt = fresh.CheckedAt
	return before == fresh
}

func (s *Service) retryManagedGoal(ctx context.Context, snap *home.Snapshot, c *home.Commission, record *home.LaunchRecord) (ControlResult, error) {
	out := ControlResult{Record: record}
	if record.Failed == nil || record.Failed.Step != StepGoalVerified || record.InputRevision == "" || hasLaunchStep(record.Steps, StepGoalVerified) {
		return out, fmt.Errorf("%w: no unresolved revision-bound managed launch to retry", home.ErrRefused)
	}
	if err := verifySupersessions(snap, record); err != nil {
		return out, err
	}
	if s.ManagedLauncher == nil {
		return out, fmt.Errorf("%w: Agent Manager dispatch is unavailable", home.ErrUnavailable)
	}
	authority, err := wire.AdmitResearchEffect(ctx, ControlOperation(ActRetryGoal), c.ID, s.Clock.Now)
	if err != nil {
		return out, err
	}
	if _, _, _, err := wire.AdmitManagedResearchLaunch(ctx, c.ID, s.Clock.Now); err != nil {
		return out, err
	}
	inputs, err := readLaunchInputs(c.Dir)
	if err != nil {
		return out, err
	}
	if inputs.revision != record.InputRevision || !inputs.matchesPacket(c.Packet) {
		return out, fmt.Errorf("%w: the managed launch packet revision changed", home.ErrRefused)
	}
	if _, err := s.verifyManagedPilot(ctx, c.ID, c.Dir, agentManagerRuntime); err != nil {
		return out, err
	}
	if err := s.runManaged(ctx, record, inputs, authority); err != nil {
		s.fail(c.ID, record, StepGoalVerified, err, "research.launch", c.ID)
		return out, err
	}
	out.Message = "Agent Manager verified the managed goal for the retained launch"
	return out, nil
}

func verifySupersessions(snap *home.Snapshot, record *home.LaunchRecord) error {
	// A restart during supersession also looks like interrupted verification.
	// Each predecessor must have committed its own replacement before dispatch.
	for _, id := range record.Supersedes {
		prior := snap.Commission(id)
		if prior == nil || prior.Launch == nil || prior.Launch.Discarded == nil || prior.Launch.SupersededBy != record.CommissionID {
			return fmt.Errorf("%w: %s has no confirmed replacement by %s", home.ErrRefused, id, record.CommissionID)
		}
	}
	return nil
}
