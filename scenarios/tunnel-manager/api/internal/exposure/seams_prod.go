package exposure

import (
	"context"
	"fmt"
	"net"
	"time"

	"tunnel-manager/internal/cmdrunner"
	"tunnel-manager/internal/manifest"
	"tunnel-manager/internal/scenarioroot"
)

// FilePortResolver translates manifest errors into broker preconditions.
type FilePortResolver struct{ files *scenarioroot.Resolver }

func NewFilePortResolver(files *scenarioroot.Resolver) *FilePortResolver {
	return &FilePortResolver{files: files}
}

func (r *FilePortResolver) UIPort(ctx context.Context, scenario string) (int, error) {
	port, err := r.files.UIPort(ctx, scenario)
	if err != nil {
		return 0, ErrPortUnresolved{Scenario: scenario, Reason: err.Error()}
	}
	return port, nil
}

func (r *FilePortResolver) HealthPath(_ context.Context, scenario string) (string, error) {
	svc, err := r.files.Service(scenario)
	if err != nil {
		return "", ErrPortUnresolved{Scenario: scenario, Reason: err.Error()}
	}
	if svc.HealthPath == "" {
		return manifest.DefaultHealthPath, nil
	}
	return svc.HealthPath, nil
}

// CLIRunner ensures the declared UI port is serving. For a cold start or port
// change, lifecycle restart validates and builds the replacement before it
// stops an existing instance.
type CLIRunner struct {
	Runner cmdrunner.Runner
	// Ports resolves the scenario's fixed UI port for the already-running
	// probe. When nil, the fast path is disabled.
	Ports PortResolver
	// Dial probes whether the UI port is already accepting connections.
	// Optional: defaults to a 300ms TCP dial. Injected in tests.
	Dial func(ctx context.Context, port int) bool
}

// NewCLIRunner constructs the production Runner with the already-running
// fast-path enabled via the supplied PortResolver.
func NewCLIRunner(runner cmdrunner.Runner, ports PortResolver) *CLIRunner {
	return &CLIRunner{Runner: runner, Ports: ports}
}

var _ Runner = (*CLIRunner)(nil)

func (r *CLIRunner) EnsureRunning(ctx context.Context, scenario string) error {
	if r.alreadyRunning(ctx, scenario) {
		return nil
	}
	// Lifecycle owns replacement and preserves the old origin if the build fails.
	if _, err := r.Runner(ctx, "vrooli", "scenario", "restart", scenario); err != nil {
		return fmt.Errorf("ensure %q running: %w", scenario, err)
	}
	if _, err := r.Runner(ctx, "vrooli", "scenario", "wait", scenario); err != nil {
		return fmt.Errorf("wait for %q readiness: %w", scenario, err)
	}
	return nil
}

// alreadyRunning reports whether the scenario's fixed UI port is already
// accepting connections, so EnsureRunning can skip the slow start shell. It is
// best-effort: a ranged scenario (no fixed port) or an unwired resolver returns
// false, falling back to the lifecycle restart.
func (r *CLIRunner) alreadyRunning(ctx context.Context, scenario string) bool {
	if r.Ports == nil {
		return false
	}
	port, err := r.Ports.UIPort(ctx, scenario)
	if err != nil || port <= 0 {
		return false
	}
	dial := r.Dial
	if dial == nil {
		dial = dialPort
	}
	return dial(ctx, port)
}

// dialPort is the production probe: a short TCP dial to localhost:<port>.
func dialPort(ctx context.Context, port int) bool {
	d := net.Dialer{Timeout: 300 * time.Millisecond}
	dctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	conn, err := d.DialContext(dctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
