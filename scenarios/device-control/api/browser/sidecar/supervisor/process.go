package supervisor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/envkit-go"
	"github.com/vrooli/platform-go"
	"github.com/vrooli/platform-go/chromesandbox"
)

// Process abstracts process operations for testing.
// The production implementation wraps exec.Cmd.
type Process interface {
	// Start starts the process.
	Start() error

	// Stop stops the process gracefully.
	// It sends SIGTERM and waits up to gracePeriod for exit.
	// If the process doesn't exit, it sends SIGKILL.
	Stop(gracePeriod time.Duration) error

	// Wait blocks until the process exits and returns any error.
	// Returns nil if the process exits with code 0.
	Wait() error

	// Pid returns the process ID, or 0 if not running.
	Pid() int

	// Running returns true if the process is currently running.
	Running() bool

	// ExitChan returns a channel that's closed when the process exits.
	// This allows callers to be notified of process exit without blocking on Wait.
	ExitChan() <-chan struct{}
}

// NodeProcess is a Process implementation that runs a Node.js script.
// It mirrors the service.json pattern: "cd playwright-driver && node dist/server.js"
type NodeProcess struct {
	argv      []string
	driverDir string
	retained  bool
	port      int
	log       *logrus.Logger
	env       []string

	cmd      *exec.Cmd
	exitChan chan struct{}
	exitErr  error
	mu       sync.Mutex
	running  bool
}

// NewNodeProcess creates a new NodeProcess.
//
// Parameters:
//   - nodePath: path to the node binary (e.g., "node" or "/usr/bin/node")
//   - driverDir: directory containing the playwright-driver (e.g., "playwright-driver")
//   - script: script to run within driverDir (e.g., "dist/server.js")
//   - port: port for the driver to listen on
//   - log: logger for process events
func NewNodeProcess(nodePath, driverDir, script string, port int, log *logrus.Logger, env ...string) *NodeProcess {
	return &NodeProcess{
		argv:      []string{nodePath, script},
		driverDir: driverDir,
		port:      port,
		log:       log,
		env:       append([]string(nil), env...),
	}
}

// NewRetainedNodeProcess uses a verified argv and working directory from the
// lifecycle owner for the lifetime of this process supervisor.
func NewRetainedNodeProcess(argv []string, cwd string, port int, log *logrus.Logger, env ...string) *NodeProcess {
	return &NodeProcess{
		argv:      append([]string(nil), argv...),
		driverDir: cwd,
		retained:  true,
		port:      port,
		log:       log,
		env:       append([]string(nil), env...),
	}
}

// Start starts the Node.js process.
func (p *NodeProcess) Start() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.running {
		return fmt.Errorf("process already running")
	}

	workDir := p.driverDir
	scriptPath := p.argv[len(p.argv)-1]
	if !p.retained {
		var err error
		workDir, err = ResolveDriverDir(p.driverDir)
		if err != nil {
			return fmt.Errorf("failed to resolve driver directory: %w", err)
		}
		scriptPath = filepath.Join(workDir, scriptPath)
	}

	if _, err := os.Stat(scriptPath); os.IsNotExist(err) {
		return fmt.Errorf("driver script not found: %s", scriptPath)
	}

	p.cmd = exec.Command(p.argv[0], p.argv[1:]...)
	p.cmd.Dir = workDir

	// The API must checkpoint open devices before stopping the driver. Keep
	// the child out of the scenario-wide stop signal. Its private stdin pipe
	// closes on an API crash, so it still shuts down when the owner vanishes.
	if err := platform.ConfigureCommand(p.cmd, platform.ProcessOptions{Detached: true}); err != nil {
		return err
	}
	if _, err := p.cmd.StdinPipe(); err != nil {
		return fmt.Errorf("driver liveness pipe: %w", err)
	}

	// Set environment variables
	// Include HISTORY_CALLBACK_URL so the driver can send history entries back to the API
	apiPort := os.Getenv("API_PORT")
	if apiPort == "" {
		apiPort = "8080" // Default API port
		p.log.Warn("API_PORT not set, using default for history callbacks")
	}
	historyCallbackURL := fmt.Sprintf("http://127.0.0.1:%s/api/v1/browser/internal/history-callback", apiPort)
	childEnv := envkit.Env{
		fmt.Sprintf("PLAYWRIGHT_DRIVER_PORT=%d", p.port),
		fmt.Sprintf("HISTORY_CALLBACK_URL=%s", historyCallbackURL),
		"DEVICE_CONTROL_OWNER_PORT=" + apiPort,
		"DEVICE_CONTROL_OWNER_PIPE=1",
	}
	// Pass the lifecycle-allocated metrics listener to the driver.
	if metricsPort := os.Getenv("PLAYWRIGHT_DRIVER_METRICS_PORT"); metricsPort != "" {
		childEnv = append(childEnv, fmt.Sprintf("METRICS_PORT=%s", metricsPort))
	}
	p.cmd.Env = envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, childEnv)
	p.cmd.Env = append(p.cmd.Env, p.env...)
	p.cmd.Env = slices.DeleteFunc(p.cmd.Env, func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(name, "ELECTRON_RUN_AS_NODE") || strings.EqualFold(name, "BROWSERBASE_API_KEY") ||
			strings.EqualFold(name, "CHROME_DEVEL_SANDBOX") ||
			strings.EqualFold(name, "NODE_OPTIONS") ||
			strings.EqualFold(name, "NODE_PATH") ||
			(p.retained && strings.EqualFold(name, lifecycle.RetainedSidecarsEnv))
	})

	if helper := chromesandbox.Helper(); helper != "" {
		p.cmd.Env = append(p.cmd.Env, "CHROME_DEVEL_SANDBOX="+helper)
	}

	// Capture stdout/stderr for logging
	p.cmd.Stdout = &logWriter{log: p.log, level: logrus.InfoLevel, prefix: "[playwright-driver]"}
	p.cmd.Stderr = &logWriter{log: p.log, level: logrus.WarnLevel, prefix: "[playwright-driver]"}

	// Start the process
	if err := p.cmd.Start(); err != nil {
		return fmt.Errorf("failed to start process: %w", err)
	}

	release, err := platform.AssignProcessContainment(p.cmd.Process)
	if err != nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
		return fmt.Errorf("contain driver process: %w", err)
	}
	p.running = true
	p.exitChan = make(chan struct{})

	// Monitor process exit in background
	go p.waitForExit(release)

	p.log.WithFields(logrus.Fields{
		"pid":  p.cmd.Process.Pid,
		"port": p.port,
		"dir":  workDir,
	}).Info("Started playwright-driver process")

	return nil
}

// waitForExit waits for the process to exit and updates state.
func (p *NodeProcess) waitForExit(release func()) {
	err := p.cmd.Wait()
	release()

	p.mu.Lock()
	p.running = false
	p.exitErr = err
	close(p.exitChan)
	p.mu.Unlock()

	if err != nil {
		p.log.WithError(err).Warn("playwright-driver process exited with error")
	} else {
		p.log.Info("playwright-driver process exited normally")
	}
}

// Stop stops the process gracefully.
func (p *NodeProcess) Stop(gracePeriod time.Duration) error {
	p.mu.Lock()
	if !p.running {
		p.mu.Unlock()
		return nil
	}
	cmd := p.cmd
	exitChan := p.exitChan
	p.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return nil
	}

	pid := cmd.Process.Pid
	p.log.WithField("pid", pid).Info("Stopping playwright-driver process")

	// Ask the owned process group to drain.
	if err := platform.GracefulStopProcess(cmd.Process); err != nil {
		// Process may have already exited
		if !errors.Is(err, os.ErrProcessDone) {
			p.log.WithError(err).Warn("Could not request a graceful stop")
		}
	}

	// Wait for graceful exit or timeout
	select {
	case <-exitChan:
		p.log.WithField("pid", pid).Info("Process exited gracefully")
		return nil
	case <-time.After(gracePeriod):
		p.log.WithField("pid", pid).Warn("Grace period expired, sending SIGKILL")
	}

	// Send SIGKILL
	if err := cmd.Process.Kill(); err != nil {
		if !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("failed to kill process: %w", err)
		}
	}

	// Wait for the kill to take effect
	<-exitChan
	p.log.WithField("pid", pid).Info("Process killed")

	return nil
}

// Wait blocks until the process exits.
func (p *NodeProcess) Wait() error {
	p.mu.Lock()
	exitChan := p.exitChan
	p.mu.Unlock()

	if exitChan == nil {
		return fmt.Errorf("process not started")
	}

	<-exitChan

	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitErr
}

// Pid returns the process ID.
func (p *NodeProcess) Pid() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// Running returns true if the process is running.
func (p *NodeProcess) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running
}

// ExitChan returns a channel that's closed when the process exits.
func (p *NodeProcess) ExitChan() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.exitChan
}

// ResolveDriverDir selects the same driver for preflight and process launch.
// If the path is absolute, it's used as-is.
// If relative, it's resolved relative to the API binary's parent directory
// (the scenario root), falling back to the current working directory.
func ResolveDriverDir(dir string) (string, error) {
	// If already absolute, use as-is
	if filepath.IsAbs(dir) {
		return dir, nil
	}

	// Try to resolve relative to the API binary location. Development builds
	// place the API at <scenario>/api/<binary>, while desktop bundles place it
	// at <bundle>/bin/api/<binary> and stage the driver at <bundle>/<driver>.
	// Check both layouts so the same sidecar supervisor owns the driver in each
	// tier.
	if execPath, err := os.Executable(); err == nil {
		execDir := filepath.Dir(execPath)
		candidates := []string{
			filepath.Join(filepath.Dir(execDir), dir),
			filepath.Join(filepath.Dir(filepath.Dir(execDir)), dir),
		}
		for _, candidatePath := range candidates {
			if absPath, err := filepath.Abs(candidatePath); err == nil {
				if info, err := os.Stat(absPath); err == nil && info.IsDir() {
					return absPath, nil
				}
			}
		}
	}

	// Fall back to resolving relative to current working directory
	return filepath.Abs(dir)
}

// logWriter is an io.Writer that logs each line to logrus.
type logWriter struct {
	log    *logrus.Logger
	level  logrus.Level
	prefix string
	buf    []byte
}

func (w *logWriter) Write(p []byte) (n int, err error) {
	w.buf = append(w.buf, p...)

	// Process complete lines
	for {
		idx := -1
		for i, b := range w.buf {
			if b == '\n' {
				idx = i
				break
			}
		}
		if idx == -1 {
			break
		}

		line := string(w.buf[:idx])
		w.buf = w.buf[idx+1:]

		if len(line) > 0 {
			w.log.Log(w.level, w.prefix+" "+line)
		}
	}

	return len(p), nil
}

// compile-time check
var _ Process = (*NodeProcess)(nil)
