// Command vrooli-policy-runner is the portable process boundary for native
// coding-agent hooks. It has no dependency on Agent Manager or live provider
// processes; all enforcement input comes from the local snapshot bundle.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	agentharness "github.com/vrooli/agentharness"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		var decisionExit exitError
		if errors.As(err, &decisionExit) {
			os.Exit(decisionExit.code)
		}
		fmt.Fprintln(os.Stderr, "vrooli-policy-runner:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) (err error) {
	if len(args) == 0 {
		return errors.New("usage: vrooli-policy-runner hook|model-hook|status|snapshot|canary|diagnose|created-paths|guard-mode")
	}
	command := args[0]
	if command == "guard-mode" {
		return runGuardMode(args[1:], stdout, stderr)
	}
	if command == "created-paths" {
		return runCreatedPaths(args[1:], stdout)
	}
	if command == "hook" {
		// A hook is a guard, never a dependency: a crash here must not read as
		// a verdict (a Go panic exits 2, which Codex treats as "block").
		defer allowOnPanic(stderr, &err)
	}
	if command == "model-hook" {
		// Before any store or profile setup: this guard must not depend on them.
		runner := "codex"
		if len(args) > 2 && args[1] == "--runner" {
			runner = args[2]
		}
		return runModelHook(runner, stdin, stderr)
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	runner := fs.String("runner", "unknown", "native coding-agent runner")
	profile := fs.String("profile", strings.TrimSpace(os.Getenv("VROOLI_AGENT_POLICY_MODE")), "rollout profile")
	storeDir := fs.String("snapshot-dir", "", "snapshot store directory")
	snapshotFile := fs.String("snapshot-file", "", "provider snapshot JSON to publish")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *profile == "" {
		*profile = string(agentharness.ProfileAdvisory)
	}
	dir := *storeDir
	if dir == "" {
		var err error
		dir, err = agentharness.DefaultDataDir()
		if err != nil {
			return err
		}
	}
	store := agentharness.NewBundleStore(dir)
	runtime := agentharness.Runtime{Profile: agentharness.RolloutProfile(strings.ToLower(*profile)), Store: store}

	switch command {
	case "hook", "canary":
		event, err := readEvent(stdin, *runner)
		if err != nil {
			return err
		}
		decision, err := runtime.Evaluate(event)
		if err != nil {
			return err
		}
		if command == "canary" {
			return writeJSON(stdout, decision)
		}
		// The guard event log already records every guard stop for the steward.
		// A receipt is only attempted where an owner configured the receipt
		// channel; otherwise each refusal would carry a warning the agent can't act on.
		if decision.Action == agentharness.ActionDeny && validEvaluatorReference(decision.ProviderID, decision.EvaluatorID) && currentReceiptEnv(hookReceiptURLKey) != "" {
			if err := persistEvaluatorReceipt(event, *runner, decision, currentReceiptEnv, nil, time.Now().UTC()); err != nil {
				// Never alter the enforcement result or leak credentials, endpoint
				// details, or evaluator context into a persisted transcript.
				fmt.Fprintln(stderr, "vrooli-policy-runner hook: evaluator audit receipt unavailable; owner friction remains unknown")
			}
		}
		return answerHook(*runner, decision, stdout, stderr)
	case "status", "diagnose":
		bundle, err := store.Load()
		if err != nil {
			return writeJSON(stdout, map[string]any{"contract_version": agentharness.ContractVersion, "status": "unavailable", "reason": err.Error(), "profile": runtime.Profile})
		}
		return writeJSON(stdout, map[string]any{"contract_version": agentharness.ContractVersion, "status": "ready", "profile": runtime.Profile, "generation": bundle.Generation, "published_at": bundle.PublishedAt, "providers": bundle.Snapshots})
	case "snapshot":
		bundle, err := store.Load()
		if err != nil {
			return err
		}
		return writeJSON(stdout, bundle)
	case "publish":
		if strings.TrimSpace(*snapshotFile) == "" {
			return errors.New("--snapshot-file is required")
		}
		data, err := os.ReadFile(*snapshotFile)
		if err != nil {
			return fmt.Errorf("read provider snapshot: %w", err)
		}
		var snapshot agentharness.ProviderSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil {
			return fmt.Errorf("parse provider snapshot: %w", err)
		}
		if err := store.PublishProvider(snapshot); err != nil {
			return err
		}
		return writeJSON(stdout, map[string]any{"status": "published", "provider_id": snapshot.ProviderID})
	default:
		return fmt.Errorf("unknown command %q", command)
	}
}

type exitError struct{ code int }

func (e exitError) Error() string { return "decision requires native hook handling" }

func readEvent(reader io.Reader, runner string) (agentharness.ToolEvent, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return agentharness.ToolEvent{}, fmt.Errorf("read hook input: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return agentharness.ToolEvent{}, errors.New("hook input is empty")
	}
	var event agentharness.ToolEvent
	if err := json.Unmarshal(data, &event); err == nil && (event.Tool != "" || len(event.Arguments) > 0) {
		if event.Runner == "" {
			event.Runner = runner
		}
		return eventWithNow(event)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return agentharness.ToolEvent{}, fmt.Errorf("parse hook input: %w", err)
	}
	event.Runner = firstString(raw, "runner", "agent")
	if event.Runner == "" {
		event.Runner = runner
	}
	event.Tool = firstString(raw, "tool", "tool_name", "name", "command_name")
	event.WorkingDirectory = firstString(raw, "working_directory", "cwd", "workdir")
	event.Shell = firstString(raw, "shell", "command", "cmd")
	event.Target = firstString(raw, "target", "path", "file")
	event.Arguments = stringList(raw["arguments"])
	// Native PreToolUse payloads (Claude Code, Codex) nest the tool's own
	// input; a command there is a shell string or an argument vector.
	if input, ok := raw["tool_input"].(map[string]any); ok {
		if event.Shell == "" {
			event.Shell = firstString(input, "command", "cmd", "script")
		}
		if event.Shell == "" && len(event.Arguments) == 0 {
			event.Arguments = stringList(input["command"])
		}
		if event.WorkingDirectory == "" {
			event.WorkingDirectory = firstString(input, "workdir", "cwd", "working_directory")
		}
		if event.Target == "" {
			event.Target = firstString(input, "file_path", "path")
		}
	}
	for _, key := range []string{"permission_mode", "shell_dialect", "session_id", "transcript_path"} {
		if value := firstString(raw, key); value != "" {
			if event.Context == nil {
				event.Context = map[string]string{}
			}
			event.Context[key] = value
		}
	}
	if event.Tool == "" && event.Shell != "" {
		event.Arguments = []string{event.Shell}
	}
	return eventWithNow(event)
}

func eventWithNow(event agentharness.ToolEvent) (agentharness.ToolEvent, error) {
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now().UTC()
	}
	if err := event.Normalize(event.OccurredAt); err != nil {
		return agentharness.ToolEvent{}, err
	}
	return event, nil
}

func firstString(raw map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := raw[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func stringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			values = append(values, text)
		}
	}
	return values
}

func writeJSON(writer io.Writer, value any) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
