package kinds

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	capacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/modelvariant"
	"github.com/vrooli/vrooli/packages/modelvariant/variantcatalog"
)

type fixedModels map[string]Choice

func (m fixedModels) List(string) ([]Choice, error) { return nil, nil }
func (m fixedModels) Find(_, id string) (Choice, error) {
	if choice, ok := m[id]; ok {
		return choice, nil
	}
	return Choice{}, ErrInput
}

func everythingInstalled(models Models) Host {
	return Host{LookPath: func(name string) (string, error) { return "/bin/" + name, nil }, Models: models}
}

func mustGet(t *testing.T, id string) Kind {
	t.Helper()
	kind, ok := Get(id)
	if !ok {
		t.Fatalf("no kind %q", id)
	}
	return kind
}

// Every kind a person can pick is complete: words to show, a need the queue
// accepts, and, unless they type the command, a command whose every blank is
// one of its inputs.
func TestEveryKindCanBeShownAndQueued(t *testing.T) {
	for _, kind := range All() {
		if kind.Name == "" || kind.Icon == "" || kind.Takes == "" || kind.Gives == "" {
			t.Errorf("%s has nothing to show for a field", kind.ID)
		}
		if kind.Guess.Demand().RAMBytes <= 0 || kind.Guess.Demand().CPUMilli <= 0 || kind.Guess.Expected() <= 0 {
			t.Errorf("%s has no size or time to start from", kind.ID)
		}
		if kind.Typed {
			continue
		}
		if kind.Requires.Program != kind.Argv[0] || kind.Requires.Install == "" {
			t.Errorf("%s does not say how to get %s", kind.ID, kind.Argv[0])
		}
		command := strings.Join(kind.Argv, " ")
		for _, input := range kind.Inputs {
			command = strings.ReplaceAll(command, "{"+input.ID+"}", "")
		}
		if strings.ContainsAny(command, "{}") {
			t.Errorf("%s leaves a blank: %s", kind.ID, command)
		}
	}
}

func TestResolveFillsTheCommandOnThisComputer(t *testing.T) {
	dir := t.TempDir()
	resolved, err := mustGet(t, "build").Resolve(everythingInstalled(nil), map[string]string{"folder": dir})
	if err != nil || !slices.Equal(resolved.Argv, []string{"make", "--directory", dir, "test"}) {
		t.Fatalf("build = %v, %v", resolved.Argv, err)
	}
	models := fixedModels{"small": {Value: "/models/small.gguf", Need: NeedForModel(4 << 30)}}
	resolved, err = mustGet(t, "chat").Resolve(everythingInstalled(models), map[string]string{"model": "small"})
	if err != nil || !slices.Contains(resolved.Argv, "/models/small.gguf") || resolved.Need.VRAMBytes <= 4<<30 {
		t.Fatalf("chat = %+v, %v; want the model's file and its size", resolved, err)
	}
}

// Sending a ready-made kind needs less trust than typing a command, so an
// input must never turn into an option, a variable or another program.
func TestInputsCannotChangeTheCommand(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "scene.blend")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, try := range map[string]struct {
		kind   string
		inputs map[string]string
	}{
		"an option":           {"build", map[string]string{"folder": dir, "target": "--eval=x"}},
		"a make variable":     {"build", map[string]string{"folder": dir, "target": "SHELL=/tmp/x"}},
		"two arguments":       {"build", map[string]string{"folder": dir, "target": "test\nclean"}},
		"a relative folder":   {"build", map[string]string{"folder": "project"}},
		"a missing folder":    {"build", map[string]string{"folder": dir + "/none"}},
		"a file for a folder": {"build", map[string]string{"folder": file}},
		"an unknown input":    {"build", map[string]string{"folder": dir, "argv": "rm"}},
		"no scene":            {"render", map[string]string{"output": dir}},
		"an unknown model":    {"chat", map[string]string{"model": "/etc/passwd"}},
		"a typed command":     {"other", nil},
	} {
		if resolved, err := mustGet(t, try.kind).Resolve(everythingInstalled(fixedModels{}), try.inputs); !errors.Is(err, ErrInput) {
			t.Errorf("%s: %v, %v; want it refused", name, resolved.Argv, err)
		}
	}
}

func TestAMissingProgramSaysHowToGetIt(t *testing.T) {
	host := Host{LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
	_, err := mustGet(t, "render").Resolve(host, nil)
	if !errors.Is(err, ErrNotInstalled) || !strings.Contains(err.Error(), "Blender") {
		t.Fatalf("err = %v", err)
	}
}

func TestChatModelsComeFromModelForgesCatalogue(t *testing.T) {
	root := t.TempDir()
	if choices, err := (ModelForge{Root: root}).List(FromModels); err != nil || len(choices) != 0 {
		t.Fatalf("without a catalogue = %v, %v; want no models", choices, err)
	}
	variant := func(id, path string) variantcatalog.Variant {
		return variantcatalog.Variant{ID: id, Artifact: modelvariant.ArtifactPin{Files: []modelvariant.FilePin{{Path: path, Bytes: 5 << 30}}}}
	}
	raw, err := json.Marshal(variantcatalog.Index{Schema: variantcatalog.Schema, Variants: map[string]variantcatalog.Variant{
		"loop-9b": variant("loop-9b", "/m/loop.gguf"), "raw": variant("raw", "/m/model.safetensors"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "catalog"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "catalog", "variants.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	choices, err := (ModelForge{Root: root}).List(FromModels)
	want := Choice{ID: "loop-9b", Name: "loop-9b", Value: "/m/loop.gguf", Need: capacity.Demand{VRAMBytes: 5<<30 + 5<<30/10 + 1<<30, RAMBytes: 2 << 30, CPUMilli: 2000}}
	if err != nil || len(choices) != 1 || choices[0] != want {
		t.Fatalf("choices = %+v, %v; want only the model the server can load, sized from its file", choices, err)
	}
}
