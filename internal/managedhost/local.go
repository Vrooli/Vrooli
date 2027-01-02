package managedhost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/runtimesupervisor"
)

// Door is the control-plane seam used by the local host adapter. It is the
// only owner that changes app modes.
type Door interface {
	Apps(ctx context.Context) ([]controlplane.App, error)
	SetMode(ctx context.Context, app string, mode operatorstate.Mode) error
}

// LocalHost adapts the existing control plane and appdata owner to Host.
type LocalHost struct {
	Door     Door
	Home     string
	Root     string
	AppsRoot func() (string, error)
}

// NewLocalHost builds the production adapter over the one control-plane door.
func NewLocalHost(root, home string) *LocalHost {
	door := controlplane.Open(root, home)
	h := &LocalHost{Door: door, Home: home, Root: root}
	h.AppsRoot = func() (string, error) {
		contract, err := repocontract.LoadDefault(root)
		if err != nil {
			return "", err
		}
		return contract.AppsRoot(home)
	}
	return h
}

func (h *LocalHost) Apps(ctx context.Context) ([]App, error) {
	items, err := h.Door.Apps(ctx)
	if err != nil {
		return nil, err
	}
	apps := make([]App, 0, len(items))
	for _, item := range items {
		apps = append(apps, App{ID: item.ID, Mode: item.Mode, Locked: item.Locked, State: string(item.State)})
	}
	return apps, nil
}

func (h *LocalHost) SetMode(ctx context.Context, app string, mode operatorstate.Mode) error {
	return h.Door.SetMode(ctx, app, mode)
}

func (h *LocalHost) Data(ctx context.Context, app string) (DataOwner, error) {
	root, err := h.AppsRoot()
	if err != nil {
		return DataOwner{}, fmt.Errorf("resolve app data folder: %w", err)
	}
	store := appdata.Open(h.Home, root, app)
	if _, found, err := store.Ownership(); err != nil {
		return DataOwner{}, &Unsupported{
			Code: "data_owner_conflict", Platform: Target{OS: runtime.GOOS, Arch: runtime.GOARCH},
			Reason:   fmt.Sprintf("Saved data for %s does not have a supported local owner: %v", app, err),
			Action:   "Keep this app on demand or repair its data owner before enabling the background host.",
			Evidence: []string{"app: " + app, "owner: conflict"},
		}
	} else if found {
		return DataOwner{}, &Unsupported{
			Code: "no_supported_data_owner", Platform: Target{OS: runtime.GOOS, Arch: runtime.GOARCH},
			Reason:   fmt.Sprintf("Saved data for %s belongs to a desktop installation and needs its own owner.", app),
			Action:   "Keep this app on demand or use the desktop owner before enabling the background host.",
			Evidence: []string{"app: " + app, "owner: desktop"},
		}
	}
	look, err := store.Look(ctx)
	if err != nil {
		return DataOwner{}, fmt.Errorf("measure saved data for %s: %w", app, err)
	}
	raw := []byte("vrooli-local-app-data-v1\n" + h.Home + "\n" + root + "\n" + app)
	sum := sha256.Sum256(raw)
	return DataOwner{Kind: OwnerLocalAppFolder, Binding: hex.EncodeToString(sum[:]), DataBytes: look.Bytes}, nil
}

// RuntimeSupervisor adapts the existing runtime supervisor owner. On Linux and
// macOS it targets the current account's per-user service; on a full Windows
// x64 host the owner returns the explicitly reviewed operator boot task that
// runs as this account. It never falls back between the two.
type RuntimeSupervisor struct {
	Home       string
	Executable string
	SourceRoot string
}

func (s RuntimeSupervisor) Describe(ctx context.Context) (SupervisorPlan, error) {
	if err := ctx.Err(); err != nil {
		return SupervisorPlan{}, err
	}
	userService := runtime.GOOS != "windows"
	description, err := runtimesupervisor.DescribeService(ctx, runtimesupervisor.ServiceInstallOptions{
		HomeDir: s.Home, Executable: s.Executable, SourceRoot: s.SourceRoot, User: userService,
	})
	if err != nil {
		return SupervisorPlan{}, err
	}
	if !description.ExecutableIsCanonical {
		return SupervisorPlan{}, fmt.Errorf("the installed Vrooli command was not found in this account; install the approved signed release before enabling the managed host")
	}
	digest, size, err := hashExecutable(description.Executable)
	if err != nil {
		return SupervisorPlan{}, err
	}
	return SupervisorPlan{
		UnitName: description.UnitName, UnitPath: description.UnitPath, Scope: description.Scope,
		OwnerKind: description.OwnerKind, Executable: description.Executable, ExecutableSHA256: digest, ExecutableBytes: size,
		LogPath: description.LogPath, StartsAtLogin: description.StartsAtLogin, Restart: description.Restart,
		MemoryReserve: description.MemoryReserve, ElevationRequired: description.ElevationRequired,
	}, nil
}

func (s RuntimeSupervisor) Install(ctx context.Context, plan SupervisorPlan) (SupervisorHealth, error) {
	userService := plan.OwnerKind == OwnerKindUserService
	if userService {
		if plan.Scope != "user" || plan.ElevationRequired {
			return SupervisorHealth{}, fmt.Errorf("refuse non-user runtime supervisor installation")
		}
	} else if plan.OwnerKind != OwnerKindWindowsOperatorBootTask || runtime.GOOS != "windows" || plan.Scope != "machine" || !plan.ElevationRequired {
		return SupervisorHealth{}, fmt.Errorf("refuse unreviewed runtime supervisor owner %q", plan.OwnerKind)
	}
	if plan.Executable != "" && s.Executable == "" {
		s.Executable = plan.Executable
	}
	result, err := runtimesupervisor.InstallService(ctx, runtimesupervisor.ServiceInstallOptions{
		HomeDir: s.Home, Executable: s.Executable, SourceRoot: s.SourceRoot, User: userService,
	})
	if err != nil {
		return SupervisorHealth{}, err
	}
	if result.Active {
		if userService {
			return SupervisorHealth{State: "running", Detail: "per-user runtime supervisor is active"}, nil
		}
		return SupervisorHealth{State: "running", Detail: "reviewed Windows account boot task is active"}, nil
	}
	if userService {
		return SupervisorHealth{State: "stopped", Detail: "per-user runtime supervisor was installed but is not active"}, nil
	}
	return SupervisorHealth{State: "stopped", Detail: "reviewed Windows account boot task was installed but is not active"}, nil
}

func (s RuntimeSupervisor) Uninstall(ctx context.Context, plan SupervisorPlan) (SupervisorHealth, error) {
	userService := plan.OwnerKind == OwnerKindUserService
	if userService {
		if plan.Scope != "user" {
			return SupervisorHealth{}, fmt.Errorf("refuse removing a non-user runtime supervisor")
		}
	} else if plan.OwnerKind != OwnerKindWindowsOperatorBootTask || runtime.GOOS != "windows" || plan.Scope != "machine" || !plan.ElevationRequired {
		return SupervisorHealth{}, fmt.Errorf("refuse removing unreviewed runtime supervisor owner %q", plan.OwnerKind)
	}
	if _, err := runtimesupervisor.UninstallService(ctx, runtimesupervisor.ServiceInstallOptions{
		HomeDir: s.Home, Executable: s.Executable, User: userService,
	}); err != nil {
		return SupervisorHealth{}, err
	}
	if userService {
		return SupervisorHealth{State: "stopped", Detail: "per-user runtime supervisor removed"}, nil
	}
	return SupervisorHealth{State: "stopped", Detail: "reviewed Windows account boot task removed"}, nil
}

func (s RuntimeSupervisor) Status(ctx context.Context) (SupervisorHealth, error) {
	cfg := runtimesupervisor.EnvConfig()
	cfg.HomeDir = s.Home
	cfg.Version = "managed-host"
	cfg.BuildIdentity = "managed-host"
	svc := runtimesupervisor.New(cfg)
	defer svc.Close()
	report, err := svc.Status(ctx)
	if err != nil {
		return SupervisorHealth{}, err
	}
	health := SupervisorHealth{
		State: "stopped", Detail: report.StatusReason,
		LastHeartbeatAt:     report.LastHeartbeatAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		HeartbeatDeadlineAt: report.HeartbeatDeadlineAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
	switch report.Status {
	case "running":
		health.State, health.Detail = "running", ""
		if !report.HeartbeatDeadlineAt.IsZero() {
			health.Detail = fmt.Sprintf("supervising %d running instance(s)", report.SupervisedInstanceCount)
		}
	case "stale", "dead":
		health.State = "stale"
		if health.Detail == "" {
			health.Detail = "the per-user background runtime is " + report.Status
		}
	default:
		if health.Detail == "" {
			health.Detail = "the per-user background runtime is " + report.Status
		}
	}
	if runtime.GOOS == "windows" {
		unit, _ := platform.CoreUnitByID(platform.CoreUnitRuntimeSupervisor)
		task, taskErr := platform.NativeServiceStatus(platform.NativeServiceOptions{Name: unit.Windows, Kind: platform.KindDaemon})
		if taskErr != nil {
			health.State = "stopped"
			health.Detail = "the Windows account boot task could not be verified: " + taskErr.Error()
		} else if task.State != platform.ServiceStateRunning {
			health.State = "stopped"
			health.Detail = "the Windows account boot task is not running"
		}
	}
	return health, nil
}

func hashExecutable(path string) (string, uint64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 512<<20 {
		return "", 0, fmt.Errorf("runtime supervisor executable is not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", 0, fmt.Errorf("runtime supervisor executable changed while opening")
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, io.LimitReader(file, 512<<20+1)); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), uint64(info.Size()), nil
}

// StateDir returns the private managed host directory under the contract's
// runtime state entry.
func StateDir(home string) (string, error) {
	root, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "managed-host"), nil
}

// ReconcileLocal is the production startup recovery entrypoint called by the
// existing runtime supervisor. It is a no-op when no managed host enrollment or
// pending change exists, so a plain installation never creates state or a
// service. It never silently creates or enables a task: it only restores the
// reviewed per-user enrollment that is already active.
func ReconcileLocal(ctx context.Context, root, home string) error {
	target := Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	if unsupported := PlatformSupport(target, false); unsupported != nil {
		return nil
	}
	stateDir, err := StateDir(home)
	if err != nil {
		return err
	}
	if _, found, err := readEnrollment(stateDir); err != nil {
		return err
	} else if !found {
		if _, pending, err := readPending(stateDir); err != nil || !pending {
			return err
		}
	}
	principal, err := config.CurrentPrivatePrincipal()
	if err != nil {
		return err
	}
	service := New(Config{
		Target: target, Principal: principal, StateDir: stateDir,
		Support:    &Support{Supported: true},
		Host:       NewLocalHost(root, home),
		Supervisor: RuntimeSupervisor{Home: home, SourceRoot: root},
	})
	_, err = service.Reconcile(ctx)
	return err
}
