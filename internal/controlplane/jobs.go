package controlplane

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/scenariocli"
	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
)

// jobLimit bounds one run, so that a command that hangs ends some day.
const jobLimit = 6 * time.Hour

// Errors of the shared clock. Their text is written for a person.
var (
	ErrNoJob      = errors.New("there is no job with that name")
	ErrNoCommand  = errors.New("this app has no such command")
	ErrNeedsYou   = errors.New("this command asks a person first, so it cannot run by itself")
	ErrJobRunning = errors.New("this job is running already")
)

// Jobs lists the shared clock.
func (d *Door) Jobs(ctx context.Context) ([]JobStatus, error) {
	settings, err := d.settings().Effective(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the settings: %w", err)
	}
	store, err := d.reader(ctx)
	if err != nil {
		return nil, err
	}
	if store != nil {
		defer store.Close()
	}
	jobs := make([]JobStatus, 0, len(settings.Jobs))
	for id, job := range settings.Jobs {
		status := JobStatus{ID: id, Job: job}
		if job.On {
			if status.NextAt, err = job.Schedule.Next(d.now()); err != nil {
				return nil, fmt.Errorf("job %s: %w", id, err)
			}
		}
		if store != nil {
			runs, err := store.ListJobRuns(ctx, id, 1)
			if err != nil {
				return nil, err
			}
			if len(runs) > 0 {
				last := jobRun(runs[0])
				status.Last = &last
			}
		}
		jobs = append(jobs, status)
	}
	slices.SortFunc(jobs, func(a, b JobStatus) int { return strings.Compare(a.ID, b.ID) })
	return jobs, nil
}

// SaveJob adds or replaces a job. The command must be in the app's own list,
// and must be one that needs no person beside it.
func (d *Door) SaveJob(ctx context.Context, id string, job Job) error {
	if err := job.Validate(); err != nil {
		return err
	}
	h, err := d.look(ctx)
	if err != nil {
		return err
	}
	app, err := h.app(job.App)
	if err != nil {
		return err
	}
	if err := d.runsByItself(app, job.Command); err != nil {
		return err
	}
	// A setting that is left out keeps its old value, so what a job no longer
	// has is said to be gone.
	schedule := map[string]any{"at": job.Schedule.At, "days": nil}
	if len(job.Schedule.Days) > 0 {
		schedule["days"] = job.Schedule.Days
	}
	whole := map[string]any{"title": nil, "app": job.App, "command": job.Command, "schedule": schedule, "on": job.On}
	if job.Title != "" {
		whole["title"] = job.Title
	}
	return d.storeJob(ctx, id, whole)
}

// RemoveJob forgets a job. Its past runs stay in the history.
func (d *Door) RemoveJob(ctx context.Context, id string) error {
	if _, err := d.job(ctx, id); err != nil {
		return err
	}
	return d.storeJob(ctx, id, nil)
}

func (d *Door) storeJob(ctx context.Context, id string, job any) error {
	patch, err := json.Marshal(map[string]any{"jobs": map[string]any{id: job}})
	if err != nil {
		return err
	}
	if _, err := d.settings().Apply(ctx, patch); err != nil {
		return fmt.Errorf("save the job: %w", err)
	}
	return nil
}

func (d *Door) job(ctx context.Context, id string) (Job, error) {
	settings, err := d.settings().Effective(ctx)
	if err != nil {
		return Job{}, fmt.Errorf("read the settings: %w", err)
	}
	job, ok := settings.Jobs[id]
	if !ok {
		return Job{}, fmt.Errorf("%s: %w", id, ErrNoJob)
	}
	return job, nil
}

// JobHistory is the newest runs first. An empty id means every job.
func (d *Door) JobHistory(ctx context.Context, id string, limit int) ([]JobRun, error) {
	store, err := d.reader(ctx)
	if err != nil {
		return nil, err
	}
	history := []JobRun{}
	if store == nil {
		return history, nil
	}
	defer store.Close()
	runs, err := store.ListJobRuns(ctx, id, limit)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		history = append(history, jobRun(run))
	}
	return history, nil
}

func jobRun(run scenarioruntime.JobRun) JobRun {
	out := JobRun{ID: run.RunID, Job: run.JobID, App: run.App, Asked: run.Asked, StartedAt: run.StartedAt, Outcome: run.Outcome, Message: run.Message}
	if run.DueAt != nil {
		out.DueAt = *run.DueAt
	}
	if run.FinishedAt != nil {
		out.FinishedAt = *run.FinishedAt
	}
	return out
}

// RunJob runs a job now, also one that is switched off, and waits for it. A
// command that fails is an answer and not an error: see JobRun.Outcome.
func (d *Door) RunJob(ctx context.Context, id string) (JobRun, error) {
	job, err := d.job(ctx, id)
	if err != nil {
		return JobRun{}, err
	}
	store, err := d.writer(ctx)
	if err != nil {
		return JobRun{}, err
	}
	defer store.Close()
	last, err := store.ListJobRuns(ctx, id, 1)
	if err != nil {
		return JobRun{}, err
	}
	if len(last) > 0 && last[0].Outcome == scenarioruntime.JobRunning && d.now().Sub(last[0].StartedAt) < jobLimit {
		return JobRun{}, fmt.Errorf("%s: %w", id, ErrJobRunning)
	}
	run, err := store.StartJobRun(ctx, scenarioruntime.JobRun{JobID: id, App: job.App, Asked: true})
	if err != nil {
		return JobRun{}, err
	}
	return d.finishJob(ctx, store, run, job)
}

// finishJob does what a started run is for and records how it went.
func (d *Door) finishJob(ctx context.Context, store *scenarioruntime.SQLiteStore, run scenarioruntime.JobRun, job Job) (JobRun, error) {
	limited, cancel := context.WithTimeout(ctx, jobLimit)
	defer cancel()
	said, err := d.runForJob(limited, store, run, job)
	run.Outcome, run.Message = scenarioruntime.JobDone, strings.TrimSpace(string(said))
	if err != nil {
		run.Outcome, run.Message = scenarioruntime.JobFailed, cmp.Or(err.Error(), run.Message)
		switch {
		case ctx.Err() != nil:
			run.Message = "It was stopped before it was done."
		case limited.Err() != nil:
			run.Message = "It took longer than six hours and was stopped."
		}
	}
	now := d.now()
	run.FinishedAt = &now
	return jobRun(run), store.FinishJobRun(context.WithoutCancel(ctx), run.RunID, run.Outcome, run.Message)
}

// runForJob rechecks the command and holds the app until the job completes.
func (d *Door) runForJob(ctx context.Context, store *scenarioruntime.SQLiteStore, run scenarioruntime.JobRun, job Job) ([]byte, error) {
	h, err := d.lookWith(ctx, store)
	if err != nil {
		return nil, err
	}
	app, err := h.app(job.App)
	if err != nil {
		return nil, err
	}
	// The app may have changed since the job was saved.
	if err := d.runsByItself(app, job.Command); err != nil {
		return nil, err
	}
	release, err := holdForJob(ctx, store, run)
	if err != nil {
		return nil, err
	}
	defer release()
	if d.runEmbeddedJob != nil {
		if h.mode(app) == operatorstate.ModePutAway {
			return nil, operatorstate.RefusePutAway(job.App)
		}
		return d.runEmbeddedJob(ctx, job.App, job.Command)
	}
	woken, err := d.Wake(ctx, job.App)
	if err != nil {
		return nil, err
	}
	if woken.State != StateRunning {
		return nil, fmt.Errorf("%s did not answer, so nothing was done", job.App)
	}
	return d.appCommand(ctx, job.App, job.Command)
}

const holdRetry = 2 * time.Second

func holdForJob(ctx context.Context, store *scenarioruntime.SQLiteStore, run scenarioruntime.JobRun) (func(), error) {
	lease := scenarioruntime.DemandLease{LeaseID: "clock-" + run.RunID, Scenario: run.App, ConsumerID: "clock:" + run.JobID, Kind: scenarioruntime.DemandLeaseJob}
	for {
		_, err := store.AcquireDemandLease(ctx, lease, 0)
		if err == nil {
			break
		}
		if !errors.Is(err, scenarioruntime.ErrDemandLeaseConflict) {
			return nil, err
		}
		select { // it is on its way to sleep: wait, then wake it
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(holdRetry):
		}
	}
	renewing, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		every := time.NewTicker(scenarioruntime.DefaultDemandLeaseTTL / 3)
		defer every.Stop()
		for {
			select {
			case <-renewing.Done():
				return
			case <-every.C:
				// Acquiring again also revives a hold that ran out while the
				// computer slept.
				_, _ = store.AcquireDemandLease(renewing, lease, 0)
			}
		}
	}()
	return func() {
		stop()
		<-done
		_, _ = store.ReleaseDemandLease(context.WithoutCancel(ctx), lease.LeaseID, "the job ended")
	}, nil
}

// appCommand runs one command of an app's own program.
func (d *Door) appCommand(ctx context.Context, app string, command []string) ([]byte, error) {
	if d.command != nil {
		return d.command(ctx, append([]string{app}, command...)...)
	}
	path, err := scenariocli.ResolveExecutableContext(ctx, d.root, d.home, app)
	if err != nil {
		return nil, fmt.Errorf("find the command of %s: %w", app, err)
	}
	program := shell.NewCommandContext(ctx, path, command...)
	program.Dir = d.home
	return runCommand(ctx, program)
}

// commandGroup is the part of an app's own command list the clock needs.
type commandGroup struct {
	Name     string         `json:"name"`
	Flat     bool           `json:"flat"`
	Groups   []commandGroup `json:"groups"`
	Commands []struct {
		Name       string `json:"name"`
		Governance struct {
			Effect               string `json:"effect"`
			RunEligible          bool   `json:"run_eligible"`
			RequiresConfirmation *bool  `json:"requires_confirmation"`
		} `json:"governance"`
	} `json:"commands"`
}

// runsByItself finds the command in the app's list and checks that it may run
// without a person.
func (d *Door) runsByItself(app scenario.Scenario, command []string) error {
	list, err := repocontract.ScenarioCLIManifestRel(d.root)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(app.Path, filepath.FromSlash(list))) // #nosec G304 -- the app's own file
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s %s: %w", app.Slug, strings.Join(command, " "), ErrNoCommand)
	}
	if err != nil {
		return fmt.Errorf("read the commands of %s: %w", app.Slug, err)
	}
	var commands commandGroup
	if err := json.Unmarshal(raw, &commands); err != nil {
		return fmt.Errorf("read the commands of %s: %w", app.Slug, err)
	}
	commands.Flat = true // the file itself is not a word of the command
	found, alone := commands.find(command)
	switch {
	case !found:
		return fmt.Errorf("%s %s: %w", app.Slug, strings.Join(command, " "), ErrNoCommand)
	case !alone:
		return fmt.Errorf("%s %s: %w", app.Slug, strings.Join(command, " "), ErrNeedsYou)
	}
	return nil
}

func (g commandGroup) find(words []string) (found, alone bool) {
	if !g.Flat {
		if len(words) < 2 || words[0] != g.Name {
			return false, false
		}
		words = words[1:]
	}
	if len(words) == 0 {
		return false, false
	}
	for _, command := range g.Commands {
		if command.Name == words[0] {
			rules := command.Governance
			asks := rules.Effect == "destructive"
			if rules.RequiresConfirmation != nil {
				asks = *rules.RequiresConfirmation
			}
			return true, rules.RunEligible && !asks
		}
	}
	for _, group := range g.Groups {
		if found, alone := group.find(words); found {
			return found, alone
		}
	}
	return false, false
}
