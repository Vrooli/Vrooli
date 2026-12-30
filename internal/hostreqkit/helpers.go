package hostreqkit

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"

	platformgo "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/shell"
)

const (
	helpersAptGet = "apt-get"
	helpersApk    = "apk"
	helpersApt    = "apt"
	helpersBrew   = "brew"
	helpersDnf    = "dnf"
	helpersPacman = "pacman"
	helpersWinget = "winget"
	helpersScoop  = "scoop"
)

const (
	helpersChoco  = "choco"
	helpersSudo   = "sudo"
	helpersYum    = "yum"
	helpersZypper = "zypper"
)

const (
	helpersParameterA = 10
)

var (
	LookPathFn = shell.LookPath

	ReadFileFn = os.ReadFile

	// CombinedOutputContextFn is the context-aware command seam. Callers that
	// already hold a lifecycle context should use it so cancellation propagates
	// to the child process.
	CombinedOutputContextFn = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return shell.CombinedOutput(shell.Spec{Context: ctx, Name: name, Args: args})
	}

	// CombinedOutputFn is retained for host helpers that predate context-aware
	// seams. Its bounded root context prevents a wedged host service from
	// stalling setup indefinitely; new probes should pass their caller context
	// through CombinedOutputContextFn.
	CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), tuning.HostRequirementCommandTimeout())
		defer cancel()
		return CombinedOutputContextFn(ctx, name, args...)
	}

	// CombinedOutputInputFn runs a command with the supplied string on stdin
	// and returns its combined stdout/stderr. Used for tools like
	// `debconf-set-selections` that read their inputs from stdin and where
	// piping via shell would break test stubs.
	CombinedOutputInputFn = func(name, input string, args ...string) ([]byte, error) {
		return shell.CombinedOutput(shell.Spec{
			Name:  name,
			Args:  args,
			Stdin: strings.NewReader(input),
		})
	}

	RunCommandFn = func(name string, args []string, opts EnsureOptions) error {
		return runCommand(name, args, os.Stdin, opts)
	}

	// RunCommandInputFn is the stdin-bearing counterpart used for Vrooli-owned
	// operator flows that must drop back to the invoking user without putting a
	// secret in argv or a temporary file. Both command paths share stderr
	// capture and propagate opts.Context.
	RunCommandInputFn = func(name string, args []string, input string, opts EnsureOptions) error {
		return runCommand(name, args, strings.NewReader(input), opts)
	}

	// WriteTempFileFn writes content to a temporary file and returns
	// the path. The caller is responsible for removing the file.
	WriteTempFileFn = func(content string) (string, error) {
		file, err := os.CreateTemp("", "vrooli-managed-*")
		if err != nil {
			return "", err
		}
		path := file.Name()
		if _, err := file.WriteString(content); err != nil {
			file.Close()
			os.Remove(path)
			return "", err
		}
		if err := file.Close(); err != nil {
			os.Remove(path)
			return "", err
		}
		return path, nil
	}
)

func runCommand(name string, args []string, stdin io.Reader, opts EnsureOptions) error {
	tail := shell.NewStderrTail(helpersParameterA)
	err := shell.Run(shell.Spec{
		Context: opts.Context,
		Name:    name,
		Args:    args,
		Stdout:  writerOrDiscard(opts.Stdout),
		Stderr:  io.MultiWriter(writerOrDiscard(opts.Stderr), tail),
		Stdin:   stdin,
	})
	if err != nil {
		if captured := strings.TrimSpace(tail.String()); captured != "" {
			return fmt.Errorf("%w: %s", err, captured)
		}
	}
	return err
}

func BaseStatus(requirement hostreqspec.ResolvedRequirement) ItemStatus {
	return ItemStatus{
		Name:             requirement.Name,
		Kind:             requirement.Kind,
		Required:         requirement.Required,
		MinVersion:       requirement.MinVersion,
		OperatorChoice:   requirement.OperatorChoice,
		Config:           requirement.Config,
		ConfigNonDefault: requirement.ConfigNonDefault,
		Manual:           requirement.Manual,
		SupportClass:     SupportSupported,
		ExecutionState:   ExecutionPending,
		Reasons:          append([]string(nil), requirement.Reasons...),
		Notes:            append([]string(nil), requirement.Notes...),
		Provenance:       append([]hostreqspec.Provenance(nil), requirement.Provenance...),
	}
}

func UnsupportedRequirementStatus(requirement hostreqspec.ResolvedRequirement, note string) ItemStatus {
	status := BaseStatus(requirement)
	status.SupportClass = SupportUnsupported
	status.ExecutionState = ExecutionUnsupported
	if strings.TrimSpace(note) != "" {
		status.Notes = append(status.Notes, note)
	}
	return status
}

func NotApplicableRequirementStatus(requirement hostreqspec.ResolvedRequirement, note string) ItemStatus {
	status := BaseStatus(requirement)
	status.SupportClass = SupportNotApplicable
	status.ExecutionState = ExecutionNotApplicable
	if strings.TrimSpace(note) != "" {
		status.Notes = append(status.Notes, note)
	}
	return status
}

func InvalidConfigStatus(requirement hostreqspec.ResolvedRequirement, note string) ItemStatus {
	status := BaseStatus(requirement)
	status.SupportClass = SupportUnsupported
	status.ExecutionState = ExecutionUnsupported
	status.BlockingReason = BlockingInvalidParameter
	if strings.TrimSpace(note) != "" {
		status.Notes = append(status.Notes, note)
	}
	return status
}

func ResolveCommand(candidates []string) (string, bool) {
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		if _, err := LookPathFn(candidate); err == nil {
			return candidate, true
		}
	}
	return "", false
}

// ResolveCommandForInvokingUser is like ResolveCommand but additionally
// probes the invoking user's well-known per-user install directories
// (~/.local/bin, ~/go/bin, ~/bin). Use this in handlers that install into
// per-user dirs (go install, npm install --prefix=$HOME, etc.) — under
// `sudo vrooli setup` the running process inherits root's PATH which
// excludes those dirs, so a plain ResolveCommand false-negatives even
// when the install actually succeeded.
//
// Returns the bare candidate name (not the full path) when found; the
// caller invokes it via PATH-based exec like with ResolveCommand. The
// assumption is that if the binary is in one of the user's standard
// dirs, it will be on PATH for the user's normal shell — we just couldn't
// see it from a sudo'd context.
func ResolveCommandForInvokingUser(candidates []string) (string, bool) {
	if cmd, ok := ResolveCommand(candidates); ok {
		return cmd, true
	}
	home, err := InvokingUserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	// Standard per-user install dirs, in priority order. ~/.local/bin
	// is the canonical XDG location and where Vrooli's own symlinks live;
	// ~/go/bin is Go's default install target; ~/bin is the older
	// convention some operators still use.
	userDirs := []string{".local/bin", "go/bin", "bin"}
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		for _, dir := range userDirs {
			full := filepath.Join(home, dir, candidate)
			if info, statErr := os.Stat(full); statErr == nil && !info.IsDir() {
				return candidate, true
			}
		}
	}
	return "", false
}

// AugmentUserToolPath returns currentPath with existing per-user tool
// directories prepended in deterministic priority order and system defaults
// appended as fallbacks. A default like /usr/local/go/bin must never displace
// a compiler explicitly selected by the caller. Lifecycle children
// must receive the same tool search path that setup uses: setup may install
// Go/npm-generated plugins into ~/.local/bin or ~/go/bin while the Vrooli
// launcher itself lives under the repo-contract runtime home.
//
// The function is deliberately pure with respect to the process environment;
// callers provide the effective home and PATH so an overridden lifecycle
// environment cannot accidentally inherit the parent process's home.
func AugmentUserToolPath(home, currentPath, localAppData string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return currentPath
	}

	return addUserToolDirectories(home, currentPath, platformgo.DefaultPathEntries(runtime.GOOS, home, localAppData))
}

func addUserToolDirectories(home, currentPath string, candidates []string) string {
	current := filepath.SplitList(currentPath)
	seen := make(map[string]struct{}, len(current))
	for _, dir := range current {
		seen[filepath.Clean(dir)] = struct{}{}
	}
	var fallback []string
	prepend := make([]string, 0, len(candidates))
	for _, dir := range candidates {
		clean := filepath.Clean(dir)
		if _, ok := seen[clean]; ok {
			continue
		}
		info, err := os.Stat(clean)
		if err != nil || !info.IsDir() {
			continue
		}
		// Windows candidates are the user's WinGet links and runtime bin,
		// including redirected LocalAppData outside the profile directory.
		rel, err := filepath.Rel(home, clean)
		if runtime.GOOS == "windows" || (err == nil && filepath.IsLocal(rel)) {
			prepend = append(prepend, clean)
		} else {
			fallback = append(fallback, clean)
		}
		seen[clean] = struct{}{}
	}
	if len(prepend) == 0 && len(fallback) == 0 {
		return currentPath
	}
	return strings.Join(append(append(prepend, current...), fallback...), string(os.PathListSeparator))
}

func CommandAvailable(name string) bool {
	_, err := LookPathFn(name)
	return err == nil
}

func DetectFirstAvailable(candidates []string) string {
	for _, candidate := range candidates {
		if CommandAvailable(candidate) {
			return candidate
		}
	}
	return ""
}

func ReadVersion(command string, args []string) string {
	version, _ := ReadVersionErr(command, args)
	return version
}

// ReadVersionErr reads a tool's version line and reports why the probe failed
// when it did. Callers that pin an exact release need this distinction: a probe
// that ran and printed a different release is a genuine version mismatch, while
// a probe that could not execute at all says nothing about the installed
// version. Collapsing the second case into an empty string makes a broken host
// environment look like a wrong or missing tool, and sends the operator to an
// install command that cannot fix it. The returned error carries the command's
// combined output, which is where tools explain themselves (for example the Go
// toolchain's "cannot determine current directory" when the working directory
// is unreadable).
func ReadVersionErr(command string, args []string) (string, error) {
	if command == "" || len(args) == 0 {
		return "", nil
	}
	output, err := CombinedOutputFn(command, args...)
	if err != nil {
		detail := FirstLine(strings.TrimSpace(string(output)))
		if detail == "" {
			return "", err
		}
		return "", fmt.Errorf("%w: %s", err, detail)
	}
	return FirstLine(strings.TrimSpace(string(output))), nil
}

// VersionMatches reports whether a version-command line contains expected as a
// complete version token. It accepts the conventional leading "v" and "go"
// prefixes while deliberately rejecting partial matches (for example 1.25.1
// does not satisfy 1.25.12). Manifests use this for exact release pins.
func VersionMatches(observed, expected string) bool {
	expected = normalizeVersionToken(expected)
	if expected == "" {
		return true
	}
	for _, token := range strings.FieldsFunc(observed, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '.' && r != '+' && r != '-'
	}) {
		if normalizeVersionToken(token) == expected {
			return true
		}
	}
	return false
}

// CompareVersions compares the first numeric dotted version in each value.
// It returns -1, 0, or 1 and treats missing trailing segments as zero.
func CompareVersions(left, right string) int {
	l := numericVersion(left)
	r := numericVersion(right)
	limit := len(l)
	if len(r) > limit {
		limit = len(r)
	}
	for index := 0; index < limit; index++ {
		lv, rv := 0, 0
		if index < len(l) {
			lv = l[index]
		}
		if index < len(r) {
			rv = r[index]
		}
		if lv < rv {
			return -1
		}
		if lv > rv {
			return 1
		}
	}
	return 0
}

func numericVersion(value string) []int {
	start := -1
	for index, char := range value {
		if char >= '0' && char <= '9' {
			start = index
			break
		}
	}
	if start < 0 {
		return nil
	}
	var numbers []int
	for _, token := range strings.Split(value[start:], ".") {
		digits := strings.Builder{}
		for _, char := range token {
			if char < '0' || char > '9' {
				break
			}
			digits.WriteRune(char)
		}
		if digits.Len() == 0 {
			break
		}
		number, _ := strconv.Atoi(digits.String())
		numbers = append(numbers, number)
	}
	return numbers
}

func normalizeVersionToken(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "go")
	value = strings.TrimPrefix(value, "v")
	return value
}

func FirstLine(value string) string {
	lines := strings.Split(strings.TrimSpace(value), "\n")
	return strings.TrimSpace(lines[0])
}

func writerOrDiscard(w io.Writer) io.Writer {
	if w != nil {
		return w
	}
	return io.Discard
}

func RunInstallCommand(command string, args []string, opts EnsureOptions) error {
	request, isPackageInstall := inferredPackageInstall(command, args)
	if opts.SetupPrivilegeSession != nil && command == helpersSudo {
		if !isPackageInstall {
			return fmt.Errorf("setup privilege session cannot route an unrecognized package install")
		}
		return RunInstallCommandWithProvenance(command, args, opts, request)
	}
	if isPackageInstall && RecordPackageInstallFn != nil {
		return RunInstallCommandWithProvenance(command, args, opts, request)
	}
	if err := RunCommandFn(command, args, opts); err != nil {
		return err
	}
	if isPackageInstall {
		RefreshProcessPath()
	}
	return nil
}

func inferredPackageInstall(command string, args []string) (InstallProvenanceRequest, bool) {
	manager, args := normalizePackageInstallCommand(command, args)
	if !slices.Contains([]string{helpersApt, helpersAptGet, helpersDnf, helpersYum, helpersBrew, helpersWinget, helpersPacman, helpersApk, helpersChoco, helpersScoop}, manager) {
		return InstallProvenanceRequest{}, false
	}
	actionIndex := packageInstallActionIndex(args)
	if actionIndex < 0 {
		return InstallProvenanceRequest{}, false
	}
	for _, arg := range args[actionIndex+1:] {
		arg = strings.TrimSpace(arg)
		if arg != "" && !strings.HasPrefix(arg, "-") {
			return InstallProvenanceRequest{PackageManager: manager, PackageName: arg}, true
		}
	}
	return InstallProvenanceRequest{}, false
}

func normalizePackageInstallCommand(command string, args []string) (string, []string) {
	manager := strings.ToLower(strings.TrimSpace(command))
	if manager == helpersSudo && len(args) > 0 {
		manager = strings.ToLower(strings.TrimSpace(args[0]))
		args = args[1:]
	}
	if manager == "env" {
		for i, arg := range args {
			candidate := strings.ToLower(strings.TrimSpace(arg))
			if candidate == helpersAptGet || candidate == helpersApt || candidate == helpersDnf || candidate == helpersYum || candidate == helpersBrew || candidate == helpersWinget || candidate == helpersPacman || candidate == helpersApk {
				manager = candidate
				args = args[i+1:]
				break
			}
		}
	}
	if manager == "homebrew" {
		manager = helpersBrew
	}
	return manager, args
}
