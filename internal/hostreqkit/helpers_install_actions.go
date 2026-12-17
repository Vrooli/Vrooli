package hostreqkit

import (
	"fmt"
	"os"
	"strings"
)

func packageInstallActionIndex(args []string) int {
	for i, arg := range args {
		if strings.EqualFold(strings.TrimSpace(arg), "install") || strings.EqualFold(strings.TrimSpace(arg), "add") || strings.EqualFold(strings.TrimSpace(arg), "-S") {
			return i
		}
	}
	return -1
}

// InstallProvenanceRequest identifies the package install being executed.
// Version probing is best-effort and conservative: a failed probe records
// unknown rather than authorizing ownership.
type InstallProvenanceRequest struct {
	PackageManager string
	PackageName    string
	VersionCommand string
	VersionArgs    []string
	Shared         bool
}

type PackageObservation string

const (
	PackagePresent PackageObservation = "present"
	PackageAbsent  PackageObservation = "absent"
	PackageUnknown PackageObservation = "unknown"
)

type PackageAction string

const (
	PackageInstalled PackageAction = "installed"
	PackageAdopted   PackageAction = "adopted"
)

type PackageInstallRecord struct {
	Home           string
	PackageManager string
	PackageName    string
	ObservedBefore PackageObservation
	Action         PackageAction
	VersionBefore  string
	VersionAfter   string
	OwningNode     string
	Shared         bool
}

// RecordPackageInstallFn is registered by the control-plane ledger package.
// Keeping the callback at this seam avoids a package cycle with config while
// ensuring every package-manager command uses the same recorder.
var RecordPackageInstallFn func(PackageInstallRecord) error

// ProbePackageStateFn is injectable because package-manager state belongs to
// the host seam, not to unit tests for individual tool handlers.
var ProbePackageStateFn = probePackageState

func RunInstallCommandWithProvenance(command string, args []string, opts EnsureOptions, request InstallProvenanceRequest) error {
	if strings.TrimSpace(request.PackageManager) == "" || strings.TrimSpace(request.PackageName) == "" {
		if opts.SetupPrivilegeSession != nil && command == helpersSudo {
			actual, ok := inferredPackageInstall(command, args)
			if !ok {
				return fmt.Errorf("setup privilege session cannot infer package identity from the install command")
			}
			if request.PackageManager != "" && canonicalPackageManager(request.PackageManager) != canonicalPackageManager(actual.PackageManager) {
				return fmt.Errorf("setup privilege package manager does not match the install command")
			}
			if request.PackageName != "" && strings.TrimSpace(request.PackageName) != actual.PackageName {
				return fmt.Errorf("setup privilege package name does not match the install command")
			}
			request.PackageManager, request.PackageName = actual.PackageManager, actual.PackageName
		} else {
			return RunCommandFn(command, args, opts)
		}
	}
	observed, versionBefore, probeErr := ProbePackageStateFn(request.PackageManager, request.PackageName)
	if probeErr != nil {
		// A probe error is never evidence of absence. Preserve the install
		// result, but make the resulting ledger entry unattributable so an
		// uninstall cannot turn an operational failure into deletion authority.
		observed = PackageUnknown
		versionBefore = ""
	}
	if err := runPackageInstallCommand(command, args, opts, request); err != nil {
		return err
	}
	RefreshProcessPath()
	versionAfter := ""
	if strings.TrimSpace(request.VersionCommand) != "" {
		versionAfter, _ = ReadVersionErr(request.VersionCommand, request.VersionArgs)
	}
	action := PackageInstalled
	if observed == PackagePresent {
		action = PackageAdopted
	}
	home, err := InvokingUserHomeDir()
	if err != nil {
		return fmt.Errorf("install succeeded but provenance home is unavailable: %w", err)
	}
	node, _ := os.Hostname()
	if RecordPackageInstallFn == nil {
		return fmt.Errorf("install succeeded but package provenance recorder is unavailable")
	}
	if err := RecordPackageInstallFn(PackageInstallRecord{
		Home: home, PackageManager: request.PackageManager, PackageName: request.PackageName,
		ObservedBefore: observed, Action: action, VersionBefore: versionBefore,
		VersionAfter: versionAfter, OwningNode: node, Shared: request.Shared,
	}); err != nil {
		return fmt.Errorf("install succeeded but package provenance could not be recorded: %w", err)
	}
	return nil
}

func runPackageInstallCommand(command string, args []string, opts EnsureOptions, request InstallProvenanceRequest) error {
	if opts.SetupPrivilegeSession != nil && command == helpersSudo {
		actual, ok := inferredPackageInstall(command, args)
		if !ok || actual.PackageName != strings.TrimSpace(request.PackageName) || canonicalPackageManager(actual.PackageManager) != canonicalPackageManager(request.PackageManager) {
			return fmt.Errorf("setup privilege package request does not match the selected install command")
		}
		return opts.SetupPrivilegeSession.InstallPackage(request.PackageManager, request.PackageName)
	}
	return RunCommandFn(command, args, opts)
}

func canonicalPackageManager(manager string) string {
	manager = strings.ToLower(strings.TrimSpace(manager))
	if manager == helpersApt {
		return helpersAptGet
	}
	return manager
}

func RunPackageInstallCommand(command string, args []string, opts EnsureOptions, manager, packageName, versionCommand string, versionArgs []string) error {
	return RunInstallCommandWithProvenance(command, args, opts, InstallProvenanceRequest{
		PackageManager: manager,
		PackageName:    packageName,
		VersionCommand: versionCommand,
		VersionArgs:    versionArgs,
	})
}

func probePackageState(manager, packageName string) (PackageObservation, string, error) {
	manager = strings.ToLower(strings.TrimSpace(manager))
	packageName = strings.TrimSpace(packageName)
	if packageName == "" {
		return PackageUnknown, "", fmt.Errorf("package name is empty")
	}
	var command string
	var args []string
	switch manager {
	case helpersBrew, "homebrew":
		command, args = helpersBrew, []string{"list", "--versions", packageName}
	case helpersApt, helpersAptGet:
		command, args = "dpkg-query", []string{"-W", "-f=${Version}", packageName}
	case helpersDnf, helpersYum:
		command, args = manager, []string{"list", "installed", packageName}
	case helpersWinget:
		command, args = helpersWinget, []string{"list", "--id", packageName, "--exact"}
	default:
		return PackageUnknown, "", fmt.Errorf("unsupported package manager %q", manager)
	}
	if _, err := LookPathFn(command); err != nil {
		return PackageUnknown, "", err
	}
	output, err := CombinedOutputFn(command, args...)
	if err != nil {
		// Package managers use a non-zero exit for a normal no-match result,
		// but a blank or unrelated failure is not evidence of absence.
		lower := strings.ToLower(string(output))
		if strings.Contains(lower, "no such keg") || strings.Contains(lower, "not installed") || strings.Contains(lower, "no path found matching") || strings.Contains(lower, "no packages found") || strings.Contains(lower, "no matching packages") || strings.Contains(lower, "no installed package") {
			return PackageAbsent, "", nil
		}
		return PackageUnknown, "", err
	}
	version := FirstLine(string(output))
	if strings.TrimSpace(version) == "" {
		return PackageAbsent, "", nil
	}
	return PackagePresent, version, nil
}

func RunPrivilegedCommand(sudoMode, command string, args []string, opts EnsureOptions) error {
	command, args, err := WithSudo(sudoMode, command, args)
	if err != nil {
		return err
	}
	return RunCommandFn(command, args, opts)
}

// RunPrivilegedCommandWithOutput is the context-free command seam used by
// callers that already own their executor and need to preserve stdout. The
// elevation decision stays in hostreqkit, so scenario code never constructs
// a sudo invocation itself.
func RunPrivilegedCommandWithOutput(sudoMode, command string, args []string, run func(string, ...string) ([]byte, error)) ([]byte, error) {
	command, args, err := WithSudo(sudoMode, command, args)
	if err != nil {
		return nil, err
	}
	if command == helpersSudo {
		args = append([]string{"-n"}, args...)
	}
	return run(command, args...)
}

// RunPrivilegedCommandWithStdin is the stdin-fed sibling of
// RunPrivilegedCommand. Use it for tools like debconf-set-selections that read
// their inputs from stdin: WithSudo wraps the command, then the input is piped
// in. Returns the typed sudo error (ErrSudoSkipped / ErrSudoUnavailable) when
// the operator's --sudo-mode forbids privilege escalation.
func RunPrivilegedCommandWithStdin(sudoMode, command, input string, args []string) ([]byte, error) {
	command, args, err := WithSudo(sudoMode, command, args)
	if err != nil {
		return nil, err
	}
	return CombinedOutputInputFn(command, input, args...)
}

func FileContentMatches(path, want string) bool {
	content, err := ReadFileFn(path)
	if err != nil {
		return false
	}
	return string(content) == want
}

func EnsureManagedDir(path string, opts EnsureOptions) error {
	if opts.DryRun {
		return nil
	}
	return RunPrivilegedCommand(opts.SudoMode, "mkdir", []string{"-p", path}, opts)
}

const (
	managedContentMode    = "644"
	managedExecutableMode = "755"
)

// InstallManagedContent writes managed data with mode 0644.
func InstallManagedContent(path, content string, opts EnsureOptions) error {
	return installManagedFile(path, content, managedContentMode, opts)
}

// InstallManagedExecutable writes managed content with mode 0755.
func InstallManagedExecutable(path, content string, opts EnsureOptions) error {
	return installManagedFile(path, content, managedExecutableMode, opts)
}

func installManagedFile(path, content, mode string, opts EnsureOptions) error {
	if opts.DryRun {
		return nil
	}
	tempPath, err := WriteTempFileFn(content)
	if err != nil {
		return fmt.Errorf("prepare managed file for %s: %w", path, err)
	}
	defer os.Remove(tempPath)
	return RunPrivilegedCommand(opts.SudoMode, "install", []string{"-m", mode, tempPath, path}, opts)
}

// RunVerificationCheck runs the post-action verification defined in a manifest
// and returns whether it passed plus a human-readable detail string on failure.
func RunVerificationCheck(vc *VerificationCheck) (bool, string) {
	if vc == nil {
		return true, ""
	}
	for _, path := range vc.Files {
		if _, err := ReadFileFn(path); err != nil {
			return false, fmt.Sprintf("verification: required file missing: %s", path)
		}
	}
	if vc.Command != "" {
		output, err := CombinedOutputFn(vc.Command, vc.Args...)
		if err != nil {
			detail := FirstLine(strings.TrimSpace(string(output)))
			if detail == "" {
				detail = err.Error()
			}
			return false, fmt.Sprintf("verification failed: %s: %s", vc.Command, detail)
		}
	}
	return true, ""
}

// FileComparison is the outcome of comparing managed content against a file on
// disk. It exists because FileContentMatches collapses "the file says something
// else" and "this process may not read the file" into a single false, and the
// two demand opposite handling: the first is a real drift, the second is an
// unprivileged probe that must not be reported as drift.
type FileComparison string

const (
	// FileComparisonMatch means the file was read and equals the wanted content.
	FileComparisonMatch FileComparison = "match"
	// FileComparisonDiffers means the file was read and does not equal it.
	FileComparisonDiffers FileComparison = "differs"
	// FileComparisonAbsent means the file does not exist.
	FileComparisonAbsent FileComparison = "absent"
	// FileComparisonUnreadable means the file exists but this process may not
	// read it. Root-owned managed files such as sudoers drop-ins are mode 440
	// root:root by necessity, so every unprivileged inspection lands here.
	FileComparisonUnreadable FileComparison = "unreadable"
)

// CompareFileContent reports how path relates to want without conflating an
// unreadable file with a differing one.
func CompareFileContent(path, want string) FileComparison {
	content, err := ReadFileFn(path)
	if err == nil {
		if string(content) == want {
			return FileComparisonMatch
		}
		return FileComparisonDiffers
	}
	if os.IsNotExist(err) {
		return FileComparisonAbsent
	}
	if os.IsPermission(err) {
		return FileComparisonUnreadable
	}
	return FileComparisonAbsent
}
