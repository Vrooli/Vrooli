package models

import (
	"reflect"
	"strings"
	"testing"
)

func TestForgeArgvPreservesSystemPromptAndPaths(t *testing.T) {
	prompt := "Rewrite the passage in a natural voice. Keep facts, code, dates, numbers, UI names, menu paths, emphasized text and links exact. Return only the rewritten passage."
	cases := [][]string{
		{"evaluation", "suite", "from-dataset", "--dataset", "/tmp/dataset file.json", "--split", "heldout", "--input-field", "text", "--grader", "rewrite_v2", "--system-prompt", prompt, "--out", "/tmp/suite.json", "--json"},
		{"datasets", "verify", "--file", "/var/lib/model-forge/dataset.json", "--json"},
		{"jobs", "watch", "--id", "job-1", "--follow", "--json", "--from-event", "0", "--from-progress", "0"},
	}
	for _, args := range cases {
		got, err := forgeArgv(args...)
		if err != nil {
			t.Fatalf("rejected valid forge args %q: %v", args, err)
		}
		if !reflect.DeepEqual(got, args) {
			t.Fatalf("argv changed: got %q want %q", got, args)
		}
	}
}

func TestForgeArgvRejectsUnsupportedOrAmbiguousInput(t *testing.T) {
	bad := [][]string{
		{},
		{"datasets"},
		{"unknown", "verify", "--json"},
		{"datasets", "unknown", "--json"},
		{"datasets", "verify", "--file", "-leading-dash"},
		{"datasets", "verify", "--file", "line\nbreak"},
		{"datasets", "verify", "--file", "nul\x00byte"},
		{"datasets", "verify", "--file", ""},
		{"datasets", "verify", "--file", strings.Repeat("a", 4097)},
		{"datasets", "verify", "--file", string([]byte{0xff})},
	}
	for _, args := range bad {
		if got, err := forgeArgv(args...); err == nil {
			t.Fatalf("accepted invalid forge args %q -> %q", args, got)
		}
	}
}

func TestForgeCommandUsesLiteralExecutable(t *testing.T) {
	cmd, err := forgeCommand(t.Context(), "datasets", "verify", "--file", "/tmp/dataset.json", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Args[0] != "resource-model-forge" || strings.Contains(cmd.Path, "sh") {
		t.Fatalf("unexpected executable %q / %q", cmd.Path, cmd.Args[0])
	}
	if cmd.Args[4] != "/tmp/dataset.json" {
		t.Fatalf("unexpected argv %q", cmd.Args)
	}
}

func TestBrowserArgvIsClosedAndPreservesValidValues(t *testing.T) {
	url := "https://example.com/articles/one"
	valid := [][]string{
		{"capabilities", "--required", "observe,control"},
		{"open", "--backend", "chrome", "--shared-tab", "tab_1"},
		{"observe", "session-1", "--article-url", url},
		{"close", "session-1"},
	}
	for _, args := range valid {
		got, err := browserArgv(args...)
		if err != nil {
			t.Fatalf("rejected valid browser args %q: %v", args, err)
		}
		want := append([]string{"browser"}, args...)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("argv changed: got %q want %q", got, want)
		}
	}
	invalid := [][]string{
		{"eval", "bad"},
		{"capabilities", "--required", "control"},
		{"open", "--backend", "chrome", "--shared-tab", "-tab"},
		{"open", "--backend", "chrome", "--shared-tab", "tab;rm"},
		{"observe", "session-1", "--article-url", "http://example.com"},
		{"observe", "session-1", "--article-url", "https://example.com/?query=1"},
		{"observe", "bad id", "--article-url", url},
		{"close", ""},
		{"close", "session\n1"},
	}
	for _, args := range invalid {
		if got, err := browserArgv(args...); err == nil {
			t.Fatalf("accepted invalid browser args %q -> %q", args, got)
		}
	}
}

func TestForgeArgvServingOperationsAreTypedAndClosed(t *testing.T) {
	valid := [][]string{
		{"adapters", "check", "--id", "voice-pilot", "--target", "ollama", "--json"},
		{"adapters", "materialize", "--id", "voice-pilot", "--target", "ollama", "--base-model", "garden-base:latest", "--model-id", "garden-1", "--out", "/tmp/recipe", "--json"},
		{"variants", "promote", "--job", "voice-pilot", "--role", pilotRole, "--json"},
		{"variants", "rollback", "--role", pilotRole, "--reason", servingRollbackReason, "--json"},
		{"variants", "promote", "--job", "voice-pilot", "--role", pilotRole, "--json", "--root", "/tmp/forge"},
	}
	before := map[string]struct{}{}
	for key, value := range forgeLiteralArgs {
		before[key] = value
	}
	for _, args := range valid {
		got, err := forgeArgv(args...)
		if err != nil {
			t.Fatalf("rejected valid serving args %q: %v", args, err)
		}
		if !reflect.DeepEqual(got, args) {
			t.Fatalf("serving argv changed: got %q want %q", got, args)
		}
	}
	if !reflect.DeepEqual(before, forgeLiteralArgs) {
		t.Fatal("serving validation mutated the canonical Forge literal allowlist")
	}
	invalid := [][]string{
		{},
		{"variants", "serve-plan", "--role", pilotRole, "--variant", "voice-pilot", "--target", "ollama", "--policy", "/tmp/policy.json", "--out", "/tmp/out", "--json"},
		{"variants", "serve-verify", "--plan", "/tmp/plan.json", "--json"},
		{"variants", "serve-apply", "--plan", "/tmp/plan.json", "--json"},
		{"variants", "serve-rollback", "--plan", "/tmp/plan.json", "--json"},
		{"variants", "promote", "--job", "voice-pilot", "--role", pilotRole, "--policy", "/tmp/policy.json", "--json"},
		{"variants", "promote", "--job", "voice-pilot", "--role", pilotRole, "--create-role", "--json"},
		{"variants", "promote", "--job", "voice-pilot", "--role", pilotRole, "--json", "--json"},
		{"variants", "promote", "--job", "voice-pilot", "--role", pilotRole, "extra"},
		{"variants", "promote", "--job", "voice-pilot"},
		{"variants", "promote", "--job", "-forged", "--role", pilotRole, "--json"},
		{"variants", "rollback", "--role", pilotRole, "--reason", "line\nbreak"},
		{"variants", "rollback", "--role", pilotRole, "--reason", ""},
		{"variants", "check", "--id", "voice-pilot", "--target", "ollama", "--json"},
		{"adapters", "materialize", "--id", "voice-pilot", "--target", "llama-cpp", "--base-model", "garden", "--out", "/tmp/recipe", "--json"},
		{"adapters", "materialize", "--id", "voice-pilot", "--target", "ollama", "--base-model", "garden", "--out", "relative", "--json"},
		{"adapters", "materialize", "--id", "voice-pilot", "--target", "ollama", "--base-model", "garden", "--out", "/tmp/recipe", "--create-role", "--json"},
		{"adapters", "check", "--id", "voice-pilot", "--target", "ollama", "--role", pilotRole, "--json"},
		{"adapters", "promote", "--job", "voice-pilot", "--role", pilotRole, "--json"},
		{"datasets", "rollback", "--role", pilotRole, "--reason", "forged", "--json"},
	}
	for _, args := range invalid {
		if got, err := forgeArgv(args...); err == nil {
			t.Fatalf("accepted invalid serving args %q -> %q", args, got)
		}
	}
}

func TestForgeCommandServingUsesCanonicalFixedExecutable(t *testing.T) {
	cmd, err := forgeCommand(t.Context(), "variants", "promote", "--job", "voice-pilot", "--role", pilotRole, "--json")
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Args[0] != "resource-model-forge" || strings.Contains(cmd.Path, "sh") {
		t.Fatalf("unexpected executable %q / %q", cmd.Path, cmd.Args[0])
	}
	if strings.Join(cmd.Args, " ") != "resource-model-forge variants promote --job voice-pilot --role prose.private.voice-pilot --json" {
		t.Fatalf("unexpected serving argv %q", cmd.Args)
	}
}

func TestForgeArgvReviewedDeferredResumeIsClosed(t *testing.T) {
	args := resumeArgs("job-1", submission{Estimate: "15m", Reclaim: true, StartNow: true})
	got, err := forgeArgv(args...)
	if err != nil {
		t.Fatalf("reviewed deferred resume rejected: %v", err)
	}
	if !reflect.DeepEqual(got, args) {
		t.Fatalf("resume argv changed: got %q want %q", got, args)
	}
	bad := [][]string{
		{"jobs", "run", "--id", "job-1", "--resume"},
		{"jobs", "resume", "--id", "job-1", "--json"},
		append(append([]string(nil), args...), "--resume"),
		append(append([]string(nil), args...), "--force"),
		append(append([]string(nil), args...), "--yes"),
	}
	for _, invalid := range bad {
		if out, err := forgeArgv(invalid...); err == nil {
			t.Fatalf("accepted direct or unreviewed resume flag %q -> %q", invalid, out)
		}
	}
}
