// This file recovers admitted queued runs through the existing launch owner.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"agent-manager/internal/domain"
	"agent-manager/internal/maintenance"
	"agent-manager/internal/runstate"

	"github.com/google/uuid"
)

// RecoverQueuedRun re-enqueues an admitted invocation before its first launch.
// The dispatcher reservation and task/lifecycle checks are the same owners used
// for ordinary launch. Executor absence alone is never a replay authorization.
func (o *Orchestrator) RecoverQueuedRun(ctx context.Context, id uuid.UUID) (*domain.Run, error) {
	return o.recoverQueuedRun(ctx, id, maintenance.ExcludeExecutor)
}

func (o *Orchestrator) recoverQueuedRun(ctx context.Context, id uuid.UUID, exclude func(context.Context, *domain.Run) error) (*domain.Run, error) {
	run, err := o.runs.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !hasRecoverableQueuedLaunch(run) {
		return nil, domain.NewStateError("Run", "unqualified", "recover queued launch", "exact pre-launch checkpoint is unavailable")
	}
	admission, err := o.dispatcher.ReserveAdmission(ctx, id)
	if err != nil {
		return nil, err
	}
	flow := &createRunFlow{o: o, run: run, admission: admission}
	defer func() {
		if !flow.admissionHandedOff {
			o.dispatcher.ReleaseAdmission(id, admission)
		}
	}()

	task, err := o.GetTask(ctx, run.TaskID)
	if err != nil {
		return nil, err
	}
	binding := run.ResolvedConfig.WorkspaceBinding
	if strings.TrimSpace(task.ProjectRoot) != binding.ProjectRoot || strings.TrimSpace(task.ScopePath) != binding.ScopePath {
		return nil, domain.NewStateError("Run", "unqualified", "recover queued launch", "admitted workspace mapping changed")
	}
	flow.task = task
	if run.AgentProfileID != nil {
		flow.profile, err = o.GetProfile(ctx, *run.AgentProfileID)
		if err != nil {
			return nil, err
		}
	}
	if o.checkpoints == nil {
		return nil, domain.NewStateError("Run", "unqualified", "recover queued launch", "phase checkpoint repository is unavailable")
	}
	checkpoint, err := o.checkpoints.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if checkpoint != nil {
		return nil, domain.NewStateError("Run", "unqualified", "recover queued launch", "execution already wrote a phase checkpoint")
	}

	root, err := o.resolveRunStateRoot(ctx)
	if err != nil {
		return nil, err
	}
	dir, err := runstate.RunDir(root, id)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return nil, fmt.Errorf("verify pre-launch run state: %w", err)
		}
		return nil, domain.NewStateError("Run", "unqualified", "recover queued launch", "runner state already exists")
	}
	if err := exclude(ctx, run); err != nil {
		return nil, fmt.Errorf("verify queued executor exclusion: %w", err)
	}
	current, err := o.runs.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !hasRecoverableQueuedLaunch(current) || current.LifecycleVersion != run.LifecycleVersion || admission.Cancelled() ||
		(current.OwnerExpiresAt != nil && !o.now().Before(*current.OwnerExpiresAt)) {
		return nil, domain.NewStateError("Run", "superseded", "recover queued launch", "admitted attempt changed during verification")
	}
	task, err = o.GetTask(ctx, current.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Status != domain.TaskStatusRunning || task.CurrentRunID == nil || *task.CurrentRunID != id ||
		strings.TrimSpace(task.ProjectRoot) != binding.ProjectRoot || strings.TrimSpace(task.ScopePath) != binding.ScopePath ||
		len(task.ContextAttachments) != 0 {
		return nil, domain.NewStateError("Run", "superseded", "recover queued launch", "task no longer proves the exact admitted attempt")
	}
	flow.task = task
	launch := current.ResolvedConfig.QueuedLaunch
	flow.run = current
	flow.userMessage, flow.systemPrompt = launch.UserPrompt, launch.SystemPrompt
	flow.req.Environment = current.CustomEnv
	return flow.dispatch(ctx, nil)
}

func hasRecoverableQueuedLaunch(run *domain.Run) bool {
	return run != nil && run.Status == domain.RunStatusPending && run.Phase == domain.RunPhaseQueued &&
		run.ExecutionMode.Normalized() == domain.ExecutionModeCodecPipe && run.RunMode == domain.RunModeInPlace &&
		run.ResolvedConfig != nil && run.ResolvedConfig.QueuedLaunch != nil && run.ResolvedConfig.WorkspaceBinding != nil &&
		run.CancelRequestedAt == nil && run.IdentityTokenRevokedAt == nil && run.ApprovalState == domain.ApprovalStateNone &&
		run.StartedAt == nil && run.EndedAt == nil && run.OwnerEpoch == 0 && run.OwnerIdentity == "" &&
		run.ParentRunID == nil && run.LastCheckpointID == nil &&
		run.SessionID == "" && run.WebConsoleSessionID == "" && run.HarnessSessionID == "" && run.SandboxID == nil &&
		run.RunnerPID == 0 && run.RunnerPGID == 0 && run.TranscriptPath == "" &&
		run.TranscriptCursor == 0 && run.TranscriptLastSeq == 0 && run.Result == nil
}
