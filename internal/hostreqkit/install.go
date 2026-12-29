package hostreqkit

import (
	"errors"
	"fmt"
	"os"
	"strings"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// RunningAsRootFn reports whether the current process has effective UID 0.
// When true, WithSudo skips the sudo wrap entirely — there's nothing to
// escalate. Exposed as a var for tests that want to simulate non-root or
// root execution without actually changing UID.
var RunningAsRootFn = func() bool {
	return os.Geteuid() == 0
}

// ElevationFacts is the typed native observation consumed by WithSudo.
type ElevationFacts struct {
	Platform   string
	Elevated   bool
	CanElevate bool
	Mechanism  string
}

var ElevationFactsFn = currentElevationFacts

func currentElevationFacts() ElevationFacts {
	platform := hostreqspec.CurrentPlatform()
	if platform == string(hostreqspec.PlatformWindows) {
		elevated, err := platformgo.CurrentProcessElevated()
		return windowsElevationFacts(elevated, err)
	}
	if RunningAsRootFn() {
		return ElevationFacts{Platform: platform, Elevated: true, CanElevate: true, Mechanism: "root"}
	}
	if SudoAvailable() {
		return ElevationFacts{Platform: platform, CanElevate: true, Mechanism: "sudo"}
	}
	return ElevationFacts{Platform: platform, Mechanism: "none"}
}

func windowsElevationFacts(elevated bool, err error) ElevationFacts {
	switch {
	case err != nil:
		return ElevationFacts{Platform: string(hostreqspec.PlatformWindows), Mechanism: "windows-token-unknown"}
	case elevated:
		return ElevationFacts{Platform: string(hostreqspec.PlatformWindows), Elevated: true, CanElevate: true, Mechanism: "windows-token"}
	default:
		return ElevationFacts{Platform: string(hostreqspec.PlatformWindows), Mechanism: "windows-uac"}
	}
}

// ErrSudoSkipped marks privileged commands that were refused because the
// operator passed --sudo-mode=skip. Renderers / runtime use errors.Is to
// classify these without string-matching the human message.
var ErrSudoSkipped = errors.New("sudo skipped")

// ErrSudoUnavailable marks privileged commands refused because
// --sudo-mode=error was set explicitly while sudo is on PATH (the operator
// asked us to fail loudly rather than fall back).
var ErrSudoUnavailable = errors.New("sudo unavailable")

// ErrElevationRequired is returned on Windows when an operation needs an
// elevated process. UAC is interactive and cannot be safely spawned by the
// non-interactive setup runner, so the caller must show the exact command.
var ErrElevationRequired = errors.New("elevation required")

// ErrElevationUnavailable marks a fail-closed Unix elevation decision.
var ErrElevationUnavailable = errors.New("elevation unavailable")

// IsSudoSkipped reports whether err (or any error it wraps) is ErrSudoSkipped
// or ErrSudoUnavailable. Callers that just want to know "was this blocked by
// sudo policy?" should use this.
func IsSudoSkipped(err error) bool {
	return errors.Is(err, ErrSudoSkipped) || errors.Is(err, ErrSudoUnavailable)
}

var linuxPackageManagers = []string{helpersAptGet, helpersDnf, helpersYum, helpersZypper, helpersPacman, helpersApk}

// LinuxPackageManagers returns the system package managers supported for
// automatic installation in host detection order. Callers that scan PATH must
// use this list so setup, node onboarding, and runtime host detection agree.
func LinuxPackageManagers() []string {
	return append([]string(nil), linuxPackageManagers...)
}

// WindowsHostPackageManagers returns the supported Windows package managers in
// host detection order.
func WindowsHostPackageManagers() []string {
	return []string{helpersWinget, helpersChoco, helpersScoop}
}

// DarwinHostPackageManagers returns the supported macOS package managers in
// host detection order.
func DarwinHostPackageManagers() []string {
	return []string{helpersBrew}
}

// LinuxHostPackageManagers returns the system package managers plus Homebrew,
// which hosts may use as a user-owned fallback.
func LinuxHostPackageManagers() []string {
	return append(LinuxPackageManagers(), helpersBrew)
}

func InstallCommand(host Host, packageName, sudoMode string) (string, []string, error) {
	command, args, err := packageInstallCommand(host, packageName)
	if err != nil {
		return "", nil, err
	}
	switch hostreqspec.PlatformFromGOOS(host.OS) {
	case hostreqspec.PlatformLinux:
		if command == helpersBrew {
			return command, args, nil
		}
		return WithSudo(sudoMode, command, args)
	case hostreqspec.PlatformWindows:
		// Windows host setup runs from an elevated process (UAC preserves the
		// user SID). A non-elevated process must fail closed with the exact
		// command instead of letting a package manager launch an interactive
		// installer prompt that a noninteractive bootstrap cannot answer.
		return WithSudo(sudoMode, command, args)
	default:
		return command, args, nil
	}
}

// InstallCommandPreview returns the command shape without evaluating
// elevation. Dry-run is an inspection operation and must not require sudo;
// real execution always goes through InstallCommand and WithSudo.
func InstallCommandPreview(host Host, packageName string) (string, []string, error) {
	return packageInstallCommand(host, packageName)
}

func packageInstallCommand(host Host, packageName string) (string, []string, error) {
	switch hostreqspec.PlatformFromGOOS(host.OS) {
	case hostreqspec.PlatformLinux:
		switch strings.TrimSpace(host.PackageManager) {
		case helpersApt, helpersAptGet:
			return helpersAptGet, []string{"install", "-y", packageName}, nil
		case helpersDnf:
			return helpersDnf, []string{"install", "-y", packageName}, nil
		case helpersYum:
			return helpersYum, []string{"install", "-y", packageName}, nil
		case helpersZypper:
			return helpersZypper, []string{"install", "-y", packageName}, nil
		case helpersPacman:
			return helpersPacman, []string{"-S", "--noconfirm", packageName}, nil
		case helpersApk:
			return helpersApk, []string{"add", packageName}, nil
		case helpersBrew:
			return helpersBrew, []string{"install", packageName}, nil
		default:
			return "", nil, fmt.Errorf("automatic install is unavailable without a supported package manager")
		}
	case hostreqspec.PlatformMacOS:
		if strings.TrimSpace(host.PackageManager) == helpersBrew {
			return helpersBrew, []string{"install", packageName}, nil
		}
		return "", nil, fmt.Errorf("automatic install is unavailable without Homebrew")
	case hostreqspec.PlatformWindows:
		switch strings.TrimSpace(host.PackageManager) {
		case helpersWinget:
			return helpersWinget, []string{"install", "--id", packageName, "--accept-package-agreements", "--accept-source-agreements"}, nil
		case helpersChoco:
			return helpersChoco, []string{"install", packageName, "-y"}, nil
		case helpersScoop:
			return helpersScoop, []string{"install", packageName}, nil
		default:
			return "", nil, fmt.Errorf("automatic install is unavailable without a supported Windows package manager (winget, choco, or scoop); install one or preinstall %s", packageName)
		}
	default:
		return "", nil, fmt.Errorf("automatic install is unsupported on %s", defaultOS(host.OS))
	}
}

// PackageRemovalCommand returns the native uninstall argv for a recorded
// package manager so ownership cleanup shares one package-manager vocabulary
// with installation.
func PackageRemovalCommand(manager, packageName string) (string, []string, error) {
	normalized := strings.ToLower(strings.TrimSpace(manager))
	switch normalized {
	case "homebrew":
		normalized = helpersBrew
	case helpersApt:
		normalized = helpersAptGet
	}
	switch normalized {
	case helpersBrew:
		return helpersBrew, []string{"uninstall", "--", packageName}, nil
	case helpersAptGet:
		return helpersAptGet, []string{"remove", "-y", "--", packageName}, nil
	case helpersDnf, helpersYum, helpersZypper:
		return normalized, []string{"remove", "-y", packageName}, nil
	case helpersPacman:
		return helpersPacman, []string{"-Rns", "--noconfirm", packageName}, nil
	case helpersApk:
		return helpersApk, []string{"del", packageName}, nil
	case helpersWinget:
		return helpersWinget, []string{"uninstall", "--id", packageName, "--exact", "--silent"}, nil
	case helpersChoco:
		return helpersChoco, []string{"uninstall", packageName, "-y"}, nil
	case helpersScoop:
		return helpersScoop, []string{"uninstall", packageName}, nil
	default:
		return "", nil, fmt.Errorf("package uninstall is unavailable without a supported package manager")
	}
}

// AllowsElevation reports whether this setup invocation may run an optional
// administrator action. It neither prompts nor executes a probe. WithSudo
// checks the same policy again when a command is actually requested.
func AllowsElevation(mode string) bool {
	_, err := elevationPrefix(mode)
	return err == nil
}

func elevationPrefix(mode string) (string, error) {
	facts := ElevationFactsFn()
	// An already elevated process never wraps a command or asks a second time.
	if facts.Elevated {
		return "", nil
	}
	if hostreqspec.PlatformFromGOOS(facts.Platform) == hostreqspec.PlatformWindows {
		return "", ErrElevationRequired
	}
	if !facts.CanElevate {
		return "", ErrElevationUnavailable
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "ask":
		return helpersSudo, nil
	case "", "skip":
		return "", fmt.Errorf("%w: re-run with `vrooli setup --sudo-mode=ask`", ErrSudoSkipped)
	case "error":
		return "", fmt.Errorf("%w: automatic install requires sudo but --sudo-mode=error", ErrSudoUnavailable)
	default:
		return "", fmt.Errorf("invalid sudo mode: %s", mode)
	}
}

func WithSudo(mode, command string, args []string) (string, []string, error) {
	prefix, err := elevationPrefix(mode)
	switch err {
	case nil:
		if prefix == "" {
			return command, args, nil
		}
		return prefix, append([]string{command}, args...), nil
	case ErrElevationRequired:
		return "", nil, fmt.Errorf("%w: run `%s %s` from an elevated Windows prompt", err, command, strings.Join(args, " "))
	case ErrElevationUnavailable:
		return "", nil, fmt.Errorf("%w: sudo unavailable for `%s %s`", err, command, strings.Join(args, " "))
	default:
		return "", nil, err
	}
}

func SudoAvailable() bool {
	_, err := LookPathFn("sudo")
	return err == nil
}

func defaultOS(value string) string {
	if strings.TrimSpace(value) == "" {
		return "this platform"
	}
	return value
}
