package forge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/worker"
	"github.com/vrooli/vrooli/resources/model-forge/cli/internal/admission"
)

func jobsCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "jobs", Description: "Create, inspect, transition, evaluate, and report transformation jobs", Subcommands: []cliapp.Command{
		{Name: "create", Description: "Create a durable job from a validated plan", Usage: "resource-model-forge jobs create --plan PATH [--root PATH] [--json]", Run: func(args []string) error { return runJobsCreate(deps, args) }},
		{Name: "list", Description: "List durable jobs", Usage: "resource-model-forge jobs list [--root PATH] [--json]", Run: func(args []string) error { return runJobsList(deps, args) }},
		{Name: "get", Description: "Show one job and its event history", Usage: "resource-model-forge jobs get <id> [--root PATH] [--json]", Run: func(args []string) error { return runJobsGet(deps, args) }},
		{Name: "watch", Description: "Stream new state events and progress notes for one job", Usage: "resource-model-forge jobs watch --id ID [--follow] [--interval 750ms] [--from-event N] [--from-progress N] [--root PATH] [--json]", Run: func(args []string) error { return runJobsWatch(deps, args) }},
		{Name: "logs", Description: "Read or follow the bounded engine logs of one job", Usage: "resource-model-forge jobs logs --id ID [--step STEP] [--tail 200] [--follow] [--root PATH] [--json]", Run: func(args []string) error { return runJobsLogs(deps, args) }},
		{Name: "transition", Description: "Compare-and-swap a job state", Usage: "resource-model-forge jobs transition --id ID --to STATE --reason TEXT [--from STATE] [--receipt-ref PATH --receipt-sha256 HEX] [--root PATH] [--json]", Run: func(args []string) error { return runJobsTransition(deps, args) }},
		{Name: "admit-check", Description: "Print the exact capacity/disk admission commands for a plan", Usage: "resource-model-forge jobs admit-check --id ID [--root PATH] [--write-disk-request PATH] [--json]", Run: func(args []string) error { return runJobsAdmitCheck(deps, args) }},
		{Name: "run", Description: "Execute the admitted plan with its pinned engines and export the artifact", Usage: "resource-model-forge jobs run --id ID [--root PATH] [--dry-run] [--admit] [--resume] [--allow-reclaim] [--lease-ttl 15m] [--verify-digests] [--timeout 2h] [--json]", Run: func(args []string) error { return runJobsRun(deps, args) }},
		{Name: "resume", Description: "Resume an interrupted job from its latest checkpoint", Usage: "resource-model-forge jobs resume --id ID [--admit] [--root PATH] [--verify-digests] [--timeout 2h] [--json]", Run: func(args []string) error { return runJobsResume(deps, args) }},
		{Name: "cancel", Description: "Cancel a non-terminal job", Usage: "resource-model-forge jobs cancel --id ID --reason TEXT [--root PATH] [--json]", Run: func(args []string) error { return runJobsCancel(deps, args) }},
		{Name: "result", Description: "Attach a durable result to an exported job", Usage: "resource-model-forge jobs result --id ID --file PATH [--root PATH] [--json]", Run: func(args []string) error { return runJobsResult(deps, args) }},
		{Name: "evaluate", Description: "Record a held-out result, gate it, and optionally promote", Usage: "resource-model-forge jobs evaluate --id ID --result PATH [--policy PATH] [--fidelity PATH] [--promote] [--root PATH] [--json]", Run: func(args []string) error { return runJobsEvaluate(deps, args) }},
		{Name: "report", Description: "Render a model card for one job", Usage: "resource-model-forge jobs report --id ID [--root PATH]", Run: func(args []string) error { return runJobsReport(deps, args) }},
	}}
}

func runJobsCreate(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs create", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	planPath := fs.String("plan", "", "Plan JSON")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *planPath == "" {
		return errors.New("--plan is required and positional arguments are not accepted")
	}
	plan, err := readPlan(*planPath)
	if err != nil {
		return err
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	record, err := modelvariant.NewRecord(plan, deps.Now())
	if err != nil {
		return err
	}
	if err := store.Create(context.Background(), record); err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, record)
	}
	_, err = fmt.Fprintf(deps.Stdout, "job %s created in state %s\nrecipe: %s\nplan sha256: %s\n", record.JobID, record.State, record.Plan.Recipe.ID, record.PlanSHA256)
	return err
}

func runJobsList(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs list", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("jobs list accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	records, err := store.List(context.Background())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"jobs": records})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-12s %-24s %s\n", "JOB", "STATE", "RECIPE", "CREATED"); err != nil {
		return err
	}
	for _, record := range records {
		if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-12s %-24s %s\n", record.JobID, record.State, record.Plan.Recipe.ID, record.CreatedAt.UTC().Format("2006-01-02T15:04:05Z")); err != nil {
			return err
		}
	}
	return nil
}

func runJobsGet(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs get", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("jobs get requires exactly one job id")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	record, err := store.Get(context.Background(), fs.Arg(0))
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, record)
	}
	if _, err := fmt.Fprintf(deps.Stdout, "job %s\nstate: %s (attempt %d)\nrecipe: %s (%s)\nplan sha256: %s\ncreated: %s\nupdated: %s\n\n", record.JobID, record.State, record.Attempt, record.Plan.Recipe.ID, record.Plan.Recipe.Kind, record.PlanSHA256, record.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"), record.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z")); err != nil {
		return err
	}
	for _, event := range record.Events {
		if _, err := fmt.Fprintf(deps.Stdout, "  %s  %s -> %s  %s\n", event.At.UTC().Format("2006-01-02T15:04:05Z"), emptyDash(string(event.From)), event.To, event.Reason); err != nil {
			return err
		}
	}
	return nil
}

func runJobsTransition(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs transition", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	from := fs.String("from", "", "Expected current state (defaults to the observed state)")
	to := fs.String("to", "", "Target state")
	reason := fs.String("reason", "", "Why the transition happened")
	receiptRef := fs.String("receipt-ref", "", "Optional canonical receipt path")
	receiptSHA := fs.String("receipt-sha256", "", "Receipt digest")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" || *to == "" || *reason == "" {
		return errors.New("--id, --to, and --reason are required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	current := modelvariant.State(*from)
	if current == "" {
		record, err := store.Get(context.Background(), *jobID)
		if err != nil {
			return err
		}
		current = record.State
	}
	record, err := store.Transition(context.Background(), *jobID, current, modelvariant.State(*to), *reason, *receiptRef, *receiptSHA, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, record)
	}
	_, err = fmt.Fprintf(deps.Stdout, "job %s: %s -> %s\n", record.JobID, current, record.State)
	return err
}

type runStepReceipt struct {
	StepID     string   `json:"step_id"`
	Executable string   `json:"executable"`
	Args       []string `json:"args"`
	LogPath    string   `json:"log_path"`
	ExitCode   int      `json:"exit_code"`
	Error      string   `json:"error,omitempty"`
}

type runReceipt struct {
	Schema                string                         `json:"schema"`
	JobID                 string                         `json:"job_id"`
	PlanSHA256            string                         `json:"plan_sha256"`
	Attempt               int                            `json:"attempt"`
	ResumeFrom            string                         `json:"resume_from,omitempty"`
	WorkerID              string                         `json:"worker_id,omitempty"`
	StartedAt             time.Time                      `json:"started_at"`
	StoppedAt             time.Time                      `json:"stopped_at"`
	Toolchain             *modelvariant.ToolchainReceipt `json:"toolchain,omitempty"`
	DatasetFilePins       *modelvariant.FilePin          `json:"dataset_file_pins,omitempty"`
	Steps                 []runStepReceipt               `json:"steps"`
	Output                *modelvariant.ArtifactPin      `json:"output,omitempty"`
	Admission             *admission.Receipt             `json:"admission,omitempty"`
	AdmissionError        string                         `json:"admission_error,omitempty"`
	AdmissionCleanupError string                         `json:"admission_cleanup_error,omitempty"`
	Error                 string                         `json:"error,omitempty"`
}

func datasetFilePinsManifestForPlan(plan modelvariant.Plan) (modelvariant.DatasetFilePinsManifest, error) {
	if plan.Dataset == nil || len(plan.Dataset.Files) == 0 {
		return modelvariant.DatasetFilePinsManifest{}, errors.New("audio CTC job has no pinned dataset files")
	}
	return modelvariant.DatasetFilePinsManifest{
		Schema: "model-forge.dataset-file-pins/v1", PlanSHA256: plan.PlanSHA256,
		DatasetID: plan.Dataset.ID, DatasetRevision: plan.Dataset.Revision,
		DatasetManifestSHA256: plan.Dataset.ManifestSHA256, Split: plan.Dataset.Split,
		Files: append([]modelvariant.FilePin(nil), plan.Dataset.Files...),
	}, nil
}

type capacityClaimPlan struct {
	Kind   string   `json:"kind"`
	Amount int64    `json:"amount"`
	Argv   []string `json:"argv"`
}

type diskRequestPath struct {
	Path      string `json:"path"`
	Role      string `json:"role"`
	PeakBytes int64  `json:"peak_bytes"`
}

type diskRequest struct {
	OwnerID      string            `json:"ownerId"`
	JobID        string            `json:"jobId"`
	ProcessID    int               `json:"processId,omitempty"`
	ProcessStart string            `json:"processStart,omitempty"`
	FloorBytes   int64             `json:"floorBytes"`
	Paths        []diskRequestPath `json:"paths"`
	Note         string            `json:"note,omitempty"`
}

func runJobsAdmitCheck(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs admit-check", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	rootFlag := fs.String("root", "", "Data root override")
	writeDisk := fs.String("write-disk-request", "", "Write the disk-request JSON here")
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
	record, err := store.Get(context.Background(), *jobID)
	if err != nil {
		return err
	}
	plan := record.Plan
	effective, estimate, err := modelvariant.EffectiveCapacity(plan)
	if err != nil {
		return err
	}
	ownerID := "model-forge:" + plan.JobID
	claims := make([]capacityClaimPlan, 0, 3)
	addClaim := func(kind string, amount int64) {
		if amount <= 0 {
			return
		}
		claims = append(claims, capacityClaimPlan{Kind: kind, Amount: amount, Argv: []string{
			"vrooli", "capacity", "claim", "--owner-kind", "op", "--owner-id", ownerID,
			"--resource-kind", kind, "--preferred", fmt.Sprint(amount), "--floor", "0",
			"--priority", "batch", "--require-admission", "--json",
		}})
	}
	addClaim("vram", effective.VRAMPeakBytes)
	addClaim("ram", effective.RAMPeakBytes)
	cpuMilli := effective.CPUMilli
	if cpuMilli == 0 {
		cpuMilli = 4000
	}
	addClaim("cpu", cpuMilli)
	disk := diskRequest{OwnerID: ownerID, JobID: plan.JobID, FloorBytes: 0,
		Note: "Reserve this from the long-running job process and bind processId/processStart there; 'jobs run --admit' does this automatically."}
	for _, path := range plan.Capacity.DiskPaths {
		disk.Paths = append(disk.Paths, diskRequestPath{Path: path.Path, Role: path.Role, PeakBytes: path.PeakBytes})
	}
	diskPath := strings.TrimSpace(*writeDisk)
	if diskPath == "" {
		diskPath = filepath.Join(root, "artifacts", plan.JobID, "disk-request.json")
	}
	if *writeDisk != "" {
		if err := writeJSONFile(diskPath, disk); err != nil {
			return err
		}
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{
			"job_id": plan.JobID, "owner_id": ownerID, "claims": claims,
			"disk_request": disk, "disk_request_path": diskPath,
			"effective_capacity": effective, "capacity_estimate": estimate,
			"note": "Admission is an external owner decision. Run these commands, then run 'jobs run'.",
		})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "job %s admission handoff\n", plan.JobID); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(deps.Stdout, "# estimated peaks (heuristic): ram %d MiB, vram %d MiB, disk %d MiB\n", estimate.RAMPeakBytes>>20, estimate.VRAMPeakBytes>>20, estimate.DiskPeakBytes>>20); err != nil {
		return err
	}
	for _, assumption := range estimate.Assumptions {
		if _, err := fmt.Fprintf(deps.Stdout, "#   %s\n", assumption); err != nil {
			return err
		}
	}
	for _, claim := range claims {
		if _, err := fmt.Fprintf(deps.Stdout, "%s\n", shellJoin(claim.Argv)); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(deps.Stdout, "# disk request: %s\n", diskPath); err != nil {
		return err
	}
	for _, path := range disk.Paths {
		if _, err := fmt.Fprintf(deps.Stdout, "#   %s (%s): %d bytes\n", path.Path, path.Role, path.PeakBytes); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(deps.Stdout, "# Disk reservation must be bound to the long-running job process; 'jobs run --admit' acquires it automatically."); err != nil {
		return err
	}
	_, err = fmt.Fprintln(deps.Stdout, "# After every claim is granted, run: resource-model-forge jobs run --id "+plan.JobID)
	return err
}

func shellJoin(argv []string) string {
	parts := make([]string, 0, len(argv))
	for _, arg := range argv {
		parts = append(parts, shellQuote(arg))
	}
	return strings.Join(parts, " ")
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	if !strings.ContainsAny(value, " \t\n'\"\\$`&|;<>()*?[]{}!") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func runJobsResume(deps Deps, args []string) error {
	return runJobsRun(deps, append([]string{"--resume"}, args...))
}

func appendJobProgress(deps Deps, store modelvariant.Store, jobID string, event modelvariant.ProgressEvent) {
	publisher, ok := store.(modelvariant.ProgressStore)
	if !ok {
		return
	}
	if _, err := publisher.AppendProgress(context.Background(), jobID, event, deps.Now()); err != nil && !errors.Is(err, modelvariant.ErrProgressFull) {
		fmt.Fprintf(deps.Stderr, "progress: %v\n", err)
	}
}

func runJobsRun(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs run", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	rootFlag := fs.String("root", "", "Data root override")
	dryRun := fs.Bool("dry-run", false, "Print the exact commands without executing")
	verifyDigests := fs.Bool("verify-digests", false, "Rehash inputs before execution (slow)")
	timeout := fs.Duration("timeout", 0, "Optional execution timeout")
	autoAdmit := fs.Bool("admit", false, "Acquire capacity leases for a planned or interrupted job before running")
	resume := fs.Bool("resume", false, "Resume an interrupted job from its latest checkpoint")
	requirePinnedTools := fs.Bool("require-pinned-tools", false, "Refuse to run when the plan has no executable digests")
	workerID := fs.String("worker", "", "Worker id; required when the job has an active assignment")
	allowReclaim := fs.Bool("allow-reclaim", false, "Allow the capacity owner to reclaim another owner's claims")
	leaseTTL := fs.Duration("lease-ttl", admission.DefaultTTL, "Capacity lease TTL")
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
	if record.State == modelvariant.StateInterrupted && !*resume {
		return fmt.Errorf("job %s is interrupted; pass --resume to continue from its latest checkpoint", *jobID)
	}
	if record.State != modelvariant.StatePlanned && record.State != modelvariant.StateAdmitted && record.State != modelvariant.StateInterrupted {
		return fmt.Errorf("job %s is %s; run requires planned, admitted, or resumable interrupted state", *jobID, record.State)
	}
	plan := record.Plan
	pinnedTools, unpinnedTools, err := modelvariant.VerifyPinnedTools(plan)
	if err != nil {
		return fmt.Errorf("toolchain verification failed: %w", err)
	}
	if *requirePinnedTools && pinnedTools == 0 {
		return errors.New("plan has no pinned tool executables; run `plans pin-tools` first")
	}
	resumeFrom := ""
	if record.State == modelvariant.StateInterrupted {
		checkpoint, err := modelvariant.FindResumeCheckpoint(plan)
		if err != nil {
			return err
		}
		resumeFrom = checkpoint
	}
	claimedWorker := ""
	if !*dryRun {
		assignment, assigned, err := worker.LoadAssignment(root, *jobID)
		if err != nil {
			return err
		}
		if assigned && assignment.State != "released" {
			if strings.TrimSpace(*workerID) == "" {
				return fmt.Errorf("job %s is assigned to worker %s; pass --worker %s or release the assignment", *jobID, assignment.WorkerID, assignment.WorkerID)
			}
			if *workerID != assignment.WorkerID {
				return fmt.Errorf("job %s is assigned to worker %s, not %s", *jobID, assignment.WorkerID, *workerID)
			}
			if _, err := worker.Claim(root, *jobID, *workerID, deps.Now()); err != nil {
				return err
			}
			claimedWorker = *workerID
			defer func() {
				if _, releaseErr := worker.Release(root, *jobID, deps.Now()); releaseErr != nil {
					fmt.Fprintf(deps.Stderr, "worker assignment release: %v\n", releaseErr)
				}
			}()
		} else if strings.TrimSpace(*workerID) != "" {
			return fmt.Errorf("job %s has no active worker assignment; run `workers dispatch` first", *jobID)
		}
	}
	if err := modelvariant.VerifyPlanFiles(plan, *verifyDigests); err != nil {
		return err
	}
	artifactDir := filepath.Join(root, "artifacts", plan.JobID)
	datasetFilePinsPath := filepath.Join(artifactDir, "dataset-file-pins.json")
	invocations := make([]modelvariant.Invocation, 0, len(plan.Steps))
	for _, step := range plan.Steps {
		invocation, err := deps.Registry.BuildStepWithOptions(plan, step, modelvariant.StepOptions{
			ResumeFrom: resumeFrom, DatasetFilePinsPath: datasetFilePinsPath,
			Env: stepToolEnvironment(deps, step),
		})
		if err != nil {
			return fmt.Errorf("step %s is not executable: %w", step.ID, err)
		}
		invocations = append(invocations, invocation)
	}
	if *dryRun {
		if *asJSON {
			return writeJSON(deps.Stdout, map[string]any{"job_id": plan.JobID, "plan_sha256": plan.PlanSHA256, "invocations": invocations})
		}
		for _, invocation := range invocations {
			if _, err := fmt.Fprintf(deps.Stdout, "%s", invocation.Executable); err != nil {
				return err
			}
			for _, arg := range invocation.Args {
				if _, err := fmt.Fprintf(deps.Stdout, " %s", arg); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintln(deps.Stdout); err != nil {
				return err
			}
		}
		return nil
	}

	if (record.State == modelvariant.StatePlanned || record.State == modelvariant.StateInterrupted) && !*autoAdmit {
		return fmt.Errorf("job %s is %s; pass --admit to acquire capacity or transition it to admitted externally", *jobID, record.State)
	}

	runCtx := ctx
	cancel := func() {}
	if *timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, *timeout)
	}
	defer cancel()
	runCtx, stop := signal.NotifyContext(runCtx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	runCtx, cancelRun := context.WithCancel(runCtx)
	defer cancelRun()

	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		return err
	}
	var datasetFilePinsReceipt *modelvariant.FilePin
	if plan.Recipe.Kind == modelvariant.KindAudioCTCLoRA {
		pins, err := datasetFilePinsManifestForPlan(plan)
		if err != nil {
			return err
		}
		if err := writeJSONFile(datasetFilePinsPath, pins); err != nil {
			return fmt.Errorf("write runtime dataset file-pins manifest: %w", err)
		}
		sha, err := fileSHA256(datasetFilePinsPath)
		if err != nil {
			return err
		}
		info, err := os.Stat(datasetFilePinsPath)
		if err != nil {
			return err
		}
		datasetFilePinsReceipt = &modelvariant.FilePin{Path: datasetFilePinsPath, SHA256: sha, Bytes: info.Size()}
	}
	var lease *admission.Lease
	if *autoAdmit && (record.State == modelvariant.StatePlanned || record.State == modelvariant.StateInterrupted) {
		runner := admission.Runner(admission.CLIRunner{Binary: deps.Getenv("VROOLI_BIN")})
		if deps.Admission != nil {
			runner = deps.Admission
		}
		diskJobID := plan.JobID
		if record.State == modelvariant.StateInterrupted {
			// The capacity ledger keeps a completed disk row under the original
			// owner/job key, so a resumed attempt needs a distinct reservation id.
			diskJobID = fmt.Sprintf("%s-attempt-%d", plan.JobID, record.Attempt+1)
		}
		acquired, err := admission.Acquire(runCtx, plan, admission.Options{
			Root: root, Runner: runner,
			TTL: *leaseTTL, AllowReclaim: *allowReclaim, Now: deps.Now,
			DiskJobID: diskJobID,
		})
		if err != nil {
			return err
		}
		lease = acquired
		admissionReceiptPath := filepath.Join(artifactDir, "admission-receipt.json")
		if err := lease.WriteReceipt(admissionReceiptPath); err != nil {
			_ = settleAdmission(context.WithoutCancel(ctx), lease)
			return err
		}
		sha, err := fileSHA256(admissionReceiptPath)
		if err != nil {
			_ = settleAdmission(context.WithoutCancel(ctx), lease)
			return err
		}
		if record.State == modelvariant.StateInterrupted {
			reason := "resumed after interruption"
			if resumeFrom != "" {
				reason += " from " + resumeFrom
			}
			record, err = store.ResumeInterrupted(runCtx, *jobID, reason, admissionReceiptPath, sha, deps.Now())
		} else {
			record, err = store.Transition(runCtx, *jobID, modelvariant.StatePlanned, modelvariant.StateAdmitted, "capacity leases acquired", admissionReceiptPath, sha, deps.Now())
		}
		if err != nil {
			_ = settleAdmission(context.WithoutCancel(ctx), lease)
			return err
		}
		appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
			Kind: modelvariant.ProgressStarted, Message: "capacity leases acquired", Percent: 5,
		})
	}
	if lease != nil {
		defer func() {
			_ = settleAdmission(context.WithoutCancel(ctx), lease)
		}()
	}
	if record.State != modelvariant.StateAdmitted {
		return fmt.Errorf("job %s is %s; run requires an admitted job", *jobID, record.State)
	}

	stopHeartbeat := func() {}
	lossCh := make(chan error, 1)
	if lease != nil {
		stopHeartbeat = lease.Maintain(runCtx, func(err error) {
			select {
			case lossCh <- err:
			default:
			}
			cancelRun()
		})
		defer stopHeartbeat()
	}

	record, err = store.Transition(runCtx, *jobID, modelvariant.StateAdmitted, modelvariant.StateRunning, "engine started", "", "", deps.Now())
	if err != nil {
		return err
	}
	startMessage := "engine started"
	if resumeFrom != "" {
		startMessage = fmt.Sprintf("engine started attempt %d from %s", record.Attempt, resumeFrom)
	}
	appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
		Kind: modelvariant.ProgressStarted, Message: startMessage, Percent: 10,
	})
	if claimedWorker != "" {
		appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
			Kind: modelvariant.ProgressNotice, Message: "claimed by worker " + claimedWorker, Percent: 12,
		})
	}
	receipt := runReceipt{
		Schema: "model-forge.run-receipt/v1", JobID: plan.JobID, PlanSHA256: plan.PlanSHA256,
		Attempt: record.Attempt, ResumeFrom: resumeFrom, WorkerID: claimedWorker, StartedAt: deps.Now(),
		DatasetFilePins: datasetFilePinsReceipt,
	}
	if lease != nil {
		current := lease.Receipt()
		receipt.Admission = &current
	}
	toolchain, toolchainErr := modelvariant.BuildToolchainReceipt(plan, deps.Registry, deps.Env, runtime.GOOS+"/"+runtime.GOARCH, detectGPU(deps, false, false), deps.Now())
	if toolchainErr == nil {
		receipt.Toolchain = &toolchain
		if err := writeJSONFile(filepath.Join(artifactDir, "toolchain-receipt.json"), toolchain); err != nil {
			return err
		}
	} else if *requirePinnedTools {
		return fmt.Errorf("build toolchain receipt: %w", toolchainErr)
	}
	if pinnedTools > 0 {
		appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
			Kind: modelvariant.ProgressNotice, Message: fmt.Sprintf("verified %d pinned tool executable(s)", pinnedTools), Percent: 8,
		})
	} else if len(unpinnedTools) > 0 {
		appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
			Kind: modelvariant.ProgressNotice, Message: "unpinned tools: " + strings.Join(unpinnedTools, ", "), Percent: 8,
		})
	}
	var runErr error
	for index, invocation := range invocations {
		step := plan.Steps[index]
		if err := os.MkdirAll(invocation.WorkDir, 0o700); err != nil {
			runErr = err
			break
		}
		logPath := filepath.Join(artifactDir, fmt.Sprintf("%02d-%s.log", index, step.ID))
		logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			runErr = err
			break
		}
		stepReceipt := runStepReceipt{StepID: step.ID, Executable: invocation.Executable, Args: invocation.Args, LogPath: logPath}
		startPercent := 10
		if len(invocations) > 0 {
			startPercent += (index * 80) / len(invocations)
		}
		appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
			Kind: modelvariant.ProgressStep, StepID: step.ID, Percent: startPercent,
			Message: "starting " + step.Operation,
		})
		stepStarted := deps.Now()
		command := exec.CommandContext(runCtx, invocation.Executable, invocation.Args...)
		command.Dir = invocation.WorkDir
		command.Env = append(os.Environ(), invocation.Env...)
		command.Stdout = io.MultiWriter(logFile, deps.Stderr)
		command.Stderr = io.MultiWriter(logFile, deps.Stderr)
		runErr = command.Run()
		_ = logFile.Close()
		if runErr != nil {
			stepReceipt.ExitCode = -1
			var exitErr *exec.ExitError
			if errors.As(runErr, &exitErr) {
				stepReceipt.ExitCode = exitErr.ExitCode()
			}
			stepReceipt.Error = runErr.Error()
			receipt.Steps = append(receipt.Steps, stepReceipt)
			appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
				Kind: modelvariant.ProgressError, StepID: step.ID, Percent: startPercent,
				Message: "step " + step.ID + " failed: " + runErr.Error(),
			})
			break
		}
		receipt.Steps = append(receipt.Steps, stepReceipt)
		finishPercent := 10
		if len(invocations) > 0 {
			finishPercent += ((index + 1) * 80) / len(invocations)
		}
		appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
			Kind: modelvariant.ProgressStep, StepID: step.ID, Percent: finishPercent,
			Message: fmt.Sprintf("completed %s in %s", step.Operation, deps.Now().Sub(stepStarted).Round(time.Second)),
		})
	}
	stopHeartbeat()
	var heartbeatErr error
	select {
	case heartbeatErr = <-lossCh:
	default:
	}
	receipt.StoppedAt = deps.Now()
	if heartbeatErr != nil {
		receipt.AdmissionError = heartbeatErr.Error()
		if runErr == nil {
			runErr = fmt.Errorf("capacity lease lost: %w", heartbeatErr)
		}
	}
	if lease != nil {
		if settleErr := settleAdmission(context.WithoutCancel(ctx), lease); settleErr != nil {
			receipt.AdmissionCleanupError = settleErr.Error()
		}
		current := lease.Receipt()
		receipt.Admission = &current
	}
	if runErr != nil {
		receipt.Error = runErr.Error()
		receiptPath := filepath.Join(artifactDir, "run-receipt.json")
		if err := writeJSONFile(receiptPath, receipt); err != nil {
			return errors.Join(runErr, err)
		}
		sha, err := fileSHA256(receiptPath)
		if err != nil {
			return errors.Join(runErr, err)
		}
		target := modelvariant.StateFailed
		reason := "engine failed: " + runErr.Error()
		if heartbeatErr != nil {
			target = modelvariant.StateInterrupted
			reason = "capacity lease lost: " + heartbeatErr.Error()
		} else if runCtx.Err() != nil {
			target = modelvariant.StateInterrupted
			reason = "engine interrupted: " + runCtx.Err().Error()
		}
		if _, transitionErr := store.Transition(ctx, *jobID, modelvariant.StateRunning, target, reason, receiptPath, sha, deps.Now()); transitionErr != nil {
			return errors.Join(runErr, transitionErr)
		}
		return runErr
	}

	output, err := collectArtifact(plan)
	if err != nil {
		receipt.Error = "artifact collection failed: " + err.Error()
		receipt.StoppedAt = deps.Now()
		receiptPath := filepath.Join(artifactDir, "run-receipt.json")
		if writeErr := writeJSONFile(receiptPath, receipt); writeErr != nil {
			return errors.Join(err, writeErr)
		}
		sha, shaErr := fileSHA256(receiptPath)
		if shaErr != nil {
			return errors.Join(err, shaErr)
		}
		if _, transitionErr := store.Transition(ctx, *jobID, modelvariant.StateRunning, modelvariant.StateFailed, receipt.Error, receiptPath, sha, deps.Now()); transitionErr != nil {
			return errors.Join(err, transitionErr)
		}
		return err
	}
	receipt.Output = &output
	receiptPath := filepath.Join(artifactDir, "run-receipt.json")
	if err := writeJSONFile(receiptPath, receipt); err != nil {
		return err
	}
	sha, err := fileSHA256(receiptPath)
	if err != nil {
		return err
	}
	record, err = store.Transition(ctx, *jobID, modelvariant.StateRunning, modelvariant.StateExported, "artifact exported", receiptPath, sha, deps.Now())
	if err != nil {
		return err
	}
	appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
		Kind: modelvariant.ProgressExported, Message: fmt.Sprintf("exported %d artifact files", len(output.Files)), Percent: 100,
	})
	result := modelvariant.JobResult{Status: "exported", Artifact: &output, Message: "run receipt " + receiptPath}
	record, err = store.SetResult(ctx, *jobID, result, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"job": record, "artifact": output, "receipt": receiptPath})
	}
	_, err = fmt.Fprintf(deps.Stdout, "job %s exported\nartifact: %d files\nreceipt: %s\n", record.JobID, len(output.Files), receiptPath)
	return err
}

func settleAdmission(parent context.Context, lease *admission.Lease) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	return lease.Settle(ctx)
}

func collectArtifact(plan modelvariant.Plan) (modelvariant.ArtifactPin, error) {
	info, err := os.Lstat(plan.Output.Path)
	if err != nil {
		return modelvariant.ArtifactPin{}, fmt.Errorf("exported artifact is unavailable: %w", err)
	}
	var files []modelvariant.FilePin
	if info.IsDir() {
		err := filepath.WalkDir(plan.Output.Path, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if path != plan.Output.Path && strings.HasPrefix(entry.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			if len(files) >= 512 {
				return errors.New("exported artifact has more than 512 files; split or package it before export")
			}
			pin, err := filePinFor(path)
			if err != nil {
				return err
			}
			files = append(files, pin)
			return nil
		})
		if err != nil {
			return modelvariant.ArtifactPin{}, err
		}
	} else {
		if !info.Mode().IsRegular() {
			return modelvariant.ArtifactPin{}, errors.New("exported artifact must be a regular file or directory")
		}
		pin, err := filePinFor(plan.Output.Path)
		if err != nil {
			return modelvariant.ArtifactPin{}, err
		}
		files = []modelvariant.FilePin{pin}
	}
	if len(files) == 0 {
		return modelvariant.ArtifactPin{}, errors.New("exported artifact contains no regular files")
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	artifact := modelvariant.ArtifactPin{
		ModelID:  plan.JobID,
		Source:   "model-forge://" + plan.ExperimentID + "/" + plan.ArmID,
		Revision: plan.PlanSHA256,
		Format:   plan.Output.Format,
		Files:    files,
		Rights:   plan.Rights,
	}
	if err := modelvariant.ValidateArtifactPin(artifact); err != nil {
		return modelvariant.ArtifactPin{}, err
	}
	return artifact, nil
}

func filePinFor(path string) (modelvariant.FilePin, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return modelvariant.FilePin{}, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return modelvariant.FilePin{}, fmt.Errorf("%s is not a regular non-symlink file", path)
	}
	sha, err := fileSHA256(path)
	if err != nil {
		return modelvariant.FilePin{}, err
	}
	return modelvariant.FilePin{Path: path, SHA256: sha, Bytes: info.Size()}, nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func runJobsCancel(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs cancel", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	reason := fs.String("reason", "", "Why the job was cancelled")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" || *reason == "" {
		return errors.New("--id and --reason are required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	current, err := store.Get(context.Background(), *jobID)
	if err != nil {
		return err
	}
	if current.State.Terminal() {
		return fmt.Errorf("job %s is already terminal in state %s", *jobID, current.State)
	}
	record, err := store.Transition(context.Background(), *jobID, current.State, modelvariant.StateCancelled, *reason, "", "", deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, record)
	}
	_, err = fmt.Fprintf(deps.Stdout, "job %s cancelled (%s)\n", record.JobID, record.State)
	return err
}

func runJobsResult(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs result", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	resultPath := fs.String("file", "", "Job result JSON")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" || *resultPath == "" {
		return errors.New("--id and --file are required and positional arguments are not accepted")
	}
	var result modelvariant.JobResult
	if err := readJSON(*resultPath, &result); err != nil {
		return err
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	record, err := store.SetResult(context.Background(), *jobID, result, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, record)
	}
	_, err = fmt.Fprintf(deps.Stdout, "result attached to job %s\n", record.JobID)
	return err
}

func runJobsEvaluate(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs evaluate", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	resultPath := fs.String("result", "", "Evaluation result JSON")
	policyPath := fs.String("policy", "", "Optional gate policy JSON")
	fidelityPath := fs.String("fidelity", "", "Optional artifact fidelity receipt for a preservation recipe")
	promote := fs.Bool("promote", false, "Promote to qualified when the gate passes")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" || *resultPath == "" {
		return errors.New("--id and --result are required and positional arguments are not accepted")
	}
	var evaluation modelvariant.EvaluationResult
	if err := readJSON(*resultPath, &evaluation); err != nil {
		return err
	}
	if strings.TrimSpace(*fidelityPath) != "" {
		fidelity, err := loadFidelityEvidence(*fidelityPath)
		if err != nil {
			return err
		}
		evaluation.Fidelity = fidelity
	}
	if err := modelvariant.ValidateEvaluation(evaluation); err != nil {
		return err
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
	if record.State != modelvariant.StateExported && record.State != modelvariant.StateEvaluated {
		return fmt.Errorf("job %s is %s; evaluate requires exported or evaluated", *jobID, record.State)
	}
	// The result must describe the artifact this job actually exported. Without
	// this check an operator could attach a held-out result from a different
	// run with a different digest.
	if record.Result != nil && record.Result.Artifact != nil && len(record.Result.Artifact.Files) > 0 {
		matched := false
		for _, file := range record.Result.Artifact.Files {
			if file.SHA256 == evaluation.CandidateDigest {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("evaluation candidate digest %s is not an exported artifact of job %s", evaluation.CandidateDigest, *jobID)
		}
	}
	policy := modelvariant.GatePolicyFor(record.Plan)
	if *policyPath != "" {
		if err := readJSON(*policyPath, &policy); err != nil {
			return err
		}
	}
	decision, err := modelvariant.Gate(evaluation, record.Plan, policy)
	if err != nil {
		return err
	}
	result := modelvariant.JobResult{Status: "evaluated", Evaluation: &evaluation}
	if record.Result != nil {
		result.Artifact = record.Result.Artifact
		result.Message = record.Result.Message
	}
	record, err = store.SetResult(ctx, *jobID, result, deps.Now())
	if err != nil {
		return err
	}
	if record.State == modelvariant.StateExported {
		record, err = store.Transition(ctx, *jobID, modelvariant.StateExported, modelvariant.StateEvaluated, "held-out result recorded", "", "", deps.Now())
		if err != nil {
			return err
		}
		appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
			Kind: modelvariant.ProgressNotice, Message: "held-out result recorded", Percent: 90,
		})
	}
	if !decision.Pass {
		if record.State == modelvariant.StateEvaluated {
			record, err = store.Transition(ctx, *jobID, modelvariant.StateEvaluated, modelvariant.StateRejected, "gate rejected: "+modelvariant.GateReasonSummary(decision), "", "", deps.Now())
			if err != nil {
				return err
			}
			appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
				Kind: modelvariant.ProgressNotice, Message: "gate rejected: " + modelvariant.GateReasonSummary(decision), Percent: 100,
			})
		}
	} else if *promote && record.State == modelvariant.StateEvaluated {
		record, err = store.Transition(ctx, *jobID, modelvariant.StateEvaluated, modelvariant.StateQualified, "gate passed: "+modelvariant.GateReasonSummary(decision), "", "", deps.Now())
		if err != nil {
			return err
		}
		appendJobProgress(deps, store, *jobID, modelvariant.ProgressEvent{
			Kind: modelvariant.ProgressNotice, Message: "gate passed and job qualified", Percent: 100,
		})
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"job": record, "gate": decision})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "job %s: gate pass=%t\n", record.JobID, decision.Pass); err != nil {
		return err
	}
	if len(decision.Reasons) > 0 {
		for _, reason := range decision.Reasons {
			if _, err := fmt.Fprintf(deps.Stdout, "  reason: %s\n", reason); err != nil {
				return err
			}
		}
	}
	_, err = fmt.Fprintf(deps.Stdout, "state: %s\n", record.State)
	return err
}

func runJobsReport(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs report", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	rootFlag := fs.String("root", "", "Data root override")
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
	record, err := store.Get(context.Background(), *jobID)
	if err != nil {
		return err
	}
	return modelvariant.RenderModelCard(deps.Stdout, record, deps.Registry, deps.Env)
}

func emptyDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}
