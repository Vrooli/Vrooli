package setup

import (
	"context"
	"errors"
	"fmt"
	"strings"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
)

// Installed is what Vrooli wrote down about putting itself on this computer.
type Installed struct {
	Programs, Files, Folders, Services int
	// Packages were put on by Vrooli and go with it. Kept were here before, or
	// nobody wrote down who put them on.
	Packages, Kept []string
	// DataFolder is where the person's own things are.
	DataFolder string
}

// HostChange is one change to the computer itself.
type HostChange struct {
	Name, Description string
	// Known is false when it could not be checked whether the change was made.
	Known bool
}

// LeavingItem is one line of a leaving plan. Bytes is set only when known.
type LeavingItem struct {
	Label, Detail string
	Bytes         uint64
	HasBytes      bool
}

// LeavingState is what can be said before a plan is frozen.
type LeavingState struct {
	DesktopOnly     bool
	Blocked         string
	Hostname, Scope string
	// Goes names managed runtime paths when the platform is installed as a
	// separately owned managed runtime rather than a full installation record.
	Goes             []LeavingItem
	Retained         []LeavingItem
	Unsupported      []LeavingItem
	Recovery         []LeavingItem
	Reinstall        []LeavingItem
	ReclaimableBytes uint64
	RetainedBytes    uint64
	// Resume names a frozen plan that stopped before every entry was observed
	// gone, so the same plan can be verified and retried.
	Resume *LeavingResume
}

// LeavingPlan is one frozen removal plan and its guarded terminal lines.
type LeavingPlan struct {
	ID, Hash, ReviewVersion, Hostname, Scope string
	KeepData                                 bool
	Goes, PutBack, Stays                     []LeavingItem
	Unsupported, Recovery, Reinstall         []LeavingItem
	ReclaimableBytes, RetainedBytes          uint64
	ApplyCommand, VerifyCommand              string
	Recheck                                  string
	DesktopOnly                              bool
	Blocked                                  string
}

// LeavingRunRequest is one explicitly approved managed removal or one
// read-only verification of a frozen plan.
type LeavingRunRequest struct {
	PlanID, ReviewVersion, ConfirmName, Scope string
	KeepData                                  bool
	ApproveIrreversible                       bool
}

// LeavingRun is the observed result of a managed execution or verification.
type LeavingRun struct {
	PlanID, PlanHash, ReviewVersion, Hostname, Scope string
	KeepData                                         bool
	Complete, Retryable                              bool
	Outcome                                          string
	Message                                          string
	Removed, Remaining, NotChecked                   []LeavingItem
	Retained, Stays, Unsupported                     []LeavingItem
	Recovery, Reinstall                              []LeavingItem
	ReclaimableBytes, RetainedBytes                  uint64
	ApplyCommand, VerifyCommand                      string
	DesktopOnly                                      bool
	Blocked                                          string
}

// LeavingResume is one frozen plan that stopped partway and can be retried.
type LeavingResume struct {
	PlanID, ReviewVersion, PlanHash, Hostname, Scope string
	KeepData                                         bool
	Partial, Retryable                               bool
	Goes, Removed, Remaining, NotChecked             []LeavingItem
	Retained, Recovery, Reinstall                    []LeavingItem
	ReclaimableBytes, RetainedBytes                  uint64
	Note                                             string
}

// Errors that a person can act on. They are never raw shell output.
var (
	ErrLeavingInvalid = errors.New("the removal request is not valid")
	ErrLeavingStale   = errors.New("the removal plan is no longer valid")
	ErrLeavingRefused = errors.New("the removal plan was refused")
	ErrLeavingBlocked = errors.New("leaving cannot be prepared here")
)

// Leaving says what taking Vrooli off would do. It changes nothing. A frozen
// plan carries an apply line for a person to run in their own terminal; this
// service never runs it and never mints a credential.
type Leaving interface {
	Installed(ctx context.Context) (Installed, error)
	HostChanges(ctx context.Context) ([]HostChange, error)
	// Command is the line a person runs in their own terminal.
	Command() string
	// State describes the computer without freezing a plan.
	State(ctx context.Context) (LeavingState, error)
	// Plan freezes one removal plan. It writes the plan only, never removes.
	Plan(ctx context.Context, scope string, keepData bool) (LeavingPlan, error)
	// Confirm rechecks a reviewed plan and returns the guarded lines. Nothing is
	// removed and no credential is minted.
	Confirm(ctx context.Context, planID, reviewVersion, confirmName string, keepData bool) (LeavingPlan, error)
	// Execute performs the separately approved irreversible removal through the
	// recorded ownership owner, then observes what remains. Confirm never
	// authorizes it.
	Execute(ctx context.Context, request LeavingRunRequest) (LeavingRun, error)
	// Verify independently observes a frozen plan without removing anything.
	Verify(ctx context.Context, request LeavingRunRequest) (LeavingRun, error)
	// Resume reports a started frozen plan that did not finish, if any.
	Resume(ctx context.Context) (*LeavingResume, error)
}

// GetLeaving lists what goes, what stays, and what nobody can take back from here.
func (s *Service) GetLeaving(ctx context.Context) (*setupv1.GetLeavingResponse, error) {
	there, err := s.Leaving.Installed(ctx)
	if err != nil {
		return nil, fmt.Errorf("we cannot read what was installed: %w", err)
	}
	state, err := s.Leaving.State(ctx)
	if err != nil {
		return nil, fmt.Errorf("we cannot describe leaving this computer: %w", err)
	}
	answer := &setupv1.GetLeavingResponse{
		Computer: s.Library.ThisComputer(), Command: s.Leaving.Command(),
		DesktopOnly: state.DesktopOnly, Blocked: state.Blocked,
		Retained: wireLeavingItems(state.Retained), Unsupported: wireLeavingItems(state.Unsupported),
		Recovery: wireLeavingItems(state.Recovery), Reinstall: wireLeavingItems(state.Reinstall),
		ReclaimableBytes: state.ReclaimableBytes, RetainedBytes: state.RetainedBytes,
		Hostname: state.Hostname, Scope: state.Scope,
		Resume: wireLeavingResume(state.Resume),
	}
	if answer.DesktopOnly || answer.Blocked != "" {
		answer.Command = ""
	} else if state.Scope != "" && !strings.Contains(answer.Command, "--scope") {
		answer.Command = strings.Replace(answer.Command, "vrooli uninstall --plan ", "vrooli uninstall --plan --scope "+state.Scope+" ", 1)
	}
	add := func(list *[]*setupv1.LeavingItem, label, detail string) {
		*list = append(*list, &setupv1.LeavingItem{Label: label, Detail: detail})
	}
	if len(state.Goes) > 0 {
		answer.Goes = wireLeavingItems(state.Goes)
	} else {
		if there.Services > 0 {
			add(&answer.Goes, "Starting with this computer", count(there.Services, "startup entry", "startup entries"))
		}
		if there.Programs > 0 {
			add(&answer.Goes, "The programs of Vrooli", count(there.Programs, "program", "programs"))
		}
		if there.Files+there.Folders > 0 {
			add(&answer.Goes, "Their files", count(there.Files, "file", "files")+" and "+count(there.Folders, "folder", "folders"))
		}
		if len(there.Packages) > 0 {
			add(&answer.Goes, "What Vrooli added for itself", joined(there.Packages))
		}
	}
	add(&answer.Stays, "What you made with your apps", "It stays in "+there.DataFolder+", unless it is in one of the folders above. The first step lists every folder, and removes nothing.")
	add(&answer.Stays, "Your coding agents' own sign-ins", "Vrooli never changed them.")
	if len(there.Kept) > 0 {
		add(&answer.Stays, "What was here before Vrooli", joined(there.Kept))
	}
	changes, err := s.Leaving.HostChanges(ctx)
	if err != nil {
		add(&answer.CannotUndo, "Changes to this computer", "We could not check which were made.")
		return answer, nil
	}
	for _, change := range changes {
		detail := change.Description
		if !change.Known {
			detail += " We could not check whether this was done."
		}
		add(&answer.CannotUndo, change.Name, detail)
	}
	return answer, nil
}

// PlanLeaving freezes one removal plan from recorded ownership. It removes
// nothing and returns the exact review version that ConfirmLeaving must present.
func (s *Service) PlanLeaving(ctx context.Context, request *setupv1.PlanLeavingRequest) (*setupv1.PlanLeavingResponse, error) {
	scope, err := leavingScope(request.GetScope())
	if err != nil {
		return nil, err
	}
	plan, err := s.Leaving.Plan(ctx, scope, keepDataOrDefault(request.KeepData))
	if err != nil {
		return nil, err
	}
	answer := &setupv1.PlanLeavingResponse{
		Computer: s.Library.ThisComputer(), PlanId: plan.ID, PlanHash: plan.Hash,
		ReviewVersion: plan.ReviewVersion, Hostname: plan.Hostname, Scope: plan.Scope,
		KeepData: plan.KeepData, Goes: wireLeavingItems(plan.Goes), PutBack: wireLeavingItems(plan.PutBack),
		Stays: wireLeavingItems(plan.Stays), Unsupported: wireLeavingItems(plan.Unsupported),
		Recovery: wireLeavingItems(plan.Recovery), Reinstall: wireLeavingItems(plan.Reinstall),
		ReclaimableBytes: plan.ReclaimableBytes, RetainedBytes: plan.RetainedBytes,
		ApplyCommand: plan.ApplyCommand, VerifyCommand: plan.VerifyCommand,
		DesktopOnly: plan.DesktopOnly, Blocked: plan.Blocked,
	}
	if answer.DesktopOnly || answer.Blocked != "" {
		return answer, nil
	}
	answer.CannotUndo = s.cannotUndo(ctx)
	return answer, nil
}

// ConfirmLeaving rechecks a reviewed plan against the live ownership record,
// disk state and options, then answers with the guarded lines. It removes
// nothing and never mints a credential.
func (s *Service) ConfirmLeaving(ctx context.Context, request *setupv1.ConfirmLeavingRequest) (*setupv1.ConfirmLeavingResponse, error) {
	if strings.TrimSpace(request.GetPlanId()) == "" || strings.TrimSpace(request.GetReviewVersion()) == "" || strings.TrimSpace(request.GetConfirmName()) == "" {
		return nil, fmt.Errorf("%w: a plan id, its review version and the computer name are required", ErrLeavingInvalid)
	}
	plan, err := s.Leaving.Confirm(ctx, request.GetPlanId(), request.GetReviewVersion(), request.GetConfirmName(), keepDataOrDefault(request.KeepData))
	if err != nil {
		return nil, err
	}
	return &setupv1.ConfirmLeavingResponse{
		Computer: s.Library.ThisComputer(), PlanId: plan.ID, PlanHash: plan.Hash,
		ReviewVersion: plan.ReviewVersion, Recheck: plan.Recheck,
		ApplyCommand: plan.ApplyCommand, VerifyCommand: plan.VerifyCommand,
		Goes: wireLeavingItems(plan.Goes), Stays: wireLeavingItems(plan.Stays),
		Unsupported: wireLeavingItems(plan.Unsupported), Recovery: wireLeavingItems(plan.Recovery),
		Reinstall: wireLeavingItems(plan.Reinstall), ReclaimableBytes: plan.ReclaimableBytes,
	}, nil
}

// ExecuteLeaving is the separate, explicitly approved irreversible action.
// ConfirmLeaving never authorizes it.
func (s *Service) ExecuteLeaving(ctx context.Context, request *setupv1.ExecuteLeavingRequest) (*setupv1.ExecuteLeavingResponse, error) {
	if err := leavingOnlyHere(request.GetTarget()); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.GetPlanId()) == "" || strings.TrimSpace(request.GetReviewVersion()) == "" || strings.TrimSpace(request.GetConfirmName()) == "" {
		return nil, fmt.Errorf("%w: a plan id, its review version and the computer name are required", ErrLeavingInvalid)
	}
	if !request.GetApproveIrreversible() {
		return nil, fmt.Errorf("%w: separate approval of irreversible removal is required", ErrLeavingInvalid)
	}
	scope := strings.TrimSpace(request.GetScope())
	if scope != "" {
		resolved, err := leavingScope(scope)
		if err != nil {
			return nil, err
		}
		scope = resolved
	}
	run, err := s.Leaving.Execute(ctx, LeavingRunRequest{
		PlanID: request.GetPlanId(), ReviewVersion: request.GetReviewVersion(), ConfirmName: strings.TrimSpace(request.GetConfirmName()),
		Scope: scope, KeepData: keepDataOrDefault(request.KeepData), ApproveIrreversible: true,
	})
	if err != nil {
		return nil, err
	}
	answer := &setupv1.ExecuteLeavingResponse{
		Computer: s.Library.ThisComputer(), PlanId: run.PlanID, PlanHash: run.PlanHash,
		ReviewVersion: run.ReviewVersion, Hostname: run.Hostname, Scope: run.Scope, KeepData: run.KeepData,
		Complete: run.Complete, Retryable: run.Retryable, Outcome: wireLeavingOutcome(run),
		Message: run.Message, Removed: wireLeavingItems(run.Removed), Remaining: wireLeavingItems(run.Remaining),
		NotChecked: wireLeavingItems(run.NotChecked), Retained: wireLeavingItems(run.Retained),
		Stays: wireLeavingItems(run.Stays), Unsupported: wireLeavingItems(run.Unsupported),
		Recovery: wireLeavingItems(run.Recovery), Reinstall: wireLeavingItems(run.Reinstall),
		ReclaimableBytes: run.ReclaimableBytes, RetainedBytes: run.RetainedBytes,
		ApplyCommand: run.ApplyCommand, VerifyCommand: run.VerifyCommand,
		DesktopOnly: run.DesktopOnly, Blocked: run.Blocked,
	}
	if answer.DesktopOnly || answer.Blocked != "" {
		answer.Outcome = setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_BLOCKED
	} else if answer.Outcome == setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_UNSPECIFIED {
		if answer.Complete {
			answer.Outcome = setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_REMOVED
		} else {
			answer.Outcome = setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_PARTIAL
		}
	}
	return answer, nil
}

// VerifyLeaving independently observes a frozen plan without removing
// anything, so interrupted or partial removal can be checked and retried.
func (s *Service) VerifyLeaving(ctx context.Context, request *setupv1.VerifyLeavingRequest) (*setupv1.VerifyLeavingResponse, error) {
	if err := leavingOnlyHere(request.GetTarget()); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.GetPlanId()) == "" || strings.TrimSpace(request.GetReviewVersion()) == "" {
		return nil, fmt.Errorf("%w: a plan id and its review version are required", ErrLeavingInvalid)
	}
	scope := strings.TrimSpace(request.GetScope())
	if scope != "" {
		resolved, err := leavingScope(scope)
		if err != nil {
			return nil, err
		}
		scope = resolved
	}
	run, err := s.Leaving.Verify(ctx, LeavingRunRequest{
		PlanID: request.GetPlanId(), ReviewVersion: request.GetReviewVersion(), Scope: scope, KeepData: keepDataOrDefault(request.KeepData),
	})
	if err != nil {
		return nil, err
	}
	return &setupv1.VerifyLeavingResponse{
		Computer: s.Library.ThisComputer(), PlanId: run.PlanID, PlanHash: run.PlanHash,
		ReviewVersion: run.ReviewVersion, Hostname: run.Hostname, Scope: run.Scope, KeepData: run.KeepData,
		Complete: run.Complete, Retryable: run.Retryable, Message: run.Message,
		Removed: wireLeavingItems(run.Removed), Remaining: wireLeavingItems(run.Remaining),
		NotChecked: wireLeavingItems(run.NotChecked), Retained: wireLeavingItems(run.Retained),
		Unsupported: wireLeavingItems(run.Unsupported), Recovery: wireLeavingItems(run.Recovery),
		Reinstall: wireLeavingItems(run.Reinstall), ReclaimableBytes: run.ReclaimableBytes, RetainedBytes: run.RetainedBytes,
	}, nil
}

func leavingOnlyHere(target string) error {
	target = strings.TrimSpace(target)
	if target != "" && target != "local" {
		return fmt.Errorf("%w: leaving can only be done at that computer itself", ErrLeavingRefused)
	}
	return nil
}

func keepDataOrDefault(value *bool) bool {
	if value == nil {
		return true
	}
	return *value
}

func wireLeavingOutcome(run LeavingRun) setupv1.LeavingExecutionOutcome {
	switch strings.ToLower(strings.TrimSpace(run.Outcome)) {
	case "removed":
		return setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_REMOVED
	case "partial":
		return setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_PARTIAL
	case "blocked":
		return setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_BLOCKED
	}
	if run.Complete {
		return setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_REMOVED
	}
	return setupv1.LeavingExecutionOutcome_LEAVING_EXECUTION_OUTCOME_UNSPECIFIED
}

func wireLeavingResume(resume *LeavingResume) *setupv1.LeavingResume {
	if resume == nil {
		return nil
	}
	return &setupv1.LeavingResume{
		PlanId: resume.PlanID, ReviewVersion: resume.ReviewVersion, PlanHash: resume.PlanHash,
		Hostname: resume.Hostname, Scope: resume.Scope, KeepData: resume.KeepData,
		Partial: resume.Partial, Retryable: resume.Retryable,
		Goes: wireLeavingItems(resume.Goes), Removed: wireLeavingItems(resume.Removed),
		Remaining: wireLeavingItems(resume.Remaining), NotChecked: wireLeavingItems(resume.NotChecked),
		Retained: wireLeavingItems(resume.Retained), Recovery: wireLeavingItems(resume.Recovery),
		Reinstall:        wireLeavingItems(resume.Reinstall),
		ReclaimableBytes: resume.ReclaimableBytes, RetainedBytes: resume.RetainedBytes, Note: resume.Note,
	}
}

func (s *Service) cannotUndo(ctx context.Context) []*setupv1.LeavingItem {
	changes, err := s.Leaving.HostChanges(ctx)
	if err != nil {
		return []*setupv1.LeavingItem{{Label: "Changes to this computer", Detail: "We could not check which were made."}}
	}
	var items []*setupv1.LeavingItem
	for _, change := range changes {
		detail := change.Description
		if !change.Known {
			detail += " We could not check whether this was done."
		}
		items = append(items, &setupv1.LeavingItem{Label: change.Name, Detail: detail})
	}
	return items
}

func leavingScope(scope string) (string, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = "all"
	}
	switch scope {
	case "all", "agent", "runtime":
		return scope, nil
	default:
		return "", fmt.Errorf("%w: scope must be all, agent or runtime", ErrLeavingInvalid)
	}
}

func wireLeavingItems(items []LeavingItem) []*setupv1.LeavingItem {
	out := make([]*setupv1.LeavingItem, 0, len(items))
	for _, item := range items {
		one := &setupv1.LeavingItem{Label: item.Label, Detail: item.Detail}
		if item.HasBytes {
			bytes := item.Bytes
			one.Bytes = &bytes
		}
		out = append(out, one)
	}
	return out
}

func count(number int, one, many string) string {
	if number == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", number, many)
}
