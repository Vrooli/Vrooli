package forge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/worker"
)

func workersCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "workers", Description: "Register execution hosts and dispatch jobs over the shared data root", Subcommands: []cliapp.Command{
		{Name: "register", Description: "Register or refresh a worker", Usage: "resource-model-forge workers register --id ID [--hostname NAME] [--platform OS/ARCH] [--gpu-count N] [--runtime DIGEST] [--slots N] [--label LABEL ...] [--ttl 120s] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersRegister(deps, args) }},
		{Name: "heartbeat", Description: "Refresh a worker lease", Usage: "resource-model-forge workers heartbeat --id ID [--ttl 120s] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersHeartbeat(deps, args) }},
		{Name: "list", Description: "List workers and their liveness", Usage: "resource-model-forge workers list [--prune] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersList(deps, args) }},
		{Name: "show", Description: "Show one worker", Usage: "resource-model-forge workers show --id ID [--root PATH] [--json]", Run: func(args []string) error { return runWorkersShow(deps, args) }},
		{Name: "drain", Description: "Stop advertising a worker for new assignments", Usage: "resource-model-forge workers drain --id ID [--root PATH] [--json]", Run: func(args []string) error { return runWorkersDrain(deps, args) }},
		{Name: "dispatch", Description: "Assign a job to a worker", Usage: "resource-model-forge workers dispatch --job ID --worker ID [--ttl 2m] [--force] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersDispatch(deps, args) }},
		{Name: "release", Description: "Release a job's worker assignment", Usage: "resource-model-forge workers release --job ID [--root PATH] [--json]", Run: func(args []string) error { return runWorkersRelease(deps, args) }},
		{Name: "assignments", Description: "List job assignments", Usage: "resource-model-forge workers assignments [--root PATH] [--json]", Run: func(args []string) error { return runWorkersAssignments(deps, args) }},
		{Name: "schedule", Description: "Schedule a job onto a capability-matching worker", Usage: "resource-model-forge workers schedule --job ID [--worker ID] [--require-label LABEL ...] [--min-gpu N] [--platform OS/ARCH] [--runtime DIGEST] [--coordinator URL --token TOKEN] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersSchedule(deps, args) }},
		{Name: "serve", Description: "Run the authenticated HTTP worker coordinator", Usage: "resource-model-forge workers serve --token TOKEN [--addr 127.0.0.1:18099] [--root PATH]", Run: func(args []string) error { return runWorkersServe(deps, args) }},
		{Name: "join", Description: "Join a coordinator as a remote execution agent", Usage: "resource-model-forge workers join --coordinator URL --token TOKEN --id ID [--runtime-bundle FILE] [--runtime-root PATH] [--slots N] [--label LABEL ...] [--gpu-count N] [--once] [--remote] [--work-root PATH] [--admit] [--allow-reclaim] [--root PATH]", Run: func(args []string) error { return runWorkersJoin(deps, args) }},
		{Name: "collect", Description: "Collect a worker's uploaded artifacts and verify them locally", Usage: "resource-model-forge workers collect --job ID [--out DIR] [--coordinator URL --token TOKEN] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersCollect(deps, args) }},
		{Name: "result", Description: "Show a worker's reported result manifest", Usage: "resource-model-forge workers result --job ID [--coordinator URL --token TOKEN] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersResult(deps, args) }},
		{Name: "publish-tools", Description: "Publish a job's pinned executables into the coordinator blob store", Usage: "resource-model-forge workers publish-tools --job ID [--root PATH] [--json]", Run: func(args []string) error { return runWorkersPublishTools(deps, args) }},
		{Name: "publish-runtime", Description: "Describe a Python/engine runtime and publish its relocatable archive by digest", Usage: "resource-model-forge workers publish-runtime [--python PATH] [--archive FILE] [--package NAME=VERSION ...] [--engine NAME=VERSION ...] [--env KEY=VALUE ...] [--out FILE] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersPublishRuntime(deps, args) }},
		{Name: "verify-runtime", Description: "Fetch, verify, extract, and probe a runtime bundle on this host", Usage: "resource-model-forge workers verify-runtime --bundle FILE [--runtime-root PATH] [--coordinator URL --token TOKEN] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersVerifyRuntime(deps, args) }},
		{Name: "runtimes", Description: "List the managed runtime-bundle catalog", Usage: "resource-model-forge workers runtimes [--root PATH] [--json]", Run: func(args []string) error { return runWorkersRuntimes(deps, args) }},
		{Name: "outbox", Description: "List results waiting for a coordinator", Usage: "resource-model-forge workers outbox [--root PATH] [--json]", Run: func(args []string) error { return runWorkersOutbox(deps, args) }},
		{Name: "flush-outbox", Description: "Retry pending worker results against a coordinator", Usage: "resource-model-forge workers flush-outbox --coordinator URL --token TOKEN [--root PATH] [--json]", Run: func(args []string) error { return runWorkersFlushOutbox(deps, args) }},
	}}
}

func runWorkersRegister(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers register", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Worker id")
	hostname := fs.String("hostname", "", "Worker hostname")
	platform := fs.String("platform", runtime.GOOS+"/"+runtime.GOARCH, "Host platform as OS/ARCH")
	gpuCount := fs.Int("gpu-count", 0, "GPU count")
	runtimeDigest := fs.String("runtime", "", "Materialized runtime bundle digest")
	slots := fs.Int("slots", 1, "Maximum concurrent assignments (default 1 for GPU safety)")
	ttl := fs.Duration("ttl", worker.DefaultTTL, "Lease duration")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	var labels multiFlag
	fs.Var(&labels, "label", "Repeatable worker label")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	host := strings.TrimSpace(*hostname)
	if host == "" {
		host, _ = os.Hostname()
	}
	if digest := strings.TrimSpace(*runtimeDigest); digest != "" {
		label := worker.RuntimeLabel(digest)
		found := false
		for _, existing := range labels {
			if existing == label {
				found = true
				break
			}
		}
		if !found {
			labels = append(labels, label)
		}
	}
	registered, err := worker.Register(root, worker.Worker{
		ID: *id, Hostname: host, Platform: *platform, Labels: labels,
		GPUCount: *gpuCount, Runtime: *runtimeDigest, Slots: *slots, TTLSeconds: int((*ttl) / time.Second),
	}, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, registered)
	}
	_, err = fmt.Fprintf(deps.Stdout, "worker %s registered\nexpires: %s\nplatform: %s\ngpus: %d\nslots: %d\nruntime: %s\nlabels: %s\n", registered.ID, registered.ExpiresAt.Format(time.RFC3339), registered.Platform, registered.GPUCount, registered.SlotsOrDefault(), runtimeLabel(registered.Runtime), strings.Join(registered.Labels, ", "))
	return err
}

func runWorkersHeartbeat(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers heartbeat", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Worker id")
	ttl := fs.Duration("ttl", worker.DefaultTTL, "Lease duration")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	heartbeat, err := worker.Heartbeat(root, *id, *ttl, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, heartbeat)
	}
	_, err = fmt.Fprintf(deps.Stdout, "worker %s heartbeat at %s expires %s\n", heartbeat.ID, heartbeat.LastHeartbeat.Format(time.RFC3339), heartbeat.ExpiresAt.Format(time.RFC3339))
	return err
}

func runWorkersList(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers list", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	prune := fs.Bool("prune", false, "Remove expired worker records")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("workers list accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	workers, err := worker.List(root, deps.Now(), *prune)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"workers": workers})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-20s %-12s %-16s %-6s %s\n", "WORKER", "STATE", "PLATFORM", "GPUS", "EXPIRES"); err != nil {
		return err
	}
	for _, item := range workers {
		if _, err := fmt.Fprintf(deps.Stdout, "%-20s %-12s %-16s %-6d %s\n", item.ID, item.State, item.Platform, item.GPUCount, item.ExpiresAt.Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return nil
}

func runWorkersShow(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers show", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Worker id")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	item, err := worker.Get(root, *id, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, item)
	}
	_, err = fmt.Fprintf(deps.Stdout, "worker %s\nhostname: %s\nplatform: %s\nstate: %s\ngpus: %d\nslots: %d\nruntime: %s\nlabels: %s\nexpires: %s\n", item.ID, item.Hostname, item.Platform, item.State, item.GPUCount, item.SlotsOrDefault(), runtimeLabel(item.Runtime), strings.Join(item.Labels, ", "), item.ExpiresAt.Format(time.RFC3339))
	return err
}

func runWorkersDrain(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers drain", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Worker id")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*id) == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	item, err := worker.SetState(root, *id, "draining", deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, item)
	}
	_, err = fmt.Fprintf(deps.Stdout, "worker %s is draining\n", item.ID)
	return err
}

func runWorkersDispatch(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers dispatch", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "Job id")
	workerID := fs.String("worker", "", "Worker id")
	ttl := fs.Duration("ttl", 2*time.Minute, "Assignment lease")
	force := fs.Bool("force", false, "Reassign an active job")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" || *workerID == "" {
		return errors.New("--job and --worker are required and positional arguments are not accepted")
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
	assignment, err := worker.Dispatch(root, worker.Assignment{
		JobID: *jobID, WorkerID: *workerID, PlanSHA256: record.PlanSHA256, Role: record.Plan.Role,
	}, *ttl, *force, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, assignment)
	}
	_, err = fmt.Fprintf(deps.Stdout, "job %s assigned to worker %s until %s\n", assignment.JobID, assignment.WorkerID, assignment.ExpiresAt.Format(time.RFC3339))
	return err
}

func runWorkersRelease(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers release", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "Job id")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" {
		return errors.New("--job is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	assignment, err := worker.Release(root, *jobID, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, assignment)
	}
	_, err = fmt.Fprintf(deps.Stdout, "job %s assignment released\n", assignment.JobID)
	return err
}

func runWorkersAssignments(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers assignments", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("workers assignments accepts no positional arguments")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	assignments, err := worker.ListAssignments(root, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"assignments": assignments})
	}
	if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-20s %-10s %s\n", "JOB", "WORKER", "STATE", "EXPIRES"); err != nil {
		return err
	}
	for _, assignment := range assignments {
		if _, err := fmt.Fprintf(deps.Stdout, "%-28s %-20s %-10s %s\n", assignment.JobID, assignment.WorkerID, assignment.State, assignment.ExpiresAt.Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return nil
}

func runWorkersSchedule(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers schedule", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "Job id")
	workerID := fs.String("worker", "", "Pin the assignment to one worker")
	platform := fs.String("platform", "", "Required platform prefix, for example linux")
	minGPU := fs.Int("min-gpu", 0, "Minimum GPU count")
	runtimeDigest := fs.String("runtime", "", "Required materialized runtime bundle digest")
	ttl := fs.Duration("ttl", 2*time.Minute, "Assignment lease")
	coordinator := fs.String("coordinator", "", "Coordinator URL; omit to schedule in the local root")
	token := fs.String("token", "", "Coordinator bearer token")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	var labels multiFlag
	fs.Var(&labels, "require-label", "Repeatable required worker label")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*jobID) == "" {
		return errors.New("--job is required and positional arguments are not accepted")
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
	if strings.TrimSpace(*runtimeDigest) == "" {
		*runtimeDigest = record.Plan.WorkerRuntimeSHA256
	}
	requirements := worker.Requirements{WorkerID: *workerID, Labels: labels, MinGPU: *minGPU, Platform: *platform, Runtime: *runtimeDigest}
	assignment := worker.Assignment{JobID: *jobID, PlanSHA256: record.PlanSHA256, Role: record.Plan.Role}
	var scheduled worker.Assignment
	if strings.TrimSpace(*coordinator) != "" {
		client, clientErr := worker.NewClient(*coordinator, *token)
		if clientErr != nil {
			return clientErr
		}
		scheduled, err = client.Schedule(context.Background(), assignment, requirements, *ttl)
	} else {
		scheduled, err = worker.Schedule(root, assignment, requirements, *ttl, deps.Now())
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, scheduled)
	}
	_, err = fmt.Fprintf(deps.Stdout, "job %s scheduled on worker %s until %s\n", scheduled.JobID, scheduled.WorkerID, scheduled.ExpiresAt.Format(time.RFC3339))
	return err
}

func runWorkersServe(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers serve", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	addr := fs.String("addr", "127.0.0.1:18099", "Listen address")
	token := fs.String("token", "", "Required bearer token (16+ characters)")
	rootFlag := fs.String("root", "", "Data root override")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*token) == "" {
		return errors.New("--token is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	server, err := worker.NewServer(root, *token)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	_, _ = fmt.Fprintf(deps.Stdout, "worker coordinator listening on %s (root %s)\n", *addr, root)
	return server.ListenAndServe(ctx, *addr)
}

func runWorkersJoin(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers join", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	coordinator := fs.String("coordinator", "", "Coordinator URL")
	token := fs.String("token", "", "Coordinator bearer token")
	id := fs.String("id", "", "Worker id")
	hostname := fs.String("hostname", "", "Worker hostname")
	platform := fs.String("platform", runtime.GOOS+"/"+runtime.GOARCH, "Host platform as OS/ARCH")
	gpuCount := fs.Int("gpu-count", 0, "GPU count")
	ttl := fs.Duration("ttl", 120*time.Second, "Worker lease")
	poll := fs.Duration("poll", 2*time.Second, "Assignment poll interval")
	once := fs.Bool("once", false, "Claim and run at most one assignment, then exit")
	remote := fs.Bool("remote", false, "Fetch the plan and inputs by digest, then upload the artifact to the coordinator")
	workRoot := fs.String("work-root", "", "Worker-local materialization root (default: <root>/work/remote)")
	runtimeBundle := fs.String("runtime-bundle", "", "Runtime bundle JSON to materialize before claiming jobs")
	runtimeRoot := fs.String("runtime-root", "", "Runtime materialization root (default: <root>/runtime)")
	slots := fs.Int("slots", 1, "Maximum concurrent assignments (default 1 for GPU safety)")
	admit := fs.Bool("admit", true, "Pass --admit to jobs run")
	allowReclaim := fs.Bool("allow-reclaim", true, "Pass --allow-reclaim to jobs run")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON for --once")
	var labels multiFlag
	fs.Var(&labels, "label", "Repeatable worker label")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*coordinator) == "" || strings.TrimSpace(*token) == "" || strings.TrimSpace(*id) == "" {
		return errors.New("--coordinator, --token, and --id are required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	client, err := worker.NewClient(*coordinator, *token)
	if err != nil {
		return err
	}
	var runtimeEnv map[string]string
	runtimeDigest := ""
	if strings.TrimSpace(*runtimeBundle) != "" {
		bundle, err := loadRuntimeBundle(*runtimeBundle)
		if err != nil {
			return err
		}
		target := strings.TrimSpace(*runtimeRoot)
		if target == "" {
			target = filepath.Join(root, "runtime")
		}
		receipt, err := worker.MaterializeRuntime(context.Background(), client, bundle, target)
		if err != nil {
			return fmt.Errorf("materialize runtime: %w", err)
		}
		runtimeEnv = receipt.Environment
		runtimeDigest = bundle.SHA256
		labels = append(labels, worker.RuntimeLabel(bundle.SHA256))
		if err := writeJSONFile(filepath.Join(target, "runtime-receipt.json"), receipt); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(deps.Stderr, "worker %s materialized runtime %s (%s)\n", *id, shortDigest(bundle.SHA256), receipt.ProbedPython); err != nil {
			return err
		}
	}
	// Deliver results from an earlier partition before claiming new work. A
	// failure is a warning: the worker can still run jobs while the entry stays
	// durable for the next attempt.
	if report, flushErr := worker.FlushOutbox(context.Background(), client, root, client.BaseURL); flushErr != nil {
		if _, logErr := fmt.Fprintf(deps.Stderr, "worker %s outbox: %v\n", *id, flushErr); logErr != nil {
			return logErr
		}
	} else if report.Flushed > 0 {
		if _, logErr := fmt.Fprintf(deps.Stderr, "worker %s delivered %d pending result(s)\n", *id, report.Flushed); logErr != nil {
			return logErr
		}
	}
	host := strings.TrimSpace(*hostname)
	if host == "" {
		host, _ = os.Hostname()
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	materializeRoot := strings.TrimSpace(*workRoot)
	if materializeRoot == "" {
		materializeRoot = filepath.Join(root, "work", "remote")
	}
	executor := func(ctx context.Context, assignment worker.Assignment) error {
		if *remote {
			return runRemoteAssignment(ctx, deps, client, executable, root, materializeRoot, *id, assignment, *admit, *allowReclaim, runtimeEnv)
		}
		return runLocalAssignment(ctx, deps, executable, root, assignment, *admit, *allowReclaim, *asJSON, runtimeEnv)
	}
	agent := &worker.Agent{
		Worker: worker.Worker{ID: *id, Hostname: host, Platform: *platform, Labels: labels, GPUCount: *gpuCount, Runtime: runtimeDigest, Slots: *slots},
		Client: client, TTL: *ttl, PollInterval: *poll, Concurrency: *slots, Executor: executor,
		Logf: func(format string, values ...any) { _, _ = fmt.Fprintf(deps.Stderr, format+"\n", values...) },
	}
	if *once {
		if _, err := agent.Register(context.Background()); err != nil {
			return err
		}
		assignment, ran, err := agent.Once(context.Background())
		if err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(deps.Stdout, map[string]any{"ran": ran, "assignment": assignment})
		}
		if !ran {
			_, err = fmt.Fprintln(deps.Stdout, "no assignment available")
			return err
		}
		_, err = fmt.Fprintf(deps.Stdout, "worker %s ran job %s\n", agent.Worker.ID, assignment.JobID)
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return agent.Run(ctx)
}

func runLocalAssignment(ctx context.Context, deps Deps, executable, root string, assignment worker.Assignment, admit, allowReclaim, quiet bool, baseEnv map[string]string) error {
	argv := []string{"jobs", "run", "--id", assignment.JobID, "--worker", assignment.WorkerID, "--root", root, "--json"}
	if admit {
		argv = append(argv, "--admit")
	}
	if allowReclaim {
		argv = append(argv, "--allow-reclaim")
	}
	// #nosec G204 -- executable is our own os.Executable and argv is fixed
	// flags plus the validated job id and worker id.
	command := exec.CommandContext(ctx, executable, argv...)
	if quiet {
		// Keep stdout reserved for the final agent receipt; stream the nested
		// job output to stderr so the JSON stays parseable.
		command.Stdout = deps.Stderr
	} else {
		command.Stdout = deps.Stdout
	}
	command.Stderr = deps.Stderr
	command.Env = mergeCommandEnv(os.Environ(), baseEnv)
	if err := command.Run(); err != nil {
		return fmt.Errorf("jobs run %s: %w", assignment.JobID, err)
	}
	return nil
}

// runRemoteAssignment materializes a coordinator plan into the worker's own
// data root, runs it locally, and uploads the result artifact by digest. The
// worker never needs the coordinator's filesystem or ledger.
func runRemoteAssignment(ctx context.Context, deps Deps, client *worker.Client, executable, root, materializeRoot, workerID string, assignment worker.Assignment, admit, allowReclaim bool, baseEnv map[string]string) error {
	plan, err := client.JobPlan(ctx, assignment.JobID)
	if err != nil {
		return fmt.Errorf("fetch plan %s: %w", assignment.JobID, err)
	}
	jobWork := filepath.Join(materializeRoot, assignment.JobID)
	if err := os.MkdirAll(jobWork, 0o700); err != nil {
		return err
	}
	localPlan, materialization, err := worker.MaterializePlan(ctx, client, plan, root, jobWork)
	if err != nil {
		return fmt.Errorf("materialize plan %s: %w", assignment.JobID, err)
	}
	planPath := filepath.Join(jobWork, "plan.json")
	if err := writeJSONFile(planPath, localPlan); err != nil {
		return err
	}
	if err := writeJSONFile(filepath.Join(jobWork, "materialization.json"), materialization); err != nil {
		return err
	}
	if _, logErr := fmt.Fprintf(deps.Stderr, "worker %s materialized job %s: %d inputs, local plan %s\n", workerID, assignment.JobID, len(materialization.Files), localPlan.PlanSHA256[:12]); logErr != nil {
		return logErr
	}
	store, err := modelvariant.NewFileStore(filepath.Join(root, "ledger"))
	if err != nil {
		return err
	}
	if _, err := store.Get(ctx, assignment.JobID); err != nil {
		if err := runCLICommand(ctx, deps, executable, nil, "jobs", "create", "--plan", planPath, "--root", root); err != nil {
			return fmt.Errorf("create local job %s: %w", assignment.JobID, err)
		}
	}
	runArgs := []string{"jobs", "run", "--id", assignment.JobID, "--root", root}
	if admit {
		runArgs = append(runArgs, "--admit")
	}
	if allowReclaim {
		runArgs = append(runArgs, "--allow-reclaim")
	}
	runErr := runCLICommand(ctx, deps, executable, worker.MergeEnvironment(worker.ToolEnvironment(localPlan.Tools), baseEnv), runArgs...)
	upload := worker.ResultUpload{
		WorkerID: workerID, State: "failed", LocalPlanSHA256: localPlan.PlanSHA256, ReportedAt: time.Now().UTC(),
	}
	var artifacts []worker.OutboxArtifact
	if runErr != nil {
		upload.Message = runErr.Error()
	}
	if record, getErr := store.Get(ctx, assignment.JobID); getErr == nil {
		upload.State = string(record.State)
		if runErr != nil && (record.State == modelvariant.StatePlanned || record.State == modelvariant.StateAdmitted) {
			// The engine never reached a terminal transition; report the local
			// attempt as failed rather than echoing an unreached state.
			upload.State = string(modelvariant.StateFailed)
		}
		if record.Result != nil && record.Result.Artifact != nil {
			for _, file := range record.Result.Artifact.Files {
				info, statErr := os.Stat(file.Path)
				if statErr != nil {
					message := fmt.Sprintf("artifact %s is missing: %v", file.Path, statErr)
					upload.Message = strings.TrimSpace(upload.Message + " " + message)
					if runErr == nil {
						runErr = errors.New(message)
					}
					continue
				}
				bytes := file.Bytes
				if bytes <= 0 {
					bytes = info.Size()
				}
				artifacts = append(artifacts, worker.OutboxArtifact{
					Name: filepath.Base(file.Path), Path: file.Path, SHA256: file.SHA256, Bytes: bytes,
				})
			}
		}
	}
	artifactDir := filepath.Join(root, "artifacts", assignment.JobID)
	// #nosec G304 -- artifactDir is root plus a validated job id.
	if body, readErr := os.ReadFile(filepath.Join(artifactDir, "run-receipt.json")); readErr == nil {
		upload.RunReceipt = body
		upload.RunReceiptSHA256 = sha256Hex(body)
	}
	// Persist before attempting delivery. A coordinator outage after a completed
	// run must not lose the result; the next join or flush retries it.
	entry := worker.OutboxEntry{
		JobID: assignment.JobID, Coordinator: client.BaseURL, WorkerID: workerID,
		Upload: upload, Artifacts: artifacts,
	}
	if _, outboxErr := worker.SaveOutbox(root, entry); outboxErr != nil {
		if runErr == nil {
			return fmt.Errorf("persist result outbox: %w", outboxErr)
		}
		return fmt.Errorf("%v; persist result outbox: %w", runErr, outboxErr)
	}
	report, flushErr := worker.FlushOutbox(ctx, client, root, client.BaseURL)
	if flushErr != nil {
		if runErr == nil {
			return flushErr
		}
		return fmt.Errorf("%v; %w", runErr, flushErr)
	}
	if report.Flushed > 0 {
		if _, logErr := fmt.Fprintf(deps.Stderr, "worker %s delivered %d pending result(s)\n", workerID, report.Flushed); logErr != nil {
			return logErr
		}
	}
	return runErr
}

func runCLICommand(ctx context.Context, deps Deps, executable string, extraEnv map[string]string, args ...string) error {
	// #nosec G204 -- executable is our own os.Executable; callers pass fixed
	// subcommands plus validated ids and paths.
	command := exec.CommandContext(ctx, executable, args...)
	command.Stdout = deps.Stderr
	command.Stderr = deps.Stderr
	command.Env = os.Environ()
	for name, value := range extraEnv {
		command.Env = append(command.Env, name+"="+value)
	}
	if err := command.Run(); err != nil {
		return err
	}
	return nil
}

func runWorkersResult(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers result", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "Job id")
	coordinator := fs.String("coordinator", "", "Coordinator URL; omit to read the local transfer store")
	token := fs.String("token", "", "Coordinator bearer token")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*jobID) == "" {
		return errors.New("--job is required and positional arguments are not accepted")
	}
	manifest, err := loadResultManifest(context.Background(), *coordinator, *token, *rootFlag, deps, *jobID)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, manifest)
	}
	_, err = fmt.Fprintf(deps.Stdout, "job %s: worker %s reported %s at %s\n", manifest.JobID, manifest.WorkerID, manifest.State, manifest.ReportedAt.Format(time.RFC3339))
	if err != nil {
		return err
	}
	for _, artifact := range manifest.Artifacts {
		if _, err := fmt.Fprintf(deps.Stdout, "  artifact %s %d bytes sha256 %s\n", artifact.Path, artifact.Bytes, artifact.SHA256); err != nil {
			return err
		}
	}
	return nil
}

func runWorkersCollect(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers collect", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "Job id")
	outDir := fs.String("out", "", "Destination directory (default: <root>/work/collected/<job>)")
	coordinator := fs.String("coordinator", "", "Coordinator URL; omit to use the local transfer store")
	token := fs.String("token", "", "Coordinator bearer token")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*jobID) == "" {
		return errors.New("--job is required and positional arguments are not accepted")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	manifest, err := loadResultManifest(context.Background(), *coordinator, *token, *rootFlag, deps, *jobID)
	if err != nil {
		return err
	}
	destination := strings.TrimSpace(*outDir)
	if destination == "" {
		destination = filepath.Join(root, "work", "collected", *jobID)
	}
	if !filepath.IsAbs(destination) {
		return errors.New("--out must be an absolute path")
	}
	var client *worker.Client
	if strings.TrimSpace(*coordinator) != "" {
		client, err = worker.NewClient(*coordinator, *token)
		if err != nil {
			return err
		}
	}
	collected := make([]worker.ArtifactUpload, 0, len(manifest.Artifacts))
	for _, artifact := range manifest.Artifacts {
		name := filepath.Base(artifact.Path)
		if name == "" || name == "." || name == string(filepath.Separator) {
			name = artifact.SHA256
		}
		dest := filepath.Join(destination, name)
		if client != nil {
			err = client.GetBlob(context.Background(), artifact.SHA256, dest)
		} else {
			err = worker.ExportBlob(root, artifact.SHA256, dest)
		}
		if err != nil {
			return fmt.Errorf("collect %s: %w", artifact.Path, err)
		}
		collected = append(collected, artifact)
	}
	receipt := map[string]any{
		"schema": "model-variant-worker-collection/v1", "job_id": manifest.JobID,
		"worker_id": manifest.WorkerID, "source_plan_sha256": manifest.SourcePlanSHA256,
		"local_plan_sha256": manifest.LocalPlanSHA256, "artifacts": collected,
		"destination": destination, "collected_at": deps.Now().UTC(),
	}
	receiptPath := filepath.Join(destination, "collection-receipt.json")
	if err := writeJSONFile(receiptPath, receipt); err != nil {
		return err
	}
	if client != nil {
		if _, err := client.MarkResultCollected(context.Background(), *jobID); err != nil {
			// The artifact is already verified locally; a failed marker is a
			// bookkeeping warning, not a collection failure.
			if _, writeErr := fmt.Fprintf(deps.Stderr, "warning: result collected but not marked: %v\n", err); writeErr != nil {
				return writeErr
			}
		}
	} else {
		manifest.Collected = true
		at := deps.Now().UTC()
		manifest.CollectedAt = &at
		if err := writeJSONFile(worker.ResultPath(root, *jobID), manifest); err != nil {
			return err
		}
	}
	if *asJSON {
		return writeJSON(deps.Stdout, receipt)
	}
	_, err = fmt.Fprintf(deps.Stdout, "collected %d artifact(s) for %s into %s\nreceipt: %s\n", len(collected), manifest.JobID, destination, receiptPath)
	return err
}

func loadResultManifest(ctx context.Context, coordinator, token, rootFlag string, deps Deps, jobID string) (worker.ResultManifest, error) {
	if strings.TrimSpace(coordinator) != "" {
		client, err := worker.NewClient(coordinator, token)
		if err != nil {
			return worker.ResultManifest{}, err
		}
		return client.Result(ctx, jobID)
	}
	root, err := resolveRoot(deps, rootFlag)
	if err != nil {
		return worker.ResultManifest{}, err
	}
	body, err := os.ReadFile(worker.ResultPath(root, jobID))
	if err != nil {
		return worker.ResultManifest{}, fmt.Errorf("read result manifest: %w", err)
	}
	var manifest worker.ResultManifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return worker.ResultManifest{}, err
	}
	return manifest, nil
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func runWorkersPublishTools(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers publish-tools", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("job", "", "Job id")
	rootFlag := fs.String("root", "", "Coordinator data root")
	asJSON := fs.Bool("json", false, "Emit JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*jobID) == "" {
		return errors.New("--job is required and positional arguments are not accepted")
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
	published := make([]worker.Blob, 0, len(record.Plan.Tools))
	for _, tool := range record.Plan.Tools {
		if strings.TrimSpace(tool.Executable) == "" || strings.TrimSpace(tool.SHA256) == "" {
			continue
		}
		handle, err := os.Open(tool.Executable)
		if err != nil {
			return fmt.Errorf("open pinned tool %s: %w", tool.Executable, err)
		}
		blob, publishErr := worker.PutBlob(root, tool.SHA256, tool.Bytes, handle)
		_ = handle.Close()
		if publishErr != nil {
			return fmt.Errorf("publish pinned tool %s: %w", tool.Name, publishErr)
		}
		published = append(published, blob)
	}
	if *asJSON {
		return writeJSON(deps.Stdout, map[string]any{"job_id": *jobID, "published": published})
	}
	_, err = fmt.Fprintf(deps.Stdout, "published %d pinned tool(s) for %s\n", len(published), *jobID)
	return err
}
