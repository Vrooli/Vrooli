package forge

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/resources/model-forge/cli/internal/admission"
)

// The capacity side of `jobs`: what the host would do with a job
// (`admit-check`) and handing it to the host queue (`run --defer`). Both call
// the host's capacity code in this process; the command a deferred job runs
// is the only argv here, and it is the queue's to execute.

// queueOwner is the owner of Model Forge's jobs in the host queue.
const queueOwner = "model-forge"

// queueJobID is the id the job has in the host queue. The queue remembers an id
// for good, so each time the job is queued again it is the id's next round.
func queueJobID(jobID string) string { return "model-forge:" + jobID }

// deferRequest is what `jobs run --defer` hands the host queue.
type deferRequest struct {
	Plan          modelvariant.Plan
	RunEstimate   time.Duration
	StartNow      bool
	By, After     time.Time
	Root          string
	Timeout       time.Duration
	VerifyDigests bool
}

// queueRequest is the host queue's request for the job. The queued command
// takes its own claims once it runs (SelfAdmits), may step idle model servers
// down (--allow-reclaim) and normally waits for quiet hours. The command
// runs only after the queue grants admission, and resumes an interrupted job by itself (--deferred).
func queueRequest(request deferRequest, home string) capacityapp.DeferRequest {
	plan := request.Plan
	argv := []string{"resource-model-forge", "jobs", "run", "--id", plan.JobID, "--admit", "--allow-reclaim", "--deferred"}
	if request.Root != "" {
		argv = append(argv, "--root", request.Root)
	}
	if request.Timeout > 0 {
		argv = append(argv, "--timeout", request.Timeout.String())
	}
	if request.VerifyDigests {
		argv = append(argv, "--verify-digests")
	}
	start := schedule.StartQuiet
	if request.StartNow {
		start = schedule.StartNow
	}
	return capacityapp.DeferRequest{Start: start,
		ID: queueJobID(plan.JobID), NextRound: true, Owner: queueOwner, Tier: admission.DefaultPriority,
		Demand: admission.Demand(plan), Run: request.RunEstimate, After: request.After, By: request.By,
		SelfAdmits: true, Argv: argv, HomeDir: home,
	}
}

// parseWhen reads what the queue accepts for --by and --after: an RFC3339
// time, or a delay from now. Empty is no time.
func parseWhen(flag, value string, now time.Time) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if at, err := time.Parse(time.RFC3339, value); err == nil {
		return at, nil
	}
	if delay, err := time.ParseDuration(value); err == nil && delay >= 0 {
		return now.Add(delay), nil
	}
	return time.Time{}, fmt.Errorf("--%s takes an RFC3339 time or a delay such as 2h, got %q", flag, value)
}

// previousRunDuration is how long the job's last attempt ran, from its run
// receipt. ok is false when there is no receipt or it records no usable span.
func previousRunDuration(root, jobID string) (time.Duration, bool) {
	body, err := os.ReadFile(filepath.Join(root, "artifacts", jobID, "run-receipt.json"))
	if err != nil {
		return 0, false
	}
	var receipt runReceipt
	if err := json.Unmarshal(body, &receipt); err != nil {
		return 0, false
	}
	if receipt.StartedAt.IsZero() || receipt.StoppedAt.IsZero() {
		return 0, false
	}
	span := receipt.StoppedAt.Sub(receipt.StartedAt)
	return span, span > 0
}

// runEstimate resolves the expected run time: the operator's, else the last
// attempt's. Unknown is not zero, so with neither the defer is refused.
func runEstimate(root, jobID string, flagged time.Duration) (time.Duration, error) {
	if flagged < 0 {
		return 0, errors.New("--run-estimate must be positive")
	}
	if flagged > 0 {
		return flagged, nil
	}
	if previous, ok := previousRunDuration(root, jobID); ok {
		return previous.Round(time.Second), nil
	}
	return 0, fmt.Errorf("job %s has no earlier run to estimate from; pass --run-estimate DURATION (for example --run-estimate 45m)", jobID)
}

// deferJob submits the job to the host queue instead of running it, and says
// what it waits for.
func deferJob(ctx context.Context, deps Deps, request deferRequest, asJSON bool) error {
	queued, err := capacityapp.Service{}.Defer(ctx, queueRequest(request, deps.QueueHome))
	if err != nil {
		return fmt.Errorf("queue job: %w", err)
	}
	if asJSON {
		return writeJSON(deps.Stdout, queued)
	}
	if !queued.Created {
		fmt.Fprintf(deps.Stdout, "%s is already in the queue (%s)\n", queued.Job.ID, queued.Job.State)
		return nil
	}
	fmt.Fprintln(deps.Stdout, queued.Job.ID)
	for _, wait := range queued.Waits {
		fmt.Fprintln(deps.Stdout, "  waits for: "+wait)
	}
	switch {
	case queued.Now.Error != "":
		fmt.Fprintln(deps.Stdout, "  now: the host could not be asked: "+queued.Now.Error)
	case queued.Now.Run:
		fmt.Fprintln(deps.Stdout, "  now: the queue would start it")
	default:
		fmt.Fprintf(deps.Stdout, "  now: held (%s): %s\n", queued.Now.Hold, queued.Now.Reason)
	}
	return nil
}

// admitCheckReport is what `jobs admit-check` says.
type admitCheckReport struct {
	JobID    string                  `json:"job_id"`
	OwnerID  string                  `json:"owner_id"`
	Asks     string                  `json:"asks"`
	RAMBytes int64                   `json:"ram_bytes"`
	CPUMilli int64                   `json:"cpu_milli"`
	VRAM     int64                   `json:"vram_bytes"`
	Disk     []modelvariant.DiskPath `json:"disk"`
	// RunSeconds is the run time the decision assumed; zero is unknown.
	RunSeconds float64 `json:"run_seconds"`
	// Decision is the host's answer for the queue starting the job now. Absent
	// while the run time is unknown.
	Decision *admitCheckDecision `json:"decision,omitempty"`
	// Estimate is the heuristic envelope, for comparison with what the plan
	// declares and the job would be admitted for.
	Estimate    modelvariant.CapacityEstimate `json:"capacity_estimate"`
	Declared    modelvariant.Capacity         `json:"declared_capacity"`
	Notes       []string                      `json:"notes,omitempty"`
	Assumptions []string                      `json:"-"`
}

type admitCheckDecision struct {
	Run    bool   `json:"run"`
	Hold   string `json:"hold,omitempty"`
	Reason string `json:"reason,omitempty"`
	Urgent bool   `json:"urgent,omitempty"`
}

// runJobsAdmitCheck says what the host would do with a job: what it would be
// admitted for, and whether the queue would start it now or hold it and why.
// It claims nothing.
func runJobsAdmitCheck(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs admit-check", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	rootFlag := fs.String("root", "", "Data root override")
	startNow := fs.Bool("start-now", false, "Check current capacity without waiting for quiet hours")
	runEstimateFlag := fs.Duration("run-estimate", 0, "Expected run time (default: the job's previous attempt)")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	ctx := context.Background()
	record, err := store.Get(ctx, *jobID)
	if err != nil {
		return err
	}
	plan := record.Plan
	run := *runEstimateFlag
	runBasis := "from --run-estimate"
	if run <= 0 {
		run, runBasis = 0, "unknown"
		if previous, ok := previousRunDuration(root, plan.JobID); ok {
			run, runBasis = previous.Round(time.Second), "the job's previous attempt"
		}
	}
	forecast, err := admission.CheckTiming(ctx, plan, run, deps.Admission, *startNow)
	if err != nil {
		return err
	}
	effective, estimate, err := modelvariant.EffectiveCapacity(plan)
	if err != nil {
		return err
	}
	report := admitCheckReport{
		JobID: plan.JobID, OwnerID: forecast.Owner, Asks: capacityapp.DescribeDemand(forecast.Demand),
		RAMBytes: forecast.Demand.RAMBytes, CPUMilli: forecast.Demand.CPUMilli, VRAM: forecast.Demand.VRAMBytes,
		Disk: forecast.Disk, RunSeconds: forecast.Run.Seconds(), Estimate: estimate, Declared: plan.Capacity, Assumptions: estimate.Assumptions,
	}
	if forecast.Decided() {
		report.Decision = &admitCheckDecision{Run: forecast.Start.Run, Hold: forecast.Start.Hold, Reason: forecast.Start.Reason, Urgent: forecast.Start.Urgent}
	} else {
		report.Notes = append(report.Notes, "no run time is known (pass --run-estimate), so the host cannot say when the queue would start the job")
	}
	if effective.RAMPeakBytes > plan.Capacity.RAMPeakBytes || effective.VRAMPeakBytes > plan.Capacity.VRAMPeakBytes {
		report.Notes = append(report.Notes, "the heuristic estimate is higher than the plan declares; the job is admitted for the declared amounts")
	}
	if *asJSON {
		return writeJSON(deps.Stdout, report)
	}
	fmt.Fprintf(deps.Stdout, "job %s\n  asks for: %s\n", report.JobID, report.Asks)
	for _, path := range report.Disk {
		fmt.Fprintf(deps.Stdout, "  disk: %s (%s) up to %d MiB\n", path.Path, path.Role, path.PeakBytes>>20)
	}
	fmt.Fprintf(deps.Stdout, "  heuristic estimate: ram %d MiB, vram %d MiB, disk %d MiB\n", estimate.RAMPeakBytes>>20, estimate.VRAMPeakBytes>>20, estimate.DiskPeakBytes>>20)
	for _, assumption := range report.Assumptions {
		fmt.Fprintf(deps.Stdout, "    %s\n", assumption)
	}
	if report.Decision == nil {
		fmt.Fprintln(deps.Stdout, "  run time: unknown")
	} else {
		fmt.Fprintf(deps.Stdout, "  run time: %s (%s)\n", forecast.Run, runBasis)
		if report.Decision.Run {
			fmt.Fprintln(deps.Stdout, "  now: the queue would start it")
		} else {
			fmt.Fprintf(deps.Stdout, "  now: the queue would hold it (%s): %s\n", report.Decision.Hold, report.Decision.Reason)
		}
	}
	for _, note := range report.Notes {
		fmt.Fprintf(deps.Stdout, "  note: %s\n", note)
	}
	return nil
}
