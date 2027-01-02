//nolint:goconst // test data deliberately reuses stable command fixtures.
package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostinventory"
	hostreqresolver "github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// AI_CHECK: GO_MIGRATION_TEST_QUALITY=3 | LAST: 2026-04-11

// Constants mirroring the remote-session-protection safeguard handler for
// integration-level assertions. The canonical values live in
// internal/safeguards/remote-session-protection/handler.go.
const (
	remoteSessionSysctlPath    = "/etc/sysctl.d/99-vrooli-remote-session-protection.conf"
	remoteSessionSystemdDir    = "/etc/systemd/system/user@.service.d"
	remoteSessionSystemdPath   = "/etc/systemd/system/user@.service.d/90-vrooli-remote-session-protection.conf"
	remoteSessionLogindDir     = "/etc/systemd/logind.conf.d"
	remoteSessionLogindPath    = "/etc/systemd/logind.conf.d/90-vrooli-remote-session-protection.conf"
	remoteSessionSysctlContent = "vm.swappiness = 10\nvm.oom_kill_allocating_task = 0\n"
	remoteSessionUnitContent   = "[Service]\nOOMScoreAdjust=-900\n"
	remoteSessionLogindContent = "[Login]\nKillUserProcesses=no\n"
	// A fully protected 16 GiB host: memory inventory is required, and swap
	// already meets the handler's RAM-sized target.
	remoteSessionProtectedMeminfo = "MemTotal:       16777216 kB\nMemFree:         8388608 kB\nMemAvailable:    8388608 kB\nSwapTotal:      16777216 kB\nSwapFree:       16777216 kB\n"
)

func TestCurrentMatchesRuntimeGOOS(t *testing.T) {
	host := Current()
	if host.OS != hostinventory.CurrentPlatform() {
		t.Fatalf("host.OS = %q, want %q", host.OS, hostinventory.CurrentPlatform())
	}
}

func TestValidateSupportMatchesCapabilityFlags(t *testing.T) {
	host := Current()
	if host.SupportsSetup {
		if err := host.ValidateSetup(); err != nil {
			t.Fatalf("ValidateSetup: %v", err)
		}
	} else if err := host.ValidateSetup(); err == nil {
		t.Fatal("ValidateSetup succeeded on unsupported host")
	}

	if host.SupportsDevelop {
		if err := host.ValidateDevelop(); err != nil {
			t.Fatalf("ValidateDevelop: %v", err)
		}
	} else if err := host.ValidateDevelop(); err == nil {
		t.Fatal("ValidateDevelop succeeded on unsupported host")
	}
}

func TestUnsupportedHostErrorsIncludePlatformNotes(t *testing.T) {
	host := hostreqkit.Host{
		OS:              "darwin",
		SupportsSetup:   false,
		SupportsDevelop: false,
		Notes:           []string{"project-level setup/develop are native, but resource and scenario lifecycle support still assumes Linux-oriented tooling"},
	}

	setupErr := host.ValidateSetup()
	if setupErr == nil || !strings.Contains(setupErr.Error(), "not supported on darwin") {
		t.Fatalf("ValidateSetup error = %v", setupErr)
	}
	if !strings.Contains(setupErr.Error(), "Linux-oriented tooling") {
		t.Fatalf("ValidateSetup error missing note: %v", setupErr)
	}

	developErr := host.ValidateDevelop()
	if developErr == nil || !strings.Contains(developErr.Error(), "not supported on darwin") {
		t.Fatalf("ValidateDevelop error = %v", developErr)
	}
}

func TestEnsureRequirementsSupportsDeclaredToolAndSafeguard(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		switch name {
		case "docker", "sh":
			return "/usr/bin/docker", nil
		case "apt-get", "sysctl", "systemctl":
			return "/usr/bin/" + name, nil
		default:
			return "", os.ErrNotExist
		}
	}
	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		return nil, os.ErrNotExist
	}

	var operations []string
	report, err := EnsureRequirements(hostreqkit.EnsureOptions{
		Environment: "development",
		DryRun:      true,
		AutoInstall: true,
		SudoMode:    "skip",
		OnOperation: func(label string) { operations = append(operations, label) },
	}, hostreqresolver.Resolution{
		Tools: []hostreqspec.ResolvedRequirement{
			{Name: "tmux", Kind: hostreqspec.KindTool, Required: true, Reasons: []string{"scenario tmux"}},
			{Name: "bats", Kind: hostreqspec.KindTool, Required: false, Manual: true, Reasons: []string{"manual bats"}},
		},
		Safeguards: []hostreqspec.ResolvedRequirement{
			{Name: "remote_session_protection", Kind: hostreqspec.KindSafeguard, Required: true, Reasons: []string{"linux guard"}},
		},
	})
	if err != nil {
		t.Fatalf("EnsureRequirements: %v", err)
	}
	if len(operations) == 0 || !strings.Contains(strings.Join(operations, "|"), "tmux") {
		t.Fatalf("operation labels = %v, want safe requirement label", operations)
	}

	tmux := findStatus(t, report.Tools, "tmux")
	if tmux.SupportClass != hostreqkit.SupportSupported {
		t.Fatalf("tmux support class = %q", tmux.SupportClass)
	}
	if tmux.ExecutionState != hostreqkit.ExecutionWouldInstall {
		t.Fatalf("tmux execution state = %q", tmux.ExecutionState)
	}
	if !containsNote(tmux.Notes, "dry-run: would run") {
		t.Fatalf("tmux notes = %v", tmux.Notes)
	}

	bats := findStatus(t, report.Tools, "bats")
	if bats.SupportClass != hostreqkit.SupportManualOnly {
		t.Fatalf("bats support class = %q", bats.SupportClass)
	}
	if bats.ExecutionState != hostreqkit.ExecutionManualActionRequired {
		t.Fatalf("bats execution state = %q", bats.ExecutionState)
	}

	safeguard := findStatus(t, report.Safeguards, "remote_session_protection")
	if safeguard.Kind != hostreqspec.KindSafeguard {
		t.Fatalf("safeguard kind = %q", safeguard.Kind)
	}
	if safeguard.ExecutionState != hostreqkit.ExecutionWouldApply {
		t.Fatalf("safeguard execution state = %q", safeguard.ExecutionState)
	}
}

func TestOptionalSafeguardWithNonDefaultConfigIsApplyableWhenOptedIn(t *testing.T) {
	status := hostreqkit.ItemStatus{
		Required:         false,
		OperatorChoice:   hostreqspec.OperatorChoiceOptedIn,
		ExecutionState:   hostreqkit.ExecutionPending,
		ConfigNonDefault: true,
	}
	updated, skip := skipOptional(status, false)
	if skip || updated.BlockingReason != hostreqkit.BlockingNone {
		t.Fatalf("updated=%#v skip=%v; opted-in non-default config should apply", updated, skip)
	}
}

func TestOptionalSafeguardWithDefaultConfigStaysSkippedWithoutIncludeOptional(t *testing.T) {
	status := hostreqkit.ItemStatus{
		Required:       false,
		OperatorChoice: hostreqspec.OperatorChoiceOptedIn,
		ExecutionState: hostreqkit.ExecutionPending,
	}
	updated, skip := skipOptional(status, false)
	if !skip || updated.BlockingReason != hostreqkit.BlockingOptionalSkipped {
		t.Fatalf("updated=%#v skip=%v; opted-in defaults should remain skipped", updated, skip)
	}
	if _, skip := skipOptional(status, true); skip {
		t.Fatal("--include-optional should reach the default-config apply path")
	}
}

func TestOptionalSafeguardNotRecordedStaysSkipped(t *testing.T) {
	status := hostreqkit.ItemStatus{Required: false, ExecutionState: hostreqkit.ExecutionPending}
	updated, skip := skipOptional(status, false)
	if !skip || updated.BlockingReason != hostreqkit.BlockingOptionalSkipped {
		t.Fatalf("updated=%#v skip=%v; not-recorded optional should remain skipped", updated, skip)
	}
}

func TestEnsureRequirementsReportsFailedInstallWithoutPretendingSuccess(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "sudo" {
			return "/usr/bin/sudo", nil
		}
		if name == "apt-get" {
			return "/usr/bin/apt-get", nil
		}
		return "", os.ErrNotExist
	}
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		return errors.New("install exploded")
	}

	report, err := EnsureRequirements(hostreqkit.EnsureOptions{
		Environment: "development",
		AutoInstall: true,
		SudoMode:    "ask",
	}, hostreqresolver.Resolution{
		Tools: []hostreqspec.ResolvedRequirement{
			{Name: "tmux", Kind: hostreqspec.KindTool, Required: true},
		},
	})
	if err == nil {
		t.Fatal("expected missing required tmux error")
	}

	tmux := findStatus(t, report.Tools, "tmux")
	if tmux.Installed {
		t.Fatalf("tmux should remain uninstalled: %+v", tmux)
	}
	if tmux.ExecutionState != hostreqkit.ExecutionFailed {
		t.Fatalf("tmux execution state = %q", tmux.ExecutionState)
	}
	if !containsNote(tmux.Notes, "install exploded") {
		t.Fatalf("tmux notes = %v", tmux.Notes)
	}
}

func TestMissingRequiredErrorIncludesToolInstallRemediation(t *testing.T) {
	err := missingRequiredError(hostreqkit.Report{
		Environment:     "development",
		MissingRequired: []string{"secret-tool"},
		Tools: []hostreqkit.ToolStatus{{
			Name:           "secret-tool",
			Kind:           hostreqspec.KindTool,
			Required:       true,
			ExecutionState: hostreqkit.ExecutionFailed,
			Notes:          []string{"managed launcher exists but its payload is missing"},
		}},
	}, hostreqkit.EnsureOptions{})
	if err == nil {
		t.Fatal("expected missing host requirement error")
	}
	if !strings.Contains(err.Error(), "secret-tool") || !strings.Contains(err.Error(), "vrooli host install secret-tool") {
		t.Fatalf("missing requirement error = %q, want tool name and install remediation", err)
	}
	if !strings.Contains(err.Error(), "state=failed") || !strings.Contains(err.Error(), "payload is missing") {
		t.Fatalf("missing requirement error = %q, want diagnostic state and note", err)
	}
}

func TestMissingRequiredErrorOmitsInstallRemediationForProbeFailures(t *testing.T) {
	err := missingRequiredError(hostreqkit.Report{
		Environment:     "development",
		MissingRequired: []string{"go"},
		Tools: []hostreqkit.ToolStatus{{
			Name:           "go",
			Kind:           hostreqspec.KindTool,
			Command:        "go",
			Required:       true,
			ExecutionState: hostreqkit.ExecutionPending,
			BlockingReason: hostreqkit.BlockingProbeFailed,
			Notes:          []string{"version probe failed, so the required 1.25.12 pin could not be verified: exit status 1: go: cannot determine current directory: stat .: permission denied"},
		}},
	}, hostreqkit.EnsureOptions{})
	if err == nil {
		t.Fatal("expected missing host requirement error")
	}
	if strings.Contains(err.Error(), "vrooli host install") {
		t.Fatalf("missing requirement error = %q, want no install remediation for an environment fault an install cannot repair", err)
	}
	if !strings.Contains(err.Error(), "cannot determine current directory") {
		t.Fatalf("missing requirement error = %q, want the underlying probe failure surfaced", err)
	}
}

func TestInspectRequirementsMarksUnknownHandlerUnsupported(t *testing.T) {
	report, err := InspectRequirements("development", hostreqresolver.Resolution{
		Tools: []hostreqspec.ResolvedRequirement{
			{Name: "missing-tool", Kind: hostreqspec.KindTool, Required: true},
		},
	})
	if err != nil {
		t.Fatalf("InspectRequirements: %v", err)
	}
	status := findStatus(t, report.Tools, "missing-tool")
	if status.SupportClass != hostreqkit.SupportUnsupported {
		t.Fatalf("support class = %q", status.SupportClass)
	}
	if status.ExecutionState != hostreqkit.ExecutionUnsupported {
		t.Fatalf("execution state = %q", status.ExecutionState)
	}
}

func TestInspectRequirementsIncludesNewCoreHandlers(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		switch name {
		case "git", "curl":
			return "/usr/bin/" + name, nil
		default:
			return "", os.ErrNotExist
		}
	}
	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		return []byte(name + " version\n"), nil
	}

	report, err := InspectRequirements("development", hostreqresolver.Resolution{
		Tools: []hostreqspec.ResolvedRequirement{
			{Name: "git", Kind: hostreqspec.KindTool, Required: true},
			{Name: "curl", Kind: hostreqspec.KindTool, Required: true},
			{Name: "jq", Kind: hostreqspec.KindTool, Required: true},
			{Name: "ffmpeg", Kind: hostreqspec.KindTool, Required: false},
		},
	})
	if err != nil {
		t.Fatalf("InspectRequirements: %v", err)
	}

	git := findStatus(t, report.Tools, "git")
	if !git.Installed || git.SupportClass != hostreqkit.SupportSupported {
		t.Fatalf("git status = %+v", git)
	}
	if git.ExecutionState != hostreqkit.ExecutionAlreadyPresent {
		t.Fatalf("git execution state = %q", git.ExecutionState)
	}
	jq := findStatus(t, report.Tools, "jq")
	if jq.SupportClass != hostreqkit.SupportSupported || jq.PackageName != "jq" {
		t.Fatalf("jq status = %+v", jq)
	}
	if jq.ExecutionState != hostreqkit.ExecutionPending {
		t.Fatalf("jq execution state = %q", jq.ExecutionState)
	}
	if !contains(report.MissingRequired, "jq") {
		t.Fatalf("missing required = %v", report.MissingRequired)
	}
	ffmpeg := findStatus(t, report.Tools, "ffmpeg")
	if ffmpeg.SupportClass != hostreqkit.SupportSupported || ffmpeg.PackageName != "ffmpeg" {
		t.Fatalf("ffmpeg status = %+v", ffmpeg)
	}
}

func TestInspectRequirementsIncludesStripeHandler(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "apt-get" {
			return "/usr/bin/apt-get", nil
		}
		return "", os.ErrNotExist
	}

	report, err := InspectRequirements("development", hostreqresolver.Resolution{
		Tools: []hostreqspec.ResolvedRequirement{
			{Name: "stripe", Kind: hostreqspec.KindTool, Required: false},
		},
	})
	if err != nil {
		t.Fatalf("InspectRequirements: %v", err)
	}

	stripe := findStatus(t, report.Tools, "stripe")
	if stripe.SupportClass != hostreqkit.SupportSupported {
		t.Fatalf("stripe support class = %q", stripe.SupportClass)
	}
	if stripe.PackageName != "stripe" {
		t.Fatalf("stripe package name = %q", stripe.PackageName)
	}
	if stripe.ExecutionState != hostreqkit.ExecutionPending {
		t.Fatalf("stripe execution state = %q", stripe.ExecutionState)
	}
}

func TestRemoteSessionProtectionClassifiesUnsupportedAndNotApplicable(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	// Prevent desktop detection from running real systemctl
	hostreqkit.CombinedOutputFn = func(string, ...string) ([]byte, error) {
		return nil, errors.New("stubbed: no desktop")
	}

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		switch path {
		case remoteSessionSysctlPath:
			return []byte(remoteSessionSysctlContent), nil
		case remoteSessionSystemdPath:
			return []byte(remoteSessionUnitContent), nil
		case remoteSessionLogindPath:
			return []byte(remoteSessionLogindContent), nil
		case "/proc/meminfo":
			return []byte(remoteSessionProtectedMeminfo), nil
		default:
			return nil, os.ErrNotExist
		}
	}

	applied := inspectRequirement(hostreqkit.Host{
		OS:              "linux",
		SupportsSysctl:  true,
		SupportsSystemd: true,
	}, hostreqspec.ResolvedRequirement{
		Name: "remote_session_protection",
		Kind: hostreqspec.KindSafeguard,
	})
	if !applied.Applied {
		t.Fatalf("expected applied safeguard, got %+v", applied)
	}
	if applied.ExecutionState != hostreqkit.ExecutionAlreadyPresent {
		t.Fatalf("applied execution state = %q", applied.ExecutionState)
	}

	unsupported := inspectRequirement(hostreqkit.Host{
		OS: "darwin",
	}, hostreqspec.ResolvedRequirement{
		Name: "remote_session_protection",
		Kind: hostreqspec.KindSafeguard,
	})
	if unsupported.SupportClass != hostreqkit.SupportUnsupported {
		t.Fatalf("unsupported class = %q", unsupported.SupportClass)
	}
	if unsupported.ExecutionState != hostreqkit.ExecutionUnsupported {
		t.Fatalf("unsupported execution state = %q", unsupported.ExecutionState)
	}

	notApplicable := inspectRequirement(hostreqkit.Host{
		OS:              "linux",
		SupportsSysctl:  false,
		SupportsSystemd: false,
	}, hostreqspec.ResolvedRequirement{
		Name: "remote_session_protection",
		Kind: hostreqspec.KindSafeguard,
	})
	if notApplicable.SupportClass != hostreqkit.SupportNotApplicable {
		t.Fatalf("notApplicable class = %q", notApplicable.SupportClass)
	}
	if notApplicable.ExecutionState != hostreqkit.ExecutionNotApplicable {
		t.Fatalf("notApplicable execution state = %q", notApplicable.ExecutionState)
	}
}

func TestInspectRequirementReportsPlatformMismatchAsNotApplicable(t *testing.T) {
	status := inspectRequirement(hostreqkit.Host{OS: "macos"}, hostreqspec.ResolvedRequirement{
		Name:      "linux_only",
		Kind:      hostreqspec.KindSafeguard,
		Platforms: []string{"linux"},
	})
	if status.SupportClass != hostreqkit.SupportNotApplicable || status.ExecutionState != hostreqkit.ExecutionNotApplicable {
		t.Fatalf("status = %+v, want typed NotApplicable", status)
	}
	if len(status.Notes) != 1 || !strings.Contains(status.Notes[0], "current host is macos") {
		t.Fatalf("notes = %v, want platform mismatch reason", status.Notes)
	}
}

func TestRemoteSessionProtectionApplyRunsManagedScript(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	// Prevent desktop detection from running real systemctl
	hostreqkit.CombinedOutputFn = func(string, ...string) ([]byte, error) {
		return nil, errors.New("stubbed: no desktop")
	}

	hostreqkit.LookPathFn = func(name string) (string, error) {
		switch name {
		case "sudo", "mkdir", "install", "sysctl", "systemctl":
			return "/usr/bin/" + name, nil
		default:
			return "", os.ErrNotExist
		}
	}

	type commandCall struct {
		name string
		args []string
	}
	calls := []commandCall{}
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		calls = append(calls, commandCall{name: name, args: append([]string(nil), args...)})
		return nil
	}

	status, err := applyRequirement(hostreqkit.Host{
		OS:              "linux",
		SupportsSysctl:  true,
		SupportsSystemd: true,
	}, hostreqkit.ItemStatus{
		Name:         "remote_session_protection",
		Kind:         hostreqspec.KindSafeguard,
		Required:     true,
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{
		SudoMode: "ask",
	})
	if err != nil {
		t.Fatalf("applyRequirement: %v", err)
	}
	if !status.Applied || status.ExecutionState != hostreqkit.ExecutionApplied {
		t.Fatalf("status = %+v", status)
	}
	if len(calls) != 8 {
		t.Fatalf("command call count = %d, want 8 (%+v)", len(calls), calls)
	}
	for _, call := range calls {
		if call.name != "sudo" {
			t.Fatalf("command = %q, want sudo", call.name)
		}
	}
	got := make([]string, 0, len(calls))
	for _, call := range calls {
		got = append(got, strings.Join(call.args, " "))
	}
	expected := []string{
		"mkdir -p " + filepath.Dir(remoteSessionSysctlPath),
		"install -m 644",
		"sysctl --system",
		"mkdir -p " + remoteSessionSystemdDir,
		"mkdir -p " + remoteSessionLogindDir,
		"install -m 644",
		"install -m 644",
		"systemctl daemon-reload",
	}
	for _, needle := range expected {
		matched := false
		for _, call := range got {
			if strings.Contains(call, needle) {
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("expected command containing %q, got %v", needle, got)
		}
	}
	if !containsJoined(got, remoteSessionSystemdPath) || !containsJoined(got, remoteSessionLogindPath) {
		t.Fatalf("install commands missing managed paths: %v", got)
	}
}

func TestInstallCommandMappings(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "sudo" {
			return "/usr/bin/sudo", nil
		}
		return "", os.ErrNotExist
	}

	command, args, err := hostreqkit.InstallCommand(hostreqkit.Host{OS: "linux", PackageManager: "apt-get"}, "jq", "ask")
	if err != nil {
		t.Fatalf("linux InstallCommand: %v", err)
	}
	if command != "sudo" || strings.Join(args, " ") != "apt-get install -y jq" {
		t.Fatalf("linux install command = %s %v", command, args)
	}

	command, args, err = hostreqkit.InstallCommand(hostreqkit.Host{OS: "darwin", PackageManager: "brew"}, "jq", "ask")
	if err != nil {
		t.Fatalf("darwin InstallCommand: %v", err)
	}
	if command != "brew" || strings.Join(args, " ") != "install jq" {
		t.Fatalf("darwin install command = %s %v", command, args)
	}
}

func TestGenericToolSudoSkippedRemainsSupportedAndNeedsSudo(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		switch name {
		case "sudo":
			return "/usr/bin/sudo", nil
		default:
			return "", os.ErrNotExist
		}
	}

	h := newGenericToolHandler(hostreqkit.ToolManifest{
		Name:           "java",
		Commands:       []string{"java"},
		DefaultPackage: "openjdk-17-jre",
	})
	req := hostreqspec.ResolvedRequirement{Name: "java", Kind: hostreqspec.KindTool, Required: true}
	status := h.Inspect(hostreqkit.Host{OS: "linux", PackageManager: "apt-get"}, req)
	out, err := h.Apply(hostreqkit.Host{OS: "linux", PackageManager: "apt-get"}, status, hostreqkit.EnsureOptions{SudoMode: "skip"})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if out.SupportClass != hostreqkit.SupportSupported {
		t.Fatalf("SupportClass = %q, want supported", out.SupportClass)
	}
	if out.ExecutionState != hostreqkit.ExecutionFailed {
		t.Fatalf("ExecutionState = %q, want failed", out.ExecutionState)
	}
	if out.BlockingReason != hostreqkit.BlockingNeedsSudo {
		t.Fatalf("BlockingReason = %q, want needs_sudo", out.BlockingReason)
	}
	if !containsNote(out.Notes, "sudo skipped") {
		t.Fatalf("notes should mention sudo skipped, got %v", out.Notes)
	}
}

func TestRegistryContainsUniqueToolAndSafeguardHandlers(t *testing.T) {
	reg, err := ensureRegistry()
	if err != nil {
		t.Fatalf("ensureRegistry: %v", err)
	}
	toolNames := reg.names(hostreqspec.KindTool)
	expectedTools := []string{
		"Xvfb", "agy", "apt-cache", "apt-get", "ast-grep", "bats", "blender-renderer", "buf", "claude", "cloud-localds", "cloudflared", "codex", "curl", "dnf", "docker", "dpkg-query", "ffmpeg", "ffmpeg-video", "git", "go", "google-chrome-stable", "grok", "helm", "hyperframes", "iopaint", "java", "journalctl", "jq", "k6", "kdump-tools", "kopia", "kubo", "launchctl", "llama-cpp", "log", "lychee", "mcelog", "node", "openbox", "opencode", "pacman", "pnpm", "powershell-test-runner", "powershell.exe", "protoc", "protoc-gen-connect-go", "protoc-gen-es", "protoc-gen-go", "python", "qemu", "qemu-arm", "quint", "rasdaemon", "realesrgan-ncnn-vulkan", "rembg", "resolvectl", "rpm", "schtasks", "sd", "sd-gpu", "secret-tool", "smartctl", "stripe", "systemctl", "tesseract", "timedatectl", "tmux", "triposr-source", "uv", "vault", "vrooli", "webkit2gtk-driver", "webkitgtk", "websockify", "windows-terminal", "x11vnc", "xdotool", "yq",
	}
	if !sort.StringsAreSorted(toolNames) {
		t.Fatalf("tool names not sorted: %v", toolNames)
	}
	for _, name := range expectedTools {
		if !contains(toolNames, name) {
			t.Fatalf("tool %q not found in registry: %v", name, toolNames)
		}
	}

	safeguardNames := reg.names(hostreqspec.KindSafeguard)
	expectedSafeguards := []string{
		"agent_session_containment", "autoheal_recovery_privileges", "autoheal_watchdog", "bubblewrap_userns", "clock", "coding_agent_shims", "crashkernel_reserve", "dns_resolution", "docker_host_firewall",
		"edac_modules", "emergency_watchdog", "generated_tree_ownership", "harness_file_ownership", "host_hardening", "kdump_observability", "kernel_config", "keyring_daemon_limits", "local_service_admission", "log_volume_bounds", "login_keyring_unlock", "model_policy_drift", "nat_protection", "netconsole", "onboarding_apply_privileges",
		"nvidia_driver",
		"ollama_resource_controls",
		"path_hygiene",
		"pstore_native", "pstore_observability", "pstore_ramoops", "graphical_session", "remote_desktop_access", "remote_session_protection", "runtime_supervisor", "tcp_tuning",
		"tpm_credential_access",
		"vrooli_launcher", "workspace_sandbox_userns",
	}
	if len(safeguardNames) != len(expectedSafeguards) {
		t.Fatalf("safeguard count = %d, want %d; got %v", len(safeguardNames), len(expectedSafeguards), safeguardNames)
	}
	if !sort.StringsAreSorted(safeguardNames) {
		t.Fatalf("safeguard names not sorted: %v", safeguardNames)
	}
	for _, name := range expectedSafeguards {
		if !contains(safeguardNames, name) {
			t.Fatalf("safeguard %q not found in registry: %v", name, safeguardNames)
		}
	}
}

func TestDetectFirstAvailableUsesSharedLookup(t *testing.T) {
	restore := stubRuntimeLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "apk" {
			return "/sbin/apk", nil
		}
		return "", os.ErrNotExist
	}

	if got := hostreqkit.DetectFirstAvailable([]string{"apt-get", "apk", "brew"}); got != "apk" {
		t.Fatalf("detectFirstAvailable = %q", got)
	}
}

func TestNewRegistryRejectsDuplicateHandlers(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered == nil {
			t.Fatal("expected duplicate handler panic")
		}
	}()

	dup := newGenericToolHandler(hostreqkit.ToolManifest{Name: "dup"})
	newRegistry(dup, dup)
}

func stubRuntimeLookups(t *testing.T) func() {
	t.Helper()
	originalLookPathFn := hostreqkit.LookPathFn
	originalReadFileFn := hostreqkit.ReadFileFn
	originalCombinedOutputFn := hostreqkit.CombinedOutputFn
	originalRunCommandFn := hostreqkit.RunCommandFn
	originalWriteTempFileFn := hostreqkit.WriteTempFileFn
	return func() {
		hostreqkit.LookPathFn = originalLookPathFn
		hostreqkit.ReadFileFn = originalReadFileFn
		hostreqkit.CombinedOutputFn = originalCombinedOutputFn
		hostreqkit.RunCommandFn = originalRunCommandFn
		hostreqkit.WriteTempFileFn = originalWriteTempFileFn
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func containsNote(values []string, target string) bool {
	for _, value := range values {
		if strings.Contains(value, target) {
			return true
		}
	}
	return false
}

func containsJoined(values []string, target string) bool {
	for _, value := range values {
		if strings.Contains(value, target) {
			return true
		}
	}
	return false
}

func findStatus(t *testing.T, items []hostreqkit.ItemStatus, name string) hostreqkit.ItemStatus {
	t.Helper()
	for _, item := range items {
		if item.Name == name {
			return item
		}
	}
	t.Fatalf("status %q not found", name)
	return hostreqkit.ItemStatus{}
}

func TestRequirementSatisfiedTreatsAlreadyPresentAsSatisfied(t *testing.T) {
	// Reproduces the mcelog supersede bug: a tool returns
	// ExecutionAlreadyPresent (e.g. superseded by rasdaemon) without setting
	// Installed=true. Before the fix, summarizeReport would still flag it as
	// missing.
	status := hostreqkit.ItemStatus{
		Name:           "mcelog",
		Kind:           hostreqspec.KindTool,
		Required:       true,
		Installed:      false,
		ExecutionState: hostreqkit.ExecutionAlreadyPresent,
	}
	if !requirementSatisfied(status) {
		t.Fatalf("ExecutionAlreadyPresent should satisfy the requirement even if Installed=false")
	}
}

func TestMarkOptionalSkippedTagsBlockingReason(t *testing.T) {
	in := hostreqkit.ItemStatus{Name: "x", Required: false, ExecutionState: hostreqkit.ExecutionPending}
	out := markOptionalSkipped(in)
	if out.BlockingReason != hostreqkit.BlockingOptionalSkipped {
		t.Fatalf("BlockingReason = %q", out.BlockingReason)
	}
}

func TestInspectRequirementRejectsInvalidConfigAsTypedUnsupported(t *testing.T) {
	status := inspectRequirement(Current(), hostreqspec.ResolvedRequirement{
		Name:        "example_safeguard",
		Kind:        hostreqspec.KindSafeguard,
		ConfigError: "invalid safeguard parameter(s) for example_safeguard: experience",
	})
	if status.SupportClass != hostreqkit.SupportUnsupported || status.ExecutionState != hostreqkit.ExecutionUnsupported {
		t.Fatalf("status = %+v, want typed unsupported", status)
	}
	if status.BlockingReason != hostreqkit.BlockingInvalidParameter || !strings.Contains(strings.Join(status.Notes, " "), "experience") {
		t.Fatalf("status = %+v, want invalid parameter blocker naming experience", status)
	}
}

func TestApplyRequirementRefusesInvalidAssembledConfigBeforeHandler(t *testing.T) {
	status := hostreqkit.InvalidConfigStatus(hostreqspec.ResolvedRequirement{
		Name: "netconsole", Kind: hostreqspec.KindSafeguard, Required: true,
	}, "unknown configuration field extra")
	// A stale/contradictory status must not let a valid-looking partial config
	// bypass the admission failure and reach the safeguard handler.
	status.SupportClass = hostreqkit.SupportSupported
	status.Config = map[string]any{"target": "6666@192.0.2.1/eth0,6666@192.0.2.2/00:11:22:33:44:55"}
	updated, err := applyRequirement(hostreqkit.Host{OS: "linux"}, status, hostreqkit.EnsureOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if updated.ExecutionState != hostreqkit.ExecutionUnsupported || updated.BlockingReason != hostreqkit.BlockingInvalidParameter {
		t.Fatalf("invalid configuration reached apply handler: %+v", updated)
	}
}

func TestAnnotateBlockingReasonDetectsSudoSentinel(t *testing.T) {
	// Handlers fold privileged-command errors into Notes via fmt.Sprintf.
	// annotateBlockingReason should pick up the typed sentinel substring.
	status := hostreqkit.ItemStatus{
		ExecutionState: hostreqkit.ExecutionFailed,
		Notes:          []string{"install kdump-tools failed: sudo skipped: automatic install skipped because --sudo-mode=skip"},
	}
	out := annotateBlockingReason(status)
	if out.BlockingReason != hostreqkit.BlockingNeedsSudo {
		t.Fatalf("BlockingReason = %q, want needs_sudo", out.BlockingReason)
	}
}

func TestAnnotateBlockingReasonPreservesExplicitValue(t *testing.T) {
	status := hostreqkit.ItemStatus{
		ExecutionState: hostreqkit.ExecutionFailed,
		BlockingReason: hostreqkit.BlockingNeedsEnv,
		Notes:          []string{"sudo skipped"},
	}
	out := annotateBlockingReason(status)
	if out.BlockingReason != hostreqkit.BlockingNeedsEnv {
		t.Fatalf("explicit BlockingReason should be preserved, got %q", out.BlockingReason)
	}
}

func TestAnnotateBlockingReasonDerivesFromExecutionState(t *testing.T) {
	if got := annotateBlockingReason(hostreqkit.ItemStatus{ExecutionState: hostreqkit.ExecutionRebootRequired}).BlockingReason; got != hostreqkit.BlockingNeedsReboot {
		t.Fatalf("reboot_required -> %q", got)
	}
	if got := annotateBlockingReason(hostreqkit.ItemStatus{ExecutionState: hostreqkit.ExecutionManualActionRequired}).BlockingReason; got != hostreqkit.BlockingManual {
		t.Fatalf("manual_action_required -> %q", got)
	}
}
