package forge

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/modelvariant/worker"
)

func workersCommands(deps Deps) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "workers", Description: "Register execution hosts and dispatch jobs over the shared data root", Subcommands: []cliapp.Command{
		{Name: "register", Description: "Register or refresh a worker", Usage: "resource-model-forge workers register --id ID [--hostname NAME] [--platform OS/ARCH] [--gpu-count N] [--label LABEL ...] [--ttl 120s] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersRegister(deps, args) }},
		{Name: "heartbeat", Description: "Refresh a worker lease", Usage: "resource-model-forge workers heartbeat --id ID [--ttl 120s] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersHeartbeat(deps, args) }},
		{Name: "list", Description: "List workers and their liveness", Usage: "resource-model-forge workers list [--prune] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersList(deps, args) }},
		{Name: "show", Description: "Show one worker", Usage: "resource-model-forge workers show --id ID [--root PATH] [--json]", Run: func(args []string) error { return runWorkersShow(deps, args) }},
		{Name: "drain", Description: "Stop advertising a worker for new assignments", Usage: "resource-model-forge workers drain --id ID [--root PATH] [--json]", Run: func(args []string) error { return runWorkersDrain(deps, args) }},
		{Name: "dispatch", Description: "Assign a job to a worker", Usage: "resource-model-forge workers dispatch --job ID --worker ID [--ttl 2m] [--force] [--root PATH] [--json]", Run: func(args []string) error { return runWorkersDispatch(deps, args) }},
		{Name: "release", Description: "Release a job's worker assignment", Usage: "resource-model-forge workers release --job ID [--root PATH] [--json]", Run: func(args []string) error { return runWorkersRelease(deps, args) }},
		{Name: "assignments", Description: "List job assignments", Usage: "resource-model-forge workers assignments [--root PATH] [--json]", Run: func(args []string) error { return runWorkersAssignments(deps, args) }},
	}}
}

func runWorkersRegister(deps Deps, args []string) error {
	fs := flag.NewFlagSet("workers register", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	id := fs.String("id", "", "Worker id")
	hostname := fs.String("hostname", "", "Worker hostname")
	platform := fs.String("platform", runtime.GOOS+"/"+runtime.GOARCH, "Host platform as OS/ARCH")
	gpuCount := fs.Int("gpu-count", 0, "GPU count")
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
	registered, err := worker.Register(root, worker.Worker{
		ID: *id, Hostname: host, Platform: *platform, Labels: labels,
		GPUCount: *gpuCount, TTLSeconds: int((*ttl) / time.Second),
	}, deps.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(deps.Stdout, registered)
	}
	_, err = fmt.Fprintf(deps.Stdout, "worker %s registered\nexpires: %s\nplatform: %s\ngpus: %d\nlabels: %s\n", registered.ID, registered.ExpiresAt.Format(time.RFC3339), registered.Platform, registered.GPUCount, strings.Join(registered.Labels, ", "))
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
	_, err = fmt.Fprintf(deps.Stdout, "worker %s\nhostname: %s\nplatform: %s\nstate: %s\ngpus: %d\nlabels: %s\nexpires: %s\n", item.ID, item.Hostname, item.Platform, item.State, item.GPUCount, strings.Join(item.Labels, ", "), item.ExpiresAt.Format(time.RFC3339))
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
