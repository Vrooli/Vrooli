package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/cli-core/agentcatalog/harness"
	"web-console/handlers/modelselection"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessions"
	"web-console/internal/sessionstore"
)

func harnessFor(t *testing.T, id string) harness.Descriptor {
	t.Helper()
	descriptor, ok := harness.Active().ByID(id)
	if !ok {
		t.Fatalf("no harness %q", id)
	}
	return descriptor
}

func TestComposableLaunchCommandSeparatesPlainStartsFromTheOperatorsOwn(t *testing.T) {
	claude, codex := harnessFor(t, "claude"), harnessFor(t, "codex")
	for _, command := range []string{"claude", "claude --dangerously-skip-permissions", "vrooli agent launch --runner claude --arg=--dangerously-skip-permissions"} {
		if !composableLaunchCommand(claude, command) {
			t.Errorf("%q should take settings", command)
		}
	}
	if !composableLaunchCommand(codex, "codex --yolo") {
		t.Error("codex --yolo should take settings")
	}
	for _, command := range []string{"", "claude | tee log", "my-wrapper claude", "claude && rm x", "claude --model opus", "CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000 claude", "vrooli agent launch --runner codex", "vrooli agent launch", "claude -mopus", "claude --model=opus", "vrooli agent launch --runner claude --arg=-mopus", "claude\rrm -rf x"} {
		if composableLaunchCommand(claude, command) {
			t.Errorf("%q is the operator's own and must stay literal", command)
		}
	}
	if composableLaunchCommand(codex, "codex -c model_auto_compact_token_limit=1") {
		t.Error("a command stating its own limit must stay literal")
	}
	for _, command := range []string{"codex -c model=gpt-6-luna", "codex --config model=gpt-6-luna", "codex --config=model=gpt-6-luna", "vrooli agent launch --runner codex --arg=-c --arg=model=gpt-6-luna"} {
		if composableLaunchCommand(codex, command) {
			t.Errorf("%q names its own model and must stay literal", command)
		}
	}
	if !composableLaunchCommand(codex, "codex -c sandbox_mode=workspace-write") {
		t.Error("a config override that is not the model still takes settings")
	}
}

func TestComposeAgentLaunchRejectsProviderWithoutModel(t *testing.T) {
	for _, source := range []string{"ollama", "vrooli-credits"} {
		intent := sessionsH.AgentLaunch{AgentID: "opencode", Provider: source}
		if command, err := (&Server{}).composeAgentLaunch(t.Context(), intent, "opencode", "local"); command != "" || !errors.Is(err, sessionsH.ErrInvalidArgument) {
			t.Errorf("provider %s without model produced %q, %v", source, command, err)
		}
	}
}

func TestComposeAgentLaunchBuildsCommandsFromTheDescriptor(t *testing.T) {
	useRepoPolicy(t, "claude-code", nil)
	s := &Server{}
	ctx := t.Context()
	for _, tc := range []struct {
		name, command, want string
		intent              sessionsH.AgentLaunch
	}{
		{"no settings runs as written", "claude | tee log", "claude | tee log", sessionsH.AgentLaunch{AgentID: "claude"}},
		{"model on a bare command", "claude", "claude --model opus", sessionsH.AgentLaunch{AgentID: "claude", Model: "opus"}},
		{"model through the launcher", "vrooli agent launch --runner claude", "vrooli agent launch --runner claude --arg=--model --arg=fable", sessionsH.AgentLaunch{AgentID: "claude", Model: "fable"}},
	} {
		got, err := s.composeAgentLaunch(ctx, tc.intent, tc.command, "local")
		if err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestContextLimitFollowsTheDescriptorsMechanism(t *testing.T) {
	claude, codex := harnessFor(t, "claude"), harnessFor(t, "codex")
	for _, tc := range []struct {
		descriptor harness.Descriptor
		command    string
		want       string
	}{
		{claude, "claude --dangerously-skip-permissions", "CLAUDE_CODE_AUTO_COMPACT_WINDOW=150000 claude --dangerously-skip-permissions"},
		{codex, "codex --yolo --no-alt-screen", "codex -c model_auto_compact_token_limit=150000 --yolo --no-alt-screen"},
		{codex, "vrooli agent launch --runner codex", "vrooli agent launch --runner codex --arg=-c --arg=model_auto_compact_token_limit=150000"},
	} {
		if got := applyContextLimit(tc.descriptor, tc.command, 150000); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestComposeAgentLaunchCarriesModelScopedLimitsForEveryVerifiedReader(t *testing.T) {
	for _, tc := range []struct {
		name, agent, resource, model, command, want string
	}{
		{"Claude statusline model", "claude", "claude-code", "sonnet", "claude", "CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000 claude --model sonnet"},
		{"Codex cache model", "codex", "codex", "gpt-6.1-terra", "codex", "codex -c model_auto_compact_token_limit=300000 -m gpt-6.1-terra"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useRepoPolicy(t, tc.resource, nil)
			if tc.agent == "claude" {
				windows := filepath.Join(t.TempDir(), "claude-windows.json")
				t.Setenv(harness.ModelWindowsEnv, windows)
				if err := harness.RecordModelWindow(windows, "claude-sonnet-5-5", 1000000, time.Now()); err != nil {
					t.Fatal(err)
				}
			} else {
				home := t.TempDir()
				t.Setenv("CODEX_HOME", home)
				cache := `{"models":[{"slug":"gpt-6.1-terra","context_window":500000}]}`
				if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(cache), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			choice := choiceNamed(t, (&Server{}).GetRoleModelChoices(t.Context(), tc.agent, "local", ""), tc.model)
			if choice.ContextWindowTokens != 500000 && tc.agent == "codex" {
				t.Fatalf("Codex context record = %+v", choice)
			}
			if choice.ContextWindowTokens != 1000000 && tc.agent == "claude" {
				t.Fatalf("Claude context record = %+v", choice)
			}
			got, err := (&Server{}).composeAgentLaunch(t.Context(), sessionsH.AgentLaunch{AgentID: tc.agent, Model: choice.Model, ContextLimitTokens: 300000}, tc.command, "local")
			if err != nil || got != tc.want {
				t.Fatalf("launch = %q, %v; want %q from %s for model %s", got, err, tc.want, choice.ContextWindowSource, choice.Model)
			}
			meta := sessionstore.Metadata{AgentType: sessionstore.Agent(tc.agent), AgentSessionID: "thread", LaunchCommand: got}
			wantResume := sessions.BuildResumeCommand(meta)
			for _, wrapper := range []string{"vrooli agent launch --runner=", "vrooli  agent launch --runner "} {
				meta.LaunchCommand, err = (&Server{}).composeAgentLaunch(t.Context(), sessionsH.AgentLaunch{AgentID: tc.agent, Model: choice.Model, ContextLimitTokens: 300000}, wrapper+tc.agent, "local")
				if err != nil || sessions.BuildResumeCommand(meta) != wantResume {
					t.Errorf("resume from %q = %q, %v, want %q", meta.LaunchCommand, sessions.BuildResumeCommand(meta), err, wantResume)
				}
			}
		})
	}
}

func TestStaleAndUnknownWindowChoicesKeepTheirOwnLimitAndProvenance(t *testing.T) {
	// A stale model catalogue and a missing context-window reader are separate
	// facts. The former remains visible as stale; the latter stays unknown even
	// when the harness can still apply one of its declared compaction limits.
	t.Run("stale catalogue with verified reader", func(t *testing.T) {
		useRepoPolicy(t, "claude-code", func(doc map[string]any) {
			doc["provenance"].(map[string]any)["observed_at"] = "2020-01-01"
		})
		windows := filepath.Join(t.TempDir(), "windows.json")
		t.Setenv(harness.ModelWindowsEnv, windows)
		if err := harness.RecordModelWindow(windows, "claude-sonnet-5-5", 1_000_000, time.Now()); err != nil {
			t.Fatal(err)
		}

		s := &Server{}
		policy := s.GetRoleModelChoices(t.Context(), "claude", "local", "")
		if !policy.CatalogStale {
			t.Fatalf("fixture should produce a stale catalogue: %+v", policy)
		}
		choice := choiceNamed(t, policy, "sonnet")
		if choice.ContextWindowTokens != 1_000_000 || choice.ContextWindowSource != harness.WindowSourceClaudeStatusline {
			t.Fatalf("stale catalogue changed independent window provenance: %+v", choice)
		}
		got, err := s.composeAgentLaunch(t.Context(), sessionsH.AgentLaunch{AgentID: "claude", Model: choice.Model, ContextLimitTokens: 300_000}, "claude", "local")
		want := "CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000 claude --model sonnet"
		if err != nil || got != want {
			t.Fatalf("stale but still offered unmetered choice launch = %q, %v; want %q", got, err, want)
		}
		window, source := (serverCompactDriver{s: s}).modelWindow(t.Context(), "claude", choice.Model)
		if window != choice.ContextWindowTokens || source != choice.ContextWindowSource {
			t.Fatalf("meter disagrees with the model-choice record: %d from %q, choice %+v", window, source, choice)
		}
	})

	t.Run("unknown reader", func(t *testing.T) {
		useRepoPolicy(t, "claude-code", nil)
		t.Setenv(harness.ModelWindowsEnv, filepath.Join(t.TempDir(), "absent-windows.json"))
		s := &Server{}
		choice := choiceNamed(t, s.GetRoleModelChoices(t.Context(), "claude", "local", ""), "sonnet")
		if choice.ContextWindowTokens != 0 || choice.ContextWindowSource != "" {
			t.Fatalf("absent reader must keep its window unknown: %+v", choice)
		}
		if !slices.Contains(choice.ContextLimitTokens, 300_000) {
			t.Fatalf("unknown window lost harness-declared launch limits: %+v", choice)
		}
		got, err := s.composeAgentLaunch(t.Context(), sessionsH.AgentLaunch{AgentID: "claude", Model: choice.Model, ContextLimitTokens: 300_000}, "claude", "local")
		want := "CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000 claude --model sonnet"
		if err != nil || got != want {
			t.Fatalf("declared limit with unknown window = %q, %v; want %q", got, err, want)
		}
		window, source := (serverCompactDriver{s: s}).modelWindow(t.Context(), "claude", choice.Model)
		if window != 0 || source != "unknown" {
			t.Fatalf("meter guessed an unavailable reader: %d from %q", window, source)
		}
	})
}

func TestComposeAgentLaunchRefusesWhatTheCatalogDoesNotOffer(t *testing.T) {
	useRepoPolicy(t, "claude-code", nil)
	s := &Server{}
	ctx := t.Context()
	for name, tc := range map[string]struct {
		intent  sessionsH.AgentLaunch
		command string
	}{
		"unknown agent":            {sessionsH.AgentLaunch{AgentID: "nobody", Model: "x"}, "claude"},
		"unoffered model":          {sessionsH.AgentLaunch{AgentID: "claude", Model: "gpt-6-astra"}, "claude"},
		"settings on a wrapper":    {sessionsH.AgentLaunch{AgentID: "claude", Model: "opus"}, "my-wrapper claude"},
		"limit nobody offers":      {sessionsH.AgentLaunch{AgentID: "claude", ContextLimitTokens: 42}, "claude"},
		"limit on a plain harness": {sessionsH.AgentLaunch{AgentID: "grok", ContextLimitTokens: 150000}, "grok"},
	} {
		if _, err := s.composeAgentLaunch(ctx, tc.intent, tc.command, "local"); !errors.Is(err, sessionsH.ErrInvalidArgument) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckContextLimitHoldsAnExplicitModelToItsOwnOptions(t *testing.T) {
	claude := harnessFor(t, "claude")
	big := modelselection.Choice{Model: "big", ContextLimitTokens: []int64{300000, 150000}}
	small := modelselection.Choice{Model: "small", ContextLimitTokens: []int64{150000}}
	policy := modelselection.Result{Choices: []modelselection.Choice{big, small}}
	if err := checkContextLimit(claude, policy, &small, 300000); !errors.Is(err, sessionsH.ErrInvalidArgument) {
		t.Fatalf("a model must not take a limit it does not offer: %v", err)
	}
	if err := checkContextLimit(claude, policy, nil, 300000); err != nil {
		t.Fatalf("with no explicit model, any offered limit stands: %v", err)
	}
}

func TestOpenCodeResumeRetainsExplicitProvider(t *testing.T) {
	useRepoPolicy(t, "opencode", nil)
	server := &Server{}
	policy := server.GetRoleModelChoices(t.Context(), "opencode", "local", "opencode")
	for _, source := range []string{"ollama", "openrouter"} {
		t.Run(source, func(t *testing.T) {
			for _, choice := range policy.Choices {
				if choice.Source != source {
					continue
				}
				intent := sessionsH.AgentLaunch{AgentID: "opencode", Model: choice.Model, Provider: source}
				for _, start := range []string{"opencode", "vrooli agent launch --runner opencode"} {
					command, err := server.composeAgentLaunch(t.Context(), intent, start, "local")
					if err != nil {
						t.Fatal(err)
					}
					meta := sessionstore.Metadata{AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_original", LaunchCommand: command}
					want := "opencode --session ses_original -m " + choice.LaunchModel + "\n"
					if got := sessions.BuildResumeCommand(meta); got != want {
						t.Errorf("resume from %q = %q, want %q", command, got, want)
					}
				}
				return
			}
			t.Fatalf("no %s offer in OpenCode policy", source)
		})
	}
}

func TestComposeAgentLaunchRefusesAMeteredChoiceFromAStaleList(t *testing.T) {
	useRepoPolicy(t, "opencode", func(doc map[string]any) {
		doc["provenance"].(map[string]any)["observed_at"] = "2020-01-01"
	})
	s := &Server{}
	policy := s.GetRoleModelChoices(t.Context(), "opencode", "local", "opencode")
	if !policy.CatalogStale {
		t.Fatalf("the list should be stale: %+v", policy.PolicyStatus)
	}
	var metered, unmetered modelselection.Choice
	for _, choice := range policy.Choices {
		if choice.Metered && metered.Model == "" {
			metered = choice
		}
		if !choice.Metered && unmetered.Model == "" {
			unmetered = choice
		}
	}
	if _, err := s.composeAgentLaunch(t.Context(), sessionsH.AgentLaunch{AgentID: "opencode", Model: metered.Model, Provider: metered.Source}, "opencode", "local"); !errors.Is(err, sessionsH.ErrFailedPrecondition) {
		t.Fatalf("metered and stale must be refused: %v", err)
	}
	got, err := s.composeAgentLaunch(t.Context(), sessionsH.AgentLaunch{AgentID: "opencode", Model: unmetered.Model, Provider: unmetered.Source}, "opencode", "local")
	if err != nil || got != "opencode -m "+unmetered.LaunchModel {
		t.Fatalf("a stale list still offers unmetered choices: %q %v", got, err)
	}
}

func TestCreateComposesBeforeAnythingStarts(t *testing.T) {
	refused := errors.New("refused")
	adapter := &sessionsH.Adapter{ComposeAgentLaunch: func(_ context.Context, intent sessionsH.AgentLaunch, command, targetID string) (string, error) {
		if intent.AgentID != "claude" || command != "claude" || targetID != "local" {
			t.Errorf("intent %+v, command %q, target %q", intent, command, targetID)
		}
		return "", refused
	}}
	if _, err := adapter.Create(t.Context(), sessionsH.CreateInput{LaunchCommand: "claude", TargetID: "local", AgentLaunch: &sessionsH.AgentLaunch{AgentID: "claude", Model: "opus"}}); !errors.Is(err, refused) {
		t.Fatalf("a refused launch must not start: %v", err)
	}
}

func TestResolveLaunchChoiceNeverPicksAMeteredSourceSilently(t *testing.T) {
	metered := modelselection.Choice{Model: "opus", Source: "openrouter", Metered: true}
	subscription := modelselection.Choice{Model: "opus", Source: "subscription"}
	for name, choices := range map[string][]modelselection.Choice{"metered listed first": {metered, subscription}, "metered listed last": {subscription, metered}} {
		if got := resolveLaunchChoice(choices, "opus", ""); got == nil || got.Source != "subscription" {
			t.Errorf("%s: got %+v", name, got)
		}
	}
	if got := resolveLaunchChoice([]modelselection.Choice{metered, subscription}, "opus", "openrouter"); got == nil || got.Source != "openrouter" {
		t.Errorf("a named provider stands: %+v", got)
	}
	if got := resolveLaunchChoice([]modelselection.Choice{metered}, "opus", ""); got == nil || got.Source != "openrouter" {
		t.Errorf("the only offer stands: %+v", got)
	}
	if got := resolveLaunchChoice([]modelselection.Choice{subscription}, "opus", "openrouter"); got != nil {
		t.Errorf("a provider that does not offer it finds nothing: %+v", got)
	}
}

func TestCodexModelEffort(t *testing.T) {
	useRepoPolicy(t, "codex", nil)
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	s := &Server{}
	choices := s.GetRoleModelChoices(t.Context(), "codex", "local", "codex").Choices
	if len(choices) == 0 {
		t.Fatal("no choices")
	}
	c := choices[0]
	if err := os.WriteFile(filepath.Join(dir, "models_cache.json"), []byte(`{"models":[{"slug":"`+c.LaunchModel+`","supported_reasoning_levels":[{"effort":"high"},{"effort":"bad"}]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	intent := sessionsH.AgentLaunch{AgentID: "codex", Model: c.Model, Provider: c.Source, ReasoningEffort: "high"}
	got, err := s.composeAgentLaunch(t.Context(), intent, "codex", "local")
	if err != nil || got != "codex -m "+c.LaunchModel+" -c model_reasoning_effort=high" {
		t.Fatalf("%s %v", got, err)
	}
	for _, v := range []string{"bad", "medium", "high; echo"} {
		intent.ReasoningEffort = v
		if _, err := s.composeAgentLaunch(t.Context(), intent, "codex", "local"); !errors.Is(err, sessionsH.ErrInvalidArgument) {
			t.Fatal(v, err)
		}
	}
}

func TestComposeOpenCodeStepLimit(t *testing.T) {
	s := &Server{}
	for _, tc := range []struct{ command, want string }{
		{"opencode", "vrooli-agent-launcher --agent opencode --step-limit 7 -- "},
		{"vrooli agent launch --runner opencode", "vrooli agent launch --runner opencode --step-limit 7"},
	} {
		got, err := s.composeAgentLaunch(t.Context(), sessionsH.AgentLaunch{AgentID: "opencode", StepLimit: 7}, tc.command, "local")
		if err != nil || got != tc.want {
			t.Fatalf("%q: got %q, %v", tc.command, got, err)
		}
	}
	for _, intent := range []sessionsH.AgentLaunch{{AgentID: "opencode", StepLimit: -1}, {AgentID: "codex", StepLimit: 7}, {AgentID: "opencode", StepLimit: 2147483648}} {
		if _, err := s.composeAgentLaunch(t.Context(), intent, intent.AgentID, "local"); !errors.Is(err, sessionsH.ErrInvalidArgument) {
			t.Fatalf("expected invalid argument for %+v: %v", intent, err)
		}
	}
}
