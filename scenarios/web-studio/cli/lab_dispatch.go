package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type dispatchJob struct {
	ID, Status string
	UpdatedAt  time.Time
}

func dispatchCandidate(jobs []dispatchJob, now time.Time) (string, string) {
	var id string
	for _, j := range jobs {
		if j.Status == "claimed" && (j.UpdatedAt.IsZero() || j.UpdatedAt.Add(24*time.Hour).After(now)) {
			return "busy", ""
		}
		// Lab lists newest first, while claim takes the oldest eligible job.
		if j.Status == "queued" || j.Status == "claimed" {
			id = j.ID
		}
	}
	if id == "" {
		return "idle", ""
	}
	return "ready", id
}

func cmdLabDispatch(args []string) error {
	fs := newFS("lab dispatch")
	run := fs.Bool("run", false, "create one Agent Manager run")
	dry := fs.Bool("dry-run", false, "inspect queue only")
	fs.StringVar(&apiOverride, "api-url", "", "Web Studio API base URL")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if *run == *dry || fs.NArg() != 0 {
		return fmt.Errorf("usage: web-studio lab dispatch --dry-run | --run")
	}
	var queue struct{ Jobs []dispatchJob }
	if err := doReq("GET", "/api/v1/lab", nil, &queue); err != nil {
		return err
	}
	if queue.Jobs == nil {
		return fmt.Errorf("missing lab queue")
	}
	now := time.Now().UTC()
	state, id := dispatchCandidate(queue.Jobs, now)
	if state != "ready" || *dry {
		printJSON(map[string]any{"state": state, "dryRun": *dry, "candidate": id})
		return nil
	}
	root := os.Getenv("VROOLI_ROOT")
	if root == "" {
		var err error
		root, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	const charter = "scenarios/web-studio/docs/lab-worker.md"
	for {
		if _, err := os.Stat(filepath.Join(root, charter)); err == nil {
			break
		}
		parent := filepath.Dir(root)
		if parent == root {
			return fmt.Errorf("cannot find %s, set VROOLI_ROOT", charter)
		}
		root = parent
	}
	// A due tick can be retried after the next hour. The API owns actual claims.
	key := fmt.Sprintf("lab-%x", sha256.Sum256([]byte(id+"-"+now.Format("2006010215"))))[:28]
	prompt := "Read " + charter + " and execute its Worker protocol once as " + key + ". Do not change scheduling."
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	agent := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "agent-manager", args...)
		cmd.Stderr = os.Stderr
		return cmd
	}
	raw, err := agent("task", "create", "--title", "Web Studio Lab "+key, "--description", prompt, "--project-root", root, "--scope-path", "scenarios/web-studio", "--created-by", "web-studio", "--json").Output()
	if err != nil {
		return fmt.Errorf("create Lab task: %w", err)
	}
	var task struct {
		ID   string
		Task struct{ ID string }
	}
	if err = json.Unmarshal(raw, &task); err != nil {
		return err
	}
	if task.ID == "" {
		task.ID = task.Task.ID
	}
	if task.ID == "" {
		return fmt.Errorf("missing Agent Manager task ID")
	}
	cmd := agent("run", "create", "--task-id", task.ID, "--role-ref", "code.default", "--workload-kind", "scheduled", "--workload-key", "web-studio/lab-worker", "--idempotency-key", key, "--target-instance", "web-studio@live", "--run-mode", "sandboxed", "--prompt", prompt, "--json")
	cmd.Stdout = os.Stdout
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("dispatch Lab task %s: %w", task.ID, err)
	}
	return nil
}
