package targetruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/api-core/demand"
	"github.com/vrooli/api-core/discovery"
	repocontract "github.com/vrooli/repo-contract-go"
	"test-genie/internal/shared"
)

// Needs declares which target services a phase plan requires.
type Needs struct {
	UI  bool
	API bool
}

// URLs contains the runtime endpoints resolved for a target scenario.
type URLs struct {
	UI  string
	API string
}

// Lease records whether Test Genie started the target scenario for this run.
type Lease struct {
	URLs    URLs
	Started bool

	// The shared hold owns renewal, cancellation and bounded idempotent cleanup.
	demandHold    *demand.Hold
	demandReceipt *DemandLeaseReceipt
}

// DemandLeaseReceipt returns an owner-issued snapshot of the exact control-
// plane demand lease held for this Test Genie target run. It is evidence of
// lease admission, not an authority token; consumers must ask Test Genie to
// verify it against the retained run before acting on it.
func (l Lease) DemandLeaseReceipt() (DemandLeaseReceipt, error) {
	if l.demandHold == nil || l.demandReceipt == nil {
		return DemandLeaseReceipt{}, ErrDemandLeaseUnavailable
	}
	return *l.demandReceipt, nil
}

// Context is the lifetime of work using this target. Renewal loss cancels it
// with the producer error as its cause. Legacy/source-only leases use parent.
func (l Lease) Context(parent context.Context) context.Context {
	if l.demandHold != nil {
		return l.demandHold.Context()
	}
	return parent
}

// NoOp is the typed runtime implementation for repository targets that are
// source trees rather than deployable scenarios. It deliberately succeeds for
// lifecycle calls while retaining an operator-visible reason for the no-op.
type NoOp struct{ reason string }

func NewNoOp(reason string) *NoOp { return &NoOp{reason: strings.TrimSpace(reason)} }
func (n *NoOp) Reason() string {
	if n == nil || n.reason == "" {
		return "target has no deployable runtime"
	}
	return n.reason
}
func (n *NoOp) RestartWithEnv(context.Context, map[string]string, io.Writer) error { return nil }
func (n *NoOp) Restore(context.Context, io.Writer) error                           { return nil }

type (
	CommandRunner func(ctx context.Context, dir string, env map[string]string, logWriter io.Writer, name string, args ...string) error
	PortProbe     func(ctx context.Context, port int) bool
	PIDProbe      func(pid int) bool
)

type scenarioURLResolver interface {
	ResolveScenarioURL(ctx context.Context, scenarioSlug, portKey string) (string, error)
}

const maxLifecycleDiagnosticBytes = 8 * 1024

const defaultStartTimeout = 2 * time.Minute

const (
	jobDemandLeaseTTL       = 10 * time.Minute
	jobDemandConsumerPrefix = "test-genie:job:"
)

// lifecycleDiagnostics retains the tail of lifecycle command output. Startup
// failures frequently put the actionable compiler or configuration error last;
// keeping that tail lets durable suite results name the failed contract instead
// of reducing it to an exit status.
type lifecycleDiagnostics struct {
	data      []byte
	truncated bool
}

func (d *lifecycleDiagnostics) Write(p []byte) (int, error) {
	written := len(p)
	if written == 0 {
		return 0, nil
	}
	if written >= maxLifecycleDiagnosticBytes {
		d.data = append(d.data[:0], p[written-maxLifecycleDiagnosticBytes:]...)
		d.truncated = true
		return written, nil
	}
	overflow := len(d.data) + written - maxLifecycleDiagnosticBytes
	if overflow > 0 {
		d.data = append(d.data[:0], d.data[overflow:]...)
		d.truncated = true
	}
	d.data = append(d.data, p...)
	return written, nil
}

func (d *lifecycleDiagnostics) String() string {
	detail := strings.TrimSpace(string(d.data))
	if detail == "" {
		return ""
	}
	if d.truncated {
		return "[last 8 KiB] " + detail
	}
	return detail
}

// Manager owns lifecycle operations for the scenario under test.
type Manager struct {
	Name         string
	ScenarioDir  string
	Home         string
	StartTimeout time.Duration
	PollInterval time.Duration

	runCommand       CommandRunner
	portOpen         PortProbe
	pidAlive         PIDProbe
	urlResolver      scenarioURLResolver
	demand           demand.LeaseClient
	demandConsumerID string
	demandRequestID  string
}

// New creates a target runtime manager for one scenario.
func New(name, scenarioDir string) *Manager {
	home, _ := os.UserHomeDir()
	return &Manager{
		Name:         strings.TrimSpace(name),
		ScenarioDir:  filepath.Clean(strings.TrimSpace(scenarioDir)),
		Home:         home,
		StartTimeout: 2 * time.Minute,
		PollInterval: 500 * time.Millisecond,
		runCommand:   defaultCommandRunner,
		portOpen:     isPortOpen,
		pidAlive:     isPIDAlive,
		urlResolver:  discovery.NewResolver(discovery.ResolverConfig{}),
	}
}

// WithCommandRunner overrides command execution for tests.
func (m *Manager) WithCommandRunner(run CommandRunner) *Manager {
	if run != nil {
		m.runCommand = run
	}
	return m
}

// WithHome overrides the Vrooli home directory for tests.
func (m *Manager) WithHome(home string) *Manager {
	if strings.TrimSpace(home) != "" {
		m.Home = filepath.Clean(home)
	}
	return m
}

// WithProbes overrides runtime probes for tests.
func (m *Manager) WithProbes(portOpen PortProbe, pidAlive PIDProbe) *Manager {
	if portOpen != nil {
		m.portOpen = portOpen
	}
	if pidAlive != nil {
		m.pidAlive = pidAlive
	}
	return m
}

// WithURLResolver overrides canonical scenario URL discovery for tests.
func (m *Manager) WithURLResolver(resolver scenarioURLResolver) *Manager {
	if resolver != nil {
		m.urlResolver = resolver
	}
	return m
}

// WithDemandLease gives this run a bounded job hold on the target scenario.
// The hold protects both already-running targets and targets started by this
// manager; Cleanup always releases it, even when lifecycle ownership is false.
func (m *Manager) WithDemandLease(client demand.LeaseClient, consumerID, requestID string) *Manager {
	if client != nil {
		m.demand = client
		m.demandConsumerID = strings.TrimSpace(consumerID)
		m.demandRequestID = strings.TrimSpace(requestID)
	}
	return m
}

// EnsureRunning starts the target scenario when the requested runtime URLs are
// not already available. If it starts the target, callers must Cleanup the lease.
func (m *Manager) EnsureRunning(ctx context.Context, needs Needs, logWriter io.Writer) (Lease, error) {
	if !needs.UI && !needs.API {
		return Lease{}, nil
	}
	if err := m.validate(); err != nil {
		return Lease{}, err
	}
	lease := Lease{}
	if m.demand != nil {
		consumerID := strings.TrimSpace(m.demandConsumerID)
		if consumerID == "" {
			consumerID = jobDemandConsumerPrefix + m.Name
		}
		requestID := strings.TrimSpace(m.demandRequestID)
		leaseID := demand.StableLeaseID(consumerID, m.Name, requestID)
		hold, err := demand.AcquireLifetime(ctx, m.demand, demand.AcquireRequest{
			LeaseID: leaseID, Scenario: m.Name, ConsumerID: consumerID,
			Kind: demand.KindJob, RequestID: requestID,
			Metadata: fmt.Sprintf(`{"owner":"test-genie","run_id":%q}`, requestID),
			TTL:      jobDemandLeaseTTL,
		}, "test-genie run completed")
		if err != nil {
			return Lease{}, fmt.Errorf("acquire Test Genie job demand for %s: %w", m.Name, err)
		}
		lease.demandHold = hold
		receipt, err := issueDemandLeaseReceipt(requestID, m.Name, hold.Lease)
		if err != nil {
			_ = hold.Close()
			return Lease{}, fmt.Errorf("issue Test Genie demand lease receipt for %s: %w", m.Name, err)
		}
		lease.demandReceipt = &receipt
		ctx = lease.Context(ctx)
	}

	if urls, ok := m.resolveURLs(ctx, needs); ok {
		lease.URLs = urls
		return lease, nil
	}

	shared.LogStep(logWriter, "starting target scenario %s", m.Name)
	if err := m.runLifecycle(ctx, nil, logWriter, "start"); err != nil {
		if lease.demandReceipt != nil {
			revokeDemandLeaseReceipt(lease.demandReceipt.ReceiptID)
		}
		_ = m.releaseDemand(context.Background(), lease, logWriter)
		return Lease{}, fmt.Errorf("start target scenario %s: %w", m.Name, err)
	}

	urls, err := m.waitForURLs(ctx, needs)
	if err != nil {
		if lease.demandReceipt != nil {
			revokeDemandLeaseReceipt(lease.demandReceipt.ReceiptID)
		}
		_ = m.releaseDemand(context.Background(), lease, logWriter)
		return Lease{}, err
	}
	lease.URLs = urls
	lease.Started = true
	return lease, nil
}

// LiveSurfaces reports the URLs of the target's currently-live surfaces. An
// empty field means that surface is not live. Unlike EnsureRunning, it never
// starts anything — it is a pure read through canonical runtime discovery. The
// self-host guard uses it to reuse a live surface instead of clobbering the
// running process with `scenario start --clean-stale`.
func (m *Manager) LiveSurfaces(ctx context.Context) URLs {
	urls, _ := m.resolveURLs(ctx, Needs{})
	return urls
}

// Cleanup releases this run's demand. A demand-managed target may have gained
// other consumers or explicit ownership since startup; only the control-plane
// reconciler can atomically decide that it is safe to stop. Legacy callers
// without demand management retain their existing start/stop ownership.
func (m *Manager) Cleanup(ctx context.Context, lease Lease, logWriter io.Writer) error {
	if lease.demandReceipt != nil {
		defer revokeDemandLeaseReceipt(lease.demandReceipt.ReceiptID)
	}
	var cleanupErr error
	if lease.Started && lease.demandHold == nil {
		shared.LogStep(logWriter, "stopping target scenario %s", m.Name)
		cleanupErr = m.runLifecycle(ctx, nil, logWriter, "stop")
	}
	if demandErr := m.releaseDemand(ctx, lease, logWriter); demandErr != nil {
		cleanupErr = errors.Join(cleanupErr, demandErr)
	}
	return cleanupErr
}

func (m *Manager) releaseDemand(_ context.Context, lease Lease, logWriter io.Writer) error {
	if lease.demandHold == nil {
		return nil
	}
	if err := lease.demandHold.Close(); err != nil {
		shared.LogWarn(logWriter, "failed to release Test Genie job demand for %s: %v", m.Name, err)
		return fmt.Errorf("release Test Genie job demand for %s: %w", m.Name, err)
	}
	return nil
}

// RestartWithEnv restarts the target scenario with temporary environment
// overrides, usually for playbooks isolation resources.
func (m *Manager) RestartWithEnv(ctx context.Context, env map[string]string, logWriter io.Writer) error {
	if err := m.validate(); err != nil {
		return err
	}
	shared.LogStep(logWriter, "restarting target scenario %s with isolated resources", m.Name)
	return m.runLifecycle(ctx, env, logWriter, "restart")
}

// Restore restarts the target scenario with the normal environment.
func (m *Manager) Restore(ctx context.Context, logWriter io.Writer) error {
	if err := m.validate(); err != nil {
		return err
	}
	shared.LogStep(logWriter, "restoring target scenario %s runtime", m.Name)
	return m.runLifecycle(ctx, nil, logWriter, "restart")
}

func (m *Manager) validate() error {
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("target scenario name is required")
	}
	if strings.TrimSpace(m.Home) == "" {
		return fmt.Errorf("vrooli home directory is required")
	}
	return nil
}

func (m *Manager) startTimeout() time.Duration {
	if m.StartTimeout > 0 {
		return m.StartTimeout
	}
	return defaultStartTimeout
}

func (m *Manager) runLifecycle(ctx context.Context, env map[string]string, logWriter io.Writer, action string) error {
	lifecycleTimeout := m.startTimeout()
	lifecycleCtx, cancel := context.WithTimeout(ctx, lifecycleTimeout)
	defer cancel()

	args := []string{"scenario", action, m.Name, "--clean-stale"}
	if action == "stop" {
		args = []string{"scenario", "stop", m.Name}
	}
	if action != "stop" && strings.TrimSpace(m.ScenarioDir) != "" {
		args = append(args, "--path", m.ScenarioDir)
	}
	if action != "stop" && m.demand != nil {
		args = append(args, "--demand-managed")
	}
	var diagnostics lifecycleDiagnostics
	writer := io.Writer(&diagnostics)
	if logWriter != nil {
		writer = io.MultiWriter(logWriter, &diagnostics)
	}
	if err := m.runCommand(lifecycleCtx, "", env, writer, "vrooli", args...); err != nil {
		if errors.Is(lifecycleCtx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("lifecycle %s timed out after %s: %w", action, lifecycleTimeout, lifecycleCtx.Err())
		}
		if detail := diagnostics.String(); detail != "" {
			return fmt.Errorf("%w; lifecycle %s output: %s", err, action, detail)
		}
		return err
	}
	return nil
}

func (m *Manager) waitForURLs(ctx context.Context, needs Needs) (URLs, error) {
	timeout := m.startTimeout()
	interval := m.PollInterval
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		urls, ok := m.resolveURLs(waitCtx, needs)
		if ok {
			return urls, nil
		}
		select {
		case <-waitCtx.Done():
			return URLs{}, fmt.Errorf("timeout waiting for target scenario %s runtime URLs: %w", m.Name, waitCtx.Err())
		case <-ticker.C:
		}
	}
}

func (m *Manager) resolveURLs(ctx context.Context, needs Needs) (URLs, bool) {
	urls := URLs{}
	if m.urlResolver != nil {
		urls.UI = m.resolveLiveURL(ctx, "UI_PORT")
		urls.API = m.resolveLiveURL(ctx, "API_PORT")
		if needs.UI || needs.API {
			if (!needs.UI || urls.UI != "") && (!needs.API || urls.API != "") {
				return urls, true
			}
		} else if urls.UI != "" && urls.API != "" {
			return urls, true
		}
	}

	// Older lifecycle integrations may still leave process records. Consult
	// these only when canonical discovery cannot satisfy the requested surface.
	records, err := m.readRecords()
	if err != nil {
		return URLs{}, false
	}

	legacy := URLs{}
	for _, record := range records {
		if record.Port <= 0 || !m.pidAlive(record.PID) || !m.portOpen(ctx, record.Port) {
			continue
		}
		step := strings.ToLower(record.Step)
		if legacy.UI == "" && strings.Contains(step, "ui") {
			legacy.UI = fmt.Sprintf("http://127.0.0.1:%d", record.Port)
		}
		if legacy.API == "" && strings.Contains(step, "api") {
			legacy.API = fmt.Sprintf("http://127.0.0.1:%d", record.Port)
		}
	}
	if urls.UI == "" {
		urls.UI = legacy.UI
	}
	if urls.API == "" {
		urls.API = legacy.API
	}
	if needs.UI && urls.UI == "" {
		return URLs{}, false
	}
	if needs.API && urls.API == "" {
		return URLs{}, false
	}
	return urls, true
}

func (m *Manager) resolveLiveURL(ctx context.Context, portKey string) string {
	resolved, err := m.urlResolver.ResolveScenarioURL(ctx, m.Name, portKey)
	if err != nil || strings.TrimSpace(resolved) == "" {
		return ""
	}
	parsed, err := url.Parse(resolved)
	if err != nil || parsed.Port() == "" {
		return ""
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1 || port > 65535 || !m.portOpen(ctx, port) {
		return ""
	}
	return resolved
}

type processRecord struct {
	PID  int    `json:"pid"`
	Port int    `json:"port"`
	Step string `json:"step"`
}

func (m *Manager) readRecords() ([]processRecord, error) {
	processes, err := repocontract.RuntimeHomeEntryPath(m.Home, repocontract.HomeKeyProcesses)
	if err != nil {
		return nil, fmt.Errorf("resolve process records: %w", err)
	}
	processDir := filepath.Join(processes, "scenarios", m.Name)
	files, err := filepath.Glob(filepath.Join(processDir, "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	records := make([]processRecord, 0, len(files))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var record processRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, err
		}
		if record.Step == "" {
			record.Step = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		}
		records = append(records, record)
	}
	return records, nil
}

func defaultCommandRunner(ctx context.Context, dir string, env map[string]string, logWriter io.Writer, name string, args ...string) error {
	cmdArgs := append([]string(nil), args...)
	cmd := exec.CommandContext(ctx, name, cmdArgs...)
	if strings.TrimSpace(dir) != "" {
		cmd.Dir = dir
	}
	cmd.Env = commandEnvironment(env)
	cmd.Stdout = logWriter
	cmd.Stderr = logWriter
	return cmd.Run()
}

func commandEnvironment(overrides map[string]string) []string {
	blocked := map[string]struct{}{
		"API_PORT": {},
		"UI_PORT":  {},
	}
	result := make([]string, 0, len(os.Environ())+len(overrides))
	for _, item := range os.Environ() {
		key, _, ok := strings.Cut(item, "=")
		if ok {
			if _, skip := blocked[key]; skip {
				continue
			}
		}
		result = append(result, item)
	}
	for key, value := range overrides {
		result = append(result, key+"="+value)
	}
	return result
}

func isPortOpen(ctx context.Context, port int) bool {
	dialer := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return process.Signal(syscall.Signal(0)) == nil
}
