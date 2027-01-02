// Package androidguest realizes the Android isolated guest as a substrate
// Provider. It drives the governed resource-android-sdk behind the shared
// substrate contract, so the control plane depends on an interface instead of a
// process name: a second backend for linux-kvm (a container runtime, a cloud
// farm) can be added without touching this package or its caller.
package androidguest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/vrooli/platform-go/substrate"
)

const (
	// ProviderName identifies this provider in a provider declaration.
	ProviderName = "android-sdk"
	// sdkCommand is the governed resource executable that owns the Android SDK
	// lifecycle. It is resolved from PATH.
	sdkCommand = "resource-android-sdk"
)

var (
	// ErrUnavailable means the guest could not be started or discovered.
	ErrUnavailable = errors.New("android guest unavailable")
	// ErrBusy means another Android emulator lifecycle operation is in progress.
	ErrBusy = errors.New("another android guest lifecycle operation is in progress")
)

// Kind returns the Android guest substrate this provider realizes on the
// current host, or the empty kind where Android guests are unsupported. The
// host-to-substrate mapping lives once, in the shared model.
func Kind() substrate.SubstrateKind { return substrate.GuestKind() }

// sdkReceipt is the first line resource-android-sdk publishes on an opened
// session. It is an internal detail of the provider: the provider translates it
// into the substrate Guest contract so the control plane never parses it.
type sdkReceipt struct {
	Profile    string               `json:"profile"`
	Serial     string               `json:"serial"`
	ServerPort string               `json:"server_port"`
	Home       string               `json:"home"`
	Plan       substrate.LaunchPlan `json:"plan"`
}

// Session is one started guest process with an open stdin lifetime handle. It
// is a seam: production wraps exec.Cmd, tests supply a fake so the contract is
// proven without booting an emulator.
type Session interface {
	// Receipt decodes the guest coordinates published on stdout.
	Receipt() (substrate.Guest, error)
	// ExitCode reports the process exit code once it has stopped, else -1.
	ExitCode() int
	// Close releases the lifetime handle (closing stdin ends the guest) and
	// waits for exit. It is safe to call more than once.
	Close() error
	// Exited closes when the process has stopped on its own.
	Exited() <-chan struct{}
}

// Spawner starts and probes the resource process. It is injectable so tests do
// not depend on an installed SDK.
type Spawner interface {
	Describe(ctx context.Context, args ...string) ([]byte, error)
	Start(ctx context.Context, args ...string) (Session, error)
}

// Provider realizes the Android guest through resource-android-sdk.
type Provider struct {
	Spawn Spawner
}

// New returns a provider backed by the real resource executable.
func New() *Provider { return &Provider{Spawn: realSpawner{}} }

// init registers the process's default provider so the substrate report and
// doctor, which read the registry, list the Android guest path in whichever
// process links this package (device-control).
func init() { substrate.RegisterProvider(New()) }

func (p *Provider) spawner() Spawner {
	if p.Spawn != nil {
		return p.Spawn
	}
	return realSpawner{}
}

func (p *Provider) Kind() substrate.SubstrateKind { return Kind() }

// Describe reports whether the guest path is ready without starting a guest.
func (p *Provider) Describe(ctx context.Context) substrate.ProviderDeclaration {
	kind := Kind()
	declaration := substrate.ProviderDeclaration{Kind: kind, Provider: ProviderName}
	if kind == "" {
		declaration.Reason = "no Android guest substrate on this host"
		return declaration
	}
	output, err := p.spawner().Describe(ctx, "avd-session", "--check", "--json")
	if err != nil {
		declaration.Reason = sdkCommand + " is not runnable"
		return declaration
	}
	var availability struct {
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
	}
	if err := json.Unmarshal(output, &availability); err != nil {
		declaration.Reason = sdkCommand + " returned an unreadable reply"
		return declaration
	}
	declaration.Installed = availability.Available
	declaration.Reason = availability.Reason
	return declaration
}

// Launch boots a fresh, private guest and returns its coordinates under the
// substrate Guest contract. The caller owns Close.
func (p *Provider) Launch(ctx context.Context, request substrate.GuestRequest) (substrate.Guest, error) {
	kind := Kind()
	if kind == "" {
		return substrate.Guest{}, ErrUnavailable
	}
	session, err := p.spawner().Start(ctx, "avd-session", "--json")
	if err != nil {
		return substrate.Guest{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	type result struct {
		guest substrate.Guest
		err   error
	}
	receipt := make(chan result, 1)
	go func() {
		guest, err := session.Receipt()
		receipt <- result{guest: guest, err: err}
	}()
	select {
	case r := <-receipt:
		if r.err != nil {
			// A session that dies before publishing a receipt carries no
			// coordinates. Exit code 4 is the SDK's "another lifecycle
			// operation in progress".
			_ = session.Close()
			if session.ExitCode() == 4 {
				return substrate.Guest{}, ErrBusy
			}
			return substrate.Guest{}, fmt.Errorf("%w: %v", ErrUnavailable, r.err)
		}
		guest := r.guest
		guest.Kind = kind
		if guest.Profile == "" {
			guest.Profile = request.Profile
		}
		guest.Done = session.Exited()
		guest.Close = func(context.Context) error { return session.Close() }
		return guest, nil
	case <-ctx.Done():
		_ = session.Close()
		return substrate.Guest{}, ErrUnavailable
	}
}

// realSpawner runs the governed resource executable.
type realSpawner struct{}

func (realSpawner) Describe(ctx context.Context, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, sdkCommand, args...)
	return command.Output()
}

func (realSpawner) Start(_ context.Context, args ...string) (Session, error) {
	// The lifetime of the guest is the stdin pipe, so the process deliberately
	// is not tied to a request context: a caller that cancels still owns Close.
	command := exec.Command(sdkCommand, args...)
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := command.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	session := &execSession{stdin: stdin, stdout: stdout, exited: make(chan struct{})}
	go func() {
		session.waitErr = command.Wait()
		session.processState = command.ProcessState
		close(session.exited)
	}()
	return session, nil
}

type execSession struct {
	stdin        io.WriteCloser
	stdout       io.ReadCloser
	exited       chan struct{}
	waitErr      error
	processState *os.ProcessState
	closeOnce    sync.Once
}

func (s *execSession) Receipt() (substrate.Guest, error) {
	var receipt sdkReceipt
	if err := json.NewDecoder(io.LimitReader(s.stdout, 64<<10)).Decode(&receipt); err != nil {
		return substrate.Guest{}, err
	}
	var plan *substrate.LaunchPlan
	if receipt.Plan.Kind != "" {
		value := receipt.Plan
		plan = &value
	}
	return substrate.Guest{
		Kind:     Kind(),
		Profile:  receipt.Profile,
		Serial:   receipt.Serial,
		Endpoint: receipt.Serial,
		Metadata: map[string]string{"server_port": receipt.ServerPort, "home": receipt.Home},
		Plan:     plan,
	}, nil
}

func (s *execSession) ExitCode() int {
	if s.processState == nil {
		return -1
	}
	return s.processState.ExitCode()
}

func (s *execSession) Exited() <-chan struct{} { return s.exited }

func (s *execSession) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		_ = s.stdin.Close()
		select {
		case <-s.exited:
		case <-time.After(5 * time.Second):
			closeErr = errors.New("android guest did not exit after its lifetime handle closed")
			return
		}
		if s.waitErr != nil {
			closeErr = s.waitErr
		}
	})
	return closeErr
}
