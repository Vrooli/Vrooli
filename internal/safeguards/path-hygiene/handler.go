package pathhygiene

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/tuning"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

const (
	pathNoteCapacity = 2
	worstPathLimit   = 3
)

// startupFiles are the shell startup files the safeguard manages, in the
// order a login shell reads them. Only files that already exist are
// touched, except that a host with none of them gets ~/.profile — the
// POSIX-standard location, read by sh, dash, and bash login shells alike.
var startupFiles = []string{".profile", ".bashrc", ".zshrc"}

// Test seams. Production wiring is the real host.
var (
	homeDirFn           = hostreqkit.InvokingUserHomeDir
	pathEnvFn           = func() string { return os.Getenv("PATH") }
	readFileFn          = func(path string) ([]byte, error) { return os.ReadFile(path) }
	statFn              = func(path string) (os.FileInfo, error) { return os.Stat(path) }
	writeFileFn         = writeFileAtomic
	windowsReadPathFn   = readWindowsUserPath
	windowsWritePathFn  = writeWindowsUserPath
	setProcessPathEnvFn = os.Setenv
)

type handler struct {
	manifest hostreqkit.SafeguardManifest
}

// NewHandler is the constructor wired into the runtime registry under the
// handler name "path_hygiene" (see internal/runtime/registry.go).
func NewHandler(manifest hostreqkit.SafeguardManifest) hostreqkit.Handler {
	return handler{manifest: manifest}
}

func (h handler) Name() string           { return h.manifest.Name }
func (h handler) Kind() hostreqspec.Kind { return hostreqspec.KindSafeguard }

// target is one startup file and the rewrite it needs.
type target struct {
	path      string
	current   string
	rewritten string
	findings  Findings
	exists    bool
}

func (h handler) Inspect(host hostreqkit.Host, requirement hostreqspec.ResolvedRequirement) hostreqkit.ItemStatus {
	status := hostreqkit.BaseStatus(requirement)
	status.SupportClass = hostreqkit.SupportSupported

	if requirement.Manual {
		status.SupportClass = hostreqkit.SupportManualOnly
		status.ExecutionState = hostreqkit.ExecutionManualActionRequired
		return status
	}

	if hostreqspec.PlatformFromGOOS(host.OS) == hostreqspec.PlatformWindows {
		return h.inspectWindows(status)
	}
	if host.OS != string(hostreqspec.PlatformLinux) && host.OS != string(hostreqspec.PlatformDarwin) {
		status.SupportClass = hostreqkit.SupportUnsupported
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		status.Notes = append(status.Notes, "PATH hygiene is not implemented for host OS "+host.OS)
		return status
	}

	home, err := homeDirFn()
	if err != nil {
		status.SupportClass = hostreqkit.SupportNotApplicable
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		status.Notes = append(status.Notes, "cannot resolve the invoking user's home directory: "+err.Error())
		return status
	}

	targets, err := h.plan(home)
	if err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, err.Error())
		return status
	}

	pending := pendingTargets(targets)
	status.Applied = len(pending) == 0
	if status.Applied {
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		status.Notes = append(status.Notes, "managed PATH block current in "+describeFiles(targets))
	} else {
		for _, t := range pending {
			status.Notes = append(status.Notes, describePending(home, t))
		}
	}

	// Observations the safeguard reports but never auto-fixes.
	status.Notes = append(status.Notes, h.observePath(home)...)
	return status
}

// inspectWindows manages the persisted HKCU\Environment\Path value through
// the registry instead of shell startup files. The live process PATH is
// normalized during Apply so setup and child processes see the same ordering.
func (h handler) inspectWindows(status hostreqkit.ItemStatus) hostreqkit.ItemStatus {
	home, err := homeDirFn()
	if err != nil {
		status.SupportClass = hostreqkit.SupportNotApplicable
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		status.Notes = append(status.Notes, "cannot resolve the invoking user's home directory: "+err.Error())
		return status
	}
	userPath, err := windowsReadPathFn()
	if err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, "read Windows user PATH: "+err.Error())
		return status
	}
	canonical := windowsCanonicalBin(home)
	rewritten, findings := RewriteWindowsPath(userPath, home)
	status.Applied = !findings.Changed
	if status.Applied {
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		status.Notes = append(status.Notes, "managed user PATH block current (first entry "+canonical+")")
	} else {
		status.Notes = append(status.Notes, describeWindowsPending(canonical, findings))
		_ = rewritten
	}
	status.Notes = append(status.Notes, h.observeWindowsPath(userPath, home, canonical)...)
	return status
}

func (h handler) observeWindowsPath(pathEnv, home, canonical string) []string {
	if strings.TrimSpace(pathEnv) == "" {
		return nil
	}
	notes := make([]string, 0, pathNoteCapacity)
	total, unique := windowsPathCounts(pathEnv, home)
	if total > unique {
		worst := make([]string, 0, worstPathLimit)
		for i, entry := range windowsDuplicateEntries(pathEnv, home) {
			if i == worstPathLimit {
				break
			}
			worst = append(worst, fmt.Sprintf("%s x%d", entry.Dir, entry.Count))
		}
		notes = append(notes, fmt.Sprintf(
			"user PATH has %d entries, %d unique (%s) — duplicates make every lookup miss scan farther; not auto-removed because they are not all Vrooli's",
			total, unique, strings.Join(worst, ", ")))
	}
	if shadows := windowsShadowingBinaries(pathEnv, canonical, "vrooli", home); len(shadows) > 0 {
		slices.Sort(shadows)
		notes = append(notes, fmt.Sprintf(
			"another vrooli binary precedes %s on user PATH: %s — a bare `vrooli` may run a stale build; remove it or let the managed entry take the front",
			canonical, strings.Join(shadows, ", ")))
	}
	return notes
}

// plan computes the rewrite for every managed startup file.
func (h handler) plan(home string) ([]target, error) {
	targets := make([]target, 0, len(startupFiles))
	anyExists := false
	for _, name := range startupFiles {
		path := filepath.Join(home, name)
		data, err := readFileFn(path)
		if errors.Is(err, os.ErrNotExist) {
			targets = append(targets, target{path: path})
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		anyExists = true
		content := string(data)
		rewritten, findings := Rewrite(content)
		targets = append(targets, target{
			path: path, current: content, rewritten: rewritten,
			findings: findings, exists: true,
		})
	}
	if anyExists {
		return targets, nil
	}
	// Fresh host with no startup files at all: create ~/.profile.
	rewritten, findings := Rewrite("")
	targets[0] = target{path: targets[0].path, rewritten: rewritten, findings: findings}
	return targets, nil
}

func pendingTargets(targets []target) []target {
	pending := make([]target, 0, len(targets))
	for _, t := range targets {
		if t.rewritten != "" && t.findings.Changed() {
			pending = append(pending, t)
		}
	}
	return pending
}

func describeFiles(targets []target) string {
	names := make([]string, 0, len(targets))
	for _, t := range targets {
		if t.exists {
			names = append(names, filepath.Base(t.path))
		}
	}
	if len(names) == 0 {
		return "no shell startup files"
	}
	return strings.Join(names, ", ")
}

func describePending(home string, t target) string {
	rel := strings.TrimPrefix(t.path, home+string(filepath.Separator))
	switch {
	case t.findings.LegacyLines > 0 && t.findings.ReplacedBlock:
		return fmt.Sprintf("~/%s: %d unguarded Vrooli PATH line(s) alongside the managed block", rel, t.findings.LegacyLines)
	case t.findings.LegacyLines > 0:
		return fmt.Sprintf("~/%s: %d unguarded Vrooli PATH line(s) will be replaced by one managed block", rel, t.findings.LegacyLines)
	case t.findings.ReplacedBlock:
		return fmt.Sprintf("~/%s: managed block is out of date", rel)
	default:
		return fmt.Sprintf("~/%s: managed block missing", rel)
	}
}

// observePath reports live-PATH problems the safeguard does not own.
func (h handler) observePath(home string) []string {
	pathEnv := pathEnvFn()
	if strings.TrimSpace(pathEnv) == "" {
		return nil
	}
	notes := make([]string, 0, pathNoteCapacity)

	if total, unique := EntryCount(pathEnv), UniqueEntryCount(pathEnv); total > unique {
		dups := DuplicateEntries(pathEnv)
		worst := make([]string, 0, worstPathLimit)
		for i, d := range dups {
			if i == worstPathLimit {
				break
			}
			worst = append(worst, fmt.Sprintf("%s x%d", d.Dir, d.Count))
		}
		notes = append(notes, fmt.Sprintf(
			"live PATH has %d entries, %d unique (%s) — duplicates make every lookup miss scan farther; not auto-removed because they are not all Vrooli's",
			total, unique, strings.Join(worst, ", ")))
	}

	canonical := filepath.Join(home, filepath.FromSlash(CanonicalBinSuffix))
	if shadows := ShadowingBinaries(pathEnv, canonical, "vrooli"); len(shadows) > 0 {
		slices.Sort(shadows)
		notes = append(notes, fmt.Sprintf(
			"another vrooli binary precedes %s on PATH: %s — a bare `vrooli` may run a stale build; remove it or let the managed block take the front",
			canonical, strings.Join(shadows, ", ")))
	}
	return notes
}

func (h handler) Apply(host hostreqkit.Host, status hostreqkit.ItemStatus, opts hostreqkit.EnsureOptions) (hostreqkit.ItemStatus, error) {
	switch status.SupportClass {
	case hostreqkit.SupportUnsupported:
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		return status, nil
	case hostreqkit.SupportNotApplicable:
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		return status, nil
	case hostreqkit.SupportManualOnly:
		status.ExecutionState = hostreqkit.ExecutionManualActionRequired
		return status, nil
	}

	if status.Applied {
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		return status, nil
	}
	if hostreqspec.PlatformFromGOOS(host.OS) == hostreqspec.PlatformWindows {
		return h.applyWindows(status, opts)
	}

	home, err := homeDirFn()
	if err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, "cannot resolve the invoking user's home directory: "+err.Error())
		return status, nil
	}
	targets, err := h.plan(home)
	if err != nil {
		return hostreqkit.FailureStatus(status, err), nil
	}
	pending := pendingTargets(targets)

	if opts.DryRun {
		status.ExecutionState = hostreqkit.ExecutionWouldApply
		for _, t := range pending {
			status.Notes = append(status.Notes, "dry-run: would rewrite "+t.path)
		}
		return status, nil
	}

	// No elevation anywhere in this path: these are the invoking user's own
	// dotfiles, and `vrooli setup` is the only place Vrooli may ask for
	// privilege at all.
	for _, t := range pending {
		if err := writeFileFn(t.path, t.rewritten); err != nil {
			status.ExecutionState = hostreqkit.ExecutionFailed
			status.Notes = append(status.Notes, fmt.Sprintf("rewrite %s failed: %v", t.path, err))
			return status, nil
		}
		status.Notes = append(status.Notes, fmt.Sprintf(
			"%s: removed %d unguarded PATH line(s), installed the managed block",
			t.path, t.findings.LegacyLines))
	}

	status.Applied = true
	status.ExecutionState = hostreqkit.ExecutionApplied
	status.Notes = append(status.Notes,
		"open a new shell (or `exec $SHELL -l`) for the corrected PATH to take effect")
	return status, nil
}

func (h handler) applyWindows(status hostreqkit.ItemStatus, opts hostreqkit.EnsureOptions) (hostreqkit.ItemStatus, error) {
	home, err := homeDirFn()
	if err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, "cannot resolve the invoking user's home directory: "+err.Error())
		return status, nil
	}
	userPath, err := windowsReadPathFn()
	if err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, "read Windows user PATH: "+err.Error())
		return status, nil
	}
	rewritten, findings := RewriteWindowsPath(userPath, home)
	canonical := windowsCanonicalBin(home)
	if !findings.Changed {
		status.Applied = true
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		return status, nil
	}
	if opts.DryRun {
		status.ExecutionState = hostreqkit.ExecutionWouldApply
		status.Notes = append(status.Notes, "dry-run: would update Windows user PATH to "+rewritten)
		return status, nil
	}
	if err := windowsWritePathFn(rewritten); err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, "write Windows user PATH: "+err.Error())
		return status, nil
	}
	// Update this process too so setup and its children resolve the CLI from
	// the canonical first entry without waiting for a new terminal.
	processPath := pathEnvFn()
	if processPath != "" {
		if normalized, _ := RewriteWindowsPath(processPath, home); normalized != processPath {
			if err := setProcessPathEnvFn("PATH", normalized); err != nil {
				status.Notes = append(status.Notes, "could not update this process PATH: "+err.Error())
			}
		}
	} else if err := setProcessPathEnvFn("PATH", rewritten); err != nil {
		status.Notes = append(status.Notes, "could not update this process PATH: "+err.Error())
	}
	status.Applied = true
	status.ExecutionState = hostreqkit.ExecutionApplied
	status.Notes = append(status.Notes, describeWindowsPending(canonical, findings))
	status.Notes = append(status.Notes, "Windows user PATH updated; open a new terminal to inherit the corrected environment")
	return status, nil
}

// writeFileAtomic replaces a file's contents without ever leaving a
// truncated startup file behind — a half-written ~/.profile would break
// every new login shell on the host.
func writeFileAtomic(path, content string) error {
	mode := os.FileMode(tuning.PermFile)
	if info, err := statFn(path); err == nil {
		mode = info.Mode().Perm()
	}
	return config.WriteOwnedFileAtomic(path, []byte(content), mode)
}
