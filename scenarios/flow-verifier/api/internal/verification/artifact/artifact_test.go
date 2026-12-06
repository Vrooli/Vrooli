package artifact

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"flow-verifier/internal/flows/kinds/temporal/contract"
	"flow-verifier/internal/flows/kinds/temporal/model"
	"flow-verifier/internal/testkit"
	"flow-verifier/internal/verification/quint"
)

func TestCanonicalJSONIsDeterministic(t *testing.T) {
	value := map[string]any{"b": 2, "a": []string{"x", "y"}}
	first, err := CanonicalJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CanonicalJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("canonical JSON was not deterministic")
	}
}

func TestBuildUsesRunnerAndNormalizesGeneratedTraces(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, GeneratorPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, GeneratorPath, "go.mod"), []byte("module test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	flow := discoveredFixture(t, root)
	const rendered = "module Example {}"
	writeFile(t, root, flow.Layout.ModelPath, "unrelated workspace model")
	runner := inspectingRunner{inspect: func(command quint.Command) {
		if command.Dir == root || filepath.IsAbs(command.Args[2]) {
			t.Fatalf("runner used workspace model: %+v", command)
		}
		got, err := os.ReadFile(filepath.Join(command.Dir, command.Args[2]))
		if err != nil || string(got) != rendered {
			t.Fatalf("runner input = %q, %v", got, err)
		}
	}}
	built, err := Build(context.Background(), flow, BuildOptions{
		Root:         root,
		Rendered:     rendered,
		QuintVersion: "0.32.0",
		RunQuint:     true,
		Runner:       runner,
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(built.GeneratedTraces) != 1 {
		t.Fatalf("generated traces = %d, want 1", len(built.GeneratedTraces))
	}
	if got := strings.Join(built.GeneratedChecks, ","); got != GeneratedCheckTransitionTable {
		t.Fatalf("generated checks = %q, want transitionTable", got)
	}
	if !built.Coverage.TransitionMatrixComplete {
		t.Fatalf("transition matrix should be complete")
	}
	if !built.Coverage.NamedTraces.AllStatesCovered || !built.Coverage.NamedTraces.AllEventsCovered {
		t.Fatalf("named traces should cover all states and events: %+v", built.Coverage.NamedTraces)
	}
	if built.Coverage.GeneratedTraces.AllPairsCovered == nil || *built.Coverage.GeneratedTraces.AllPairsCovered {
		t.Fatalf("generated trace pair coverage should not be inferred from matrix completeness: %+v", built.Coverage.GeneratedTraces)
	}
	if got := strings.Join(built.Coverage.GeneratedTraces.CoveredPairs, ","); got != "idle/start" {
		t.Fatalf("generated trace covered pairs = %q, want idle/start", got)
	}
}

func TestBuildReportsRunnerFailures(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, GeneratorPath), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, filepath.Join(GeneratorPath, "go.mod"), "module test\n")
	flow := discoveredFixture(t, root)
	_, err := Build(context.Background(), flow, BuildOptions{
		Root:         root,
		Rendered:     "module Example {}",
		QuintVersion: "0.32.0",
		RunQuint:     true,
		Runner:       failingRunner{},
	})
	if err == nil || !strings.Contains(err.Error(), "command failed: quint test") || !strings.Contains(err.Error(), "stderr") {
		t.Fatalf("Build() error = %v", err)
	}
}

func TestBuildRejectsContractChangedDuringVerification(t *testing.T) {
	root := t.TempDir()
	flow := discoveredFixture(t, root)
	runner := changingContractRunner{change: func() {
		path := filepath.Join(root, flow.ContractPath)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, root, flow.ContractPath, string(data)+"\n")
	}}
	_, err := Build(t.Context(), flow, BuildOptions{
		Root: root, Rendered: "module Example {}", RunQuint: true, Runner: runner,
	})
	if !errors.Is(err, ErrContractChanged) {
		t.Fatalf("Build() = %v, want changed contract error", err)
	}
}

func discoveredFixture(t *testing.T, root string) model.Flow {
	t.Helper()
	fixture := testkit.ValidRawContract()
	testkit.WriteFlowJSON(t, root, fixture.ContractPath, fixture)
	raw, err := contract.LoadRaw(filepath.Join(root, fixture.ContractPath), fixture.ContractPath)
	if err != nil {
		t.Fatal(err)
	}
	return testkit.MustCompile(t, raw)
}

type changingContractRunner struct{ change func() }

func (r changingContractRunner) Run(ctx context.Context, command quint.Command) (quint.Result, error) {
	if len(command.Args) >= 2 && command.Args[1] == "run" {
		r.change()
	}
	return testkit.FakeRunner{}.Run(ctx, command)
}

type inspectingRunner struct{ inspect func(quint.Command) }

func (r inspectingRunner) Run(ctx context.Context, command quint.Command) (quint.Result, error) {
	r.inspect(command)
	return testkit.FakeRunner{}.Run(ctx, command)
}

type failingRunner struct{}

func (f failingRunner) Run(_ context.Context, command quint.Command) (quint.Result, error) {
	if len(command.Args) >= 2 && command.Args[1] == "test" {
		return quint.Result{Stdout: "stdout", Stderr: "stderr"}, os.ErrPermission
	}
	return testkit.FakeRunner{}.Run(context.Background(), command)
}

func writeFile(t *testing.T, root string, rel string, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
