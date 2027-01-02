package capacity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kinds"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
)

// The host queue for deferred work: `vrooli capacity defer`, `queue` and
// `run`, and the runner the runtime supervisor keeps going. Whether a job may
// start is the capacity model's start rule (Broker.Start); this file only
// submits, shows and runs.

// DeferRequest submits a command, or a ready-made kind of work, to the host
// queue.
type DeferRequest struct {
	// ID is remembered for good: a second request returns the first record.
	ID string
	// NextRound queues the work again under the ID's next round (id#2, id#3)
	// once the last round has finished.
	NextRound bool
	Owner     string
	// Series names repeated runs of the same work; their completed runs
	// measure the next one's run time. Empty: the job is measured by --run
	// alone.
	Series string
	Tier   string
	// Demand is what the command needs while it runs.
	Demand sharedcapacity.Demand
	// Run is the expected run time. Zero is allowed only when completed runs
	// of the same series already measure it.
	Run time.Duration
	// Start is what a person chose: quiet (the default), now, or at After.
	Start      schedule.StartMode
	After      time.Time
	By         time.Time
	NoReclaim  bool
	SelfAdmits bool
	// Limit is how long an attempt may run before it is asked to stop.
	Limit time.Duration
	// Attempts is how often it may be tried. Zero is the queue's default.
	Attempts int
	// AskedByKind is person or agent, AskedBy a name.
	AskedByKind string
	AskedBy     string
	Dir         string
	Env         map[string]string
	Argv        []string
	// Kind and Inputs ask for a ready-made kind instead of a command. This
	// computer turns them into the command itself.
	Kind   string
	Inputs map[string]string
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
	Job schedule.Job `json:"job"`
	// Created is false when the ID was already known; Job is then the first
	// record, with its outcome if it finished.
	Created bool          `json:"created"`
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
	// Start is what a person chose; LimitSeconds is zero without a limit.
	Start        string     `json:"start"`
	LimitSeconds float64    `json:"limitSeconds,omitempty"`
	SelfAdmits   bool       `json:"selfAdmits,omitempty"`
	RunSeconds   float64    `json:"runSeconds"`
	Measured     bool       `json:"measured"`
	Command      []string   `json:"command,omitempty"`
	StartedAt    *time.Time `json:"startedAt,omitempty"`
}

// FinishedJob is a job that will not run again: completed, failed or
// canceled, with its last run's estimate and actual time when it ran.
type FinishedJob struct {
	ID               string     `json:"id"`
	Owner            string     `json:"owner"`
	Series           string     `json:"series,omitempty"`
	State            string     `json:"state"`
	Reason           string     `json:"reason,omitempty"`
	FailureKind      string     `json:"failureKind,omitempty"`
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
	// Tail is the end of what a job that ended badly printed.
	Tail string `json:"tail,omitempty"`
}

// queueFinishedShown bounds the finished jobs `capacity queue` lists.
const queueFinishedShown = 10

func openDeferredStore(ctx context.Context, home string) (*schedule.Store, error) {
	return schedule.NewStore(ctx, schedule.Config{HomeDir: home})
}

// openQueueBroker opens the ledger beside the queue, so work is admitted
// against the same home it was queued in.
func openQueueBroker(ctx context.Context, home string) (*sharedcapacity.Broker, error) {
	path, err := engine.DefaultDBPath(home)
	if err != nil {
		return nil, err
	}
	return sharedcapacity.NewBroker(ctx, path)
}

// DefaultDeferOwner names a command's work by its program when the submitter
// names no owner.
func DefaultDeferOwner(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	return filepath.Base(argv[0])
}

// ErrAgentsNotAllowed refuses work an agent asked for on a computer whose
// person has not allowed agents.
var ErrAgentsNotAllowed = errors.New("agents may not run tasks here")

// refuseAgent applies the computer's agent_tasks setting to a request. The
// start rule asks again when the work would start.
func refuseAgent(ctx context.Context, home, askedByKind string) error {
	if askedByKind != schedule.AskedByAgent {
		return nil
	}
	broker, err := openQueueBroker(ctx, home)
	if err != nil {
		return err
	}
	defer broker.Close()
	refusal, err := broker.AgentTasksRefusal(ctx)
	if err != nil {
		return err
	}
	if refusal != "" {
		return fmt.Errorf("%w: %s", ErrAgentsNotAllowed, refusal)
	}
	return nil
}

// resolveKind makes a ready-made kind the request's command. What the chosen
// model needs raises the demand: a caller elsewhere may not know its size.
func (req *DeferRequest) resolveKind() error {
	if req.Kind == "" {
		return nil
	}
	if len(req.Argv) > 0 || req.Dir != "" || len(req.Env) > 0 {
		return errors.New("a ready-made kind brings its own command")
	}
	kind, ok := kinds.Get(req.Kind)
	if !ok {
		return fmt.Errorf("this computer knows no kind %q", req.Kind)
	}
	resolved, err := kind.Resolve(kinds.Host{}, req.Inputs)
	if err != nil {
		return err
	}
	req.Argv, req.SelfAdmits = resolved.Argv, kind.SelfAdmits
	guess := kind.Guess.Demand()
	if req.Demand == (sharedcapacity.Demand{}) {
		req.Demand = guess
	}
	req.Demand.RAMBytes = max(req.Demand.RAMBytes, resolved.Need.RAMBytes)
	req.Demand.CPUMilli = max(req.Demand.CPUMilli, resolved.Need.CPUMilli)
	req.Demand.VRAMBytes = max(req.Demand.VRAMBytes, resolved.Need.VRAMBytes)
	if req.Run <= 0 {
		req.Run = kind.Guess.Expected()
	}
	return nil
}

// Defer submits work to the host queue and says what it waits for.
func (s Service) Defer(ctx context.Context, req DeferRequest) (DeferOutput, error) {
	store, err := openDeferredStore(ctx, req.HomeDir)
	if err != nil {
		return DeferOutput{}, err
	}
	defer store.Close()
	logDir, err := schedule.DefaultLogDir(req.HomeDir)
	if err != nil {
		return DeferOutput{}, err
	}
	output := func(job schedule.Job, created bool) DeferOutput {
		return DeferOutput{Job: job, Created: created, LogPath: schedule.CommandExecutor{LogDir: logDir}.LogPath(job.ID)}
	}
	req.ID = strings.TrimSpace(req.ID)
	if req.ID != "" && !req.NextRound {
		// A known ID is answered before anything else is asked: what has
		// changed on this computer since cannot change what already happened.
		known, err := store.Get(ctx, req.ID)
		if err == nil {
			return output(known, false), nil
		}
		if !errors.Is(err, schedule.ErrJobNotFound) {
			return DeferOutput{}, err
		}
	}
	if err := refuseAgent(ctx, req.HomeDir, req.AskedByKind); err != nil {
		return DeferOutput{}, err
	}
	if err := req.resolveKind(); err != nil {
		return DeferOutput{}, err
	}
	if len(req.Argv) == 0 {
		return DeferOutput{}, errors.New("capacity defer needs a command after --")
	}
	if req.Demand.RAMBytes <= 0 && req.Demand.CPUMilli <= 0 && req.Demand.VRAMBytes <= 0 {
		return DeferOutput{}, errors.New("capacity defer: an unknown size is not zero; name at least one pool (ram, vram or cpu)")
	}
	if req.Demand.VRAMBytes > 0 && req.Demand.GPUUUID == "" {
		// The broker asks a host with several GPUs to name one. Whoever sends
		// work from elsewhere cannot know them, so this host chooses.
		snapshot, err := hostinventory.CollectGPUFacts(ctx)
		if err != nil {
			return DeferOutput{}, fmt.Errorf("read this computer's graphics cards: %w", err)
		}
		if len(snapshot.GPUs) > 1 {
			req.Demand.GPUUUID = largestGPU(snapshot.GPUs).UUID
		}
	}
	owner := strings.TrimSpace(req.Owner)
	if owner == "" {
		owner = DefaultDeferOwner(req.Argv)
	}
	series := strings.TrimSpace(req.Series)
	measured, err := store.Measured(ctx, schedule.KindCommand, owner, series)
	if err != nil {
		return DeferOutput{}, err
	}
	if req.Run <= 0 && measured.Runs == 0 {
		if series == "" {
			return DeferOutput{}, errors.New("capacity defer needs --run (or --series naming work whose completed runs measure it)")
		}
		return DeferOutput{}, fmt.Errorf("capacity defer needs --run: no completed run of series %q of %q measures it yet", series, owner)
	}
	job := schedule.Job{
		ID: req.ID, Kind: schedule.KindCommand, Owner: owner, Series: series,
		Tier: schedule.Tier(strings.TrimSpace(req.Tier)), Demand: req.Demand,
		NoReclaim: req.NoReclaim, SelfAdmits: req.SelfAdmits,
		Command:  &schedule.Command{Argv: req.Argv, Dir: req.Dir, Env: req.Env},
		Estimate: schedule.Estimate{Seconds: req.Run.Seconds()},
		Value:    1, Start: req.Start, NotBefore: req.After,
		LimitSeconds: req.Limit.Seconds(), MaxAttempts: req.Attempts,
		AskedByKind: req.AskedByKind, AskedBy: req.AskedBy,
	}
	if job.ID == "" {
		job.ID = schedule.NewID("deferred")
	}
	if !req.By.IsZero() {
		by := req.By
		job.Deadline = &by
	}
	submit := store.Submit
	if req.NextRound {
		submit = store.SubmitNext
	}
	submitted, created, err := submit(ctx, job)
	if err != nil {
		return DeferOutput{}, err
	}
	out := output(submitted, created)
	if !created {
		return out, nil
	}
	run := req.Run
	if measured.Runs > 0 {
		run = time.Duration(measured.Seconds * float64(time.Second))
	}
	out.Waits = deferWaits(submitted, run, measured.Runs > 0)
	out.Now = previewStart(ctx, req.HomeDir, submitted, run)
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
	if !job.Start.Prompt() {
		waits = append(waits, quietWait(job, run, basis))
	}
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

func quietWait(job schedule.Job, run time.Duration, basis string) string {
	forecast := fmt.Sprintf("a quiet forecast over its %s run (%s); quiet hours decide where the host has no usage history", run.Round(time.Second), basis)
	if job.Deadline != nil {
		forecast += "; near its deadline " + job.Deadline.Local().Format(time.RFC3339) + " the forecast no longer holds it back"
	}
	return forecast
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
func previewStart(ctx context.Context, home string, job schedule.Job, run time.Duration) DeferredStart {
	broker, err := openQueueBroker(ctx, home)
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
		Prompt: job.Start.Prompt(), ByAgent: job.AskedByKind == schedule.AskedByAgent,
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
			RunSeconds: job.Estimate.Seconds, StartedAt: job.AttemptStartedAt,
			Start: string(job.Start), LimitSeconds: job.LimitSeconds,
		}
		if job.Command != nil {
			view.Command = job.Command.Argv
		}
		if measured, err := store.Measured(ctx, job.Kind, job.Owner, job.Series); err != nil {
			return QueueOutput{}, err
		} else if measured.Runs > 0 {
			view.RunSeconds, view.Measured = measured.Seconds, true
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
		view := FinishedJob{ID: job.ID, Owner: job.Owner, Series: job.Series, State: string(job.State), Reason: job.LastReason, FailureKind: string(job.FailureKind), FinishedAt: job.FinishedAt, Attempts: job.Attempts}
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
			executor := schedule.CommandExecutor{LogDir: dir}
			detail.LogPath = executor.LogPath(id)
			if job.State == schedule.StateFailed {
				detail.Tail = executor.Tail(id)
			}
		}
	}
	return detail, nil
}

// QueueJobs returns the records of the given IDs, in their order. An ID this
// queue never had is left out.
func (s Service) QueueJobs(ctx context.Context, home string, ids []string) ([]schedule.Job, error) {
	store, err := openDeferredStore(ctx, home)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	var jobs []schedule.Job
	for _, id := range ids {
		job, err := store.Get(ctx, id)
		if errors.Is(err, schedule.ErrJobNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

// QueueReschedule changes when a waiting job starts: now, at a time, or when
// this computer is quiet. It keeps the job's identity, demand and run history.
func (s Service) QueueReschedule(ctx context.Context, home, id string, start schedule.StartMode, after time.Time) (schedule.Job, error) {
	return changeJob(ctx, home, func(store *schedule.Store) (schedule.Job, error) {
		return store.Reschedule(ctx, id, start, after)
	})
}

// QueueExtend sets how long a job may run, counted from its start. It names
// the whole limit, so a repeated call changes nothing.
func (s Service) QueueExtend(ctx context.Context, home, id string, limit time.Duration) (schedule.Job, error) {
	return changeJob(ctx, home, func(store *schedule.Store) (schedule.Job, error) {
		return store.SetLimit(ctx, id, limit.Seconds())
	})
}

// QueueCancel withdraws a job. A running command is asked to stop within
// seconds and stopped if it does not. A job that already ended keeps its
// outcome and is returned as it is, so a repeated cancel is harmless.
func (s Service) QueueCancel(ctx context.Context, home, id string) (schedule.Job, error) {
	return changeJob(ctx, home, func(store *schedule.Store) (schedule.Job, error) {
		job, err := store.Get(ctx, id)
		if err != nil || job.State.Terminal() {
			return job, err
		}
		return store.Cancel(ctx, id, "canceled by a person")
	})
}

// QueueWithdraw cancels a job only while it still waits. One that was already
// canceled is returned as it is.
func (s Service) QueueWithdraw(ctx context.Context, home, id string) (schedule.Job, error) {
	return changeJob(ctx, home, func(store *schedule.Store) (schedule.Job, error) {
		job, err := store.Get(ctx, id)
		if err != nil || job.State == schedule.StateCanceled {
			return job, err
		}
		return store.Withdraw(ctx, id, "withdrawn before it started")
	})
}

func changeJob(ctx context.Context, home string, change func(*schedule.Store) (schedule.Job, error)) (schedule.Job, error) {
	store, err := openDeferredStore(ctx, home)
	if err != nil {
		return schedule.Job{}, err
	}
	defer store.Close()
	return change(store)
}

// DeferredQueueOptions configures the host queue's runner.
type DeferredQueueOptions struct {
	// HomeDir selects the runtime home. Empty is the invoking user's.
	HomeDir string
	// Once runs one tick and returns its result instead of ticking until ctx
	// ends.
	Once bool
}

// RunDeferredQueue runs the host queue's command jobs, side by side where the
// broker has room for them: one tick with Once, otherwise until ctx ends. The
// runtime supervisor runs it in its own worker; `vrooli capacity queue-run`
// runs it in the foreground.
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
	broker, err := openQueueBroker(ctx, opts.HomeDir)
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
		Admission: admission, Parallel: true,
		Executor:   schedule.CommandExecutor{LogDir: logDir, GPUMemory: gpuMemoryByProcess, UnitPrefix: unitPrefix(store.Path())},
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

// unitPrefix keeps the units of two queues of one user apart.
func unitPrefix(database string) string {
	digest := sha256.Sum256([]byte(database))
	return schedule.DefaultUnitPrefix + "-" + hex.EncodeToString(digest[:4])
}

// gpuMemoryByProcess reads what each process holds on this computer's NVIDIA
// GPUs. Other GPUs do not say, and what they hold stays unmeasured.
func gpuMemoryByProcess(ctx context.Context) (map[int]int64, error) {
	snapshot, err := hostinventory.CollectGPUFacts(ctx)
	if err != nil {
		return nil, err
	}
	if snapshot, err = hostinventory.RefreshNvidiaGPUProcesses(ctx, snapshot); err != nil {
		return nil, err
	}
	used := map[int]int64{}
	for _, process := range snapshot.GPUProcesses {
		used[process.PID] += int64(process.UsedBytes)
	}
	return used, nil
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
		ended, runErr := schedule.RunProcess(ctx, schedule.Process{
			Argv: req.Argv, Env: os.Environ(), Stdin: req.Stdin, Stdout: req.Stdout, Stderr: req.Stderr,
		})
		code = ended.Code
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
