package localmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/harnesscontract"
)

func (f *fakeRunner) asked(prefix string) bool {
	for _, c := range f.calls {
		if strings.HasPrefix(c.name+" "+strings.Join(c.args, " "), prefix) {
			return true
		}
	}
	return false
}

func TestASessionUsesAReadyModelAsItIs(t *testing.T) {
	const role, model = "code.local", "small:1b"
	for _, one := range []struct {
		name      string
		admitted  bool
		installed []string
		downloads bool
	}{
		{name: "ready", admitted: true, installed: []string{model}},
		{name: "never probed", installed: []string{model}, downloads: true},
		{name: "not here", admitted: true, installed: []string{"other:1b"}, downloads: true},
	} {
		t.Run(one.name, func(t *testing.T) {
			runner := &fakeRunner{role: role, model: model, installed: one.installed}
			receipt, err := PrepareSession(context.Background(), role, Hooks{
				Runner: runner, EvidencePath: "/evidence.json",
				Admitted:        func(got string) bool { return one.admitted && got == model },
				CommitSelection: func(context.Context, string) error { t.Error("the user's own settings were changed"); return nil },
			})
			if err != nil || receipt.Status != "ready" || receipt.SelectedModel != "" {
				t.Fatalf("receipt = %+v, %v", receipt, err)
			}
			if source := receipt.Source; source == nil || source.Kind != "local" || source.Model != model || source.BaseURL != ollamaSessionURL || source.SecretEnv != "" {
				t.Errorf("source = %+v", source)
			}
			if runner.asked("resource-ollama ensure") != one.downloads || runner.asked("resource-ollama capacity reserve-model") != one.downloads {
				t.Errorf("it asked %v", runner.calls)
			}
			if one.downloads && !runner.asked("resource-ollama models probe-tools --role code.local --json --write-evidence /evidence.json") {
				t.Error("the probe's verdict is not kept, so every session would probe again")
			}
		})
	}
}

func TestASessionThatCannotBePreparedHasNoSource(t *testing.T) {
	for _, fails := range []string{"resource-ollama policy resolve", "resource-ollama capacity confirm-model-reservation", "resource-ollama ensure", "resource-ollama models probe-tools"} {
		receipt, err := PrepareSession(context.Background(), "code.local", Hooks{Runner: &fakeRunner{role: "code.local", model: "small:1b", failPrefix: fails}})
		if err == nil || receipt.Status != "failed" || receipt.Source != nil {
			t.Errorf("%s: %+v, %v", fails, receipt, err)
		}
	}
}

func TestThePrepareCommandPrintsOneReceipt(t *testing.T) {
	evidence := filepath.Join(t.TempDir(), "evidence.json")
	t.Setenv(harnesscontract.EvidenceConfigEnv, evidence)
	var out, progress bytes.Buffer
	runner := &fakeRunner{role: "code.local", model: "small:1b"}
	handlers := &Handlers{Stdout: &out, Stderr: &progress, Hooks: Hooks{Runner: runner}}
	if err := handlers.Prepare([]string{"--role", "code.local", "--json"}); err != nil {
		t.Fatal(err)
	}
	var receipt Receipt
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil || receipt.Source == nil {
		t.Fatalf("receipt = %q, %v", out.String(), err)
	}
	if !runner.asked("resource-ollama models probe-tools --role code.local --json --write-evidence " + evidence) {
		t.Errorf("it asked %v", runner.calls)
	}
	for _, wrong := range [][]string{{}, {"--role", "code.local", "more"}, {"--role", "code.local", "--timeout-seconds", "0"}} {
		if err := handlers.Prepare(wrong); err == nil {
			t.Errorf("%v is accepted", wrong)
		}
	}
}

// Agent Manager reads the model of this role from OpenCode's policy, and Ollama's
// policy decides which one is prepared. A run refuses to start when they differ.
func TestBothPoliciesNameTheSameLocalModel(t *testing.T) {
	model := func(resource string) string {
		var policy struct {
			Roles map[string]struct {
				Model string `json:"model"`
			} `json:"roles"`
		}
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", resource, "model-policy.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &policy); err != nil {
			t.Fatal(err)
		}
		return policy.Roles["code.local"].Model
	}
	if ours, theirs := model("opencode"), model("ollama"); ours != "ollama/"+theirs || theirs == "" {
		t.Errorf("OpenCode's code.local is %q, Ollama's is %q", ours, theirs)
	}
}
