// This file executes reserved Research Desk dispatch effects and records receipts.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/webconsole"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/interactive"
	"agent-manager/internal/repository"

	"github.com/google/uuid"
)

const (
	researchDispatchCallerKind = "research-desk-commission"
	researchDispatchScope      = "agent-manager:orchestrate"
)

type researchDispatchStartKey struct{}

// ResearchDispatchGoalReceipt is evidence from the owned run and its goal
// receiver. It describes no successful launch until the exact goal is observed.
type ResearchDispatchGoalReceipt struct {
	ResearchDispatchRequest
	RunID          uuid.UUID `json:"run_id"`
	SessionID      string    `json:"session_id"`
	ThreadID       string    `json:"thread_id"`
	GoalDelivery   string    `json:"goal_delivery,omitempty"`
	GoalVerifiedAt time.Time `json:"goal_verified_at"`
	AcceptedAt     time.Time `json:"accepted_at"`
}

// ResearchDispatchEffectReady checks the installed owner profile and required
// native and persistence seams. A newly admitted launch still has its own
// current authorization, provider policy and health gates.
func (o *Orchestrator) ResearchDispatchEffectReady(ctx context.Context, cfg ResearchDispatchConfig) error {
	if o == nil || o.profiles == nil || o.tasks == nil || o.runs == nil || o.events == nil ||
		o.dispatcher == nil || o.runners == nil || len(o.identitySecret) == 0 {
		return errors.New("managed research runtime is unavailable")
	}
	if _, ok := o.idempotency.(repository.ResearchDispatchReservationRepository); !ok {
		return errors.New("managed research dispatch reservation storage is unavailable")
	}
	profile, err := o.profiles.GetByKey(ctx, cfg.ProfileKey)
	if err != nil || profile == nil || profile.ID == uuid.Nil || profile.OwnerScenario != "research-desk" ||
		!slices.Contains(profile.IdentityScopeCeiling(), researchDispatchScope) {
		return errors.New("managed research requires a fixed Research Desk orchestration profile")
	}
	if cfg.Runner == "opencode" {
		if !GoalLoopEnabled(o.runLevers()) {
			return errors.New("managed OpenCode requires the engine goal loop")
		}
		if _, err := o.runners.Get(domain.RunnerTypeOpenCode); err != nil {
			return err
		}
		config, _, err := o.resolveRunConfig(ctx, CreateRunRequest{AgentProfileID: &profile.ID, PreferredRunner: cfg.Runner, ExecutionMode: domain.ExecutionModeCodecPipe})
		if err != nil {
			return err
		}
		if config == nil || config.RunnerType != domain.RunnerTypeOpenCode {
			return errors.New("managed research profile has no eligible OpenCode configuration")
		}
		return nil
	}
	if cfg.Runner != "" || o.interactiveSessions == nil {
		return errors.New("native research runtime unavailable")
	}
	selected, err := o.runners.Get(domain.RunnerTypeCodex)
	if err != nil {
		return err
	}
	native, ok := selected.(runner.NativeCodexLaunchInfo)
	if !ok {
		return errors.New("managed research requires a native Codex launch adapter")
	}
	request := CreateRunRequest{
		AgentProfileID: &profile.ID, PreferredRunner: string(domain.RunnerTypeCodex), ExecutionMode: domain.ExecutionModeInteractive,
	}
	config, _, err := o.resolveRunConfig(ctx, request)
	if err != nil || config == nil || config.RunnerType != domain.RunnerTypeCodex {
		return errors.New("managed research profile has no eligible Codex execution configuration")
	}
	config.SandboxConfig, err = o.resolveSandboxConfig(request, profile)
	if err != nil {
		return err
	}
	_, err = native.NativeCodexSettings(config)
	if err != nil {
		return fmt.Errorf("resolve managed research Codex configuration: %w", err)
	}
	if _, ok := o.interactiveSessions.(webconsole.NativeGoalController); !ok {
		return errors.New("managed Codex goal controller is unavailable")
	}
	if _, ok := o.interactiveSessions.(webconsole.NativeBoundPromptSender); !ok {
		return errors.New("managed Codex prompt delivery is unavailable")
	}
	if _, ok := o.interactiveSessions.(webconsole.NativeAgentProbe); !ok {
		return errors.New("managed Codex native readback is unavailable")
	}
	if _, err := o.interactiveSessions.ListSessions(ctx); err != nil {
		return fmt.Errorf("read Web Console runtime: %w", err)
	}
	return nil
}

// DispatchResearchCommission is a private lifecycle operation for the exact
// authenticated Desk request and its owner callback. No wire field can carry an
// approval, task, profile or scope. The generic CreateRun route stays separate.
func (o *Orchestrator) DispatchResearchCommission(ctx context.Context, cfg ResearchDispatchConfig, request ResearchDispatchRequest, approver ResearchDispatchApprover) (ResearchDispatchGoalReceipt, error) {
	var empty ResearchDispatchGoalReceipt
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if err := AuthorizeResearchDispatchCaller(ctx, o.now()); err != nil {
		return empty, err
	}
	if cfg.Runner != request.Runner {
		return empty, errors.New("research runner differs from approved route")
	}
	if err := o.ResearchDispatchEffectReady(ctx, cfg); err != nil {
		return empty, err
	}
	plan, err := o.ReserveResearchDispatch(ctx, cfg, request, approver)
	if err != nil {
		return empty, err
	}
	expected := plan.Task
	expected.ScopePath = "."
	expected.CreatedBy = researchDispatchCallerKind
	if err := o.ensureResearchDispatchTask(ctx, expected); err != nil {
		return empty, err
	}
	create := plan.Run
	create.researchDispatchTask = &expected
	create.caller = researchDispatchRunCaller(plan.Approval)
	create.OwnerSubject = plan.Approval.OwnerSubject
	create.OwnerScopes = []string{researchDispatchScope}
	create.OwnerExpiresAt = &plan.Approval.ExpiresAt
	// The callback is usable only during this authenticated request. While the
	// common dispatcher queues, Desk consent may expire or be revoked.
	create.researchDispatchStart = func(startCtx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		checkCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(startCtx, cancel)
		defer stop()
		current, err := o.ReserveResearchDispatch(checkCtx, cfg, request, approver)
		if err != nil {
			return err
		}
		if current.Task.ID != plan.Task.ID || !current.AcceptedAt.Equal(plan.AcceptedAt) ||
			!plan.Approval.ExpiresAt.After(o.now()) ||
			(plan.Run.researchDeadline != nil && !plan.Run.researchDeadline.After(o.now())) {
			return errors.New("managed research dispatch admission changed before launch")
		}
		return nil
	}
	run, err := o.createRun(ctx, create, nil)
	if err != nil {
		return empty, err
	}
	return o.awaitResearchDispatchGoal(ctx, plan, run.ID)
}

func researchDispatchRunCaller(approval ResearchDispatchApproval) *domain.CreateRunCaller {
	actor, _ := uuid.Parse(approval.ActorID)
	return &domain.CreateRunCaller{Kind: researchDispatchCallerKind, Subject: approval.OwnerSubject, RunID: actor, GrantID: approval.GrantID}
}

func (o *Orchestrator) ensureResearchDispatchTask(ctx context.Context, expected domain.Task) error {
	current, err := o.tasks.Get(ctx, expected.ID)
	if err != nil {
		return err
	}
	if current == nil {
		if _, createErr := o.CreateTask(ctx, &expected); createErr == nil {
			return nil
		}
		current, err = o.tasks.Get(ctx, expected.ID)
		if err != nil {
			return err
		}
	}
	if !sameResearchDispatchTask(current, &expected) {
		return errors.New("reserved research dispatch task has no matching owner inputs")
	}
	return nil
}

func sameResearchDispatchTask(current, expected *domain.Task) bool {
	return current != nil && current.ID == expected.ID && current.CreatedBy == expected.CreatedBy &&
		current.Title == expected.Title && current.ProjectRoot == expected.ProjectRoot && current.ScopePath == expected.ScopePath &&
		current.Description == "" && len(current.ContextAttachments) == 0 && len(current.PhasePromptIDs) == 0
}

func (o *Orchestrator) awaitResearchDispatchGoal(ctx context.Context, plan ResearchDispatchPlan, runID uuid.UUID) (ResearchDispatchGoalReceipt, error) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		receipt, err := o.readResearchDispatchGoal(ctx, plan, runID)
		if err != nil {
			return ResearchDispatchGoalReceipt{}, err
		}
		if receipt != nil {
			return *receipt, nil
		}
		select {
		case <-ctx.Done():
			return ResearchDispatchGoalReceipt{}, ctx.Err()
		case <-tick.C:
		}
	}
}

func (o *Orchestrator) readResearchDispatchGoal(ctx context.Context, plan ResearchDispatchPlan, runID uuid.UUID) (*ResearchDispatchGoalReceipt, error) {
	run, err := o.runs.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run == nil || run.ID != runID || run.TaskID != plan.Task.ID || run.IdempotencyKey != plan.Run.IdempotencyKey ||
		run.AgentProfileID == nil || plan.Run.AgentProfileID == nil || *run.AgentProfileID != *plan.Run.AgentProfileID ||
		run.OwnerSubject != plan.Approval.OwnerSubject || run.ExecutionMode.Normalized() != plan.Run.ExecutionMode ||
		run.CharterPath != plan.Run.CharterPath || run.ResolvedConfig == nil || string(run.ResolvedConfig.RunnerType) != plan.Run.PreferredRunner ||
		run.ResolvedConfig.Until != plan.Run.Until || run.ResolvedConfig.Admission == nil ||
		run.ResolvedConfig.Admission.CreateCaller == nil || *run.ResolvedConfig.Admission.CreateCaller != *researchDispatchRunCaller(plan.Approval) {
		return nil, errors.New("managed research run does not retain this dispatch admission")
	}
	engine := plan.Approval.Runner == "opencode"
	// A codec process can finish between two polls, even between engine
	// turns. Recover its original activation event, never infer a verdict.
	completedTurn := engine && run.Status == domain.RunStatusComplete
	if run.Status.IsTerminal() && !completedTurn {
		return nil, fmt.Errorf("managed research run %s ended before verified live goal readback", run.ID)
	}
	if engine {
		deadline := researchDeadline(run)
		if deadline == nil || plan.Run.researchDeadline == nil || !deadline.Equal(*plan.Run.researchDeadline) {
			return nil, errors.New("managed research run lost its original allowance")
		}
		if completedTurn && run.SessionID == "" {
			return nil, errors.New("completed engine turn has no verified session")
		}
		// The codec session ID comes from runner output. A queued run or generated run ID alone is insufficient.
		if !goalLoopApplies(run, GoalLoopEnabled(o.runLevers())) {
			return nil, errors.New("managed engine goal unavailable")
		}
		if (!completedTurn && run.Status != domain.RunStatusRunning) || run.SessionID == "" {
			return nil, nil
		}
	} else if run.GoalDelivery != interactive.GoalDeliveryNativeVerified || run.SessionID == "" || run.WebConsoleSessionID == "" {
		return nil, nil
	}
	events, err := o.GetRunEvents(ctx, run.ID, event.GetOptions{EventTypes: []domain.RunEventType{domain.EventTypeGoalStatusChanged}, Limit: 100})
	if err != nil {
		return nil, err
	}
	for _, observed := range events {
		marker, ok := observed.Data.(*domain.GoalStatusChangedEventData)
		if !ok || observed.RunID != run.ID || observed.Timestamp.Before(plan.AcceptedAt) ||
			marker.Objective != plan.Run.Until || marker.Status != "active" {
			continue
		}
		if engine {
			if marker.LastReason != "engine session "+run.SessionID {
				continue
			}
			return &ResearchDispatchGoalReceipt{ResearchDispatchRequest: plan.Approval.ResearchDispatchRequest,
				GoalDelivery: interactive.GoalDeliveryPromptCarried, RunID: run.ID, SessionID: run.SessionID, AcceptedAt: plan.AcceptedAt, GoalVerifiedAt: observed.Timestamp.UTC()}, nil
		}
		if _, err := o.verifyInteractiveSessionOwner(ctx, run); err != nil {
			return nil, err
		}
		return &ResearchDispatchGoalReceipt{ResearchDispatchRequest: plan.Approval.ResearchDispatchRequest,
			RunID: run.ID, SessionID: run.WebConsoleSessionID, ThreadID: run.SessionID,
			GoalVerifiedAt: observed.Timestamp.UTC(), AcceptedAt: plan.AcceptedAt}, nil
	}
	return nil, nil
}
