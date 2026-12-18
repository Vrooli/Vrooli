package androidadb

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
)

type Runner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type Process interface {
	Start() error
	Interrupt() error
	Kill() error
	Wait() error
}

type commandProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stderr cappedBuffer
}

func (p *commandProcess) Start() error {
	p.stderr.limit = 2048
	p.cmd.Stderr = &p.stderr
	stdin, err := p.cmd.StdinPipe()
	if err != nil {
		return err
	}
	p.stdin = stdin
	return p.cmd.Start()
}

func (p *commandProcess) Interrupt() error {
	if p.stdin == nil {
		return fmt.Errorf("process has not started")
	}
	_, err := p.stdin.Write([]byte{3})
	return err
}

func (p *commandProcess) Kill() error {
	if p.cmd.Process == nil {
		return fmt.Errorf("process has not started")
	}
	return p.cmd.Process.Kill()
}

func (p *commandProcess) Wait() error {
	err := p.cmd.Wait()
	if err != nil {
		if detail := strings.TrimSpace(p.stderr.buffer.String()); detail != "" {
			return fmt.Errorf("%w: %s", err, detail)
		}
	}
	return err
}

type ProcessRunner interface {
	Start(string, ...string) (Process, error)
}

type commandRunner struct {
	requireDefaultADBServer bool
	guest                   *guestConnection
}

// The SDK owns both the server process and its sole emulator. Unlike an
// operator ADB daemon, this server terminates with the guest. Pin its first
// verified transport and reject any replacement connection or installation.
type guestConnection struct {
	port, home, serial string
	bound              atomic.Pointer[guestTransport]
	display            guestDisplay
}
type guestTransport struct{ identity, transport string }

func (g *guestConnection) bind(profile, path, identity, transport string) bool {
	if profile != filepath.Base(g.home) || filepath.Clean(path) != filepath.Join(g.home, profile+".avd") || identity == "" || transport == "" {
		return false
	}
	next := guestTransport{identity, transport}
	g.bound.CompareAndSwap(nil, &next)
	return *g.bound.Load() == next
}

// NewIsolatedGuest pins all commands to the private SDK-owned loopback
// server. -H prevents adb from starting or falling back to an owner server.
func NewIsolatedGuest(serverPort, home, serial string) *Adapter {
	return newAdapter(commandRunner{requireDefaultADBServer: true, guest: &guestConnection{port: serverPort, home: home, serial: serial}}, "")
}

func (r commandRunner) command(ctx context.Context, name string, args ...string) *exec.Cmd {
	// A packaged desktop build ships its own toolchain. Resolve from the app's
	// host tools first so a television or phone works without the operator
	// installing an SDK; fall back to PATH inside the resolver.
	binary := name
	if resolved := hosttools.Resolve(name); resolved.Available {
		binary = resolved.Path
	}
	if r.guest == nil {
		return exec.CommandContext(ctx, binary, args...)
	}
	if name == "adb" {
		args = append([]string{"-H", "127.0.0.1", "-P", r.guest.port}, args...)
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	// A late command must fail before exec once the SDK retires this guest.
	cmd.Dir = r.guest.home
	cmd.Env = []string{"HOME=" + r.guest.home, "TMPDIR=" + r.guest.home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	return cmd
}

type boundedRunner interface {
	RunBounded(context.Context, string, int, ...string) ([]byte, error)
}

type streamingRunner interface {
	stream(context.Context, string, ...string) (*exec.Cmd, error)
}

func (r commandRunner) stream(ctx context.Context, name string, args ...string) (*exec.Cmd, error) {
	return r.command(ctx, name, args...), nil
}

const wirelessADBPort = "5555"

func (r commandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	output, err := r.command(ctx, name, args...).CombinedOutput()
	if err != nil && ctx.Err() != nil {
		return output, fmt.Errorf("command failed (%v) after context ended: %w", err, ctx.Err())
	}
	return output, err
}

func (r commandRunner) RunBounded(ctx context.Context, name string, maxBytes int, args ...string) ([]byte, error) {
	cmd := r.command(ctx, name, args...)
	var stdout, stderr cappedBuffer
	stdout.limit, stderr.limit = maxBytes, 8*1024
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if stdout.exceeded || stderr.exceeded {
		return nil, fmt.Errorf("command output exceeded configured limit")
	}
	if err != nil && ctx.Err() != nil {
		return stdout.buffer.Bytes(), fmt.Errorf("command failed (%v) after context ended: %w", err, ctx.Err())
	}
	return stdout.buffer.Bytes(), err
}

func (r commandRunner) Start(name string, args ...string) (Process, error) {
	return &commandProcess{cmd: r.command(context.Background(), name, args...)}, nil
}
