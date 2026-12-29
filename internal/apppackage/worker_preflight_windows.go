//go:build windows

package apppackage

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/hostreq"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func collectWindowsReleaseWorkerFacts(ctx context.Context, cli string) (hostreq.WindowsReleaseWorkerFacts, error) {
	if err := ctx.Err(); err != nil {
		return hostreq.WindowsReleaseWorkerFacts{}, err
	}
	build, nativeX64, known := sandboxHostFacts()
	featureState, featureReason := queryWindowsSandboxFeature(ctx)
	pendingKnown, pending, pendingSources, pendingReason := queryWindowsPendingReboot()
	return hostreq.WindowsReleaseWorkerFacts{
		Platform:             runtime.GOOS,
		Architecture:         runtime.GOARCH,
		BuildNumber:          build,
		NativeX64:            nativeX64,
		NativeX64Known:       known,
		FeatureState:         featureState,
		FeatureReason:        featureReason,
		PendingRebootKnown:   pendingKnown,
		PendingReboot:        pending,
		PendingRebootSources: pendingSources,
		PendingRebootReason:  pendingReason,
		SandboxCLI:           inspectWindowsSandboxCLI(ctx, cli),
	}, nil
}

type limitedBuffer struct {
	builder strings.Builder
	limit   int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	remaining := b.limit - b.builder.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		p = p[:remaining]
	}
	b.builder.Write(p)
	return len(p), nil
}

func queryWindowsSandboxFeature(ctx context.Context) (hostreq.WindowsSandboxFeatureState, string) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return hostreq.WindowsSandboxFeatureUnknown, "the Windows system directory could not be resolved; feature state is unknown"
	}
	dism := filepath.Join(system, "dism.exe")
	queryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(queryCtx, dism, "/Online", "/Get-FeatureInfo", "/FeatureName:"+hostreq.WindowsSandboxOptionalFeature)
	cmd.Dir = system
	cmd.Env = []string{"PATH=" + system}
	for _, name := range []string{"SystemRoot", "windir", "TEMP", "TMP"} {
		if value := os.Getenv(name); value != "" {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	cmd.WaitDelay = 2 * time.Second
	out := &limitedBuffer{limit: 64 << 10}
	cmd.Stdout = out
	cmd.Stderr = out
	err = cmd.Run()
	if ctx.Err() != nil {
		return hostreq.WindowsSandboxFeatureUnknown, "the read-only DISM feature query was cancelled; feature state is unknown"
	}
	if err == nil {
		return parseWindowsSandboxFeatureQuery(0, out.builder.String())
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return parseWindowsSandboxFeatureQuery(exit.ExitCode(), out.builder.String())
	}
	return hostreq.WindowsSandboxFeatureUnknown, "the read-only DISM feature query could not start; feature state is unknown"
}

func queryWindowsPendingReboot() (known, pending bool, sources []string, reason string) {
	type check struct {
		name  string
		path  string
		value string
	}
	checks := []check{
		{name: "component based servicing reboot pending key", path: `SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending`},
		{name: "Windows Update reboot required key", path: `SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired`},
		{name: "session manager pending file rename operations", path: `SYSTEM\CurrentControlSet\Control\Session Manager`, value: "PendingFileRenameOperations"},
	}
	var unknown []string
	for _, item := range checks {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, item.path, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			unknown = append(unknown, item.name)
			continue
		}
		if item.value == "" {
			_ = key.Close()
			pending = true
			sources = append(sources, item.name)
			continue
		}
		values, _, valueErr := key.GetStringsValue(item.value)
		if errors.Is(valueErr, registry.ErrNotExist) {
			_ = key.Close()
			continue
		}
		if valueErr != nil {
			single, _, singleErr := key.GetStringValue(item.value)
			if errors.Is(singleErr, registry.ErrNotExist) {
				_ = key.Close()
				continue
			}
			if singleErr != nil {
				unknown = append(unknown, item.name)
				_ = key.Close()
				continue
			}
			if single != "" {
				pending = true
				sources = append(sources, item.name)
			}
			_ = key.Close()
			continue
		}
		_ = key.Close()
		if len(values) > 0 {
			pending = true
			sources = append(sources, item.name)
		}
	}
	if pending {
		return true, true, sources, ""
	}
	if len(unknown) > 0 {
		return false, false, nil, "could not inspect " + strings.Join(unknown, ", ")
	}
	return true, false, nil, ""
}

func inspectWindowsSandboxCLI(ctx context.Context, path string) hostreq.WorkerSandboxCLIObservation {
	const refused = "select the signed Microsoft wsb.exe in a system installation directory"
	path = strings.TrimSpace(path)
	if path == "" {
		return hostreq.WorkerSandboxCLIObservation{State: hostreq.WorkerSandboxCLINotSelected, Reason: "no Windows Sandbox executable was selected"}
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.EqualFold(filepath.Base(path), "wsb.exe") {
		return hostreq.WorkerSandboxCLIObservation{State: hostreq.WorkerSandboxCLIUntrusted, Path: path, Reason: refused}
	}
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return hostreq.WorkerSandboxCLIObservation{State: hostreq.WorkerSandboxCLIMissing, Path: path, Reason: "selected Windows Sandbox executable does not exist"}
		}
		return hostreq.WorkerSandboxCLIObservation{State: hostreq.WorkerSandboxCLIUntrusted, Path: path, Reason: "selected Windows Sandbox executable could not be inspected"}
	}
	if _, err := validateSandboxClientPath(path); err != nil {
		return hostreq.WorkerSandboxCLIObservation{State: hostreq.WorkerSandboxCLIUntrusted, Path: path, Reason: err.Error()}
	}
	file, err := openTrustedSandboxClient(ctx, path)
	if err != nil {
		return hostreq.WorkerSandboxCLIObservation{State: hostreq.WorkerSandboxCLIUntrusted, Path: path, Reason: err.Error()}
	}
	_ = file.Close()
	return hostreq.WorkerSandboxCLIObservation{State: hostreq.WorkerSandboxCLIVerified, Path: path, Trusted: true}
}
