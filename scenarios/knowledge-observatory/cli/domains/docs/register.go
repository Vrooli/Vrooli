package docs

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"

	"knowledge-observatory/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"

	kov1 "github.com/vrooli/vrooli/packages/proto/gen/go/knowledge-observatory/v1"
	kov1connect "github.com/vrooli/vrooli/packages/proto/gen/go/knowledge-observatory/v1/knowledgeobservatoryv1connect"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type FileSearchRequest struct {
	Pattern        string `json:"pattern"`
	Scope          string `json:"scope,omitempty"`
	Scenario       string `json:"scenario,omitempty"`
	BasePath       string `json:"base_path,omitempty"`
	Limit          int    `json:"limit,omitempty"`
	IncludeContent bool   `json:"include_content,omitempty"`
}

type TextSearchRequest struct {
	Query         string   `json:"query"`
	Scope         string   `json:"scope,omitempty"`
	Scenario      string   `json:"scenario,omitempty"`
	BasePath      string   `json:"base_path,omitempty"`
	FileTypes     []string `json:"file_types,omitempty"`
	CaseSensitive bool     `json:"case_sensitive,omitempty"`
	Limit         int      `json:"limit,omitempty"`
	ContextLines  int      `json:"context_lines,omitempty"`
}

type DeepSearchRequest struct {
	Query          string `json:"query"`
	Scope          string `json:"scope,omitempty"`
	Scenario       string `json:"scenario,omitempty"`
	BasePath       string `json:"base_path,omitempty"`
	MaxResults     int    `json:"max_results,omitempty"`
	FollowRefs     *bool  `json:"follow_refs,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
}

type DeepSearchJob struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type AddEntryRequest struct {
	Title  string `json:"title"`
	Body   string `json:"body,omitempty"`
	Author string `json:"author,omitempty"`
	Status string `json:"status,omitempty"`
}

type ResetRequest struct {
	Path           string `json:"path"`
	MaxAgeDays     int    `json:"max_age_days,omitempty"`
	KeepMinEntries int    `json:"keep_min_entries,omitempty"`
	PreviewOnly    bool   `json:"preview_only,omitempty"`
}

type HealRequest struct {
	ScenarioName string   `json:"scenario_name"`
	Issues       []string `json:"issues,omitempty"`
	AutoApprove  bool     `json:"auto_approve,omitempty"`
	DryRun       bool     `json:"dry_run,omitempty"`
}

type HealJob struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type AutoFixRequest struct {
	DryRun bool `json:"dry_run,omitempty"`
}

type AutoFixResponse struct {
	ScenarioName string           `json:"scenario_name"`
	Moved        []AutoFixMoved   `json:"moved"`
	Skipped      []AutoFixSkipped `json:"skipped"`
	HealthBefore float64          `json:"health_before"`
	HealthAfter  float64          `json:"health_after"`
	DryRun       bool             `json:"dry_run"`
}

type AutoFixMoved struct {
	FromPath string `json:"from_path"`
	ToPath   string `json:"to_path"`
	DocType  string `json:"doc_type"`
}

type AutoFixSkipped struct {
	FromPath string `json:"from_path"`
	ToPath   string `json:"to_path"`
	DocType  string `json:"doc_type"`
	Reason   string `json:"reason"`
}

type TemplateListItem struct {
	DocType      string `json:"doc_type"`
	ExpectedPath string `json:"expected_path"`
	Purpose      string `json:"purpose"`
}

type TemplateDetailResponse struct {
	DocType      string `json:"doc_type"`
	ExpectedPath string `json:"expected_path"`
	Purpose      string `json:"purpose"`
	Content      string `json:"content"`
}

func Register(deps support.Dependencies) cliapp.CommandGroup {
	return cliapp.CommandGroup{
		Title: "Documentation",
		Commands: []cliapp.Command{
			{Name: "docs", NeedsAPI: true, Description: "Documentation explorer commands", Run: func(args []string) error {
				return run(deps, args)
			}},
		},
	}
}

func Usage() string {
	return `Usage: docs <subcommand> [options]

Subcommands:
  read          Read a scenario doc by type
  add           Add an entry to any manifest-declared append log
  view          View a doc by file path
  search-files  Find files by glob pattern
  search-text   Full-text search across docs
  search-deep   Semantic deep search
  scenarios     List all scenarios with doc stats
  tree          Show doc tree for a scenario
  health        Check documentation health
  validate-diagrams  Validate Mermaid diagrams in Markdown
  audit         Run comprehensive documentation audit
  heal          Auto-fix documentation health issues (agent)
  heal-status   Check heal job status
  autofix       Quick-fix misplaced docs (deterministic, no agent)
  fix-placeholders  Quote unquoted <...> placeholders in command snippets (deterministic, no agent)
  reset         Clean up stale entries
  stats         Show read/write/reset stats
  templates     List available document templates
  template      Get a document template by type

Run 'docs <subcommand> --help' for subcommand-specific flags.`
}

func run(deps support.Dependencies, args []string) error {
	if len(args) == 0 {
		fmt.Fprintln(os.Stdout, Usage())
		return nil
	}
	subcommand := strings.TrimSpace(args[0])
	switch subcommand {
	case "help", "--help", "-help", "-h":
		fmt.Fprintln(os.Stdout, Usage())
		return nil
	case "search-files":
		return searchFiles(deps, args[1:])
	case "search-text":
		return searchText(deps, args[1:])
	case "search-deep":
		return searchDeep(deps, args[1:])
	case "scenarios":
		return scenarios(deps, args[1:])
	case "tree":
		return tree(deps, args[1:])
	case "health":
		return health(deps, args[1:])
	case "validate-diagrams":
		return validateDiagrams(deps, args[1:])
	case "view":
		return view(deps, args[1:])
	case "reset":
		return reset(deps, args[1:])
	case "heal":
		return heal(deps, args[1:])
	case "heal-status":
		return healStatus(deps, args[1:])
	case "autofix":
		return autoFix(deps, args[1:])
	case "fix-placeholders":
		return fixPlaceholders(deps, args[1:])
	case "read":
		return read(deps, args[1:])
	case "add":
		return add(deps, args[1:])
	case "stats":
		return stats(deps, args[1:])
	case "templates":
		return templates(deps, args[1:])
	case "template":
		return template(deps, args[1:])
	case "audit":
		return audit(deps, args[1:])
	default:
		return fmt.Errorf("unknown docs subcommand: %s\n\n%s", subcommand, Usage())
	}
}

func validateDiagrams(deps support.Dependencies, args []string) error {
	args, jsonFromPositional := support.StripBoolFlag(args, "--json")
	fs := flag.NewFlagSet("docs validate-diagrams", flag.ContinueOnError)
	path := fs.String("path", "", "Markdown file to validate (reads stdin when omitted)")
	jsonOut := fs.Bool("json", false, "Output raw JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	content := ""
	source := "stdin"
	if p := strings.TrimSpace(*path); p != "" {
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		content = string(body)
		source = p
	} else {
		body, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		content = string(body)
	}
	httpClient, baseURL := cliapp.NewConnectHTTPClient(deps.ScenarioApp())
	if strings.TrimSpace(baseURL) == "" {
		return fmt.Errorf("knowledge-observatory API base URL is empty")
	}
	client := kov1connect.NewKnowledgeObservatoryServiceClient(httpClient, baseURL, connect.WithProtoJSON())
	resp, err := client.ValidateMarkdownDiagrams(context.Background(), connect.NewRequest(&kov1.ValidateMarkdownDiagramsRequest{Content: content, SourceLabel: &source}))
	if err != nil {
		return fmt.Errorf("ValidateMarkdownDiagrams RPC failed: %w", err)
	}
	if *jsonOut || jsonFromPositional {
		body, err := protojson.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(resp.Msg)
		if err != nil {
			return err
		}
		fmt.Println(string(body))
	} else {
		fmt.Printf("Engine: %s\n", resp.Msg.GetEngine())
		for _, finding := range resp.Msg.GetFindings() {
			fmt.Printf("%s:%d [%s] %s\n", finding.GetPath(), finding.GetLine(), finding.GetCode(), finding.GetMessage())
		}
	}
	for _, finding := range resp.Msg.GetFindings() {
		if finding.GetCode() == "mermaid_invalid" {
			return fmt.Errorf("invalid Mermaid diagram")
		}
	}
	return nil
}

func searchFiles(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs search-files", flag.ContinueOnError)
	pattern := fs.String("pattern", "", "Glob pattern (e.g. **/README.md)")
	scope := fs.String("scope", "", "Scope: global, scenario, or path")
	scenario := fs.String("scenario", "", "Scenario name (required for scope=scenario)")
	basePath := fs.String("base-path", "", "Base path (required for scope=path)")
	limit := fs.Int("limit", 0, "Maximum number of results")
	includeContent := fs.Bool("include-content", false, "Include content preview")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	patternValue := strings.TrimSpace(*pattern)
	if patternValue == "" {
		patternValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if patternValue == "" {
		return fmt.Errorf("usage: docs search-files <pattern> [--scope=global|scenario|path] [--scenario=name] [--base-path=path] [--limit=N] [--include-content]")
	}

	req := FileSearchRequest{
		Pattern:        patternValue,
		Scope:          strings.TrimSpace(*scope),
		Scenario:       strings.TrimSpace(*scenario),
		BasePath:       strings.TrimSpace(*basePath),
		IncludeContent: *includeContent,
	}
	if *limit > 0 {
		req.Limit = *limit
	}
	return printJSON(deps.ScenarioApp().Request("POST", "/docs/search/files", nil, req))
}

func searchText(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs search-text", flag.ContinueOnError)
	query := fs.String("query", "", "Text query (regex supported)")
	scope := fs.String("scope", "", "Scope: global, scenario, or path")
	scenario := fs.String("scenario", "", "Scenario name (required for scope=scenario)")
	basePath := fs.String("base-path", "", "Base path (required for scope=path)")
	fileTypes := fs.String("file-types", "", "Comma-separated file extensions")
	caseSensitive := fs.Bool("case-sensitive", false, "Case-sensitive search")
	limit := fs.Int("limit", 0, "Maximum number of results")
	contextLines := fs.Int("context-lines", 0, "Lines of context before/after matches")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	queryValue := strings.TrimSpace(*query)
	if queryValue == "" {
		queryValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if queryValue == "" {
		return fmt.Errorf("usage: docs search-text <query> [--scope=global|scenario|path] [--scenario=name] [--base-path=path] [--file-types=md,txt] [--case-sensitive] [--limit=N] [--context-lines=N]")
	}

	req := TextSearchRequest{
		Query:         queryValue,
		Scope:         strings.TrimSpace(*scope),
		Scenario:      strings.TrimSpace(*scenario),
		BasePath:      strings.TrimSpace(*basePath),
		FileTypes:     support.SplitCSV(*fileTypes),
		CaseSensitive: *caseSensitive,
		ContextLines:  *contextLines,
	}
	if *limit > 0 {
		req.Limit = *limit
	}
	return printJSON(deps.ScenarioApp().Request("POST", "/docs/search/text", nil, req))
}

func searchDeep(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs search-deep", flag.ContinueOnError)
	query := fs.String("query", "", "Deep search query")
	scope := fs.String("scope", "", "Scope: global, scenario, or path")
	scenario := fs.String("scenario", "", "Scenario name (required for scope=scenario)")
	basePath := fs.String("base-path", "", "Base path (required for scope=path)")
	maxResults := fs.Int("max-results", 0, "Maximum number of results (default 10)")
	followRefs := fs.Bool("follow-refs", true, "Follow documentation references")
	timeoutSeconds := fs.Int("timeout-seconds", 0, "Agent timeout in seconds")
	wait := fs.Bool("wait", true, "Wait for results to complete")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}

	queryValue := strings.TrimSpace(*query)
	if queryValue == "" {
		queryValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if queryValue == "" {
		return fmt.Errorf("usage: docs search-deep <query> [--scope=global|scenario|path] [--scenario=name] [--base-path=path] [--max-results=N] [--follow-refs] [--timeout-seconds=N] [--wait]")
	}

	req := DeepSearchRequest{
		Query:          queryValue,
		Scope:          strings.TrimSpace(*scope),
		Scenario:       strings.TrimSpace(*scenario),
		BasePath:       strings.TrimSpace(*basePath),
		FollowRefs:     followRefs,
		TimeoutSeconds: *timeoutSeconds,
	}
	if *maxResults > 0 {
		req.MaxResults = *maxResults
	}

	body, err := deps.ScenarioApp().Request("POST", "/docs/search/deep", nil, req)
	if err != nil {
		return err
	}
	if !*wait {
		cliutil.PrintJSON(body)
		return nil
	}

	var job DeepSearchJob
	if err := json.Unmarshal(body, &job); err != nil {
		return fmt.Errorf("failed to decode job: %w", err)
	}
	if job.JobID == "" {
		return fmt.Errorf("missing job id in response")
	}
	if job.Status == "completed" || job.Status == "failed" {
		cliutil.PrintJSON(body)
		return nil
	}

	timeout := time.Duration(*timeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	deadline := time.Now().Add(timeout + 5*time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		statusBody, err := deps.ScenarioApp().Request("GET", fmt.Sprintf("/docs/search/deep/%s", job.JobID), nil, nil)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(statusBody, &job); err != nil {
			return fmt.Errorf("failed to decode job status: %w", err)
		}
		if job.Status == "completed" || job.Status == "failed" {
			cliutil.PrintJSON(statusBody)
			return nil
		}
	}
	return fmt.Errorf("deep search timed out before completion")
}

func scenarios(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs scenarios", flag.ContinueOnError)
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	return printJSON(deps.ScenarioApp().Request("GET", "/scenarios", nil, nil))
}

func tree(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs tree", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Scenario name")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	scenarioValue := strings.TrimSpace(*scenario)
	if scenarioValue == "" {
		scenarioValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if scenarioValue == "" {
		return fmt.Errorf("usage: docs tree <scenario> [--scenario=name]")
	}
	return printJSON(deps.ScenarioApp().Request("GET", fmt.Sprintf("/scenarios/%s/docs", scenarioValue), nil, nil))
}

func health(deps support.Dependencies, args []string) error {
	args, jsonFromPositional := support.StripBoolFlag(args, "--json")
	fs := flag.NewFlagSet("docs health", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Scenario name")
	scope := fs.String("scope", "", "Scope: scenario (default), path (containing scenario), or path-exact (requested path only)")
	path := fs.String("path", "", "Docs path to scan for path or path-exact scope (absolute or repo-relative)")
	checks := fs.String("checks", "", "Comma-separated checks to run (structure,content,links,refs,commands,manifest,numbers,assertions); default all applicable")
	jsonOut := fs.Bool("json", false, "Output raw JSON")
	strictExternal := fs.Bool("strict-external-links", false, "Treat external link failures as failures (overrides server default)")
	requireRegistered := fs.Bool("require-all-docs-registered", false, "Fail when scenario docs are missing from docs/manifest.json")
	skipExternal := fs.Bool("skip-external-links", false, "Skip external link probing entirely (offline mode)")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	scenarioValue := strings.TrimSpace(*scenario)
	scopeValue := strings.ToLower(strings.TrimSpace(*scope))
	pathValue := strings.TrimSpace(*path)
	if scenarioValue == "" && scopeValue != "path" && scopeValue != "path-exact" && pathValue == "" {
		scenarioValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if scopeValue == "path" || scopeValue == "path-exact" || pathValue != "" {
		if pathValue == "" {
			return fmt.Errorf("usage: docs health --scope=path|path-exact --path <dir|file> [--checks=...] [--json]")
		}
		if scopeValue == "" {
			scopeValue = "path"
		}
	} else if scenarioValue == "" {
		return fmt.Errorf("usage: docs health <scenario> [--scenario=name] [--scope=path|path-exact --path=DIR] [--checks=structure,content,links,refs,commands,manifest,numbers,assertions] [--strict-external-links] [--require-all-docs-registered] [--skip-external-links] [--json]")
	}

	httpClient, baseURL := cliapp.NewConnectHTTPClient(deps.ScenarioApp())
	if strings.TrimSpace(baseURL) == "" {
		return fmt.Errorf("knowledge-observatory API base URL is empty — start the scenario or pass --api-base")
	}
	client := kov1connect.NewKnowledgeObservatoryServiceClient(httpClient, baseURL)

	req := &kov1.DocHealthRequest{ScenarioName: scenarioValue}
	if scopeValue != "" {
		req.Scope = &scopeValue
	}
	if pathValue != "" {
		req.Path = &pathValue
	}
	if checkList := support.SplitCSV(*checks); len(checkList) > 0 {
		req.Checks = checkList
	}
	if isFlagSet(fs, "strict-external-links") {
		v := *strictExternal
		req.StrictExternalLinks = &v
	}
	if isFlagSet(fs, "require-all-docs-registered") {
		v := *requireRegistered
		req.RequireAllDocsRegistered = &v
	}
	if isFlagSet(fs, "skip-external-links") {
		v := *skipExternal
		req.SkipExternalLinks = &v
	}

	resp, err := client.DocHealth(context.Background(), connect.NewRequest(req))
	if err != nil {
		return fmt.Errorf("DocHealth RPC failed: %w", err)
	}
	if *jsonOut || jsonFromPositional {
		body, err := protojson.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(resp.Msg)
		if err != nil {
			return err
		}
		fmt.Println(string(body))
		return nil
	}
	fmt.Print(RenderHealthReport(protoToHealthResponse(resp.Msg), scenarioValue))
	return nil
}

func isFlagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

func view(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs view", flag.ContinueOnError)
	path := fs.String("path", "", "Document path")
	format := fs.String("format", "raw", "Output format: raw (default, content only) or json (full response)")
	jsonOut := fs.Bool("json", false, "Output full JSON response (shorthand for --format json)")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	pathValue := strings.TrimSpace(*path)
	if pathValue == "" {
		pathValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if pathValue == "" {
		return fmt.Errorf("usage: docs view <path> [--format=raw|json] [--json]")
	}
	wantJSON := *jsonOut || strings.TrimSpace(*format) == "json"
	query := url.Values{}
	query.Set("path", pathValue)
	if !wantJSON {
		if formatValue := strings.TrimSpace(*format); formatValue != "" {
			query.Set("format", formatValue)
		}
	}
	body, err := deps.ScenarioApp().Request("GET", "/docs/content", query, nil)
	if err != nil {
		return err
	}
	if wantJSON {
		cliutil.PrintJSON(body)
		return nil
	}
	return printDocContent(body)
}

func reset(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs reset", flag.ContinueOnError)
	path := fs.String("path", "", "Document path")
	maxAgeDays := fs.Int("max-age-days", 0, "Remove entries older than N days")
	keepMin := fs.Int("keep-min-entries", 0, "Always keep at least N entries")
	preview := fs.Bool("preview", false, "Preview changes without writing")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	pathValue := strings.TrimSpace(*path)
	if pathValue == "" {
		pathValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if pathValue == "" {
		return fmt.Errorf("usage: docs reset <path> [--max-age-days=N] [--keep-min-entries=N] [--preview]")
	}
	req := ResetRequest{Path: pathValue, MaxAgeDays: *maxAgeDays, KeepMinEntries: *keepMin, PreviewOnly: *preview}
	return printJSON(deps.ScenarioApp().Request("POST", "/docs/reset", nil, req))
}

func heal(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs heal", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Scenario name")
	issues := fs.String("issues", "", "Comma-separated issue labels")
	autoApprove := fs.Bool("auto-approve", false, "Auto-approve if health improves")
	dryRun := fs.Bool("dry-run", false, "Preview only (no apply)")
	wait := fs.Bool("wait", false, "Wait for job completion")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	scenarioValue := strings.TrimSpace(*scenario)
	if scenarioValue == "" {
		scenarioValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if scenarioValue == "" {
		return fmt.Errorf("usage: docs heal <scenario> [--issues=label1,label2] [--auto-approve] [--dry-run] [--wait]")
	}

	req := HealRequest{ScenarioName: scenarioValue, Issues: support.SplitCSV(*issues), AutoApprove: *autoApprove, DryRun: *dryRun}
	body, err := deps.ScenarioApp().Request("POST", fmt.Sprintf("/scenarios/%s/docs/heal", scenarioValue), nil, req)
	if err != nil {
		return err
	}
	if !*wait {
		cliutil.PrintJSON(body)
		return nil
	}

	var job HealJob
	if err := json.Unmarshal(body, &job); err != nil {
		return err
	}
	if job.JobID == "" {
		return fmt.Errorf("healing job id missing")
	}
	for {
		statusBody, err := deps.ScenarioApp().Request("GET", fmt.Sprintf("/docs/heal/%s", job.JobID), nil, nil)
		if err != nil {
			return err
		}
		var status HealJob
		if err := json.Unmarshal(statusBody, &status); err != nil {
			return err
		}
		if status.Status != "pending" && status.Status != "running" {
			cliutil.PrintJSON(statusBody)
			return nil
		}
		time.Sleep(2 * time.Second)
	}
}

func healStatus(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs heal-status", flag.ContinueOnError)
	jobID := fs.String("job-id", "", "Healing job ID")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	jobValue := strings.TrimSpace(*jobID)
	if jobValue == "" {
		jobValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if jobValue == "" {
		return fmt.Errorf("usage: docs heal-status <job_id>")
	}
	return printJSON(deps.ScenarioApp().Request("GET", fmt.Sprintf("/docs/heal/%s", jobValue), nil, nil))
}

func autoFix(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs autofix", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Scenario name")
	dryRun := fs.Bool("dry-run", false, "Preview only (no moves)")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	scenarioValue := strings.TrimSpace(*scenario)
	if scenarioValue == "" {
		scenarioValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if scenarioValue == "" {
		return fmt.Errorf("usage: docs autofix <scenario> [--dry-run]")
	}
	body, err := deps.ScenarioApp().Request("POST", fmt.Sprintf("/scenarios/%s/docs/autofix", scenarioValue), nil, AutoFixRequest{DryRun: *dryRun})
	if err != nil {
		return err
	}

	var result AutoFixResponse
	if err := json.Unmarshal(body, &result); err != nil {
		cliutil.PrintJSON(body)
		return nil
	}

	if *dryRun {
		fmt.Println("Dry run — no files were moved.")
	}
	if len(result.Moved) > 0 {
		fmt.Printf("Moved %d file(s):\n", len(result.Moved))
		for _, move := range result.Moved {
			fmt.Printf("  %s → %s\n", move.FromPath, move.ToPath)
		}
	}
	if len(result.Skipped) > 0 {
		fmt.Printf("Skipped %d file(s):\n", len(result.Skipped))
		for _, skipped := range result.Skipped {
			fmt.Printf("  %s → %s (%s)\n", skipped.FromPath, skipped.ToPath, skipped.Reason)
		}
	}
	if len(result.Moved) == 0 && len(result.Skipped) == 0 {
		fmt.Println("No misplaced docs to fix.")
	}
	fmt.Printf("Health: %.0f%% → %.0f%%\n", result.HealthBefore*100, result.HealthAfter*100)
	return nil
}

// fixPlaceholders is a thin wrapper over the shared scenario-validation Fix
// RPC scoped to the placeholder_style rule: PreviewFix for --dry-run, ApplyFix
// otherwise. The server computes and applies the byte-exact edits; the CLI
// only renders the returned candidates as a unified diff.
func fixPlaceholders(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs fix-placeholders", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Scenario name")
	dryRun := fs.Bool("dry-run", false, "Preview the unified diff without writing")
	jsonOut := fs.Bool("json", false, "Output raw JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	scenarioValue := strings.TrimSpace(*scenario)
	if scenarioValue == "" {
		scenarioValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if scenarioValue == "" {
		return fmt.Errorf("usage: docs fix-placeholders <scenario> [--dry-run] [--json]")
	}

	httpClient, baseURL := cliapp.NewConnectHTTPClient(deps.ScenarioApp())
	if strings.TrimSpace(baseURL) == "" {
		return fmt.Errorf("knowledge-observatory API base URL is empty — start the scenario or pass --api-base")
	}
	client := scenariovalidationv1connect.NewScenarioValidationServiceClient(httpClient, baseURL)
	req := connect.NewRequest(&scenariovalidationv1.FixRequest{
		Scenario: scenarioValue,
		RuleIds:  []string{"placeholder_style"},
	})
	var resp *connect.Response[scenariovalidationv1.FixResponse]
	var err error
	if *dryRun {
		resp, err = client.PreviewFix(context.Background(), req)
	} else {
		resp, err = client.ApplyFix(context.Background(), req)
	}
	if err != nil {
		return fmt.Errorf("placeholder fix RPC failed: %w", err)
	}
	if *jsonOut {
		body, err := protojson.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(resp.Msg)
		if err != nil {
			return err
		}
		fmt.Println(string(body))
		return nil
	}

	if *dryRun {
		fmt.Println("Dry run — no files were written.")
	}
	candidates := resp.Msg.GetCandidates()
	if len(candidates) == 0 {
		fmt.Println("No unquoted placeholders to fix.")
	}
	for _, c := range candidates {
		fmt.Printf("%s: %s\n", c.GetFilePath(), c.GetDescription())
		fmt.Print(renderBeforeAfterDiff(c.GetFilePath(), c.GetBefore(), c.GetAfter()))
	}
	for _, m := range resp.Msg.GetMessages() {
		fmt.Println(m)
	}
	return nil
}

// renderBeforeAfterDiff renders a minimal unified diff (one hunk per changed
// line) from full before/after file contents.
func renderBeforeAfterDiff(path, before, after string) string {
	beforeLines := strings.Split(before, "\n")
	afterLines := strings.Split(after, "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", path, path)
	n := len(beforeLines)
	if len(afterLines) < n {
		n = len(afterLines)
	}
	for i := 0; i < n; i++ {
		if beforeLines[i] != afterLines[i] {
			fmt.Fprintf(&b, "@@ -%d +%d @@\n-%s\n+%s\n", i+1, i+1, beforeLines[i], afterLines[i])
		}
	}
	return b.String()
}

func read(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs read", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Scenario name")
	doc := fs.String("doc", "", "Document type")
	format := fs.String("format", "raw", "Output format: raw (default, content only) or json (full response)")
	jsonOut := fs.Bool("json", false, "Output full JSON response (shorthand for --format json)")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	scenarioValue := strings.TrimSpace(*scenario)
	docValue := strings.TrimSpace(*doc)
	positional := fs.Args()
	if scenarioValue == "" && len(positional) > 0 {
		scenarioValue = strings.TrimSpace(positional[0])
		positional = positional[1:]
	}
	if docValue == "" && len(positional) > 0 {
		docValue = strings.TrimSpace(positional[0])
	}
	if scenarioValue == "" || docValue == "" {
		return fmt.Errorf("usage: docs read <scenario> <type> [--format=raw|json] [--json]")
	}
	wantJSON := *jsonOut || strings.TrimSpace(*format) == "json"
	query := url.Values{}
	if !wantJSON {
		if formatValue := strings.TrimSpace(*format); formatValue != "" {
			query.Set("format", formatValue)
		}
	}
	body, err := deps.ScenarioApp().Request("GET", fmt.Sprintf("/scenarios/%s/docs/%s/content", scenarioValue, docValue), query, nil)
	if err != nil {
		return err
	}
	if wantJSON {
		cliutil.PrintJSON(body)
		return nil
	}
	return printDocContent(body)
}

func add(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs add", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Scenario name")
	doc := fs.String("doc", "", "Document identifier or alias with append-log support")
	title := fs.String("title", "", "Entry title (required)")
	body := fs.String("body", "", "Entry body/notes")
	author := fs.String("author", "", "Author when supported by the document log format")
	status := fs.String("status", "", "Status when supported by the document log format")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	scenarioValue := strings.TrimSpace(*scenario)
	docValue := strings.TrimSpace(*doc)
	titleValue := strings.TrimSpace(*title)
	if scenarioValue == "" || docValue == "" || titleValue == "" {
		return fmt.Errorf("usage: docs add --scenario <name> --doc <type> --title \"...\" [--body \"...\"] [--author \"...\"] [--status \"...\"]")
	}
	req := AddEntryRequest{Title: titleValue, Body: strings.TrimSpace(*body), Author: strings.TrimSpace(*author), Status: strings.TrimSpace(*status)}
	return printJSON(deps.ScenarioApp().Request("POST", fmt.Sprintf("/scenarios/%s/docs/%s/entries", scenarioValue, docValue), nil, req))
}

func stats(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs stats", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Filter by scenario name")
	doc := fs.String("doc", "", "Filter by document type")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	query := url.Values{}
	if s := strings.TrimSpace(*scenario); s != "" {
		query.Set("scenario", s)
	}
	if d := strings.TrimSpace(*doc); d != "" {
		query.Set("doc_type", d)
	}
	return printJSON(deps.ScenarioApp().Request("GET", "/docs/stats", query, nil))
}

func templates(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs templates", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output raw JSON")
	templateID := fs.String("template", "", "Scenario template id (defaults to react-vite)")
	scenario := fs.String("scenario", "", "Scenario name used to select its source template")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	query := url.Values{}
	if value := strings.TrimSpace(*templateID); value != "" {
		query.Set("template", value)
	}
	if value := strings.TrimSpace(*scenario); value != "" {
		query.Set("scenario", value)
	}
	body, err := deps.ScenarioApp().Request("GET", "/docs/templates", query, nil)
	if err != nil {
		return err
	}
	if *jsonOut {
		cliutil.PrintJSON(body)
		return nil
	}
	var items []TemplateListItem
	if err := json.Unmarshal(body, &items); err != nil {
		cliutil.PrintJSON(body)
		return nil
	}
	for _, item := range items {
		fmt.Printf("%-20s %s\n", item.DocType, item.Purpose)
	}
	return nil
}

func template(deps support.Dependencies, args []string) error {
	fs := flag.NewFlagSet("docs template", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output full JSON response")
	templateID := fs.String("template", "", "Scenario template id (defaults to react-vite)")
	scenario := fs.String("scenario", "", "Scenario name used to select its source template")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	docType := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if docType == "" {
		return fmt.Errorf("usage: docs template <type> [--template=react-vite|--scenario=name] [--json]")
	}
	query := url.Values{}
	if value := strings.TrimSpace(*templateID); value != "" {
		query.Set("template", value)
	}
	if value := strings.TrimSpace(*scenario); value != "" {
		query.Set("scenario", value)
	}
	body, err := deps.ScenarioApp().Request("GET", fmt.Sprintf("/docs/templates/%s", docType), query, nil)
	if err != nil {
		return err
	}
	if *jsonOut {
		cliutil.PrintJSON(body)
		return nil
	}
	var detail TemplateDetailResponse
	if err := json.Unmarshal(body, &detail); err != nil {
		cliutil.PrintJSON(body)
		return nil
	}
	fmt.Print(detail.Content)
	return nil
}

func audit(deps support.Dependencies, args []string) error {
	args, jsonFromPositional := support.StripBoolFlag(args, "--json")
	fs := flag.NewFlagSet("docs audit", flag.ContinueOnError)
	scenario := fs.String("scenario", "", "Scenario name")
	jsonOut := fs.Bool("json", false, "Output raw JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	scenarioValue := strings.TrimSpace(*scenario)
	if scenarioValue == "" {
		scenarioValue = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if scenarioValue == "" {
		return fmt.Errorf("usage: docs audit <scenario> [--json]")
	}
	body, err := deps.ScenarioApp().Request("GET", fmt.Sprintf("/scenarios/%s/docs/audit", scenarioValue), nil, nil)
	if err != nil {
		return err
	}
	if *jsonOut || jsonFromPositional {
		cliutil.PrintJSON(body)
		return nil
	}
	var result AuditResponse
	if err := json.Unmarshal(body, &result); err != nil {
		cliutil.PrintJSON(body)
		return nil
	}
	fmt.Print(RenderAuditReport(result, scenarioValue))
	return nil
}

func printJSON(body []byte, err error) error {
	if err != nil {
		return err
	}
	cliutil.PrintJSON(body)
	return nil
}

func printDocContent(body []byte) error {
	var doc struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		cliutil.PrintJSON(body)
		return nil
	}
	fmt.Print(doc.Content)
	return nil
}
