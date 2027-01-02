package runtimesupervisor

import (
	"context"
	"fmt"
	"runtime"

	platform "github.com/vrooli/platform-go"
)

const (
	// OwnerKindUserService is the ordinary per-user service loaded by systemd
	// or launchd.
	OwnerKindUserService = "user-service"
	// OwnerKindWindowsOperatorBootTask is the explicitly reviewed Windows
	// Task Scheduler boot task installed by the native operator owner. It runs
	// as the actual account with least privilege, not as SYSTEM, and requires
	// administrator approval to register.
	OwnerKindWindowsOperatorBootTask = "windows-operator-boot-task"
)

// ServiceDescription is the read-only readiness answer of the runtime
// supervisor owner. It reserves no state and performs no effect.
type ServiceDescription struct {
	Target                string
	UnitName              string
	UnitPath              string
	Scope                 string
	OwnerKind             string
	Executable            string
	ExecutableIsCanonical bool
	LogPath               string
	StartsAtLogin         bool
	Restart               string
	MemoryReserve         string
	ElevationRequired     bool
}

type supervisorServiceDescribeEffects struct {
	target      string
	executable  func(string, string) (string, bool, error)
	userService func() bool
	nativeTask  func() bool
	operator    func(string, string, string) (platform.NativeSystemServiceBrokerOptions, error)
	definition  func(string, platform.RuntimeSupervisorOptions) (platform.ServiceDefinition, error)
	unitPath    func(string, string) string
	coreUnit    func(string) (platform.CoreUnit, bool)
}

// DescribeService reports what the real runtime supervisor owner can install
// for opts without changing the machine. Wiring uses this readiness decision
// before offering managed host continuity; it never treats an OS name or a
// Boolean alone as proof of support.
func DescribeService(ctx context.Context, opts ServiceInstallOptions) (ServiceDescription, error) {
	return describeServiceWith(ctx, opts, supervisorServiceDescribeEffects{
		target: runtime.GOOS, executable: ExecutablePath,
		userService: func() bool { return platform.SupportsService(true) },
		nativeTask:  func() bool { return platform.SupportsService(false) },
		operator:    nativeSupervisorInstallOperator,
		definition:  platform.RuntimeSupervisorDefinition,
		unitPath:    platform.RuntimeSupervisorUnitPath,
		coreUnit:    platform.CoreUnitByID,
	})
}

func describeServiceWith(ctx context.Context, opts ServiceInstallOptions, e supervisorServiceDescribeEffects) (ServiceDescription, error) {
	if err := ctx.Err(); err != nil {
		return ServiceDescription{}, err
	}
	executable, canonical, err := e.executable(opts.HomeDir, opts.Executable)
	if err != nil {
		return ServiceDescription{}, err
	}
	logPath, err := LogPath(opts.HomeDir)
	if err != nil {
		return ServiceDescription{}, err
	}
	if e.target == "windows" {
		if opts.User {
			return ServiceDescription{}, fmt.Errorf("platform: per-user Windows RuntimeSupervisor is unsupported; a reviewed Windows operator boot task is required")
		}
		if !e.nativeTask() {
			return ServiceDescription{}, fmt.Errorf("platform: Windows Task Scheduler boot task owner is unavailable")
		}
		if _, err := e.operator(e.target, opts.HomeDir, executable); err != nil {
			return ServiceDescription{}, err
		}
		unit, ok := e.coreUnit(platform.CoreUnitRuntimeSupervisor)
		if !ok || unit.Windows == "" || unit.Windows != "VrooliRuntimeSupervisor" {
			return ServiceDescription{}, fmt.Errorf("platform: fixed Windows runtime supervisor task identity is unavailable")
		}
		definition, err := e.definition(e.target, platform.RuntimeSupervisorOptions{Home: opts.HomeDir, Executable: executable, SourceRoot: opts.SourceRoot, LogPath: logPath})
		if err != nil {
			return ServiceDescription{}, err
		}
		return ServiceDescription{
			Target: e.target, UnitName: unit.Windows, UnitPath: unit.Windows, Scope: "machine",
			OwnerKind: OwnerKindWindowsOperatorBootTask, Executable: executable, ExecutableIsCanonical: canonical,
			LogPath: logPath, StartsAtLogin: true, Restart: "always", MemoryReserve: definition.Protections.MemoryMin,
			ElevationRequired: true,
		}, nil
	}
	if !opts.User {
		return ServiceDescription{}, fmt.Errorf("platform: system-scoped runtime supervisor requires the native operator broker")
	}
	if !e.userService() {
		return ServiceDescription{}, fmt.Errorf("platform: no supported per-user service manager is available in this account")
	}
	definition, err := e.definition(e.target, platform.RuntimeSupervisorOptions{Home: opts.HomeDir, Executable: executable, SourceRoot: opts.SourceRoot, LogPath: logPath})
	if err != nil {
		return ServiceDescription{}, err
	}
	return ServiceDescription{
		Target: e.target, UnitName: definition.Name, UnitPath: e.unitPath(e.target, opts.HomeDir), Scope: "user",
		OwnerKind: OwnerKindUserService, Executable: executable, ExecutableIsCanonical: canonical,
		LogPath: logPath, StartsAtLogin: true, Restart: "always", MemoryReserve: definition.Protections.MemoryMin,
		ElevationRequired: false,
	}, nil
}
