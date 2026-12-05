package worker

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Executor runs one claimed assignment. The agent owns registration, heartbeat,
// claim, and release; the executor owns the actual job invocation.
type Executor func(ctx context.Context, assignment Assignment) error

// Agent is a remote worker loop. It registers with a coordinator, keeps its
// lease alive, claims assignments addressed to it, executes them, and releases
// them. It is deliberately single-job-at-a-time so a GPU worker cannot
// oversubscribe itself by accident.
type Agent struct {
	Worker       Worker
	Client       *Client
	TTL          time.Duration
	PollInterval time.Duration
	Executor     Executor
	Logf         func(format string, args ...any)
}

func (a *Agent) logf(format string, args ...any) {
	if a.Logf != nil {
		a.Logf(format, args...)
	}
}

func (a *Agent) ttl() time.Duration {
	if a.TTL <= 0 {
		return DefaultTTL
	}
	return a.TTL
}

func (a *Agent) pollInterval() time.Duration {
	if a.PollInterval <= 0 {
		return 2 * time.Second
	}
	return a.PollInterval
}

// Register registers or refreshes the agent's worker record.
func (a *Agent) Register(ctx context.Context) (Worker, error) {
	if a.Client == nil {
		return Worker{}, errors.New("worker agent needs a coordinator client")
	}
	worker := a.Worker
	worker.TTLSeconds = int(a.ttl() / time.Second)
	registered, err := a.Client.Register(ctx, worker)
	if err != nil {
		return Worker{}, err
	}
	a.Worker = registered
	return registered, nil
}

// Once heartbeats, claims at most one assignment addressed to this worker, and
// executes it. It returns false when there is no work.
func (a *Agent) Once(ctx context.Context) (Assignment, bool, error) {
	if a.Client == nil {
		return Assignment{}, false, errors.New("worker agent needs a coordinator client")
	}
	if a.Executor == nil {
		return Assignment{}, false, errors.New("worker agent needs an executor")
	}
	if _, err := a.Client.Heartbeat(ctx, a.Worker.ID, a.ttl()); err != nil {
		return Assignment{}, false, fmt.Errorf("heartbeat %s: %w", a.Worker.ID, err)
	}
	assignments, err := a.Client.Assignments(ctx)
	if err != nil {
		return Assignment{}, false, err
	}
	var chosen *Assignment
	for index := range assignments {
		assignment := assignments[index]
		if assignment.WorkerID == a.Worker.ID && assignment.State == "assigned" {
			copy := assignment
			chosen = &copy
			break
		}
	}
	if chosen == nil {
		return Assignment{}, false, nil
	}
	claimed, err := a.Client.Claim(ctx, chosen.JobID, a.Worker.ID)
	if err != nil {
		// Another agent or a stale lease may have won the race. This is normal.
		return Assignment{}, false, nil
	}
	a.logf("worker %s claimed job %s (plan %s)", a.Worker.ID, claimed.JobID, claimed.PlanSHA256)
	runErr := a.Executor(ctx, claimed)
	releaseCtx := context.WithoutCancel(ctx)
	if _, err := a.Client.Release(releaseCtx, claimed.JobID); err != nil {
		a.logf("worker %s could not release job %s: %v", a.Worker.ID, claimed.JobID, err)
		if runErr == nil {
			runErr = err
		}
	}
	return claimed, true, runErr
}

// Run registers and then serves until ctx is cancelled. Heartbeats continue
// while a job executes; polling pauses until the executor returns.
func (a *Agent) Run(ctx context.Context) error {
	if _, err := a.Register(ctx); err != nil {
		return err
	}
	a.logf("worker %s registered with %s", a.Worker.ID, a.Client.BaseURL)
	heartbeat := time.NewTicker(a.ttl() / 3)
	defer heartbeat.Stop()
	poll := time.NewTicker(a.pollInterval())
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			_, _ = a.Client.SetState(context.WithoutCancel(ctx), a.Worker.ID, "draining")
			return nil
		case <-heartbeat.C:
			if _, err := a.Client.Heartbeat(ctx, a.Worker.ID, a.ttl()); err != nil {
				a.logf("worker %s heartbeat failed: %v", a.Worker.ID, err)
			}
		case <-poll.C:
			assignment, ran, err := a.Once(ctx)
			if err != nil {
				a.logf("worker %s job %s failed: %v", a.Worker.ID, assignment.JobID, err)
			}
			if ran && err == nil {
				a.logf("worker %s completed job %s", a.Worker.ID, assignment.JobID)
			}
		}
	}
}
