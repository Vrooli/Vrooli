package core

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"agent-manager/internal/domain"

	"github.com/vrooli/cli-core/cliutil"
)

const readyOllama = `{"status":"ready","runtime":"ollama","role":"code.local","model":"small:1b","model_source":{"id":"Ollama","kind":"local","model":"small:1b","base_url":"http://127.0.0.1:11434/v1","context_tokens":16384}}`

func localRun(model, role string) *domain.RunConfig {
	return &domain.RunConfig{
		RunnerType: domain.RunnerTypeOpenCode, Model: model,
		AllowedTools: []string{"read_file", "write_file"}, DeniedTools: []string{"git_push"},
		PolicySnapshot: &domain.ExecutionPolicySnapshot{SelectedCandidate: domain.ExecutionCandidate{RunnerType: domain.RunnerTypeOpenCode, ResourceRole: role, Model: model}},
	}
}

// The model of this computer is prepared by its owner, for this run alone, and
// what the run may do stays as it was.
func TestALocalModelIsPreparedForTheRunAlone(t *testing.T) {
	for _, one := range []struct{ name, model, command, answer string }{
		{"ollama", "ollama/small:1b", "resource-opencode local-model prepare --role code.local --json", readyOllama},
		{"llama.cpp", "llama-cpp/loop", "resource-opencode local-model select --runtime llama-cpp --role code.local --json", `{"status":"ready","runtime":"llama-cpp","role":"code.local","selected_model":"llama-cpp/loop"}`},
	} {
		t.Run(one.name, func(t *testing.T) {
			cfg, before := localRun(one.model, "code.local"), localRun(one.model, "code.local")
			given := map[string]string{"MINE": "1"}
			asked, said := "", ""
			got, err := prepareLocalModel(context.Background(), cfg, given, func(text string) { said = text }, func(_ context.Context, name string, args ...string) ([]byte, error) {
				asked = name + " " + strings.Join(args, " ")
				return []byte(one.answer), nil
			})
			if err != nil || asked != one.command {
				t.Fatalf("asked %q, %v", asked, err)
			}
			if !strings.Contains(said, "downloaded") {
				t.Errorf("a person who waits is told %q", said)
			}
			if !reflect.DeepEqual(cfg, before) || len(given) != 1 || got["MINE"] != "1" {
				t.Error("the run's own settings were changed")
			}
			if one.name != "ollama" {
				return
			}
			var source cliutil.ModelSource
			if err := json.Unmarshal([]byte(got[cliutil.ModelSourceEnvironment]), &source); err != nil || source.Model != "small:1b" || source.ContextTokens != 16384 {
				t.Errorf("the run's model is %+v, %v", source, err)
			}
			// The launch then uses that model and nothing else.
			args, _, err := cliutil.ResolveModelSourceEnvironment("opencode", []string{"run", "-m", one.model}, []string{cliutil.ModelSourceEnvironment + "=" + got[cliutil.ModelSourceEnvironment]})
			if err != nil || !reflect.DeepEqual(args, []string{"run", "--model", "vrooli-source/small:1b"}) {
				t.Errorf("it starts with %v, %v", args, err)
			}
		})
	}
}

func TestOtherRunsPrepareNothing(t *testing.T) {
	codex := localRun("ollama/small:1b", "code.local")
	codex.RunnerType = domain.RunnerTypeCodex
	chosen := map[string]string{cliutil.ModelSourceEnvironment: `{"kind":"vrooli_credits"}`}
	for name, one := range map[string]struct {
		cfg *domain.RunConfig
		env map[string]string
	}{
		"nothing chosen":          {},
		"a hosted model":          {cfg: localRun("openrouter/a/b", "code.default")},
		"a model a person named":  {cfg: localRun("ollama/small:1b", "code.default")},
		"another agent":           {cfg: codex},
		"a source chosen already": {cfg: localRun("ollama/small:1b", "code.local"), env: chosen},
	} {
		got, err := prepareLocalModel(context.Background(), one.cfg, one.env, func(string) { t.Errorf("%s: it speaks", name) }, func(context.Context, string, ...string) ([]byte, error) {
			t.Errorf("%s: something was prepared", name)
			return nil, nil
		})
		if err != nil || !reflect.DeepEqual(got, one.env) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

func TestARunNeverStartsOnAnotherLocalModel(t *testing.T) {
	answers := func(text string, err error) localPreparer {
		return func(context.Context, string, ...string) ([]byte, error) { return []byte(text), err }
	}
	other := localRun("ollama/small:1b", "code.local")
	other.PolicySnapshot.SelectedCandidate.Model = "ollama/other:1b"
	for name, one := range map[string]struct {
		cfg *domain.RunConfig
		run localPreparer
	}{
		"another role":         {localRun("llama-cpp/loop", "code.default"), answers("{}", nil)},
		"another choice":       {other, answers(readyOllama, nil)},
		"another model":        {localRun("ollama/small:1b", "code.local"), answers(strings.ReplaceAll(readyOllama, "small", "other"), nil)},
		"another llama model":  {localRun("llama-cpp/loop", "code.local"), answers(`{"status":"ready","runtime":"llama-cpp","role":"code.local","selected_model":"llama-cpp/other"}`, nil)},
		"no source":            {localRun("ollama/small:1b", "code.local"), answers(`{"status":"ready","runtime":"ollama","role":"code.local","model":"small:1b"}`, nil)},
		"it could not be done": {localRun("ollama/small:1b", "code.local"), answers("", errors.New("no room"))},
		"no answer":            {localRun("ollama/small:1b", "code.local"), answers("", nil)},
	} {
		if _, err := prepareLocalModel(context.Background(), one.cfg, nil, func(string) {}, one.run); err == nil {
			t.Errorf("%s: the run starts", name)
		}
	}
}
