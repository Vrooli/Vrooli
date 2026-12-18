package capacity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
)

// The host queue for deferred work: `vrooli capacity defer`, `queue` and
// `run`, and the runner the runtime supervisor keeps going. Whether a job may
// start is the capacity model's start rule (Broker.Start); this file only
// submits, shows and runs.

// DeferRequest submits a command to the host queue.
type DeferRequest struct {
	ID    string
	Owner string
	// Series names repeated runs of the same work; their completed runs
	// measure the next one's run time. Empty: the job is measured by --run
	// alone.
	Series string
	Tier   string
	// Demand is what the command needs while it runs.
	Demand sharedcapacity.Demand
	// Run is the expected run time. Zero is allowed only when completed runs
	// of the same series already measure it.
	Run        time.Duration
	After      time.Time
	By         time.Time
	NoReclaim  bool
	SelfAdmits bool
	Dir        string
	Env        map[string]string
	Argv       []string
	// HomeDir selects the runtime home. Empty is the invoking user's.
	HomeDir string
}

// DeferredStart is the start rule's answer for a job at one moment.
type DeferredStart struct {
	Run    bool   `json:"run"`
	Hold   string `json:"hold,omitempty"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// DeferOutput is a submitted job and what it waits for.
type DeferOutput struct {
	Job     schedule.Job  `json:"job"`
	Waits   []string      `json:"waits"`
	Now     DeferredStart `json:"now"`
	LogPath string        `json:"logPath"`
}

// QueueJob is one waiting or running job as `capacity queue` shows it.
type QueueJob struct {
	ID          string                `json:"id"`
	Owner       string                `json:"owner"`
	Series      string                `json:"series,omitempty"`
	Kind        string                `json:"kind"`
	Tier        string                `json:"tier"`
	State       string                `json:"state"`
	Hold        string                `json:"hold,omitempty"`
	Reason      string                `json:"reason,omitempty"`
	Due         time.Time             `json:"due"`
	Deadline    *time.Time            `json:"deadline,omitempty"`
	Attempts    int                   `json:"attempts"`
	MaxAttempts int                   `json:"maxAttempts"`
	Demand      sharedcapacity.Demand `json:"demand"`
	SelfAdmits  bool                  `json:"selfAdmits,omitempty"`
	RunSeconds  float64               `json:"runSeconds"`
	Measured    bool                  `json:"measured"`
	Command     []string              `json:"command,omitempty"`
	StartedAt   *time.Time            `json:"startedAt,omitempty"`
}

// FinishedJob is a job that will not run again: completed, failed or
// canceled, with its last run's estimate and actual time when it ran.
type FinishedJob struct {
	ID               string     `json:"id"`
	Owner            string     `json:"owner"`
	Series           string     `json:"series,omitempty"`
	State            string     `json:"state"`
	Reason           string     `json:"reason,omitempty"`
	FinishedAt       *time.Time `json:"finishedAt,omitempty"`
	Attempts         int        `json:"attempts"`
	Ran              bool       `json:"ran"`
	EstimatedSeconds float64    `json:"estimatedSeconds,omitempty"`
	ActualSeconds    float64    `json:"actualSeconds,omitempty"`
}

// QueueOutput is the host queue: what waits and why, what runs, what ran.
type QueueOutput struct {
	At       time.Time     `json:"at"`
	Database string        `json:"database"`
	Waiting  []QueueJob    `json:"waiting"`
	Running  []QueueJob    `json:"running"`
	Finished []FinishedJob `json:"finished"`
}

// QueueJobDetail is one job with its runs and log.
type QueueJobDetail struct {
	Job     schedule.Job          `json:"job"`
	Runs    []schedule.RunSummary `json:"runs"`
	LogPath string                `json:"logPath,omitempty"`
}

// queueFinishedShown bounds the finished jobs `capacity queue` lists.
const queueFinishedShown = 10

func openDeferredStore(ctx context.Context, home string) (*schedule.Store, error) {
	return schedule.NewStore(ctx, schedule.Config{HomeDir: home})
}

// DefaultDeferOwner names a command's work by its program when the submitter
// names no owner.
func DefaultDeferOwner(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	return filepath.Base(argv[0])
}

// Defer submits a command to the host queue and says what it waits for.
func (s Service) Defer(ctx context.Context, req DeferRequest) (DeferOutput, error) {
	if len(req.Argv) == 0 {
		return DeferOutput{}, errors.New("capacity defer needs a command after --")
	}
	demand := req.Demand
	if demand.RAMBytes <= 0 && demand.CPUMilli <= 0 && demand.VRAMBytes <= 0 {
		return DeferOutput{}, errors.New("capacity defer: an unknown size is not zero; name at least one pool (ram, vram or cpu)")
	}
	owner := strings.TrimSpace(req.Owner)
	if owner == "" {
		owner = DefaultDeferOwner(req.Argv)
	}
	store, err := openDeferredStore(ctx, req.HomeDir)
	if err != nil {
		return DeferOutput{}, err
	}
	defer store.Close()
	series := strings.TrimSpace(req.Series)
	measured, isMeasured, err := store.MeasuredSeconds(ctx, schedule.KindCommand, owner, series)
	if err != nil {
		return DeferOutput{}, err
	}
	if req.Run <= 0 && !isMeasured {
		if series == "" {
			return DeferOutput{}, errors.New("capacity defer needs --run (or --series naming work whose completed runs measure it)")
		}
		return DeferOutput{}, fmt.Errorf("capacity defer needs --run: no completed run of series %q of %q measures it yet", series, owner)
	}
	job := schedule.Job{
		ID: strings.TrimSpace(req.ID), Kind: schedule.KindCommand, Owner: owner, Series: series,
		Tier: schedule.Tier(strings.TrimSpace(req.Tier)), Demand: demand,
		NoReclaim: req.NoReclaim, SelfAdmits: req.SelfAdmits,
		Command:  &schedule.Command{Argv: req.Argv, Dir: req.Dir, Env: req.Env},
		Estimate: schedule.Estimate{Seconds: req.Run.Seconds()},
		Value:    1, NotBefore: req.After,
	}
	if job.ID == "" {
		job.ID = schedule.NewID("deferred")
	}
	if !req.By.IsZero() {
		by := req.By
		job.Deadline = &by
	}
	submitted, err := store.Submit(ctx, job)
	if errors.Is(err, schedule.ErrJobExists) {
		return DeferOutput{}, fmt.Errorf("capacity defer: job %s is already in the queue and not finished (%w); see vrooli capacity queue show %s", job.ID, err, job.ID)
	}
	if err != nil {
		return DeferOutput{}, err
	}
	run := req.Run
	if isMeasured {
		run = time.Duration(measured * float64(time.Second))
	}
	logDir, _ := schedule.DefaultLogDir(req.HomeDir)
	out := DeferOutput{Job: submitted, Waits: deferWaits(submitted, run, isMeasured), LogPath: schedule.CommandExecutor{LogDir: logDir}.LogPath(submitted.ID)}
	out.Now = previewStart(ctx, submitted, run)
	return out, nil
}

// deferWaits words what a submitted job waits for.
func deferWaits(job schedule.Job, run time.Duration, measured bool) []string {
	var waits []string
	if job.NotBefore.After(time.Now()) {
		waits = append(waits, "not before "+job.NotBefore.Local().Format(time.RFC3339))
	}
	basis := "as submitted"
	if measured {
		basis = "as measured by the last completed runs of series " + job.Series
	}
	waits = append(waits, "no planned downtime")
	forecast := fmt.Sprintf("a quiet forecast over its %s run (%s); quiet hours decide where the host has no usage history", run.Round(time.Second), basis)
	if job.Deadline != nil {
		forecast += "; near its deadline " + job.Deadline.Local().Format(time.RFC3339) + " the forecast no longer holds it back"
	}
	waits = append(waits, forecast)
	if job.SelfAdmits {
		waits = append(waits, "the command takes its own claims; the queue asks only whether it may start")
	} else {
		room := "room for " + DescribeDemand(job.Demand)
		if job.NoReclaim {
			room += " from free capacity only"
		}
		waits = append(waits, room)
	}
	return waits
}

// DescribeDemand words a demand: "ram 16.0 GiB, cpu 2.0 cores, vram 9.0 GiB".
func DescribeDemand(demand sharedcapacity.Demand) string {
	var parts []string
	if demand.RAMBytes > 0 {
		parts = append(parts, "ram "+humanGiB(demand.RAMBytes))
	}
	if demand.CPUMilli > 0 {
		parts = append(parts, fmt.Sprintf("cpu %.1f cores", float64(demand.CPUMilli)/1000))
	}
	if demand.VRAMBytes > 0 {
		vram := "vram " + humanGiB(demand.VRAMBytes)
		if demand.GPUUUID != "" {
			vram += " on " + demand.GPUUUID
		}
		parts = append(parts, vram)
	}
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, ", ")
}

func humanGiB(bytes int64) string {
	if bytes < 1<<30 {
		return fmt.Sprintf("%.0f MiB", float64(bytes)/(1<<20))
	}
	return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30))
}

// previewStart asks the start rule without admitting: the answer the queue
// would get now. It reads the host and the ledger and records nothing.
func previewStart(ctx context.Context, job schedule.Job, run time.Duration) DeferredStart {
	broker, err := sharedcapacity.NewBroker(ctx, "")
	if err != nil {
		return DeferredStart{Error: err.Error()}
	}
	defer broker.Close()
	admission, err := schedule.NewBrokerAdmission(broker, "")
	if err != nil {
		return DeferredStart{Error: err.Error()}
	}
	_, start, err := admission.Start(ctx, schedule.StartRequest{
		JobIDs: []string{job.ID}, Kind: job.Kind, Owner: job.Owner, Tier: job.Tier, Demand: job.Demand,
		Run: run, NotBefore: job.NotBefore, Deadline: job.Deadline, NoReclaim: job.NoReclaim, SelfAdmits: true,
	})
	if err != nil {
		return DeferredStart{Error: err.Error()}
	}
	return DeferredStart{Run: start.Run, Hold: start.Hold, Reason: start.Reason}
}

// Queue lists the host queue.
func (s Service) Queue(ctx context.Context, home string) (QueueOutput, error) {
	store, err := openDeferredStore(ctx, home)
	if err != nil {
		return QueueOutput{}, err
	}
	defer store.Close()
	out := QueueOutput{At: time.Now().UTC(), Database: store.Path(), Waiting: []QueueJob{}, Running: []QueueJob{}, Finished: []FinishedJob{}}
	jobs, err := store.List(ctx, schedule.ListFilter{States: []schedule.State{schedule.StateQueued, schedule.StateDeferred, schedule.StateRunning}})
	if err != nil {
		return QueueOutput{}, err
	}
	for _, job := range jobs {
		view := QueueJob{
			ID: job.ID, Owner: job.Owner, Series: job.Series, Kind: job.Kind, Tier: string(job.Tier), State: string(job.State),
			Hold: job.Hold, Reason: job.LastReason, Due: job.NotBefore, Deadline: job.Deadline,
			Attempts: job.Attempts, MaxAttempts: job.MaxAttempts, Demand: job.Demand, SelfAdmits: job.SelfAdmits,
			RunSeconds: job.Estimate.Seconds, StartedAt: job.StartedAt,
		}
		if job.Command != nil {
			view.Command = job.Command.Argv
		}
		if seconds, ok, err := store.MeasuredSeconds(ctx, job.Kind, job.Owner, job.Series); err != nil {
			return QueueOutput{}, err
		} else if ok {
			view.RunSeconds, view.Measured = seconds, true
		}
		if job.State == schedule.StateRunning {
			out.Running = append(out.Running, view)
		} else {
			out.Waiting = append(out.Waiting, view)
		}
	}
	finished, err := store.List(ctx, schedule.ListFilter{
		States:              []schedule.State{schedule.StateCompleted, schedule.StateFailed, schedule.StateCanceled},
		Limit:               queueFinishedShown,
		NewestFinishedFirst: true,
	})
	if err != nil {
		return QueueOutput{}, err
	}
	runs, err := store.RecentRuns(ctx, 500)
	if err != nil {
		return QueueOutput{}, err
	}
	lastRun := map[string]schedule.RunSummary{}
	for _, run := range runs {
		if _, seen := lastRun[run.JobID]; !seen {
			lastRun[run.JobID] = run
		}
	}
	for _, job := range finished {
		view := FinishedJob{ID: job.ID, Owner: job.Owner, Series: job.Series, State: string(job.State), Reason: job.LastReason, FinishedAt: job.FinishedAt, Attempts: job.Attempts}
		if run, ok := lastRun[job.ID]; ok {
			view.Ran, view.EstimatedSeconds, view.ActualSeconds = true, run.EstimatedSeconds, run.ActualSeconds
		}
		out.Finished = append(out.Finished, view)
	}
	return out, nil
}

// QueueShow returns one job with its runs and log path.
func (s Service) QueueShow(ctx context.Context, home, id string) (QueueJobDetail, error) {
	store, err := openDeferredStore(ctx, home)
	if err != nil {
		return QueueJobDetail{}, err
	}
	defer store.Close()
	job, err := store.Get(ctx, id)
	if err != nil {
		return QueueJobDetail{}, err
	}
	detail := QueueJobDetail{Job: job, Runs: []schedule.RunSummary{}}
	runs, err := store.RecentRuns(ctx, 500)
	if err != nil {
		return QueueJobDetail{}, err
	}
	for _, run := range runs {
		if run.JobID == id {
			detail.Runs = append(detail.Runs, run)
		}
	}
	if job.Command != nil {
		if dir, err := schedule.DefaultLogDir(home); err == nil {
			detail.LogPath = schedule.CommandExecutor{LogDir: dir}.LogPath(id)
		}
	}
	return detail, nil
}

// QueueReschedule keeps the original job identity, demand and run history.
func (s Service) QueueReschedule(ctx context.Context, home, id string, after time.Time) (schedule.Job, error) {
	store, err := openDeferredStore(ctx, home)
	if err != nil {
		return schedule.Job{}, err
	}
	defer store.Close()
	return store.Reschedule(ctx, id, after)
}

// QueueCancel withdraws a job. A running command is stopped by its runner when
// the job's lease next renews.
func (s Service) QueueCancel(ctx context.Context, home, id string) (schedule.Job, error) {
	store, err := openDeferredStore(ctx, home)
	if err != nil {
		return schedule.Job{}, err
	}
	defer store.Close()
	return store.Cancel(ctx, id, "canceled by the operator")
}

// DeferredQueueOptions configures the host queue's runner.
type DeferredQueueOptions struct {
	// HomeDir selects the runtime home. Empty is the invoking user's.
	HomeDir string
	// Once runs one tick and returns its result instead of ticking until ctx
	// ends.
	Once bool
}

// RunDeferredQueue runs the host queue's command jobs: one tick with Once,
// otherwise until ctx ends. The runtime supervisor runs it in its own worker;
// `vrooli capacity queue run` runs it in the foreground.
func RunDeferredQueue(ctx context.Context, opts DeferredQueueOptions) (schedule.TickResult, error) {
	store, err := openDeferredStore(ctx, opts.HomeDir)
	if err != nil {
		return schedule.TickResult{}, err
	}
	defer store.Close()
	logDir, err := schedule.DefaultLogDir(opts.HomeDir)
	if err != nil {
		return schedule.TickResult{}, err
	}
	broker, err := sharedcapacity.NewBroker(ctx, "")
	if err != nil {
		return schedule.TickResult{}, fmt.Errorf("open capacity broker for the deferred queue: %w", err)
	}
	defer broker.Close()
	admission, err := schedule.NewBrokerAdmission(broker, "")
	if err != nil {
		return schedule.TickResult{}, err
	}
	scheduler, err := schedule.New(schedule.SchedulerConfig{
		Store: store, Policy: schedule.Policy{Mode: schedule.ModeOn},
		Admission: admission, Executor: schedule.CommandExecutor{LogDir: logDir},
		Kinds:      []string{schedule.KindCommand},
		LeaseOwner: fmt.Sprintf("deferred-runner:%d", os.Getpid()),
	})
	if err != nil {
		return schedule.TickResult{}, err
	}
	if opts.Once {
		return scheduler.Tick(ctx)
	}
	return schedule.TickResult{}, scheduler.Run(ctx)
}

// RunRequest runs a command under a capacity claim now: `vrooli capacity run`.
type RunRequest struct {
	Owner     string
	Tier      string
	Demand    sharedcapacity.Demand
	NoReclaim bool
	Argv      []string
	Stdin     io.Reader
	Stdout    io.Writer
	Stderr    io.Writer
	// Admit is the seam around the child: capacity.Run in production.
	Admit func(context.Context, sharedcapacity.Work, func(context.Context) error) error
}

// ErrRunRefused wraps a capacity refusal of `capacity run`; its message is the
// verdict's reason.
type ErrRunRefused struct{ Reason string }

func (e *ErrRunRefused) Error() string { return "capacity refused: " + e.Reason }

// RunCommand admits the demand, runs the command while holding and renewing
// the claims, releases them, and returns the command's exit status. A refusal
// returns schedule.ExitTryLater and *ErrRunRefused without running anything.
func (s Service) RunCommand(ctx context.Context, req RunRequest) (int, error) {
	if len(req.Argv) == 0 {
		return -1, errors.New("capacity run needs a command after --")
	}
	if req.Demand.RAMBytes <= 0 && req.Demand.CPUMilli <= 0 && req.Demand.VRAMBytes <= 0 {
		return -1, errors.New("capacity run: an unknown size is not zero; name at least one pool (ram, vram or cpu)")
	}
	owner := strings.TrimSpace(req.Owner)
	if owner == "" {
		owner = "run:" + DefaultDeferOwner(req.Argv)
	}
	admit := req.Admit
	if admit == nil {
		admit = sharedcapacity.Run
	}
	code := -1
	err := admit(ctx, sharedcapacity.Work{OwnerID: owner, Tier: req.Tier, Demand: req.Demand, NoReclaim: req.NoReclaim}, func(ctx context.Context) error {
		status, runErr := schedule.RunProcess(ctx, schedule.Process{
			Argv: req.Argv, Env: os.Environ(), Stdin: req.Stdin, Stdout: req.Stdout, Stderr: req.Stderr,
		})
		code = status
		return runErr
	})
	var refused *sharedcapacity.UnavailableError
	if errors.As(err, &refused) && code == -1 {
		reason := strings.TrimSpace(refused.Verdict.Reason)
		if reason == "" {
			reason = refused.Verdict.Kind
		}
		return schedule.ExitTryLater, &ErrRunRefused{Reason: reason}
	}
	if err != nil && code < 0 {
		return -1, err
	}
	// A failure to release after the child ran does not change its status.
	return code, nil
}
