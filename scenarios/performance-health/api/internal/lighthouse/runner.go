package lighthouse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"

	"performance-health/internal/scenarioroot"
	"performance-health/internal/toolrun"
)

const uiPortKey = "UI_PORT"

// CLIRunner resolves the scenario's served UI and measures the pages declared
// in .vrooli/lighthouse.json using a fresh sandboxed Chrome for each audit.
type CLIRunner struct {
	RepoRoot string

	// Resolve maps (scenario, path) → scenario root; nil uses the repo contract.
	Resolve func(scenario, path string) (string, error)

	// ResolveUIURL maps a scenario slug → its served UI base URL; nil uses the
	// discovery resolver against UI_PORT. An error means "no UI" (clean skip).
	ResolveUIURL func(ctx context.Context, scenario string) (string, error)

	// LookLighthouse returns the lighthouse invocation ("lighthouse" path or
	// "npx") or an error when neither is available; nil uses the default lookup.
	LookLighthouse func(ctx context.Context) (string, error)

	// RunAudit runs one Lighthouse audit for url and returns 0..1 category
	// scores keyed by category id; nil uses the real CLI. Accessibility scores are
	// retained as evidence but never independently gated by Lighthouse thresholds.
	RunAudit func(ctx context.Context, lighthouse, url string, options AuditOptions) (map[string]float64, error)

	// Reviewed loads need the measured URL and paint timing from the report.
	runReport func(ctx context.Context, lighthouse, url string, options AuditOptions) ([]byte, error)
}

var _ Runner = (*CLIRunner)(nil)

// Run scores a scenario's pages with Lighthouse, skipping cleanly when impossible.
func (r *CLIRunner) Run(ctx context.Context, scenario, path string) (Result, error) {
	return r.run(ctx, scenario, path, Selection{})
}

func (r *CLIRunner) run(ctx context.Context, scenario, path string, selection Selection) (Result, error) {
	route := selection.Path
	name := scenario
	if route != "" {
		name, _, _ = strings.Cut(scenario, "@")
	}
	root, err := r.resolveRoot(name, path)
	if err != nil {
		return Result{Scenario: scenario, Outcome: OutcomeSkipped, Reason: "could not resolve scenario root: " + err.Error()}, nil
	}
	if !hasUISurface(root) {
		return Result{Scenario: scenario, Outcome: OutcomeSkipped, Reason: "no browser UI surface"}, nil
	}

	cfg, err := loadConfig(root)
	if err != nil {
		return Result{Scenario: scenario, Outcome: OutcomeConfigurationInvalid, Reason: "invalid lighthouse config: " + err.Error()}, nil
	}
	if err := cfg.validateConfig(); err != nil {
		return Result{Scenario: scenario, Outcome: OutcomeConfigurationInvalid, Reason: err.Error()}, nil
	}

	if route != "" {
		cfg.Pages = slices.DeleteFunc(cfg.Pages, func(p pageConfig) bool { return p.Path != route })
		if len(cfg.Pages) != 1 {
			return Result{Scenario: scenario, Outcome: OutcomeConfigurationInvalid, Reason: "reviewed route must match exactly one declared Lighthouse page"}, nil
		}
	}
	baseURL, err := r.resolveUIURL(ctx, scenario)
	if err != nil || strings.TrimSpace(baseURL) == "" {
		return Result{Scenario: scenario, Outcome: OutcomeUnavailable, Reason: "no resolvable UI URL for scenario"}, nil
	}
	if route != "" {
		origin, ok := localUIOrigin(baseURL)
		if !ok {
			return Result{Scenario: scenario, Outcome: OutcomeFailed, Reason: "reviewed route requires a local HTTP UI port"}, nil
		}
		if selection.origin != "" && selection.origin != origin {
			return Result{Scenario: scenario, Outcome: OutcomeFailed, Reason: "reviewed URL does not match the scenario UI origin"}, nil
		}
		baseURL = origin
	}

	lh, err := r.lookLighthouse(ctx)
	if err != nil {
		return Result{Scenario: scenario, Outcome: OutcomeUnavailable, Reason: "lighthouse CLI not available"}, nil
	}

	categories := cfg.categories()
	if route != "" {
		page := cfg.Pages[0]
		return r.measureRoute(ctx, lh, scenario, baseURL, page, cfg.auditOptions(page, categories), selection.ColdLoads), nil
	}
	var pages []PageScore
	for _, page := range cfg.Pages {
		url := joinURL(baseURL, page.Path)
		options := cfg.auditOptions(page, categories)
		scores, aerr := r.runAudit(ctx, lh, url, options)
		if aerr != nil {
			return Result{Scenario: scenario, Outcome: OutcomeUnavailable, Pages: pages, Reason: fmt.Sprintf("lighthouse audit unavailable for %s: %v", url, aerr)}, nil
		}
		pages = append(pages, scorePage(url, scores, page.Thresholds))
	}

	return Result{Scenario: scenario, Outcome: OutcomeScored, Pages: pages}, nil
}

// scorePage maps raw category scores onto a PageScore and records a violation
// for each category whose score falls below its configured error threshold.
func scorePage(url string, scores map[string]float64, thresholds map[string]threshold) PageScore {
	ps := PageScore{
		URL:           url,
		Performance:   scores["performance"],
		Accessibility: scores["accessibility"],
		BestPractices: scores["best-practices"],
		SEO:           scores["seo"],
	}
	for category, th := range thresholds {
		// Lighthouse accessibility remains useful observed evidence, but its
		// score is not an independent pass/fail judge. The unified experience
		// phase owns accessibility gating and reports not-evaluated when it has
		// no qualifying evidence.
		if category == "accessibility" {
			continue
		}
		score, ok := scores[category]
		if !ok {
			continue
		}
		switch {
		case th.Error > 0 && score < th.Error:
			v := fmt.Sprintf("%s %.2f < error %.2f", category, score, th.Error)
			ps.Violations = append(ps.Violations, v)
			ps.ErrorViolations = append(ps.ErrorViolations, v)
		case th.Warn > 0 && score < th.Warn:
			ps.Violations = append(ps.Violations, fmt.Sprintf("%s %.2f < warn %.2f", category, score, th.Warn))
		}
	}
	return ps
}

func (r *CLIRunner) resolveRoot(scenario, path string) (string, error) {
	if r.Resolve != nil {
		return r.Resolve(scenario, path)
	}
	return scenarioroot.Resolve(r.RepoRoot, scenario, path)
}

func (r *CLIRunner) resolveUIURL(ctx context.Context, scenario string) (string, error) {
	if r.ResolveUIURL != nil {
		return r.ResolveUIURL(ctx, scenario)
	}
	if strings.TrimSpace(scenario) == "" {
		return "", errors.New("scenario is required to resolve a UI URL")
	}
	return discovery.NewResolver(discovery.ResolverConfig{}).ResolveScenarioURL(ctx, scenario, uiPortKey)
}

func (r *CLIRunner) lookLighthouse(ctx context.Context) (string, error) {
	if r.LookLighthouse != nil {
		return r.LookLighthouse(ctx)
	}
	return defaultLookLighthouse(ctx)
}

func (r *CLIRunner) runAudit(ctx context.Context, lh, url string, options AuditOptions) (map[string]float64, error) {
	if r.RunAudit != nil {
		return r.RunAudit(ctx, lh, url, options)
	}
	return defaultRunAudit(ctx, lh, url, options)
}

// --- config (migrated shape from test-genie's .vrooli/lighthouse.json) ---

// AuditOptions carries the effective per-page settings to the CLI boundary.
// A page viewport overrides the global form factor. Lighthouse owns device
// defaults through --preset=desktop; explicit screen/throttling settings override
// those defaults instead of copying Lighthouse's evolving presets into Go.
type AuditOptions struct {
	Categories       []string
	SkipAudits       []string
	FormFactor       string
	ThrottlingMethod string
	ScreenEmulation  map[string]any
	Throttling       map[string]any
	ChromeFlags      []string
	Timeout          time.Duration
	// Set only by the reviewed load owner. Scenario files cannot supply it.
	proxyURL string
}

type config struct {
	Enabled       bool         `json:"enabled"`
	Pages         []pageConfig `json:"pages"`
	GlobalOptions *struct {
		Lighthouse *struct {
			Settings *struct {
				SkipAudits       []string       `json:"skipAudits"`
				OnlyCategories   []string       `json:"onlyCategories"`
				FormFactor       string         `json:"formFactor"`
				ThrottlingMethod string         `json:"throttlingMethod"`
				ScreenEmulation  map[string]any `json:"screenEmulation"`
				Throttling       map[string]any `json:"throttling"`
			} `json:"settings"`
		} `json:"lighthouse"`
		ChromeFlags []string `json:"chrome_flags"`
		TimeoutMS   int      `json:"timeout_ms"`
	} `json:"global_options"`
}

type pageConfig struct {
	ID         string               `json:"id"`
	Path       string               `json:"path"`
	Viewport   string               `json:"viewport"`
	Thresholds map[string]threshold `json:"thresholds"`
}

func (c config) auditOptions(page pageConfig, categories []string) AuditOptions {
	o := AuditOptions{
		Categories: categories, Timeout: 120 * time.Second,
		ChromeFlags: []string{"--headless", "--disable-gpu"},
	}
	if g := c.GlobalOptions; g != nil {
		if len(g.ChromeFlags) > 0 {
			o.ChromeFlags, _ = browserFlags(g.ChromeFlags)
		}
		if g.TimeoutMS > 0 {
			o.Timeout = time.Duration(g.TimeoutMS) * time.Millisecond
		}
		if g.Lighthouse != nil && g.Lighthouse.Settings != nil {
			s := g.Lighthouse.Settings
			o.FormFactor, o.ThrottlingMethod = s.FormFactor, s.ThrottlingMethod
			o.ScreenEmulation, o.Throttling = s.ScreenEmulation, s.Throttling
			o.SkipAudits = s.SkipAudits
		}
	}
	if page.Viewport != "" && page.Viewport != o.FormFactor {
		previous := o.FormFactor
		// Screen emulation belongs to the global device. A page selecting another
		// device must get that device's defaults, not a desktop screen on mobile.
		o.FormFactor = page.Viewport
		if previous != "" {
			o.ScreenEmulation = nil
			o.Throttling = nil
		}
	}
	return o
}

type threshold struct {
	Error float64 `json:"error"`
	Warn  float64 `json:"warn"`
}

func (c config) validateConfig() error {
	if !c.Enabled {
		return errors.New("lighthouse is disabled for a browser UI; only non-browser surfaces may opt out")
	}
	if len(c.Pages) == 0 {
		return errors.New("lighthouse pages are required for a browser UI")
	}
	if c.GlobalOptions != nil {
		if _, err := browserFlags(c.GlobalOptions.ChromeFlags); err != nil {
			return err
		}
	}
	for _, page := range c.Pages {
		o := c.auditOptions(page, c.categories())
		if o.FormFactor != "" && o.FormFactor != "desktop" && o.FormFactor != "mobile" {
			return fmt.Errorf("page %q has unsupported form factor %q", page.ID, o.FormFactor)
		}
		if o.ThrottlingMethod != "" && o.ThrottlingMethod != "simulate" && o.ThrottlingMethod != "devtools" && o.ThrottlingMethod != "provided" {
			return fmt.Errorf("page %q has unsupported throttling method %q", page.ID, o.ThrottlingMethod)
		}
	}
	return nil
}

func hasUISurface(root string) bool {
	info, err := os.Stat(filepath.Join(root, "ui", "package.json"))
	return err == nil && !info.IsDir()
}

func (c config) categories() []string {
	if c.GlobalOptions != nil && c.GlobalOptions.Lighthouse != nil &&
		c.GlobalOptions.Lighthouse.Settings != nil &&
		len(c.GlobalOptions.Lighthouse.Settings.OnlyCategories) > 0 {
		return c.GlobalOptions.Lighthouse.Settings.OnlyCategories
	}
	return []string{"performance", "accessibility", "best-practices", "seo"}
}

func loadConfig(root string) (config, error) {
	raw, err := os.ReadFile(filepath.Join(root, ".vrooli", "lighthouse.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return config{}, errors.New(".vrooli/lighthouse.json is missing")
		}
		return config{}, err
	}
	var cfg config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return config{}, err
	}
	return cfg, nil
}

// --- default CLI invocation ---

// defaultLookLighthouse locates the lighthouse CLI, falling back to npx, mirroring
// test-genie's resolution. Returns the invocation token or an error.
func defaultLookLighthouse(ctx context.Context) (string, error) {
	if path, err := exec.LookPath("lighthouse"); err == nil {
		return path, nil
	}
	if _, err := exec.LookPath("npx"); err == nil {
		probe, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if exec.CommandContext(probe, "npx", "--offline", "--no", "--", "lighthouse", "--version").Run() == nil {
			return "npx", nil
		}
		// npx exists but lighthouse is not pre-installed: do NOT auto-install in
		// an autonomous run — treat as absent so the runner skips cleanly.
		return "", errors.New("lighthouse not installed (npx present but no cached lighthouse)")
	}
	return "", errors.New("neither 'lighthouse' nor 'npx' found in PATH")
}

// defaultRunAudit shells the Lighthouse CLI once and returns 0..1 category scores.
func defaultRunAudit(ctx context.Context, lh, url string, options AuditOptions) (map[string]float64, error) {
	raw, err := runAuditReport(ctx, lh, url, options)
	if err != nil {
		return nil, err
	}
	return parseScores(raw)
}

func runAuditReport(ctx context.Context, lh, url string, options AuditOptions) ([]byte, error) {
	flags, err := browserFlags(options.ChromeFlags)
	if err != nil {
		return nil, err
	}
	if options.proxyURL != "" {
		flags = append(flags, "--proxy-server="+options.proxyURL, "--proxy-bypass-list=<-loopback>", "--disable-quic", "--disable-background-networking")
	}
	tmp, err := os.MkdirTemp("", "perf-health-lh-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "report")

	args := []string{
		url,
		"--output=json",
		"--output-path=" + out,
		"--chrome-flags=" + strings.Join(flags, " "),
		"--only-categories=" + strings.Join(options.Categories, ","),
	}

	if len(options.SkipAudits) > 0 {
		args = append(args, "--skip-audits="+strings.Join(options.SkipAudits, ","))
	}
	if options.FormFactor == "desktop" {
		args = append(args, "--preset=desktop")
	} else if options.FormFactor == "mobile" {
		args = append(args, "--form-factor=mobile")
	}
	if options.ThrottlingMethod != "" {
		args = append(args, "--throttling-method="+options.ThrottlingMethod)
	}
	for _, group := range []struct {
		name   string
		values map[string]any
	}{
		{"screenEmulation", options.ScreenEmulation}, {"throttling", options.Throttling},
	} {
		keys := make([]string, 0, len(group.values))
		for key := range group.values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := fmt.Sprint(group.values[key])
			args = append(args, "--"+group.name+"."+key+"="+value)
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, options.Timeout)
	defer cancel()
	var cmd *exec.Cmd
	if lh == "npx" {
		cmd = exec.CommandContext(runCtx, "npx", append([]string{"--offline", "--no", "--", "lighthouse"}, args...)...)
	} else {
		cmd = exec.CommandContext(runCtx, lh, args...)
	}
	if err := configureBrowser(cmd, tmp); err != nil {
		return nil, err
	}
	if err := toolrun.Run(cmd); err != nil {
		return nil, fmt.Errorf("lighthouse CLI: %w", err)
	}

	info, err := os.Lstat(out)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return nil, errors.New("missing or oversized Lighthouse report")
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		return nil, fmt.Errorf("read lighthouse output: %w", err)
	}
	if options.FormFactor != "" {
		var report struct {
			ConfigSettings struct {
				FormFactor string `json:"formFactor"`
			} `json:"configSettings"`
		}
		if err := json.Unmarshal(raw, &report); err != nil {
			return nil, fmt.Errorf("parse lighthouse settings: %w", err)
		}
		if report.ConfigSettings.FormFactor != options.FormFactor {
			return nil, fmt.Errorf("lighthouse measured %q instead of declared %q", report.ConfigSettings.FormFactor, options.FormFactor)
		}
	}
	return raw, nil
}

// parseScores extracts 0..1 category scores from a Lighthouse JSON report.
func parseScores(raw []byte) (map[string]float64, error) {
	var lhr auditReport
	if err := json.Unmarshal(raw, &lhr); err != nil {
		return nil, fmt.Errorf("parse lighthouse output: %w", err)
	}
	scores := make(map[string]float64, len(lhr.Categories))
	for id, c := range lhr.Categories {
		if c.Score != nil {
			scores[id] = *c.Score
		}
	}
	return scores, nil
}

func joinURL(base, path string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	path = strings.TrimSpace(path)
	if path == "" || path == "/" {
		return base + "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return base + path
}
