// Package profile owns the pinned Lean and Mathlib proof environment.
package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/cliresolve"
	envkit "github.com/vrooli/envkit-go"
	"github.com/vrooli/vrooli/internal/artifactlock"
)

const (
	DefaultVersion    = "v4.33.1"
	ComparatorVersion = "v4.36.0"
	mathlibURL        = "https://github.com/leanprover-community/mathlib4.git"
	cacheVar          = "VROOLI_MATHLIB_CACHE_DIR"
	smokeModule       = "VrooliMathlibSmoke"
)

const smokeProof = `import Mathlib.Data.Nat.Prime.Defs

theorem vrooliMathlibSmoke : Nat.Prime 2 := Nat.prime_two
`

var errToolchainMissing = errors.New("Elan toolchain is missing")

type pin struct {
	version string
	commit  string
}

func selectProfile(version string) (pin, error) {
	switch version {
	case "", DefaultVersion:
		return pin{version: DefaultVersion, commit: "0df444a360eaa60ab8c11dca51a86af692955474"}, nil
	case ComparatorVersion:
		return pin{version: ComparatorVersion, commit: "fc4f59e577feb1a4956671bc04ac18aaaf8cd842"}, nil
	default:
		return pin{}, fmt.Errorf("unknown Mathlib profile %q (choose %s or %s)", version, DefaultVersion, ComparatorVersion)
	}
}

func (p pin) toolchain() string {
	return "leanprover/lean4:" + p.version
}

func (p pin) installCommand() string {
	if p.version == DefaultVersion {
		return "vrooli resource install mathlib"
	}
	return "resource-mathlib profile install --profile " + p.version
}

// Report is the environment a proof runner needs to elaborate and replay proofs.
type Report struct {
	Ready         bool     `json:"ready"`
	Profile       string   `json:"profile"`
	LeanToolchain string   `json:"lean_toolchain"`
	MathlibCommit string   `json:"mathlib_commit"`
	Workspace     string   `json:"workspace"`
	Lean          string   `json:"lean"`
	LeanChecker   string   `json:"leanchecker"`
	Lake          string   `json:"lake"`
	LeanPath      []string `json:"lean_path"`
	Reason        string   `json:"reason,omitempty"`
}

type Service struct {
	cache string
	home  string
	pin   pin
}

func New(version string) (Service, error) {
	selected, err := selectProfile(version)
	if err != nil {
		return Service{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Service{}, fmt.Errorf("resolve home directory: %w", err)
	}
	cache := os.Getenv(cacheVar)
	if cache == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return Service{}, fmt.Errorf("resolve cache directory: %w", err)
		}
		cache = filepath.Join(base, "vrooli", "resources", "mathlib")
	}
	if !filepath.IsAbs(cache) {
		return Service{}, fmt.Errorf("%s must name an absolute path", cacheVar)
	}
	return Service{cache: filepath.Clean(cache), home: home, pin: selected}, nil
}

// Inspect resolves the pinned checkout, tools, and import paths without elaborating a proof.
func (s Service) Inspect(ctx context.Context) Report {
	return s.inspect(ctx, s.resolve)
}

// Health also elaborates and replays a small Mathlib theorem.
func (s Service) Health(ctx context.Context) Report {
	return s.inspect(ctx, s.probe)
}

func (s Service) inspect(ctx context.Context, check func(context.Context, *Report) (string, error)) Report {
	report := s.report(filepath.Join(s.cache, s.pin.version))
	_, err := check(ctx, &report)
	report.Ready = err == nil
	if err != nil {
		report.Reason = err.Error()
	}
	return report
}

// Install converges the pinned toolchain and cache. Only a checked workspace is
// published on a new install, and an existing checkout must match the pin.
func (s Service) Install(ctx context.Context, output io.Writer, installElan func() error) (Report, error) {
	version := s.pin.version
	target := filepath.Join(s.cache, version)
	report := s.report(target)
	unlock, err := artifactlock.AcquireContext(ctx, "mathlib-"+version)
	if err != nil {
		return report, err
	}
	defer unlock()

	lake, err := s.probe(ctx, &report)
	if err == nil {
		report.Ready = true
		return report, nil
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}

	staged := false
	if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(s.cache, 0o755); err != nil {
			return report, fmt.Errorf("create Mathlib cache directory: %w", err)
		}
		dir, err := os.MkdirTemp(s.cache, ".mathlib-"+version+"-")
		if err != nil {
			return report, fmt.Errorf("stage Mathlib checkout: %w", err)
		}
		defer os.RemoveAll(dir)
		report.Workspace, staged = filepath.Join(dir, "workspace"), true
		if err := s.run(ctx, dir, output, nil, "git", "-c", "advice.detachedHead=false", "clone", "--depth=1", "--branch", version, "--", mathlibURL, report.Workspace); err != nil {
			return report, err
		}
	}
	if err := s.checkWorkspace(ctx, report.Workspace); err != nil {
		return report, err
	}

	if lake == "" {
		elan, err := s.elan()
		if err != nil {
			if err := installElan(); err != nil {
				return report, fmt.Errorf("install Elan host tool: %w", err)
			}
			elan, err = s.elan()
			if err != nil {
				return report, err
			}
		}
		lake, err = s.resolveTools(ctx, &report)
		if errors.Is(err, errToolchainMissing) {
			if err := s.run(ctx, s.home, output, nil, elan, "toolchain", "install", s.pin.toolchain()); err != nil {
				return report, err
			}
			lake, err = s.resolveTools(ctx, &report)
		}
		if err != nil {
			return report, err
		}
		if !staged {
			if _, err := s.probe(ctx, &report); err == nil {
				report.Ready = true
				return report, nil
			}
		}
	}

	if err := s.checkDependencies(ctx, report.Workspace, true); err != nil {
		return report, err
	}
	cacheVerb := "get"
	if !staged {
		cacheVerb = "get!"
	}
	// Mathlib's cache invokes `lean --print-prefix` by name to locate leantar.
	// Give that child the same toolchain Lake and the proof probe use.
	path := filepath.Dir(report.Lean) + string(os.PathListSeparator) + os.Getenv("PATH")
	if err := s.fetchCache(ctx, report.Workspace, output, path, lake, cacheVerb); err != nil {
		return report, err
	}
	if _, err := s.probe(ctx, &report); err != nil {
		return report, err
	}
	if staged {
		previous := report.Workspace
		if err := os.Rename(previous, target); err != nil {
			return report, fmt.Errorf("publish verified Mathlib workspace: %w", err)
		}
		report.Workspace = target
		for i, entry := range report.LeanPath {
			rel, err := filepath.Rel(previous, entry)
			if err != nil {
				return report, fmt.Errorf("relocate Mathlib search path: %w", err)
			}
			report.LeanPath[i] = filepath.Join(target, rel)
		}
	}
	report.Ready = true
	return report, nil
}

func (s Service) downloadDir() string {
	downloads := "downloads"
	if s.pin.version != DefaultVersion {
		downloads += "-" + s.pin.version
	}
	return filepath.Join(s.cache, downloads)
}

// Lake unpacks .ltar archives into the workspace. Keep legacy caches usable
// offline, but scope new downloads to this invocation, including failed runs.
func (s Service) fetchCache(ctx context.Context, workspace string, output io.Writer, path, lake, verb string) error {
	dir := s.downloadDir()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect Mathlib downloads: %w", err)
	}
	if len(entries) == 0 {
		dir, err = os.MkdirTemp(s.cache, ".downloads-"+s.pin.version+"-")
		if err != nil {
			return fmt.Errorf("stage Mathlib downloads: %w", err)
		}
		defer os.RemoveAll(dir)
	}
	return s.run(ctx, workspace, output, []string{"PATH=" + path, "MATHLIB_CACHE_DIR=" + dir}, lake, "exe", "cache", verb)
}

func (s Service) report(workspace string) Report {
	return Report{Profile: s.pin.version, LeanToolchain: s.pin.toolchain(), MathlibCommit: s.pin.commit, Workspace: workspace, LeanPath: []string{}}
}

func (s Service) probe(ctx context.Context, report *Report) (string, error) {
	lake, err := s.resolve(ctx, report)
	if err != nil {
		return lake, err
	}
	return lake, s.verifyProof(ctx, *report)
}

func (s Service) resolve(ctx context.Context, report *Report) (string, error) {
	if err := s.checkWorkspace(ctx, report.Workspace); err != nil {
		return "", err
	}
	lake, err := s.resolveTools(ctx, report)
	if err != nil {
		return "", err
	}

	// Lake may fetch missing dependencies when loading the workspace. Only ask
	// it for the search path after checking that the locked dependencies exist.
	if err := s.checkDependencies(ctx, report.Workspace, false); err != nil {
		return lake, err
	}
	umbrella := filepath.Join(report.Workspace, ".lake", "build", "lib", "lean", "Mathlib.olean")
	if info, err := os.Stat(umbrella); err != nil || !info.Mode().IsRegular() {
		return lake, fmt.Errorf("Mathlib cache is incomplete at %s; run %s", report.Workspace, s.pin.installCommand())
	}
	// Keep Lake's installed-package lookup independent of URL rewrites. Newer
	// Lake versions otherwise try to reset the origin on every inspection.
	lakeEnv, err := s.output(ctx, report.Workspace, inspectionGitEnv(), lake, "env")
	if err != nil {
		return lake, err
	}
	paths, err := workspaceLeanPath(report.Workspace, report.Lean, lakeEnv)
	if err != nil {
		return lake, err
	}
	report.LeanPath = paths
	return lake, nil
}

func inspectionGitEnv() []string {
	return []string{
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_COUNT=0", "GIT_CONFIG_PARAMETERS=", "GIT_OPTIONAL_LOCKS=0",
		"LAKE_PKG_URL_MAP={}",
	}
}

func (s Service) checkWorkspace(ctx context.Context, dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("Mathlib workspace is missing at %s; run %s", dir, s.pin.installCommand())
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("Mathlib workspace must be a directory: %s", dir)
	}
	if err := s.checkCheckout(ctx, dir, s.pin.commit); err != nil {
		return err
	}
	toolchain, err := os.ReadFile(filepath.Join(dir, "lean-toolchain"))
	if err != nil {
		return fmt.Errorf("read Mathlib lean-toolchain: %w", err)
	}
	if strings.TrimSpace(string(toolchain)) != s.pin.toolchain() {
		return fmt.Errorf("Mathlib workspace does not declare %s", s.pin.toolchain())
	}
	return nil
}

func (s Service) checkCheckout(ctx context.Context, dir, pin string) error {
	// Require a checkout rooted here. An absent .git can otherwise resolve
	// to a repository above the cache directory.
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return fmt.Errorf("locate pinned Git checkout at %s: %w", dir, err)
	}
	env := inspectionGitEnv()
	head, err := s.output(ctx, dir, env, "git", "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if strings.TrimSpace(head) != pin {
		return fmt.Errorf("checkout at %s must be pinned to %s (found %s)", dir, pin, strings.TrimSpace(head))
	}
	status, err := s.output(ctx, dir, env, "git", "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) != "" {
		return fmt.Errorf("checkout at %s has modified tracked files", dir)
	}
	return nil
}

func (s Service) checkDependencies(ctx context.Context, workspace string, allowMissing bool) error {
	raw, err := os.ReadFile(filepath.Join(workspace, "lake-manifest.json"))
	if err != nil {
		return fmt.Errorf("read Mathlib Lake manifest: %w", err)
	}
	var lock struct {
		PackagesDir string `json:"packagesDir"`
		Packages    []struct {
			Name string `json:"name"`
			Rev  string `json:"rev"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(raw, &lock); err != nil {
		return fmt.Errorf("decode Mathlib Lake manifest: %w", err)
	}
	for _, dep := range lock.Packages {
		dir := filepath.Join(workspace, lock.PackagesDir, dep.Name)
		if allowMissing {
			if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
				continue
			}
		}
		if err := s.checkCheckout(ctx, dir, dep.Rev); err != nil {
			return fmt.Errorf("Mathlib dependency %s: %w", dep.Name, err)
		}
	}
	return nil
}

func (s Service) elan() (string, error) {
	if path, err := cliresolve.Executable(s.home, "elan"); err == nil {
		return path, nil
	}
	elanHome := os.Getenv("ELAN_HOME")
	if elanHome == "" {
		elanHome = filepath.Join(s.home, ".elan")
	}
	if path, err := exec.LookPath(filepath.Join(elanHome, "bin", "elan")); err == nil {
		return path, nil
	}
	path, err := exec.LookPath("elan")
	if err != nil {
		return "", fmt.Errorf("Elan is unavailable; run vrooli host install elan")
	}
	return filepath.Abs(path)
}

func (s Service) resolveTools(ctx context.Context, report *Report) (string, error) {
	toolchain := s.pin.toolchain()
	elan, err := s.elan()
	if err != nil {
		return "", err
	}
	list, err := s.output(ctx, s.home, nil, elan, "toolchain", "list")
	if err != nil {
		return "", err
	}
	found := false
	for _, line := range strings.Split(list, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == toolchain {
			found = true
			break
		}
	}
	if !found {
		return "", fmt.Errorf("%w: %s; run %s", errToolchainMissing, toolchain, s.pin.installCommand())
	}
	env := []string{"ELAN_TOOLCHAIN=" + toolchain}
	tools := make([]string, 0, 3)
	for _, name := range []string{"lean", "leanchecker", "lake"} {
		output, err := s.output(ctx, s.home, env, elan, "which", name)
		if err != nil {
			return "", err
		}
		resolved := strings.TrimSpace(output)
		if !filepath.IsAbs(resolved) {
			return "", fmt.Errorf("Elan reported a non-absolute path for %s: %q", name, resolved)
		}
		path, err := exec.LookPath(resolved)
		if err != nil {
			return "", fmt.Errorf("locate pinned %s executable: %w", name, err)
		}
		tools = append(tools, path)
	}
	report.Lean, report.LeanChecker, report.Lake = tools[0], tools[1], tools[2]
	lake := report.Lake
	if filepath.Dir(report.Lean) != filepath.Dir(report.LeanChecker) || filepath.Dir(report.Lean) != filepath.Dir(lake) {
		return "", fmt.Errorf("Elan reported executables from different toolchains")
	}
	actual, err := s.output(ctx, s.home, nil, report.Lean, "--version")
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(actual, "Lean (version "+strings.TrimPrefix(s.pin.version, "v")+",") {
		return "", fmt.Errorf("expected %s; found %s", toolchain, strings.TrimSpace(actual))
	}
	return lake, nil
}

func workspaceLeanPath(workspace, lean, environment string) ([]string, error) {
	resolvedWorkspace, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return nil, err
	}
	sysrootLibrary := filepath.Join(filepath.Dir(filepath.Dir(lean)), "lib", "lean")
	var paths []string
	for _, line := range strings.Split(environment, "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "LEAN_PATH=")
		if !ok {
			continue
		}
		for _, entry := range filepath.SplitList(value) {
			if filepath.Clean(entry) == sysrootLibrary {
				continue
			}
			if !filepath.IsAbs(entry) {
				return nil, fmt.Errorf("Lake reported a non-absolute Lean library path: %q", entry)
			}
			resolved, err := filepath.EvalSymlinks(entry)
			// Lake advertises default build directories for every package,
			// including packages without any cached importable modules.
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("resolve Lake Lean library path: %w", err)
			}
			rel, err := filepath.Rel(resolvedWorkspace, resolved)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return nil, fmt.Errorf("Lake Lean library path is outside the Mathlib workspace: %s", entry)
			}
			paths = append(paths, filepath.Join(workspace, rel))
		}
		break
	}
	rootLibrary := filepath.Join(workspace, ".lake", "build", "lib", "lean")
	if !slices.Contains(paths, rootLibrary) {
		return nil, fmt.Errorf("Lake did not include the Mathlib workspace library: %s", rootLibrary)
	}
	return paths, nil
}

func (s Service) verifyProof(ctx context.Context, report Report) error {
	scratch, err := os.MkdirTemp("", "vrooli-mathlib-smoke-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	if err := os.WriteFile(filepath.Join(scratch, smokeModule+".lean"), []byte(smokeProof), 0o600); err != nil {
		return err
	}
	libPaths := append([]string{scratch}, report.LeanPath...)
	env := []string{
		"LEAN_PATH=" + strings.Join(libPaths, string(os.PathListSeparator)),
		"LEAN_SYSROOT=" + filepath.Dir(filepath.Dir(report.Lean)),
	}
	if _, err := s.output(ctx, scratch, env, report.Lean, "-DwarningAsError=true", "-o", smokeModule+".olean", smokeModule+".lean"); err != nil {
		return fmt.Errorf("elaborate Mathlib smoke proof: %w", err)
	}
	if _, err := s.output(ctx, scratch, env, report.LeanChecker, smokeModule); err != nil {
		return fmt.Errorf("replay Mathlib smoke proof: %w", err)
	}
	return nil
}

func (s Service) run(ctx context.Context, dir string, writer io.Writer, overlay []string, program string, args ...string) error {
	cmd := s.command(ctx, dir, overlay, program, args)
	cmd.Stdout, cmd.Stderr = writer, writer
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", filepath.Base(program), strings.Join(args, " "), err)
	}
	return nil
}

func (s Service) output(ctx context.Context, dir string, overlay []string, program string, args ...string) (string, error) {
	cmd := s.command(ctx, dir, overlay, program, args)
	output, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s %s: %w", filepath.Base(program), strings.Join(args, " "), ctx.Err())
		}
		detail := strings.TrimSpace(string(output))
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			detail = strings.TrimSpace(detail + "\n" + string(exitErr.Stderr))
		}
		if detail != "" {
			return "", fmt.Errorf("%s %s: %w: %s", filepath.Base(program), strings.Join(args, " "), err, detail)
		}
		return "", fmt.Errorf("%s %s: %w", filepath.Base(program), strings.Join(args, " "), err)
	}
	return string(output), nil
}

func (s Service) command(ctx context.Context, dir string, overlay []string, program string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	var inherited []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "ELAN_TOOLCHAIN", "LEAN_PATH", "LEAN_SRC_PATH", "LEAN_SYSROOT", "LAKE", "LAKE_HOME",
			"MATHLIB_CACHE_GET_URL", "MATHLIB_CACHE_PUT_URL", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE":
			continue
		}
		inherited = append(inherited, entry)
	}
	env := append([]string{"GIT_TERMINAL_PROMPT=0", "MATHLIB_CACHE_DIR=" + s.downloadDir()}, overlay...)
	cmd.Env = envkit.WithOverlay(inherited, envkit.Resource, env)
	return cmd
}
