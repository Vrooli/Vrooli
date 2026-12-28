package managed

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/managedservice"
	"github.com/vrooli/vrooli/packages/capabilityprobe"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"

	"vrooli-bridge/agent/internal/platform"
	"vrooli-bridge/agent/internal/service"
)

// supervisor is the computer's own service manager.
type supervisor struct {
	unit    *service.Definition
	running bool
	refuse  error
	stuck   bool
	// Nobody is signed in.
	signedOut bool
	// starts: programs belong to somebody's desktop. boot: why a program
	// can't be made to start without a login.
	// undone counts how often the setting was put back.
	starts service.BootStart
	boot   error
	undone int
}

func (*supervisor) Kind() platform.ServiceManagerKind         { return platform.ServiceManagerSystemd }
func (*supervisor) Render(service.Definition) (string, error) { return "", nil }
func (s *supervisor) Install(_ context.Context, d service.Definition) (service.InstallResult, error) {
	if s.refuse != nil {
		return service.InstallResult{}, s.refuse
	}
	s.unit, s.running = &d, true
	return service.InstallResult{}, nil
}
func (s *supervisor) BootStart(service.Definition) service.BootStart { return s.starts }
func (s *supervisor) StartAtBoot(_ context.Context, _ service.Definition, receipt string) error {
	if s.boot != nil || s.starts == service.BootStartOn {
		return s.boot
	}
	s.starts = service.BootStartOn
	return errors.Join(os.MkdirAll(filepath.Dir(receipt), 0o700), os.WriteFile(receipt, nil, 0o600))
}
func (s *supervisor) UndoStartAtBoot(_ context.Context, receipt string) error {
	if s.signedOut {
		return service.ErrNobodySignedIn
	}
	s.undone++
	return os.Remove(receipt)
}
func (s *supervisor) Status(context.Context, service.Definition) (service.StatusResult, error) {
	return service.StatusResult{Installed: s.unit != nil, Running: s.running, Detail: "exit 1"}, nil
}
func (s *supervisor) Uninstall(context.Context, service.Definition) (service.UninstallResult, error) {
	if !s.stuck {
		s.unit, s.running = nil, false
	}
	return service.UninstallResult{}, nil
}

type rig struct {
	*Host
	units   *supervisor
	program []byte
	reads   int
	store   string
}

func newRig(t *testing.T) *rig {
	r := &rig{units: &supervisor{starts: service.BootStartOn}, program: bytes.Repeat([]byte("one"), 1000), store: `{"initialized":true,"unattended":{"enabled":true,"key_store":"tpm"}}`}
	r.Host = &Host{Home: t.TempDir(), Services: r.units, Read: func(_ context.Context, _ string, at int64) ([]byte, error) {
		r.reads++
		return r.program[min(at, int64(len(r.program))):min(at+700, int64(len(r.program)))], nil
	}, StoreStatus: func(context.Context) ([]byte, error) { return []byte(r.store), nil }}
	return r
}

func (r *rig) do(kind companionv1.CompanionOperationKind) *companionv1.CompanionResponse {
	return r.Handle(context.Background(), &companionv1.CompanionCommand{OperationId: "op", NodeId: "attic", ServiceId: managedservice.ComputeWatcher, Kind: kind, BinarySha256: sum(r.program), BinaryBytes: int64(len(r.program))})
}

func sum(b []byte) string { d := sha256.Sum256(b); return hex.EncodeToString(d[:]) }

func (r *rig) path() string {
	row, _ := managedservice.Get(managedservice.ComputeWatcher)
	return row.Path(runtime.GOOS, r.Home)
}

const (
	install = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSTALL
	inspect = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT
	upgrade = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_UPGRADE
	remove  = companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REMOVE
)

func TestAProgramIsInstalledUpgradedAndRemoved(t *testing.T) {
	r := newRig(t)
	require.Equal(t, absent, r.do(inspect).GetState())
	out := r.do(install)
	require.Equal(t, ready, out.GetState(), out.GetRecovery())
	require.Equal(t, sum(r.program), out.GetVersion())
	data := filepath.Join(r.Home, ".vrooli", "compute-watcher")
	require.Equal(t, r.path(), r.units.unit.ExecPath)
	require.Equal(t, []string{"--data", data}, r.units.unit.Args)

	reads := r.reads
	require.Equal(t, ready, r.do(install).GetState())
	require.Equal(t, reads, r.reads, "the same program is not fetched twice")

	r.program = []byte("two")
	require.Equal(t, sum(r.program), r.do(upgrade).GetVersion())
	r.units.running = false
	require.Equal(t, degraded, r.do(inspect).GetState())

	require.NoError(t, os.WriteFile(filepath.Join(data, "list-a.json"), []byte("{}"), 0o600))
	require.Equal(t, companionv1.CompanionState_COMPANION_STATE_REMOVED, r.do(remove).GetState())
	require.NoFileExists(t, r.path())
	require.NoDirExists(t, data)
	require.Equal(t, absent, r.do(inspect).GetState())
	require.Equal(t, companionv1.CompanionState_COMPANION_STATE_REMOVED, r.do(remove).GetState(), "removing twice is fine")
}

func TestOnlyTheAnnouncedProgramIsPlaced(t *testing.T) {
	r := newRig(t)
	require.Equal(t, ready, r.do(install).GetState())
	good := r.program
	for name, read := range map[string]Read{
		"other bytes": func(_ context.Context, _ string, at int64) ([]byte, error) { return bytes.Repeat([]byte("x"), 3), nil },
		"too short":   func(context.Context, string, int64) ([]byte, error) { return nil, nil },
		"too long":    func(context.Context, string, int64) ([]byte, error) { return bytes.Repeat([]byte("x"), 99), nil },
		"cut off":     func(context.Context, string, int64) ([]byte, error) { return nil, errors.New("connection lost") },
	} {
		r.Host.Read = read
		r.program = []byte("newer!")
		require.Equal(t, failed, r.do(upgrade).GetState(), name)
		have, err := os.ReadFile(r.path())
		require.NoError(t, err)
		require.Equal(t, good, have, name)
	}
	left, err := os.ReadDir(filepath.Dir(r.path()))
	require.NoError(t, err)
	require.Len(t, left, 1, "half a program is not left behind")
}

func TestAComputerThatOnlySendsReadingsHostsNothing(t *testing.T) {
	r := newRig(t)
	only := true
	r.ReadingsOnly = func() bool { return only }
	out := r.do(install)
	require.Equal(t, failed, out.GetState())
	require.Equal(t, string(managedservice.NeedsFullAccess), out.GetReasonCode())
	require.NoFileExists(t, r.path())
	require.Zero(t, r.reads)

	only = false
	require.Equal(t, ready, r.do(install).GetState(), "a person allowed more since")
}

// A program that waits for somebody to sign in would leave rentals running
// after a power cut.
func TestAProgramThatWaitsForALoginIsNotHosted(t *testing.T) {
	r := newRig(t)
	r.units.starts = service.BootStartNever
	seen := r.Observations(time.Now())
	require.Equal(t, string(managedservice.StartsAfterSignIn), seen[0].Detail)
	require.Equal(t, capabilityprobe.Missing, seen[0].State)

	r.units.boot = errors.New("not allowed")
	out := r.do(install)
	require.Equal(t, failed, out.GetState())
	require.Equal(t, string(managedservice.StartsAfterSignIn), out.GetReasonCode())
	require.NoFileExists(t, r.path())
}

func TestStartingWithoutALoginIsSaidFirstAndPutBack(t *testing.T) {
	r := newRig(t)
	r.units.starts = service.BootStartOff
	seen := r.Observations(time.Now())[0]
	require.Equal(t, capabilityprobe.Ready, seen.State)
	require.Equal(t, managedservice.WillStartWithoutSignIn, seen.Detail)

	require.Equal(t, ready, r.do(install).GetState())
	require.Empty(t, r.Observations(time.Now())[0].Detail)
	require.Zero(t, r.units.undone, "it is needed while the program is here")

	// With nobody signed in, putting it back would end the agent itself.
	r.units.signedOut = true
	r.do(remove)
	r.Observations(time.Now())
	require.Zero(t, r.units.undone)
	r.units.signedOut = false
	r.Observations(time.Now())
	r.Observations(time.Now())
	require.Equal(t, 1, r.units.undone)
}

func TestASettingThatWasAlreadyOnStaysOn(t *testing.T) {
	r := newRig(t)
	r.do(install)
	r.do(remove)
	r.Observations(time.Now())
	require.Zero(t, r.units.undone)
}

func TestOnlyListedProgramsAreHandled(t *testing.T) {
	r := newRig(t)
	for _, id := range []string{"", managedservice.Desktop, "../../evil"} {
		out := r.Handle(context.Background(), &companionv1.CompanionCommand{ServiceId: id, Kind: install, BinarySha256: sum(r.program), BinaryBytes: 3000})
		require.Equal(t, failed, out.GetState())
	}
	require.Nil(t, r.units.unit)
}

func TestFilesStayWhileTheProgramStillRuns(t *testing.T) {
	r := newRig(t)
	r.do(install)
	r.units.stuck = true
	require.Equal(t, failed, r.do(remove).GetState())
	require.FileExists(t, r.path())
}

func TestTheStoreMustOpenWithNobodyThere(t *testing.T) {
	r := newRig(t)
	for status, want := range map[string]managedservice.Refusal{
		r.store: "",
		`{"initialized":true,"unattended":{"enabled":true,"key_store":"keychain"}}`: managedservice.StoreNeedsAPerson,
		`{"initialized":true,"unattended":{"enabled":false}}`:                       managedservice.StoreNeedsAPerson,
		`{"initialized":true}`:  managedservice.StoreNeedsAPerson,
		`{"initialized":false}`: managedservice.StoreNeedsAPerson,
		`no such command`:       managedservice.StoreUnknown,
	} {
		r.store = status
		seen := r.Observations(time.Now())
		require.Len(t, seen, 1)
		require.Equal(t, string(want), seen[0].Detail, status)
		require.Equal(t, want == "", seen[0].State == capabilityprobe.Ready, status)
	}
}
