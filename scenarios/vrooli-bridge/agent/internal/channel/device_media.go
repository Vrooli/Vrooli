package channel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/bridgemedia"
	"github.com/vrooli/cliresolve"
)

// DeviceMediaAdapter opens one node-local persistent media stream for a
// device-media session. The returned stream is the raw framed mediabundle byte
// stream; the session layer forwards it to Bridge unchanged.
type DeviceMediaAdapter interface {
	Open(ctx context.Context, open *bridgemedia.Open) (io.ReadCloser, error)
}

type commandDeviceMediaAdapter struct {
	bin      string
	workDir  string
	resolver *cliresolve.Resolver
	logger   *log.Logger
}

func newCommandDeviceMediaAdapter(bin, workDir string, logger *log.Logger) DeviceMediaAdapter {
	if logger == nil {
		logger = log.Default()
	}
	return &commandDeviceMediaAdapter{
		bin: strings.TrimSpace(bin), workDir: strings.TrimSpace(workDir),
		resolver: cliresolve.New(homeForVrooliBinary(bin)), logger: logger,
	}
}

func (a *commandDeviceMediaAdapter) Open(ctx context.Context, open *bridgemedia.Open) (io.ReadCloser, error) {
	if open == nil {
		return nil, errors.New("device media open command is required")
	}
	deviceID := strings.TrimSpace(open.DeviceID)
	actor := strings.TrimSpace(open.Actor)
	lease := strings.TrimSpace(open.LeaseToken)
	mode := strings.ToLower(strings.TrimSpace(open.Mode))
	if deviceID == "" || actor == "" || lease == "" {
		return nil, errors.New("device media open requires device_id, actor, and lease_token")
	}
	if mode != "frames" && mode != "h264" {
		return nil, fmt.Errorf("device media mode %q is unsupported", mode)
	}
	for _, token := range []string{deviceID, actor, lease, mode} {
		if err := validateMediaArgvToken(token); err != nil {
			return nil, err
		}
	}
	resolved, err := a.resolveDeviceControlCLI()
	if err != nil {
		return nil, err
	}
	argv := []string{
		resolved, "device", "media-stream", deviceID,
		"--lease", lease, "--actor", actor, "--mode", mode,
	}
	// #nosec G204 -- argv is a fixed installed CLI, allowlisted verb, and
	// validated typed values; no shell string is constructed.
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if a.workDir != "" {
		cmd.Dir = a.workDir
	}
	cmd.Env = interactiveCommandEnv(resolved, interactiveCommandEnv(a.bin, os.Environ()))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("device media stream stdin: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("device media stream stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("start device media stream: %w", err)
	}
	process := &deviceMediaProcess{cmd: cmd, stdin: stdin, stdout: stdout, done: make(chan struct{})}
	go func() {
		process.waitErr = cmd.Wait()
		close(process.done)
	}()
	return process, nil
}

func (a *commandDeviceMediaAdapter) resolveDeviceControlCLI() (string, error) {
	resolver := a.resolver
	if resolver == nil {
		resolver = cliresolve.New(homeForVrooliBinary(a.bin))
	}
	resolved, err := resolver.Executable("device-control")
	if err != nil {
		return "", fmt.Errorf("resolve device-control CLI for media stream: %w", err)
	}
	return resolved, nil
}

func validateMediaArgvToken(value string) error {
	if strings.HasPrefix(value, "-") {
		return errors.New("device media argument must not start with '-'")
	}
	if strings.ContainsAny(value, "\x00\r\n") {
		return errors.New("device media argument contains an invalid control character")
	}
	if err := cliresolve.ValidateArgvToken(value); err != nil {
		return fmt.Errorf("device media argument: %w", err)
	}
	return nil
}

type deviceMediaProcess struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    io.ReadCloser
	waitErr   error
	done      chan struct{}
	closeOnce sync.Once
}

func (p *deviceMediaProcess) Read(buf []byte) (int, error) {
	return p.stdout.Read(buf)
}

// Close closes the command's stdin so the stream command can close its
// node-local media session and exit, then kills it if it does not stop within
// the graceful window.
func (p *deviceMediaProcess) Close() error {
	if p == nil {
		return nil
	}
	p.closeOnce.Do(func() {
		_ = p.stdin.Close()
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-p.done:
		case <-timer.C:
			if p.cmd.Process != nil {
				_ = p.cmd.Process.Kill()
			}
			<-p.done
		}
	})
	return nil
}
