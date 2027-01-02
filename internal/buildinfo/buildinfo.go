package buildinfo

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/clock"
	"github.com/vrooli/vrooli/internal/repocontractmeta"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
)

const (
	// SourceRootEnvVar points to the repository root used for stale checks.
	SourceRootEnvVar = "VROOLI_SOURCE_ROOT"
	// SourceRootFallbackEnvVar falls back to the active Vrooli root when set.
	SourceRootFallbackEnvVar = "VROOLI_ROOT"
	// FingerprintPathsEnvVar overrides which relative paths participate in the fingerprint.
	FingerprintPathsEnvVar = "VROOLI_FINGERPRINT_PATHS"
	// BuildTargetEnvVar overrides the go build target used by RebuildAndReexec.
	BuildTargetEnvVar = "VROOLI_BUILD_TARGET"
	// ArtifactModeEnvVar marks an installed target CLI whose source-reduced
	// release tree must not be treated as a development checkout.
	ArtifactModeEnvVar = "VROOLI_CLI_ARTIFACT_MODE"
	// RebuildLoopEnvVar records the fingerprint that triggered the last rebuild.
	RebuildLoopEnvVar = "VROOLI_REBUILD_FINGERPRINT"
	// FingerprintDebugEnvVar enables a per-file fingerprint dump to debugWriter
	// (default os.Stderr) for diagnosing stale-rebuild loops. When set to a
	// truthy value, every ComputeSourceFingerprintReport call emits one line per
	// matched file: "<rel> <size> <sha256-hex>", sorted by relative path.
	FingerprintDebugEnvVar = "VROOLI_FINGERPRINT_DEBUG"
	rebuildTempPrefix      = "vrooli-rebuild-"
	rebuildOrphanHorizon   = time.Hour
)

var (
	// Fingerprint is populated at build time via -ldflags.
	Fingerprint = scenarioruntime.HealthStatusUnknown
	// BuildContextFingerprint is populated for context-aware root CLI builds.
	// It remains empty in legacy and non-root executables.
	BuildContextFingerprint string
	// GitCommit is populated at build time via -ldflags.
	GitCommit = scenarioruntime.HealthStatusUnknown
	// BuildTime is populated at build time via -ldflags.
	BuildTime = scenarioruntime.HealthStatusUnknown
)

var (
	nowFunc          = clock.Real{}.Now
	executablePathFn = os.Executable
	homeDirFn        = config.HomeDir
	commandOutputFn  = func(dir, name string, args ...string) ([]byte, error) {
		return shell.Output(shell.Spec{
			Name: name,
			Args: args,
			Dir:  dir,
		})
	}
	goBuildFn = func(spec shell.Spec) error {
		return shell.Run(shell.Spec{
			Name:    spec.Name,
			Args:    spec.Args,
			Dir:     spec.Dir,
			Env:     spec.Env,
			Context: spec.Context,
			Stdout:  os.Stdout,
			Stderr:  os.Stderr,
			Stdin:   os.Stdin,
		})
	}
	execFn = platform.ReplaceProcess
	// openFileFn opens lock files; injectable for test fault injection.
	openFileFn = func(name string, flag int, perm os.FileMode) (*os.File, error) {
		return os.OpenFile(name, flag, perm)
	}
	// renameFn commits a prepared file through the canonical owned-write seam;
	// it remains injectable so tests can assert the atomic-install invariant.
	renameFn = replaceManagedFile
	// debugWriter is the destination for VROOLI_FINGERPRINT_DEBUG dumps. Tests
	// override it; production code leaves it pointing at os.Stderr.
	debugWriter io.Writer = os.Stderr
)

var skippedDirs = map[string]struct{}{
	".git":                            {},
	repocontractmeta.ProjectConfigDir: {},
	"build":                           {},
	"dist":                            {},
	"node_modules":                    {},
	"tmp":                             {},
}

// FingerprintOptions controls how source fingerprint requests validate their
// target set. The zero value keeps fingerprint checks permissive by default.
type FingerprintOptions struct {
	RequireExistingTargets bool
	RequireGoFiles         bool

	// OnlyFiles, when it holds anything, keeps the fingerprint to these
	// relative files.
	//
	// A computer that was given a source tree holds work of its own beside it:
	// a generated file its setup made, a stale artifact from an older version,
	// something somebody wrote there. The program it runs was not built from
	// that work, so judging the program against everything in the folder would
	// report a mismatch that is not one. The computer that sent the tree names
	// the files it sent and only those count. The list does not have to be the
	// fingerprint's input set exactly: files it names that the fingerprint
	// would not read change nothing, so a sender cannot widen the check by
	// listing more, and cannot hide a file it did send by listing less.
	OnlyFiles []string
}

// FingerprintReport describes the source set that participated in a fingerprint
// calculation. It is primarily intended for build tooling and diagnostics.
type FingerprintReport struct {
	Root                      string
	Targets                   []string
	MissingTargets            []string
	MatchedFiles              int
	Fingerprint               string
	RuntimeHomeSnapshotDigest string
	BuildFlagPolicyDigest     string
}

// ExecutableFingerprintReceipt is the canonical source identity used to stamp
// and verify one project executable. The digest intentionally retains the
// existing conservative source-fingerprint semantics; the named executable
// binds it to the same target policy at build and freshness call sites.
//
// Its fields are private so callers cannot accidentally pair a digest with a
// different executable policy. Sidecars continue to store the digest alone
// for compatibility with already published local artifacts.
type ExecutableFingerprintReceipt struct {
	executable  string
	fingerprint string
}

// NewExecutableFingerprintReceipt binds a previously computed digest to one
// canonical executable policy. Builders that compute a digest through a
// specialized but semantically equivalent path can use this constructor; most
// callers should use ComputeExecutableFingerprintReceipt.
func NewExecutableFingerprintReceipt(executableName, fingerprint string) (ExecutableFingerprintReceipt, error) {
	executableName = strings.TrimSuffix(filepath.Base(strings.TrimSpace(executableName)), ".exe")
	if len(FingerprintTargetsForExecutable(executableName)) == 0 {
		return ExecutableFingerprintReceipt{}, fmt.Errorf("no fingerprint targets are defined for executable %q", executableName)
	}
	fingerprint = strings.TrimSpace(fingerprint)
	if len(fingerprint) != sha256.Size*2 {
		return ExecutableFingerprintReceipt{}, errors.New("executable receipt fingerprint must be a SHA-256 hex digest")
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		return ExecutableFingerprintReceipt{}, fmt.Errorf("invalid executable receipt fingerprint: %w", err)
	}
	return ExecutableFingerprintReceipt{executable: executableName, fingerprint: strings.ToLower(fingerprint)}, nil
}

// ComputeExecutableFingerprintReceipt computes the canonical source identity
// for executableName. It is shared by artifact builders and freshness checks;
// it does not claim to be a target-specific compiler dependency closure.
func ComputeExecutableFingerprintReceipt(root, executableName string) (ExecutableFingerprintReceipt, error) {
	executableName = strings.TrimSuffix(filepath.Base(strings.TrimSpace(executableName)), ".exe")
	targets := FingerprintTargetsForExecutable(executableName)
	if len(targets) == 0 {
		return ExecutableFingerprintReceipt{}, fmt.Errorf("no fingerprint targets are defined for executable %q", executableName)
	}
	fingerprint, err := ComputeSourceFingerprintForPaths(root, targets...)
	if err != nil {
		return ExecutableFingerprintReceipt{}, err
	}
	return NewExecutableFingerprintReceipt(executableName, fingerprint)
}

// Executable returns the executable policy name bound to this receipt.
func (r ExecutableFingerprintReceipt) Executable() string { return r.executable }

// Fingerprint returns the legacy digest representation used in binaries and
// sidecars.
func (r ExecutableFingerprintReceipt) Fingerprint() string { return r.fingerprint }

// Valid reports whether the receipt was produced for a known executable and
// contains a source digest.
func (r ExecutableFingerprintReceipt) Valid() bool {
	if r.executable == "" || len(FingerprintTargetsForExecutable(r.executable)) == 0 || len(r.fingerprint) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(r.fingerprint)
	return err == nil
}

// MatchesExecutable reports whether the receipt belongs to executableName.
func (r ExecutableFingerprintReceipt) MatchesExecutable(executableName string) bool {
	executableName = strings.TrimSuffix(filepath.Base(strings.TrimSpace(executableName)), ".exe")
	return r.Valid() && r.executable == executableName
}

// StaleCheck describes the outcome of comparing the embedded build fingerprint
// to the current source tree.
type StaleCheck struct {
	Root                string
	Targets             []string
	CurrentFingerprint  string
	EmbeddedFingerprint string
	Stale               bool
}

// MissingTargetsError reports targets that were requested but do not exist
// beneath the repository root.
type MissingTargetsError struct {
	Targets []string
}

func (e MissingTargetsError) Error() string {
	return fmt.Sprintf("missing fingerprint targets: %s", strings.Join(e.Targets, ", "))
}

// NoGoFilesMatchedError reports that the requested targets exist but do not
// include any Go files in the fingerprint set.
type NoGoFilesMatchedError struct {
	Root    string
	Targets []string
}

func (e NoGoFilesMatchedError) Error() string {
	return fmt.Sprintf("no Go files matched beneath root %q for targets %s", e.Root, strings.Join(e.Targets, ", "))
}

type TargetPathErrorReason string

const (
	TargetPathMustBeRelative TargetPathErrorReason = "must_be_relative"
	TargetPathEscapesRoot    TargetPathErrorReason = "escapes_root"
)

// TargetPathError reports invalid target path requests before the filesystem is
// accessed.
type TargetPathError struct {
	Target string
	Root   string
	Reason TargetPathErrorReason
}

func (e TargetPathError) Error() string {
	switch e.Reason {
	case TargetPathMustBeRelative:
		return fmt.Sprintf("target %q must be relative to the repository root", e.Target)
	case TargetPathEscapesRoot:
		return fmt.Sprintf("target %q escapes repository root %s", e.Target, e.Root)
	default:
		return fmt.Sprintf("target %q is invalid", e.Target)
	}
}

// CompilerInputPaths returns the sorted paths, relative to rootDir, of every
// file that participates in a fingerprint for the given targets: non-test Go
// sources, the embed targets those sources name, module files, and the repo
// contract that carries the runtime-home and build-flag authority.
//
// This is the build snapshot's file set. Because a snapshot is captured from
// exactly these paths, the snapshot and the live tree fingerprint identically
// by construction, and a snapshot can never silently omit a compiler input.
func CompilerInputPaths(rootDir string, relPaths ...string) ([]string, error) {
	rootDir = strings.TrimSpace(rootDir)
	if rootDir == "" {
		return nil, errors.New("root directory is required")
	}
	absoluteRoot, err := filepath.Abs(filepath.Clean(rootDir))
	if err != nil {
		return nil, fmt.Errorf("resolve root directory: %w", err)
	}
	targets := normalizeTargets(relPaths)
	if len(targets) == 0 {
		targets = []string{"."}
	}
	pathSet := make(map[string]struct{})
	for _, target := range targets {
		base, err := resolveTargetPath(absoluteRoot, target)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(base)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("resolve target %s: %w", target, err)
		}
		if info.IsDir() {
			names, err := collectFingerprintPaths(absoluteRoot, base)
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				pathSet[name] = struct{}{}
			}
			continue
		}
		if fingerprintSourceFile(info.Name()) {
			relative, err := filepath.Rel(absoluteRoot, base)
			if err != nil {
				return nil, err
			}
			pathSet[filepath.ToSlash(relative)] = struct{}{}
		}
	}
	var sourceNames []string
	for name := range pathSet {
		if strings.HasSuffix(name, ".go") {
			sourceNames = append(sourceNames, name)
		}
	}
	sort.Strings(sourceNames)
	for _, name := range sourceNames {
		source := filepath.Join(absoluteRoot, filepath.FromSlash(name))
		patterns, err := sourceEmbedPatterns(source)
		if err != nil {
			return nil, err
		}
		for _, pattern := range patterns {
			files, err := embeddedFiles(filepath.Dir(source), pattern)
			if err != nil && !errors.Is(err, errUnmatchedEmbed) {
				return nil, fmt.Errorf("resolve embedded input in %s: %w", name, err)
			}
			for _, file := range files {
				relative, err := filepath.Rel(absoluteRoot, file)
				if err != nil {
					return nil, err
				}
				pathSet[filepath.ToSlash(relative)] = struct{}{}
			}
		}
	}
	paths := make([]string, 0, len(pathSet)+1)
	for name := range pathSet {
		paths = append(paths, name)
	}
	contractPath := repocontractmeta.ContractPath(absoluteRoot)
	if _, err := os.Lstat(contractPath); err == nil {
		relative, relErr := filepath.Rel(absoluteRoot, contractPath)
		if relErr != nil {
			return nil, fmt.Errorf("locate repo contract: %w", relErr)
		}
		paths = append(paths, filepath.ToSlash(relative))
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect repo contract: %w", err)
	}
	sort.Strings(paths)
	return slices.Compact(paths), nil
}

// CurrentFingerprint computes the fingerprint for the current binary's source set.
func CurrentFingerprint() (string, error) {
	report, err := CurrentFingerprintReport()
	if err != nil {
		return "", err
	}
	return report.Fingerprint, nil
}

// CurrentFingerprintReport computes the current binary's source fingerprint and
// returns metadata about the source set used for the calculation.
func CurrentFingerprintReport() (FingerprintReport, error) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(ArtifactModeEnvVar)), "1") || strings.EqualFold(strings.TrimSpace(os.Getenv(ArtifactModeEnvVar)), "true") {
		return FingerprintReport{Fingerprint: strings.TrimSpace(Fingerprint)}, nil
	}
	root, err := ResolveSourceRoot()
	if err != nil {
		return FingerprintReport{}, err
	}

	targets, err := fingerprintTargets()
	if err != nil {
		return FingerprintReport{}, err
	}
	return ComputeSourceFingerprintReport(root, FingerprintOptions{
		RequireExistingTargets: true,
		RequireGoFiles:         true,
	}, targets...)
}

// ManagedWatchdogVersion identifies the source fingerprint used by watchdog admission.
func ManagedWatchdogVersion(fingerprint string) string { return "managed:" + fingerprint }

// FingerprintTargetsForExecutable returns the canonical source targets used to
// decide whether a project-level binary is fresh. Build and distribution tools
// must use this function rather than maintaining a second target list, otherwise
// a transferred sidecar can never be authoritative on the destination host.
func FingerprintTargetsForExecutable(executableName string) []string {
	executableName = strings.TrimSuffix(filepath.Base(strings.TrimSpace(executableName)), ".exe")
	switch executableName {
	case "vrooli-agent-launcher":
		return []string{"cmd/vrooli-agent-launcher", "packages/cli-core", "packages/opencode-version"}
	case "vrooli-api":
		return []string{"cmd/vrooli-api", "internal", "install", "packages", "go.mod", "go.sum"}
	case "vrooli":
		return []string{"cmd/vrooli", "cli", "internal", "install", "packages", "go.mod", "go.sum"}
	case "vrooli-watchdog":
		return []string{"cmd/vrooli-watchdog", "internal", "install", "packages", "go.mod", "go.sum"}
	case "vrooli-atomic-install":
		return []string{"cmd/vrooli-atomic-install", "internal", "packages", "go.mod", "go.sum"}
	case "vrooli-gocacheprog":
		// The helper links the build-cache protocol, the compiled store
		// descriptors it publishes, both storage policy packages, and the
		// standard library. Keep these roots in sync with the resolved closure
		// coverage test below.
		return []string{"cmd/vrooli-gocacheprog", "internal/gocache", "internal/stateformat", "packages/api-core/storage", "packages/repo-contract-go", "go.mod", "go.sum"}
	default:
		return nil
	}
}

func fingerprintTargets() ([]string, error) {
	if value := strings.TrimSpace(os.Getenv(FingerprintPathsEnvVar)); value != "" {
		parts := strings.Split(value, ",")
		targets := normalizeTargets(parts)
		if len(targets) == 0 {
			return nil, errors.New("no fingerprint paths configured")
		}
		return targets, nil
	}

	executable, err := executablePathFn()
	if err != nil {
		return nil, fmt.Errorf("resolve executable: %w", err)
	}

	return FingerprintTargetsForExecutable(executable), nil
}

func buildTargetForExecutable(executable string) (string, error) {
	if override := strings.TrimSpace(os.Getenv(BuildTargetEnvVar)); override != "" {
		return override, nil
	}

	executable = strings.TrimSpace(executable)
	if executable == "" {
		return "", errors.New("unable to infer build target from executable path")
	}

	name := filepath.Base(executable)
	if name == "" || name == "." {
		return "", errors.New("unable to infer build target from executable path")
	}

	return "./cmd/" + name, nil
}
