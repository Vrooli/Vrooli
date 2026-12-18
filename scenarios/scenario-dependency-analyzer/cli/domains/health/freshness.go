package health

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/envkit-go"
	"golang.org/x/mod/modfile"
	"scenario-dependency-analyzer/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
)

type freshnessReport struct {
	Clean       bool                       `json:"clean"`
	Root        string                     `json:"root"`
	Mode        string                     `json:"mode"`
	Touched     []string                   `json:"touched,omitempty"`
	Surfaces    []freshnessSurfaceReport   `json:"surfaces"`
	Exclusions  []freshnessExclusionReport `json:"exclusions,omitempty"`
	Summary     freshnessSummary           `json:"summary"`
	NextActions []freshnessAction          `json:"next_actions,omitempty"`
	ElapsedMs   int64                      `json:"elapsed_ms"`
}

type freshnessSummary struct {
	Checked       int `json:"checked"`
	Clean         int `json:"clean"`
	Stale         int `json:"stale"`
	Errors        int `json:"errors"`
	NeedsDownload int `json:"needs_download"`
	Skipped       int `json:"skipped"`
}

type freshnessSurfaceReport struct {
	Scenario        string   `json:"scenario"`
	Surface         string   `json:"surface"`
	GoModPath       string   `json:"go_mod_path"`
	Status          string   `json:"status"`
	DiffPaths       []string `json:"diff_paths,omitempty"`
	ImpactedBy      []string `json:"impacted_by,omitempty"`
	ImpactedByCount int      `json:"impacted_by_count,omitempty"`
	Error           string   `json:"error,omitempty"`
	CacheHit        bool     `json:"cache_hit,omitempty"`
}

type freshnessAction struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Command    string `json:"command"`
	Fixability string `json:"fixability,omitempty"`
}

type freshnessExclusionReport struct {
	GoModPath string `json:"go_mod_path"`
	Reason    string `json:"reason"`
}

type goSurface struct {
	scenario                   string
	surface                    string
	goMod                      string
	module                     string
	ambiguous                  bool
	requires                   map[string]struct{}
	replaces                   map[string]string
	moduleFingerprint          string
	moduleFingerprintReady     bool
	dependencyFingerprint      string
	dependencyFingerprintReady bool
	cacheKey                   string
	cacheKeyReady              bool
}

type goModule struct {
	ambiguous bool
	dir       string
	module    string
	requires  map[string]struct{}
	replaces  map[string]string
}

type moduleExclusion struct {
	Path   string
	Reason string
}

var freshnessExclusions = []moduleExclusion{
	{Path: "scenarios/browser-automation-studio/bas/seeds/go.mod", Reason: "synthetic BAS seed fixture"},
	{Path: "scenarios/go-code-graph/bas/fixtures/go-cycles/go.mod", Reason: "synthetic BAS fixture"},
	{Path: "scenarios/go-code-graph/bas/fixtures/go-usage-facts/go.mod", Reason: "synthetic BAS fixture"},
	{Path: "scenarios/go-code-graph/bas/fixtures/go-tests/go.mod", Reason: "synthetic BAS fixture"},
	{Path: "scenarios/go-code-graph/bas/fixtures/go-mislocated/go.mod", Reason: "synthetic BAS fixture"},
}

func runFreshness(args []string) error {
	fs := support.NewFlagSet("freshness")
	var repoRoot string
	var concurrency int
	var touched, all, build, jsonOutput bool
	var timings bool
	var module string
	var timeout time.Duration
	var noCache bool
	fs.StringVar(&repoRoot, "repo-root", "", "Repository root (defaults to current workspace)")
	fs.IntVar(&concurrency, "concurrency", 8, "Maximum package surfaces to check concurrently")
	fs.BoolVar(&touched, "touched", false, "Only check surfaces impacted by changed in-repo modules")
	fs.BoolVar(&all, "all", false, "Check every discovered Go scenario surface")
	fs.BoolVar(&build, "build", false, "Run go build ./... after tidy checks")
	fs.StringVar(&module, "module", "", "Only check one Go module by repository-relative path or module path")
	fs.BoolVar(&jsonOutput, "json", false, "Output raw JSON")
	fs.BoolVar(&timings, "timings", false, "Write phase and per-surface timings to stderr")
	fs.DurationVar(&timeout, "timeout", 5*time.Minute, "Overall freshness deadline")
	fs.BoolVar(&noCache, "no-cache", false, "Do not read or write the freshness result cache")
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	moduleSpecified := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "module" {
			moduleSpecified = true
		}
	})
	if moduleSpecified && strings.TrimSpace(module) == "" {
		return fmt.Errorf("--module requires a nonempty module path")
	}
	if len(fs.Args()) != 0 || (touched && all) || (moduleSpecified && (touched || all)) {
		return fmt.Errorf("usage: %s freshness [--touched|--all|--module <path>] [--build] [--concurrency <n>] [--repo-root <path>] [--json] [--timings]", support.AppName)
	}
	if !touched && !all && module == "" {
		touched = true
	}
	root, err := resolveRepoRoot(repoRoot)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	report, err := checkFreshness(ctx, root, freshnessRequest{touched: touched, all: all, module: module, build: build, noCache: noCache, concurrency: concurrency, timings: timings})
	if err != nil {
		return err
	}
	if jsonOutput {
		return support.PrintReportJSON(report)
	}
	return printFreshnessReport(report)
}

type freshnessRequest struct {
	touched     bool
	all         bool
	module      string
	build       bool
	noCache     bool
	concurrency int
	timings     bool
}

var freshnessTraceMu sync.Mutex

func freshnessTrace(req freshnessRequest, phase string, elapsed time.Duration, detail string) {
	if !req.timings {
		return
	}
	freshnessTraceMu.Lock()
	defer freshnessTraceMu.Unlock()
	fmt.Fprintf(os.Stderr, "sda-freshness phase=%s elapsed_ms=%d %s\n", phase, elapsed.Milliseconds(), detail)
}

func checkFreshness(ctx context.Context, root string, req freshnessRequest) (freshnessReport, error) {
	start := time.Now()
	cacheEnabled := !req.noCache && !req.build
	var workspaceStatus *freshnessWorkspaceStatus
	if (req.touched && req.module == "") || cacheEnabled {
		phaseStart := time.Now()
		status, err := readFreshnessWorkspaceStatus(root)
		if err != nil {
			if req.touched && req.module == "" {
				return freshnessReport{}, err
			}
		} else {
			workspaceStatus = &status
			freshnessTrace(req, "changed_paths", time.Since(phaseStart), fmt.Sprintf("paths=%d untracked_go=%d", len(status.paths), len(status.untrackedGo)))
		}
	}
	phaseStart := time.Now()
	modules, err := discoverGoModulesWithStatus(root, workspaceStatus)
	if err != nil {
		return freshnessReport{}, err
	}
	freshnessTrace(req, "module_inventory", time.Since(phaseStart), fmt.Sprintf("modules=%d", len(modules)))
	phaseStart = time.Now()
	// An existing repository path explicitly names the owner even when a
	// retained fixture declares the same module ID. ID-only ambiguity refuses.
	if req.module != "" {
		candidate := filepath.Join(root, filepath.FromSlash(strings.TrimSpace(req.module)))
		if filepath.Base(candidate) != "go.mod" {
			candidate = filepath.Join(candidate, "go.mod")
		}
		if resolved, resolveErr := filepath.EvalSymlinks(candidate); resolveErr == nil {
			canonicalRoot, err := filepath.EvalSymlinks(root)
			if err != nil {
				return freshnessReport{}, err
			}
			rel, err := filepath.Rel(canonicalRoot, resolved)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return freshnessReport{}, fmt.Errorf("module path escapes repository root")
			}
			view, err := parseGoModFile(resolved)
			if err != nil {
				return freshnessReport{}, err
			}
			if !excludedGoMod(candidate, root) {
				modules[view.module] = goModule{dir: filepath.Dir(candidate), module: view.module, requires: view.requires, replaces: view.replaces}
			}
		}
	}

	surfaces, err := discoverGoSurfacesFromModules(root, modules)
	if err != nil {
		return freshnessReport{}, err
	}
	freshnessTrace(req, "surface_discovery", time.Since(phaseStart), fmt.Sprintf("surfaces=%d", len(surfaces)))
	touchedPaths := []string(nil)
	impacted := map[string][]string{}
	if req.module != "" {
		surfaces = filterGoSurfacesByModule(root, surfaces, req.module)
		if len(surfaces) == 0 {
			return freshnessReport{}, fmt.Errorf("no Go module matches selector %q", req.module)
		}
		for _, surface := range surfaces {
			if surface.ambiguous {
				return freshnessReport{}, fmt.Errorf("Go module %q is declared from multiple source directories; select one with --module <repository-relative go.mod path>", surface.module)
			}
		}
	} else if req.touched {
		touchedPaths = workspaceStatus.paths
		phaseStart = time.Now()
		impacted = impactedSurfaces(root, surfaces, modules, touchedPaths)
		touchedPaths = reportTouchedPaths(impacted)
		surfaces = filterImpactedSurfaces(surfaces, impacted)
		freshnessTrace(req, "impact_analysis", time.Since(phaseStart), fmt.Sprintf("impacted_surfaces=%d", len(surfaces)))
	}
	if cacheEnabled {
		phaseStart = time.Now()
		attachFreshnessCacheFingerprints(root, surfaces, modules, workspaceStatus)
		for idx := range surfaces {
			surfaces[idx].cacheKey, surfaces[idx].cacheKeyReady = freshnessCacheKey(surfaces[idx])
		}
		freshnessTrace(req, "cache_fingerprint_before", time.Since(phaseStart), fmt.Sprintf("surfaces=%d", len(surfaces)))
	}

	report := freshnessReport{
		Clean:      true,
		Root:       root,
		Mode:       "all",
		Touched:    touchedPaths,
		Surfaces:   make([]freshnessSurfaceReport, 0, len(surfaces)),
		ElapsedMs:  time.Since(start).Milliseconds(),
		Exclusions: discoverGoExclusions(root, modules),
	}
	if req.touched {
		report.Mode = "touched"
	} else if req.module != "" {
		report.Mode = "module"
	}
	report.Surfaces = checkGoSurfaces(ctx, root, surfaces, impacted, req)
	if cacheEnabled {
		// Recompute only identities that may be stored, sharing module scans
		// across the pending results.
		var pending []goSurface
		var pendingIndexes []int
		for idx, surface := range surfaces {
			item := report.Surfaces[idx]
			if !surface.cacheKeyReady || item.CacheHit {
				continue
			}
			pending = append(pending, surface)
			pendingIndexes = append(pendingIndexes, idx)
		}
		phaseStart = time.Now()
		var afterStatus *freshnessWorkspaceStatus
		if len(pending) > 0 && workspaceStatus != nil {
			if status, statusErr := readFreshnessWorkspaceStatus(root); statusErr == nil {
				beforeIdentity := freshnessWorkspaceStatusIdentity(*workspaceStatus)
				if freshnessWorkspaceStatusIdentity(status) != beforeIdentity {
					pending = nil
					pendingIndexes = nil
				} else {
					afterStatus = &status
				}
			} else {
				pending = nil
				pendingIndexes = nil
			}
		}
		if len(pending) > 0 {
			attachFreshnessCacheFingerprints(root, pending, modules, afterStatus)
		}
		for pendingIdx, surface := range pending {
			currentKey, currentReady := freshnessCacheKey(surface)
			if !currentReady || currentKey != surface.cacheKey {
				continue
			}
			storeFreshnessCache(root, surface.cacheKey, report.Surfaces[pendingIndexes[pendingIdx]])
		}
		freshnessTrace(req, "cache_fingerprint_after", time.Since(phaseStart), fmt.Sprintf("pending_surfaces=%d", len(pending)))
	}
	for _, item := range report.Surfaces {
		switch item.Status {
		case "clean":
			report.Summary.Clean++
		case "stale":
			report.Summary.Stale++
			report.Clean = false
		case "error":
			report.Summary.Errors++
			report.Clean = false
		case "needs_download":
			report.Summary.NeedsDownload++
			report.Clean = false
		default:
			report.Summary.Skipped++
			report.Clean = false
		}
	}
	report.Summary.Checked = len(report.Surfaces)
	if report.Summary.Stale > 0 {
		report.NextActions = append(report.NextActions, freshnessAction{
			Code:       "reconcile_go_modules",
			Message:    "Converge the stale Go modules through SDA's governed reconcile; requirements that need a new dependency decision are refused with the exact `deps approved` command.",
			Command:    reconcileCommand(report),
			Fixability: "automatic",
		})
	}
	if reportHasMissingLocalReplaceError(report) {
		report.NextActions = append(report.NextActions, freshnessAction{
			Code:       "preview_missing_local_replaces",
			Message:    "Preview SDA-owned local replace reconciliation for errored Go surfaces.",
			Command:    fmt.Sprintf("%s deps reconcile --all --json", support.AppName),
			Fixability: "guided",
		})
	}
	report.ElapsedMs = time.Since(start).Milliseconds()
	freshnessTrace(req, "complete", time.Since(start), fmt.Sprintf("checked=%d cache_hits=%d clean=%d stale=%d errors=%d needs_download=%d", report.Summary.Checked, countFreshnessCacheHits(report.Surfaces), report.Summary.Clean, report.Summary.Stale, report.Summary.Errors, report.Summary.NeedsDownload))
	return report, nil
}

func countFreshnessCacheHits(surfaces []freshnessSurfaceReport) int {
	hits := 0
	for _, surface := range surfaces {
		if surface.CacheHit {
			hits++
		}
	}
	return hits
}

func shellQuoteCommandArg(value string) string {
	if value != "" && strings.IndexFunc(value, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("_./-", r))
	}) < 0 {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// reconcileCommand names the governed repair for the stale surfaces: the
// scenario when they all belong to one, otherwise every module (convergence is
// idempotent, so converging already-clean modules is a no-op).
func reconcileCommand(report freshnessReport) string {
	scenarios := map[string]struct{}{}
	for _, item := range report.Surfaces {
		if item.Status == "stale" {
			scenarios[item.Scenario] = struct{}{}
		}
	}
	if len(scenarios) == 1 {
		for scenario := range scenarios {
			if scenario != "root" {
				return fmt.Sprintf("%s deps reconcile --scenario %s --apply", support.AppName, shellQuoteCommandArg(scenario))
			}
		}
	}
	return fmt.Sprintf("%s deps reconcile --all-modules --apply", support.AppName)
}

func filterGoSurfacesByModule(root string, surfaces []goSurface, selector string) []goSurface {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return nil
	}
	selector = filepath.ToSlash(filepath.Clean(selector))
	out := make([]goSurface, 0, 1)
	for _, surface := range surfaces {
		relGoMod := filepath.ToSlash(mustRel(root, surface.goMod))
		relDir := filepath.ToSlash(mustRel(root, filepath.Dir(surface.goMod)))
		if selector == surface.module || selector == relGoMod || selector == relDir {
			out = append(out, surface)
		}
	}
	return out
}

func discoverGoExclusions(root string, modules map[string]goModule) []freshnessExclusionReport {
	var out []freshnessExclusionReport
	seen := map[string]struct{}{}
	for _, module := range modules {
		path := filepath.Join(module.dir, "go.mod")
		rel, err := filepath.Rel(root, path)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		reason := ""
		for _, exclusion := range freshnessExclusions {
			if rel == exclusion.Path {
				reason = exclusion.Reason
				break
			}
		}
		if reason == "" && strings.HasPrefix(rel, "templates/") {
			reason = "template module is a generation source, not a fleet surface"
		}
		if reason == "" && excludedGoMod(path, root) {
			reason = "retained documentation or evidence module, not a fleet surface"
		}
		if reason != "" {
			out = append(out, freshnessExclusionReport{GoModPath: rel, Reason: reason})
			seen[rel] = struct{}{}
		}
	}
	for _, exclusion := range freshnessExclusions {
		if _, ok := seen[exclusion.Path]; ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, exclusion.Path)); err == nil {
			out = append(out, freshnessExclusionReport{GoModPath: exclusion.Path, Reason: exclusion.Reason})
		}
	}
	templatesRoot := filepath.Join(root, "templates")
	_ = filepath.WalkDir(templatesRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if d.Name() == "go.mod" {
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			if _, ok := seen[rel]; !ok {
				out = append(out, freshnessExclusionReport{GoModPath: rel, Reason: "template module is a generation source, not a fleet surface"})
				seen[rel] = struct{}{}
			}
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].GoModPath < out[j].GoModPath })
	return out
}

func checkGoSurfaces(ctx context.Context, root string, surfaces []goSurface, impacted map[string][]string, req freshnessRequest) []freshnessSurfaceReport {
	if len(surfaces) == 0 {
		return nil
	}
	concurrency := req.concurrency
	if concurrency <= 0 {
		concurrency = 8
	}
	if concurrency > len(surfaces) {
		concurrency = len(surfaces)
	}
	out := make([]freshnessSurfaceReport, len(surfaces))
	jobs := make(chan int)
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for worker := 0; worker < concurrency; worker++ {
		go func() {
			defer wg.Done()
			for idx := range jobs {
				surface := surfaces[idx]
				started := time.Now()
				out[idx] = checkGoFreshness(ctx, root, surface, impacted[surface.goMod], req)
				freshnessTrace(req, "surface", time.Since(started), fmt.Sprintf("go_mod=%q status=%s cache_hit=%t", filepath.ToSlash(mustRel(root, surface.goMod)), out[idx].Status, out[idx].CacheHit))
			}
		}()
	}
	for idx := range surfaces {
		jobs <- idx
	}
	close(jobs)
	wg.Wait()
	return out
}

func discoverGoSurfacesFromModules(root string, modules map[string]goModule) ([]goSurface, error) {
	var out []goSurface
	for _, module := range modules {
		goModPath := filepath.Join(module.dir, "go.mod")
		if excludedGoMod(goModPath, root) {
			continue
		}
		rel, _ := filepath.Rel(root, module.dir)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		scenario, surface := "root", filepath.ToSlash(rel)
		if len(parts) >= 2 && parts[0] == "scenarios" {
			scenario = parts[1]
			surface = strings.Join(parts[2:], "/")
			if surface == "" {
				surface = scenario
			}
		}
		out = append(out, goSurface{scenario: scenario, surface: surface, goMod: goModPath, module: module.module, ambiguous: module.ambiguous, requires: module.requires, replaces: module.replaces})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].goMod < out[j].goMod })
	return out, nil
}

func discoverGoModules(root string) (map[string]goModule, error) {
	return discoverGoModulesWithStatus(root, nil)
}

func discoverGoModulesWithStatus(root string, status *freshnessWorkspaceStatus) (map[string]goModule, error) {
	out := map[string]goModule{}
	paths, err := goModuleManifestPaths(root, status)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		if excludedGoMod(path, root) {
			out["__excluded:"+path] = goModule{dir: filepath.Dir(path)}
			continue
		}
		view, err := parseGoModFile(path)
		// Git retains unstaged deletions in the index. A removed module
		// directory has no surface, but a surviving one still needs its manifest.
		if os.IsNotExist(err) {
			if _, dirErr := os.Stat(filepath.Dir(path)); os.IsNotExist(dirErr) {
				continue
			}
		}
		if err != nil {
			return nil, fmt.Errorf("discover Go module coverage: %w", err)
		}
		// Retained fixture/evidence copies must not shadow the repository's
		// own module, which owns resource CLIs and the control plane.
		if existing, ok := out[view.module]; ok && existing.dir == root {
			continue
		}
		existing, duplicate := out[view.module]
		out[view.module] = goModule{
			ambiguous: filepath.Dir(path) != root && duplicate && existing.dir != filepath.Dir(path),
			dir:       filepath.Dir(path),
			module:    view.module,
			requires:  view.requires,
			replaces:  view.replaces,
		}
	}
	return out, nil
}

type freshnessWorkspaceStatus struct {
	paths          []string
	untrackedFiles []string
	untrackedGo    []string
}

// readFreshnessWorkspaceStatus asks Git only for Go inputs and module manifests.
// A full status scan walks unrelated files and generated snapshots even though
// freshness cannot use them.
func readFreshnessWorkspaceStatus(root string) (freshnessWorkspaceStatus, error) {
	pathspecs := []string{
		":(glob)**/*.go", ":(glob)**/go.mod", ":(glob)**/go.sum", "go.mod", "go.sum",
		":(exclude,glob).vrooli/**", ":(exclude,glob)**/vendor/**", ":(exclude,glob)**/node_modules/**",
		":(exclude,glob)**/data/**", ":(exclude,glob)**/dist/**", ":(exclude,glob)**/build/**", ":(exclude,glob)**/.cache/**",
		":(exclude,glob)packages/proto/.runtime-artifacts/**", ":(exclude,glob)packages/proto/.proto-artifacts*/**",
		":(exclude,glob)packages/proto/.proto-compatibility-*/**", ":(exclude,glob)packages/proto/.tmp*/**",
	}
	changedCmd := exec.Command("git", append([]string{"diff", "--no-renames", "--name-only", "-z", "HEAD", "--"}, pathspecs...)...)
	changedCmd.Dir = root
	untrackedCmd := exec.Command("git", append([]string{"ls-files", "--others", "--exclude-standard", "-z", "--"}, pathspecs...)...)
	untrackedCmd.Dir = root
	changedCmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	untrackedCmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	type gitCommandResult struct {
		data []byte
		err  error
	}
	changedResult := make(chan gitCommandResult, 1)
	untrackedResult := make(chan gitCommandResult, 1)
	go func() {
		data, err := changedCmd.Output()
		changedResult <- gitCommandResult{data: data, err: err}
	}()
	go func() {
		data, err := untrackedCmd.Output()
		untrackedResult <- gitCommandResult{data: data, err: err}
	}()
	changedOutput, untrackedOutput := <-changedResult, <-untrackedResult
	if changedOutput.err != nil {
		// An initialized repository without its first commit has no HEAD to
		// compare against. Union index-vs-HEAD and worktree-vs-index changes.
		worktreeCmd := exec.Command("git", append([]string{"diff", "--no-renames", "--name-only", "-z", "--"}, pathspecs...)...)
		worktreeCmd.Dir = root
		worktreeCmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
		worktree, worktreeErr := worktreeCmd.Output()
		cachedCmd := exec.Command("git", append([]string{"diff", "--cached", "--no-renames", "--name-only", "-z", "--"}, pathspecs...)...)
		cachedCmd.Dir = root
		cachedCmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
		cached, cachedErr := cachedCmd.Output()
		if worktreeErr != nil || cachedErr != nil {
			return freshnessWorkspaceStatus{}, changedOutput.err
		}
		changedOutput.data = append(worktree, cached...)
	}
	if untrackedOutput.err != nil {
		return freshnessWorkspaceStatus{}, untrackedOutput.err
	}
	var status freshnessWorkspaceStatus
	seen := map[string]struct{}{}
	for _, rawPath := range bytes.Split(changedOutput.data, []byte{0}) {
		rel := filepath.ToSlash(string(rawPath))
		if rel != "" && isFreshnessInputPath(rel) && !ignoredModuleInventoryPath(rel) {
			status.paths = appendFreshnessPath(status.paths, seen, rel)
		}
	}
	for _, rawPath := range bytes.Split(untrackedOutput.data, []byte{0}) {
		rel := filepath.ToSlash(string(rawPath))
		if rel == "" || ignoredModuleInventoryPath(rel) {
			continue
		}
		if filepath.Base(rel) == "go.mod" {
			status.untrackedFiles = append(status.untrackedFiles, rel)
		}
		if strings.HasSuffix(rel, ".go") {
			status.untrackedGo = append(status.untrackedGo, rel)
		}
		if isFreshnessInputPath(rel) {
			status.paths = appendFreshnessPath(status.paths, seen, rel)
		}
	}
	sort.Strings(status.paths)
	sort.Strings(status.untrackedFiles)
	sort.Strings(status.untrackedGo)
	return status, nil
}

func freshnessWorkspaceStatusIdentity(status freshnessWorkspaceStatus) string {
	return strings.Join(status.paths, "\x00") + "\x01" + strings.Join(status.untrackedFiles, "\x00") + "\x01" + strings.Join(status.untrackedGo, "\x00")
}

func appendFreshnessPath(paths []string, seen map[string]struct{}, rel string) []string {
	if _, ok := seen[rel]; ok {
		return paths
	}
	seen[rel] = struct{}{}
	return append(paths, rel)
}

func isFreshnessInputPath(rel string) bool {
	base := filepath.Base(rel)
	return base == "go.mod" || base == "go.sum" || strings.HasSuffix(rel, ".go")
}

func changedPaths(root string) ([]string, error) {
	status, err := readFreshnessWorkspaceStatus(root)
	if err != nil {
		return nil, err
	}
	return status.paths, nil
}

// goModuleManifestPaths lists checked-in module manifests cheaply and examines
// only untracked source directories when touched-check status is available.
// The full inventory fallback remains for explicit --all/--module requests and
// temporary non-Git repository fixtures.
func goModuleManifestPaths(root string, status *freshnessWorkspaceStatus) ([]string, error) {
	cmd := exec.Command("git", "ls-files", "--cached", "-z", "--", ":(glob)**/go.mod")
	cmd.Dir = root
	raw, err := cmd.Output()
	if err == nil {
		paths := make([]string, 0, 400)
		seen := map[string]struct{}{}
		appendManifest := func(rel string) {
			rel = filepath.ToSlash(strings.TrimSpace(rel))
			if rel == "" || filepath.Base(rel) != "go.mod" || ignoredModuleInventoryPath(rel) {
				return
			}
			if _, exists := seen[rel]; exists {
				return
			}
			seen[rel] = struct{}{}
			paths = append(paths, filepath.Join(root, filepath.FromSlash(rel)))
		}
		for _, entry := range bytes.Split(raw, []byte{0}) {
			appendManifest(string(entry))
		}
		if status != nil {
			for _, rel := range status.untrackedFiles {
				appendManifest(rel)
			}
		} else {
			untracked := exec.Command("git", "ls-files", "--others", "--exclude-standard", "-z", "--", ":(glob)**/go.mod")
			untracked.Dir = root
			data, untrackedErr := untracked.Output()
			if untrackedErr != nil {
				return nil, fmt.Errorf("discover untracked Go module manifests: %w", untrackedErr)
			}
			for _, entry := range bytes.Split(data, []byte{0}) {
				appendManifest(string(entry))
			}
		}
		sort.Strings(paths)
		return paths, nil
	}

	// Keep temporary repository fixtures and exported source trees usable even
	// when they are not Git worktrees.
	var paths []string
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("discover Go module coverage at %s: %w", path, walkErr)
		}
		if entry.IsDir() {
			rel, relErr := filepath.Rel(root, path)
			if relErr == nil && ignoredModuleInventoryPath(filepath.ToSlash(rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Name() == "go.mod" {
			paths = append(paths, path)
		}
		return nil
	})
	return paths, err
}

func walkFreshnessGoManifests(root, relDir string, appendManifest func(string)) error {
	absolute := filepath.Join(root, filepath.FromSlash(relDir))
	return filepath.WalkDir(absolute, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("discover untracked Go modules at %s: %w", current, walkErr)
		}
		rel, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() && ignoredModuleInventoryPath(rel) {
			return filepath.SkipDir
		}
		if !entry.IsDir() && entry.Name() == "go.mod" {
			appendManifest(rel)
		}
		return nil
	})
}

func ignoredModuleInventoryPath(rel string) bool {
	if rel == "." || rel == "" {
		return false
	}
	if rel == ".vrooli" || strings.HasPrefix(rel, ".vrooli/") {
		return true
	}
	parts := strings.Split(rel, "/")
	if len(parts) >= 3 && parts[0] == "packages" && parts[1] == "proto" && isProtoArtifactStateDir(parts[2]) {
		return true
	}
	for _, part := range parts {
		switch part {
		case ".git", "node_modules", "vendor", "data", "dist", "build", ".cache", "phase-cache":
			return true
		}
	}
	return false
}

type goModView struct {
	module   string
	requires map[string]struct{}
	replaces map[string]string
}

func parseGoModFile(path string) (goModView, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return goModView{}, err
	}
	file, err := modfile.Parse(path, data, nil)
	if err != nil {
		return goModView{}, fmt.Errorf("parse %s: %w", path, err)
	}
	view := goModView{requires: map[string]struct{}{}, replaces: map[string]string{}}
	if file.Module != nil {
		view.module = file.Module.Mod.Path
	}
	if view.module == "" {
		return goModView{}, fmt.Errorf("%s: module path is empty", path)
	}
	for _, req := range file.Require {
		view.requires[req.Mod.Path] = struct{}{}
	}
	for _, replacement := range file.Replace {
		view.replaces[replacement.Old.Path] = replacement.New.Path
	}
	return view, nil
}

func excludedGoMod(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	// Documentation directories may retain captured source trees for evidence
	// and examples. Their go.mod files are not active build surfaces, wherever
	// the owning scenario keeps its docs.
	if rel == "docs/go.mod" || strings.HasPrefix(rel, "docs/") || strings.Contains(rel, "/docs/") {
		return true
	}
	if strings.HasPrefix(rel, "templates/") {
		return true
	}
	for _, exclusion := range freshnessExclusions {
		if rel == exclusion.Path {
			return true
		}
	}
	return false
}

func impactedSurfaces(root string, surfaces []goSurface, modules map[string]goModule, touched []string) map[string][]string {
	moduleByDir := map[string]string{}
	for _, module := range modules {
		if module.module != "" {
			moduleByDir[filepath.ToSlash(mustRel(root, module.dir))] = module.module
		}
	}
	changedModules := map[string][]string{}
	rootModuleChanged := false
	for _, path := range touched {
		if path == "go.mod" || path == "go.sum" {
			rootModuleChanged = true
			continue
		}
		for dir, module := range moduleByDir {
			if path == dir || strings.HasPrefix(path, dir+"/") {
				changedModules[module] = append(changedModules[module], path)
			}
		}
	}
	out := map[string][]string{}
	for _, surface := range surfaces {
		if rootModuleChanged {
			out[surface.goMod] = append(out[surface.goMod], "go.mod", "go.sum")
			continue
		}
		surfaceDir := filepath.ToSlash(mustRel(root, filepath.Dir(surface.goMod)))
		for _, path := range touched {
			if path == surfaceDir+"/go.mod" || path == surfaceDir+"/go.sum" {
				out[surface.goMod] = append(out[surface.goMod], path)
			}
		}
		required := transitiveRequirements(surface.module, modules)
		for module, paths := range changedModules {
			if _, ok := required[module]; ok && module != surface.module {
				out[surface.goMod] = append(out[surface.goMod], paths...)
			}
		}
	}
	for key, paths := range out {
		sort.Strings(paths)
		out[key] = compactStrings(paths)
	}
	return out
}

func transitiveRequirements(module string, modules map[string]goModule) map[string]struct{} {
	out := map[string]struct{}{}
	var walk func(string)
	walk = func(path string) {
		mod, ok := modules[path]
		if !ok {
			return
		}
		for required := range mod.requires {
			if _, seen := out[required]; seen {
				continue
			}
			out[required] = struct{}{}
			walk(required)
		}
	}
	walk(module)
	return out
}

func filterImpactedSurfaces(surfaces []goSurface, impacted map[string][]string) []goSurface {
	if len(impacted) == 0 {
		return nil
	}
	out := surfaces[:0:0]
	for _, surface := range surfaces {
		if len(impacted[surface.goMod]) > 0 {
			out = append(out, surface)
		}
	}
	return out
}

func checkGoFreshness(ctx context.Context, root string, surface goSurface, impactedBy []string, req freshnessRequest) freshnessSurfaceReport {
	item := freshnessSurfaceReport{
		Scenario: surface.scenario, Surface: surface.surface,
		GoModPath: filepath.ToSlash(mustRel(root, surface.goMod)), Status: "clean",
		ImpactedBy: limitStrings(compactStrings(impactedBy), maxImpactedByPaths), ImpactedByCount: len(compactStrings(impactedBy)),
	}
	if surface.ambiguous {
		item.Status = "error"
		item.Error = fmt.Sprintf("Go module %q is declared from multiple source directories; select one with --module <repository-relative go.mod path>", surface.module)
		return item
	}
	if !req.noCache && !req.build {
		if surface.cacheKeyReady {
			if cached, ok := loadFreshnessCache(root, surface.cacheKey); ok {
				cached.Scenario, cached.Surface, cached.GoModPath = item.Scenario, item.Surface, item.GoModPath
				cached.ImpactedBy, cached.ImpactedByCount = item.ImpactedBy, item.ImpactedByCount
				cached.CacheHit = true
				return cached
			}
		}
	}
	return checkGoFreshnessUncached(ctx, root, surface, impactedBy, req)
}

func checkGoFreshnessUncached(ctx context.Context, root string, surface goSurface, impactedBy []string, req freshnessRequest) freshnessSurfaceReport {
	impactedBy = compactStrings(impactedBy)
	item := freshnessSurfaceReport{
		Scenario:        surface.scenario,
		Surface:         surface.surface,
		GoModPath:       filepath.ToSlash(mustRel(root, surface.goMod)),
		Status:          "clean",
		ImpactedBy:      limitStrings(impactedBy, maxImpactedByPaths),
		ImpactedByCount: len(impactedBy),
	}
	surfaceRoot := filepath.Dir(surface.goMod)
	diff, clean, err := runGoCommand(ctx, surfaceRoot, "mod", "tidy", "-diff")
	if err != nil {
		if needsModuleDownload(err) && !knownInRepoDownload(root, err) {
			// Offline evaluation is authoritative for defects. A single ambient
			// proxy retry distinguishes a cold host cache from a bad surface.
			retryDiff, retryClean, retryErr := runGoNetwork(ctx, surfaceRoot, "mod", "tidy", "-diff")
			item.Status = "needs_download"
			if retryErr != nil {
				item.Error = retryErr.Error()
			} else if !retryClean {
				item.DiffPaths = tidyDiffPaths(root, surface.goMod, retryDiff)
			}
			return item
		}
		item.Status = "error"
		item.Error = err.Error()
		return item
	}
	if !clean {
		item.Status = "stale"
		item.DiffPaths = tidyDiffPaths(root, surface.goMod, diff)
		return item
	}
	if req.build {
		_, _, err := runGoCommand(ctx, surfaceRoot, "build", "./...")
		if err != nil {
			item.Status = "error"
			item.Error = "go build ./... failed: " + err.Error()
		}
	}
	return item
}

const (
	freshnessCacheSchema           = 4
	freshnessCacheLimit            = 2000
	freshnessNeedsDownloadCacheTTL = 30 * time.Second
)

var freshnessCacheMu sync.Mutex
var freshnessCacheStoresSincePrune int

func freshnessCacheDir(root string) string {
	return filepath.Join(root, "scenarios", "scenario-dependency-analyzer", "data", "freshness-cache")
}

func freshnessCacheKey(surface goSurface) (string, bool) {
	if !surface.moduleFingerprintReady || !surface.dependencyFingerprintReady {
		return "", false
	}
	h := sha256.New()
	h.Write([]byte(fmt.Sprintf("schema=%d\nmodule=%s\n", freshnessCacheSchema, surface.module)))
	h.Write([]byte("surface\n" + surface.moduleFingerprint + "\n"))
	h.Write([]byte("local-dependencies\n" + surface.dependencyFingerprint + "\n"))
	return fmt.Sprintf("%x", h.Sum(nil)), true
}

// attachFreshnessCacheFingerprints binds each selected surface's cache
// identity to its own module and the discovered in-repository modules that its
// Go requirement closure can load. Module content is fingerprinted once per
// pass even when several selected surfaces share modules.
func attachFreshnessCacheFingerprints(root string, surfaces []goSurface, modules map[string]goModule, status *freshnessWorkspaceStatus) {
	requirements := make([][]string, len(surfaces))
	needed := map[string]goModule{}
	for idx, surface := range surfaces {
		if module, ok := modules[surface.module]; ok {
			needed[surface.module] = module
		}
		for modulePath := range transitiveRequirements(surface.module, modules) {
			module, ok := modules[modulePath]
			if !ok {
				continue
			}
			requirements[idx] = append(requirements[idx], modulePath)
			needed[modulePath] = module
		}
		sort.Strings(requirements[idx])
	}

	fingerprints, valid := freshnessModuleFingerprints(root, needed, modules, status)
	for idx := range surfaces {
		h := sha256.New()
		ready := true
		ownFingerprint, ownReady := fingerprints[surfaces[idx].module]
		surfaces[idx].moduleFingerprint = ownFingerprint
		surfaces[idx].moduleFingerprintReady = ownReady && ownFingerprint != ""
		for _, modulePath := range requirements[idx] {
			if !valid[modulePath] {
				ready = false
				break
			}
			h.Write([]byte(modulePath + "\n" + fingerprints[modulePath] + "\n"))
		}
		surfaces[idx].dependencyFingerprint = fmt.Sprintf("%x", h.Sum(nil))
		surfaces[idx].dependencyFingerprintReady = ready && surfaces[idx].moduleFingerprintReady
	}
}

// freshnessModuleFingerprints hashes all selected modules in one directory
// traversal per top-level selected module. The old implementation walked each
// module tree independently, which repeated the same filesystem work for root
// and nested modules and read the same Go files once for every cache phase.
func freshnessModuleFingerprints(root string, needed, modules map[string]goModule, status *freshnessWorkspaceStatus) (map[string]string, map[string]bool) {
	fingerprints := make(map[string]string, len(needed))
	valid := make(map[string]bool, len(needed))
	moduleAtDir := make(map[string]string, len(modules))
	neededAtDir := make(map[string]string, len(needed))
	hashers := make(map[string]hash.Hash, len(needed))
	var sourceIndex freshnessSourceDigestIndex
	if status == nil {
		sourceIndex = loadFreshnessSourceDigestIndex(root)
	}
	for modulePath, module := range modules {
		dir, err := filepath.Abs(module.dir)
		if err != nil {
			continue
		}
		moduleAtDir[filepath.Clean(dir)] = modulePath
	}
	for modulePath, module := range needed {
		dir, err := filepath.Abs(module.dir)
		if err != nil {
			continue
		}
		neededAtDir[filepath.Clean(dir)] = modulePath
		h := sha256.New()
		hashers[modulePath] = h
		for _, name := range []string{"go.mod", "go.sum"} {
			data, readErr := os.ReadFile(filepath.Join(module.dir, name))
			if readErr != nil {
				if name == "go.sum" && os.IsNotExist(readErr) {
					continue
				}
				valid[modulePath] = false
				break
			}
			h.Write([]byte(name + "\n"))
			h.Write(data)
		}
		if _, ok := valid[modulePath]; !ok {
			valid[modulePath] = true
		}
	}
	if status != nil {
		if err := fingerprintGitSourceInventory(root, moduleAtDir, neededAtDir, hashers, valid, *status); err != nil {
			for modulePath := range needed {
				valid[modulePath] = false
			}
		}
		for modulePath := range needed {
			fingerprints[modulePath] = fmt.Sprintf("%x", hashers[modulePath].Sum(nil))
			if _, exists := valid[modulePath]; !exists {
				valid[modulePath] = true
			}
		}
		return fingerprints, valid
	}

	// Walking a selected module also encounters nested modules. Keep them as
	// independent owners, and prune nested modules outside the selected closure.
	var roots []string
	for dir := range neededAtDir {
		parent := filepath.Dir(dir)
		covered := false
		for parent != dir {
			if _, ok := neededAtDir[parent]; ok {
				covered = true
				break
			}
			dirParent := filepath.Dir(parent)
			if dirParent == parent {
				break
			}
			parent = dirParent
		}
		if !covered {
			roots = append(roots, dir)
		}
	}
	sort.Strings(roots)
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				clean := filepath.Clean(path)
				if path != root {
					if _, statErr := os.Stat(filepath.Join(clean, "go.mod")); statErr == nil {
						if _, known := moduleAtDir[clean]; !known {
							return filepath.SkipDir
						}
					}
				}
				ownerDir := clean
				for {
					if _, selected := neededAtDir[ownerDir]; selected {
						break
					}
					parent := filepath.Dir(ownerDir)
					if parent == ownerDir || !strings.HasPrefix(ownerDir, root) {
						ownerDir = root
						break
					}
					ownerDir = parent
				}
				if path != root {
					if _, isModule := moduleAtDir[clean]; isModule {
						if _, selected := neededAtDir[clean]; !selected {
							return filepath.SkipDir
						}
					}
					name := entry.Name()
					if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
						return filepath.SkipDir
					}
					switch name {
					case "vendor", "node_modules", "dist", "build", ".cache":
						return filepath.SkipDir
					}
					if filepath.Base(ownerDir) == "proto" && filepath.Base(filepath.Dir(ownerDir)) == "packages" {
						rel, relErr := filepath.Rel(ownerDir, clean)
						if relErr == nil && !strings.Contains(filepath.ToSlash(rel), "/") && isProtoArtifactStateDir(filepath.Base(clean)) {
							return filepath.SkipDir
						}
					}
				}
				return nil
			}
			if !strings.HasSuffix(entry.Name(), ".go") {
				return nil
			}
			ownerDir := filepath.Dir(path)
			for {
				if _, selected := neededAtDir[ownerDir]; selected {
					break
				}
				parent := filepath.Dir(ownerDir)
				if parent == ownerDir || !strings.HasPrefix(ownerDir, root) {
					return nil
				}
				ownerDir = parent
			}
			modulePath := neededAtDir[ownerDir]
			rel, relErr := filepath.Rel(ownerDir, path)
			if relErr != nil {
				return relErr
			}
			digest, digestErr := freshnessSourceDigest(root, path, sourceIndex)
			if digestErr != nil {
				valid[modulePath] = false
				return nil
			}
			// Paths are gathered in lexical walk order; the relative path keeps
			// the digest portable between checkout locations.
			h := hashers[modulePath]
			h.Write([]byte(filepath.ToSlash(rel) + "\n"))
			h.Write([]byte(digest))
			return nil
		})
		if err != nil {
			for dir, modulePath := range neededAtDir {
				if dir == root || strings.HasPrefix(dir, root+string(filepath.Separator)) {
					valid[modulePath] = false
				}
			}
		}
	}
	for modulePath := range needed {
		fingerprints[modulePath] = fmt.Sprintf("%x", hashers[modulePath].Sum(nil))
		if _, exists := valid[modulePath]; !exists {
			valid[modulePath] = true
		}
	}
	storeFreshnessSourceDigestIndex(root, sourceIndex)
	return fingerprints, valid
}

type freshnessGoInput struct {
	path string
	oid  string
}

func fingerprintGitSourceInventory(root string, moduleAtDir, neededAtDir map[string]string, hashers map[string]hash.Hash, valid map[string]bool, status freshnessWorkspaceStatus) error {
	cmd := exec.Command("git", "ls-files", "--stage", "-z", "--", ":(glob)**/*.go")
	cmd.Dir = root
	raw, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("list tracked Go sources: %w", err)
	}
	changed := make(map[string]struct{}, len(status.paths))
	for _, rel := range status.paths {
		changed[filepath.ToSlash(rel)] = struct{}{}
	}
	inputs := make([]freshnessGoInput, 0, 4096)
	for _, record := range bytes.Split(raw, []byte{0}) {
		separator := bytes.IndexByte(record, '\t')
		if separator < 0 {
			continue
		}
		fields := strings.Fields(string(record[:separator]))
		if len(fields) < 2 {
			continue
		}
		rel := filepath.ToSlash(string(record[separator+1:]))
		if !strings.HasSuffix(rel, ".go") || ignoredFreshnessSourcePath(rel) {
			continue
		}
		owner := freshnessInputOwner(root, rel, moduleAtDir, neededAtDir)
		if owner == "" {
			continue
		}
		if _, modified := changed[rel]; modified {
			if _, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); os.IsNotExist(statErr) {
				continue
			}
			inputs = append(inputs, freshnessGoInput{path: rel, oid: "worktree"})
		} else {
			inputs = append(inputs, freshnessGoInput{path: rel, oid: fields[1]})
		}
	}
	for _, rel := range status.untrackedGo {
		if ignoredFreshnessSourcePath(rel) {
			continue
		}
		if freshnessInputOwner(root, rel, moduleAtDir, neededAtDir) == "" {
			continue
		}
		inputs = append(inputs, freshnessGoInput{path: filepath.ToSlash(rel), oid: "worktree"})
	}
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].path < inputs[j].path })
	for _, input := range inputs {
		owner := freshnessInputOwner(root, input.path, moduleAtDir, neededAtDir)
		if owner == "" {
			continue
		}
		digest := input.oid
		if input.oid == "worktree" {
			data, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(input.path)))
			if readErr != nil {
				if os.IsNotExist(readErr) {
					continue
				}
				valid[owner] = false
				continue
			}
			sum := sha256.Sum256(data)
			digest = fmt.Sprintf("%x", sum)
		}
		h := hashers[owner]
		h.Write([]byte(input.path + "\n" + digest + "\n"))
	}
	return nil
}

func freshnessInputOwner(root, rel string, moduleAtDir, neededAtDir map[string]string) string {
	dir := filepath.Clean(filepath.Join(root, filepath.FromSlash(filepath.Dir(rel))))
	for {
		if modulePath, ok := moduleAtDir[dir]; ok {
			if _, selected := neededAtDir[dir]; selected {
				return modulePath
			}
			return ""
		}
		if dir == filepath.Clean(root) || dir == "." || dir == "" {
			return ""
		}
		dir = filepath.Dir(dir)
	}
}

func ignoredFreshnessSourcePath(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, part := range parts[:len(parts)-1] {
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
			return true
		}
		switch part {
		case "vendor", "node_modules", "dist", "build", ".cache", "phase-cache":
			return true
		}
	}
	if len(parts) > 3 && parts[0] == "packages" && parts[1] == "proto" && isProtoArtifactStateDir(parts[2]) {
		return true
	}
	return false
}

type freshnessSourceDigestEntry struct {
	Metadata string `json:"metadata"`
	Digest   string `json:"digest"`
}

type freshnessSourceDigestIndex struct {
	Schema int                                   `json:"schema"`
	Files  map[string]freshnessSourceDigestEntry `json:"files"`
}

const freshnessSourceDigestSchema = 1

func freshnessSourceDigestIndexPath(root string) string {
	return filepath.Join(freshnessCacheDir(root), "source-digests.json.gz")
}

func loadFreshnessSourceDigestIndex(root string) freshnessSourceDigestIndex {
	index := freshnessSourceDigestIndex{Schema: freshnessSourceDigestSchema, Files: map[string]freshnessSourceDigestEntry{}}
	file, err := os.Open(freshnessSourceDigestIndexPath(root))
	if err != nil {
		return index
	}
	defer file.Close()
	compressed, err := gzip.NewReader(file)
	if err != nil {
		return index
	}
	defer compressed.Close()
	data, err := io.ReadAll(compressed)
	if err != nil {
		return index
	}
	var stored freshnessSourceDigestIndex
	if json.Unmarshal(data, &stored) == nil && stored.Schema == freshnessSourceDigestSchema && stored.Files != nil {
		return stored
	}
	return index
}

func freshnessSourceMetadata(info os.FileInfo) string {
	// Sys includes inode and change-time fields on supported filesystems, so a
	// same-size rewrite with a restored mtime still invalidates the digest.
	sys := reflect.ValueOf(info.Sys())
	if sys.IsValid() && sys.Kind() == reflect.Ptr {
		sys = sys.Elem()
	}
	var identity []string
	for _, name := range []string{"Dev", "Ino", "Ctim", "Ctimespec"} {
		if !sys.IsValid() || sys.Kind() != reflect.Struct {
			break
		}
		field := sys.FieldByName(name)
		if field.IsValid() && field.CanInterface() {
			identity = append(identity, fmt.Sprintf("%s=%v", name, field.Interface()))
		}
	}
	return fmt.Sprintf("%d:%d:%d:%s", info.Size(), info.ModTime().UnixNano(), info.Mode(), strings.Join(identity, ","))
}

func freshnessSourceDigest(root, path string, index freshnessSourceDigestIndex) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", err
	}
	key := filepath.ToSlash(rel)
	metadata := freshnessSourceMetadata(info)
	if entry, ok := index.Files[key]; ok && entry.Metadata == metadata && entry.Digest != "" {
		return entry.Digest, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	index.Files[key] = freshnessSourceDigestEntry{Metadata: metadata, Digest: digest}
	return digest, nil
}

func storeFreshnessSourceDigestIndex(root string, index freshnessSourceDigestIndex) {
	if len(index.Files) == 0 {
		return
	}
	data, err := json.Marshal(index)
	if err != nil {
		return
	}
	dir := freshnessCacheDir(root)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".source-digests-*")
	if err != nil {
		return
	}
	name := tmp.Name()
	defer os.Remove(name)
	compressed := gzip.NewWriter(tmp)
	if _, err := compressed.Write(data); err != nil {
		_ = compressed.Close()
		_ = tmp.Close()
		return
	}
	if err := compressed.Close(); err != nil {
		_ = tmp.Close()
		return
	}
	if err := tmp.Close(); err != nil {
		return
	}
	_ = os.Rename(name, freshnessSourceDigestIndexPath(root))
}

// isProtoArtifactStateDir identifies immutable proto-generation snapshots and
// temporary artifact roots. They contain copies of generated Go code for
// verification/rollback; they are not active packages in the proto module.
// Walking them made every proto-dependent surface rehash hundreds of
// megabytes and invalidated its result cache whenever a snapshot was added.
func isProtoArtifactStateDir(name string) bool {
	return name == ".runtime-artifacts" || name == ".tmp" ||
		strings.HasPrefix(name, ".proto-artifacts") ||
		strings.HasPrefix(name, ".proto-compatibility-") ||
		strings.HasPrefix(name, ".tmp-")
}

func loadFreshnessCache(root, key string) (freshnessSurfaceReport, bool) {
	if key == "" {
		return freshnessSurfaceReport{}, false
	}
	data, err := os.ReadFile(filepath.Join(freshnessCacheDir(root), key+".json"))
	if err != nil {
		return freshnessSurfaceReport{}, false
	}
	var item freshnessSurfaceReport
	if json.Unmarshal(data, &item) != nil || item.Status == "" {
		return freshnessSurfaceReport{}, false
	}
	if item.Status == "needs_download" {
		info, err := os.Stat(filepath.Join(freshnessCacheDir(root), key+".json"))
		if err != nil || time.Since(info.ModTime()) > freshnessNeedsDownloadCacheTTL {
			return freshnessSurfaceReport{}, false
		}
	}
	return item, true
}

func storeFreshnessCache(root, key string, item freshnessSurfaceReport) {
	freshnessCacheMu.Lock()
	defer freshnessCacheMu.Unlock()
	if key == "" {
		return
	}
	dir := freshnessCacheDir(root)
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	data, err := json.Marshal(item)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".freshness-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Close()
	} else {
		_ = tmp.Close()
	}
	if err == nil {
		_ = os.Rename(tmpName, filepath.Join(dir, key+".json"))
	}
	freshnessCacheStoresSincePrune++
	if freshnessCacheStoresSincePrune >= 128 {
		freshnessCacheStoresSincePrune = 0
		pruneFreshnessCache(dir)
	}
}

func pruneFreshnessCache(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cacheFile struct {
		path    string
		modTime time.Time
	}
	var files []cacheFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || entry.Name() == "source-digests.json" {
			continue
		}
		info, err := entry.Info()
		if err == nil {
			files = append(files, cacheFile{path: filepath.Join(dir, entry.Name()), modTime: info.ModTime()})
		}
	}
	if len(files) <= freshnessCacheLimit {
		return
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].modTime.Equal(files[j].modTime) {
			return files[i].path < files[j].path
		}
		return files[i].modTime.Before(files[j].modTime)
	})
	for _, file := range files[:len(files)-freshnessCacheLimit] {
		_ = os.Remove(file.path)
	}
}

const maxImpactedByPaths = 20

func reportTouchedPaths(impacted map[string][]string) []string {
	var touched []string
	for _, paths := range impacted {
		touched = append(touched, paths...)
	}
	return compactStrings(touched)
}

func limitStrings(values []string, limit int) []string {
	if len(values) <= limit {
		return values
	}
	out := append([]string(nil), values[:limit]...)
	out = append(out, fmt.Sprintf("... %d more", len(values)-limit))
	return out
}

var (
	runGoCommand = runGo
	runGoNetwork = runGoNetworkCommand
)

func runGo(ctx context.Context, dir string, args ...string) (string, bool, error) {
	return runGoEnv(ctx, dir, true, args...)
}

// freshnessGoEnv is the environment of every Go probe before the toolchain
// floor: the workspace is switched off and offline probes pin GOPROXY=off.
// The inherited GOFLAGS is kept, never cleared; the spawn site composes the
// build width through envkit.Toolchain.
func freshnessGoEnv(parent envkit.Env, offline bool) envkit.Env {
	overlay := envkit.Env{"GOWORK=off"}
	if offline {
		overlay = append(overlay, "GOPROXY=off")
	}
	return envkit.WithOverlay(parent, envkit.SameScenario, overlay)
}

func runGoNetworkCommand(ctx context.Context, dir string, args ...string) (string, bool, error) {
	return runGoEnv(ctx, dir, false, args...)
}

func runGoEnv(ctx context.Context, dir string, offline bool, args ...string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = envkit.Toolchain(freshnessGoEnv(envkit.Env(os.Environ()), offline), envkit.ToolchainOptions{})
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), true, nil
	}
	if len(args) >= 3 && args[0] == "mod" && args[1] == "tidy" && args[2] == "-diff" {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 && stdout.Len() > 0 {
			return stdout.String(), false, nil
		}
	}
	return stdout.String(), false, fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
}

func needsModuleDownload(err error) bool {
	return err != nil && strings.Contains(err.Error(), "module lookup disabled by GOPROXY=off")
}

func knownInRepoDownload(root string, err error) bool {
	message := err.Error()
	// In-repo modules are a surface defect when their replace is absent. They
	// must never enter the ambient retry tier, or the same local defect becomes
	// a network request for every consumer.
	_, statErr := os.Stat(filepath.Join(root, "packages", "envkit-go", "go.mod"))
	return strings.Contains(message, "github.com/vrooli/envkit-go") && statErr == nil
}

func tidyDiffPaths(root, goModPath, diff string) []string {
	candidates := []string{filepath.ToSlash(mustRel(root, goModPath)), filepath.ToSlash(mustRel(root, filepath.Join(filepath.Dir(goModPath), "go.sum")))}
	var out []string
	for _, candidate := range candidates {
		if strings.Contains(diff, filepath.Base(candidate)) {
			out = append(out, candidate)
		}
	}
	if len(out) == 0 {
		out = []string{candidates[0]}
	}
	return out
}

func printFreshnessReport(report freshnessReport) error {
	status := "clean"
	if !report.Clean {
		status = "needs attention"
	}
	lines := []string{
		fmt.Sprintf("Status: %s", status),
		fmt.Sprintf("Mode: %s", report.Mode),
		fmt.Sprintf("Surfaces checked: %d", report.Summary.Checked),
		fmt.Sprintf("Stale: %d", report.Summary.Stale),
		fmt.Sprintf("Errors: %d", report.Summary.Errors),
		fmt.Sprintf("Needs download: %d", report.Summary.NeedsDownload),
	}
	var results []string
	for _, surface := range report.Surfaces {
		if surface.Status == "clean" {
			continue
		}
		results = append(results, fmt.Sprintf("%s/%s: %s %s", surface.Scenario, surface.Surface, surface.Status, strings.Join(surface.DiffPaths, ", ")))
	}
	hints := freshnessRetrievalHints(report)
	return support.PrintList(false, cliapp.ListReport{
		Summary:        lines,
		ResultsHeading: "Impacted Surfaces",
		Results:        results,
		RetrievalHints: hints,
	}, nil)
}

func freshnessRetrievalHints(report freshnessReport) []string {
	var hints []string
	for _, action := range report.NextActions {
		if strings.TrimSpace(action.Command) != "" {
			hints = append(hints, action.Command)
		}
	}
	hints = append(hints, fmt.Sprintf("%s freshness --%s --json", support.AppName, report.Mode))
	return hints
}

func reportHasMissingLocalReplaceError(report freshnessReport) bool {
	for _, surface := range report.Surfaces {
		if surface.Status == "error" && isMissingLocalReplaceError(surface.Error) {
			return true
		}
	}
	return false
}

func isMissingLocalReplaceError(message string) bool {
	message = strings.ToLower(message)
	return strings.Contains(message, "github.com/vrooli/") &&
		strings.Contains(message, "go.mod at revision v0.0.0") &&
		strings.Contains(message, "repository not found")
}

func resolveRepoRoot(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return filepath.Abs(explicit)
	}
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	out, err := cmd.Output()
	if err != nil {
		wd, wdErr := os.Getwd()
		if wdErr != nil {
			return "", err
		}
		return wd, nil
	}
	return filepath.Clean(strings.TrimSpace(string(out))), nil
}

func compactStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func mustRel(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return rel
}

func _ensureFreshnessReportJSONShape(report freshnessReport) ([]byte, error) {
	return json.Marshal(report)
}
