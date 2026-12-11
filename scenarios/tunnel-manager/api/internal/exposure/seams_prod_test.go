package exposure

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"tunnel-manager/internal/testutil/mocks"
)

type fakeScenarioFiles struct{ path string }

func (f fakeScenarioFiles) ServiceFile(string) (string, error) { return f.path, nil }

// fixedPorts is a tiny PortResolver returning a single scenario's UI port.
type fixedPorts struct {
	port int
	err  error
}

func (f fixedPorts) UIPort(context.Context, string) (int, error) { return f.port, f.err }

func TestEnsureRunning_SkipsStartWhenPortListening(t *testing.T) {
	cmd := &mocks.FakeCmdRunner{}
	runner := &CLIRunner{
		Runner: cmd.Run,
		Ports:  fixedPorts{port: 21242},
		Dial:   func(context.Context, int) bool { return true }, // already serving
	}
	if err := runner.EnsureRunning(context.Background(), "react-component-library"); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	if cmd.CallCount() != 0 {
		t.Fatalf("expected zero `scenario start` shells for an already-running scenario, got %d", cmd.CallCount())
	}
}

func TestEnsureRunning_UsesSafeRestartWhenNotListening(t *testing.T) {
	cmd := &mocks.FakeCmdRunner{}
	runner := &CLIRunner{
		Runner: cmd.Run,
		Ports:  fixedPorts{port: 21242},
		Dial:   func(context.Context, int) bool { return false }, // cold
	}
	if err := runner.EnsureRunning(context.Background(), "react-component-library"); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	if cmd.CallCount() != 1 {
		t.Fatalf("expected one lifecycle restart, got %d calls", cmd.CallCount())
	}
	got := cmd.Calls[0]
	if got.Name != "vrooli" || len(got.Args) != 3 || got.Args[0] != "scenario" || got.Args[1] != "restart" || got.Args[2] != "react-component-library" {
		t.Fatalf("unexpected argv for restart: %s %v", got.Name, got.Args)
	}
}

func TestEnsureRunning_RangedScenarioFallsBackToRestart(t *testing.T) {
	cmd := &mocks.FakeCmdRunner{}
	// No fixed UI port (ranged scenario): resolver errors, so the fast-path is
	// disabled and EnsureRunning falls back to restart.
	runner := &CLIRunner{
		Runner: cmd.Run,
		Ports:  fixedPorts{err: ErrPortUnresolved{Scenario: "ranged", Reason: "no fixed UI port"}},
		Dial:   func(context.Context, int) bool { t.Fatal("dial must not run when port unresolved"); return false },
	}
	if err := runner.EnsureRunning(context.Background(), "ranged"); err != nil {
		t.Fatalf("EnsureRunning: %v", err)
	}
	if cmd.CallCount() != 1 || cmd.Calls[0].Args[1] != "restart" {
		t.Fatalf("expected one lifecycle restart for unresolved port, got %v", cmd.Calls)
	}
}

func TestFilePortResolverHealthPathUsesScenarioReadinessContract(t *testing.T) {
	path := filepath.Join(t.TempDir(), "service.json")
	if err := os.WriteFile(path, []byte(`{"lifecycle":{"health":{"endpoints":{"ui":"/ui-ready"}}}}`), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	resolver := NewFilePortResolver(fakeScenarioFiles{path: path})
	got, err := resolver.HealthPath(context.Background(), "secrets-manager")
	if err != nil {
		t.Fatalf("HealthPath() error = %v", err)
	}
	if got != "/ui-ready" {
		t.Fatalf("HealthPath() = %q, want /ui-ready", got)
	}
}
