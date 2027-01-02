package runtimesupervisor

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	platform "github.com/vrooli/platform-go"
)

func describeTestEffects(target string, userService, nativeTask bool) supervisorServiceDescribeEffects {
	return supervisorServiceDescribeEffects{
		target: target,
		executable: func(home, requested string) (string, bool, error) {
			return filepath.Join(home, "vrooli"), true, nil
		},
		userService: func() bool { return userService },
		nativeTask:  func() bool { return nativeTask },
		operator: func(os, home, image string) (platform.NativeSystemServiceBrokerOptions, error) {
			if os != "windows" || home == "" || image == "" {
				return platform.NativeSystemServiceBrokerOptions{}, errors.New("bad operator input")
			}
			return platform.NativeSystemServiceBrokerOptions{OperatorHome: home, ExecutableSHA256: strings.Repeat("a", 64)}, nil
		},
		definition: func(target string, options platform.RuntimeSupervisorOptions) (platform.ServiceDefinition, error) {
			return platform.ServiceDefinition{Name: "vrooli-runtime-supervisor", Protections: platform.Protections{MemoryMin: "128M"}}, nil
		},
		unitPath: func(target, home string) string { return filepath.Join(home, "unit") },
		coreUnit: platform.CoreUnitByID,
	}
}

func TestDescribeServiceReportsOnlyRealOwnerReadiness(t *testing.T) {
	home := t.TempDir()
	linux, err := describeServiceWith(context.Background(), ServiceInstallOptions{HomeDir: home, User: true}, describeTestEffects("linux", true, false))
	if err != nil || linux.Scope != "user" || linux.OwnerKind != OwnerKindUserService || linux.ElevationRequired || !linux.StartsAtLogin {
		t.Fatalf("linux description = %+v, %v", linux, err)
	}
	if _, err := describeServiceWith(context.Background(), ServiceInstallOptions{HomeDir: home, User: true}, describeTestEffects("linux", false, false)); err == nil {
		t.Fatal("accepted missing per-user service manager")
	}
	if _, err := describeServiceWith(context.Background(), ServiceInstallOptions{HomeDir: home, User: true}, describeTestEffects("windows", false, true)); err == nil {
		t.Fatal("accepted per-user Windows owner as supported")
	}
	windows, err := describeServiceWith(context.Background(), ServiceInstallOptions{HomeDir: home, User: false}, describeTestEffects("windows", false, true))
	if err != nil || windows.Scope != "machine" || windows.OwnerKind != OwnerKindWindowsOperatorBootTask || !windows.ElevationRequired ||
		windows.UnitName != "VrooliRuntimeSupervisor" || windows.UnitPath != "VrooliRuntimeSupervisor" || !windows.StartsAtLogin {
		t.Fatalf("windows description = %+v, %v", windows, err)
	}
	if _, err := describeServiceWith(context.Background(), ServiceInstallOptions{HomeDir: home, User: false}, describeTestEffects("windows", false, false)); err == nil {
		t.Fatal("accepted unavailable Windows task owner")
	}
}
