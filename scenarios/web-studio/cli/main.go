package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

const appName = "web-studio"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		printHelp()
		return nil
	}
	switch args[0] {
	case "lab":
		return cmdLab(args[1:])
	case "evidence":
		return cmdEvidence(args[1:])
	case "health":
		return cmdSimpleGet("/health", args[1:])
	case "overview":
		return cmdSimpleGet("/api/v1/overview", args[1:])
	case "reviews":
		return cmdSimpleGet("/api/v1/reviews", args[1:])
	case "review-payload":
		return cmdReviewPayload(args[1:])
	case "settings":
		return cmdSettings(args[1:])
	case "projects":
		return cmdProjects(args[1:])
	case "templates":
		return cmdTemplates(args[1:])
	case "init":
		return cmdInit(args[1:])
	case "works":
		return cmdWorks(args[1:])
	case "work":
		return cmdWork(args[1:])
	case "versions":
		return cmdVersions(args[1:])
	case "capture":
		return cmdCapture(args[1:])
	case "metrics":
		return cmdMetrics(args[1:])
	case "compare":
		return cmdCompare(args[1:])
	case "briefs":
		return cmdDesignBriefs(args[1:])
	case "brief":
		return cmdBrief(args[1:])
	case "inputs":
		return cmdInputs(args[1:])
	case "findings":
		return cmdFindings(args[1:])
	case "feedback":
		return cmdFeedback(args[1:])
	case "decisions":
		return cmdDecisions(args[1:])
	case "review-queue":
		return cmdReviewQueue(args[1:])
	case "quality":
		return cmdQuality(args[1:])
	case "seed":
		return cmdSeed(args[1:])
	case "version":
		return cmdVersion(args[1:])
	default:
		return fmt.Errorf("unknown command %q; run `web-studio help`", args[0])
	}
}

func printHelp() {
	fmt.Printf(`%s — design work studio CLI

Usage:
  web-studio health [--json]
  web-studio overview [--json]
  web-studio reviews [--json]
  web-studio review-payload <folder> [--work <id>] [--json]
  web-studio settings reviews|notifications get|set [options]
    reviews set: --enabled --notifications --sessions N --minutes-per-item N --max-minutes N
    notifications set: --created --updated --decisions
  web-studio projects list | create --name <name> [--description <text>]
  web-studio templates [--json]
  web-studio init <title> [--project <name>] [--id <slug>] [--target <target>] [--scope <key>] [--template presentation|review-shell|before-after|gallery]
  web-studio works list [--archived|--all] [--json] | create --title <title> [--project <id|name>] [--target <target>]
                     [--artifact html|component|image] [--scope full|page|pageset|component|componentset|oneoff]
  web-studio works resume <work-id> [--json]
  web-studio works sync [folder-id ...] [--root <dir>] [--dry-run] [--watch] [--interval 5] [--json]
  web-studio works submit <folder> [--work <id>] [--title <title>] [--project <name>] [--force]
  web-studio works archive <work-id> | unarchive <work-id> | delete <work-id> --yes [--keep-source]
  web-studio works primary <work-id> <version-label>
  web-studio work open <path> [--work <id>] [--entry <file>] [--label v1] [--notes <text>] [--capture]
                     [--title <title>] [--project <name>] [--target <target>] [--artifact <kind>] [--scope <key>]
  web-studio work show <work-id> [--json]
  web-studio versions add <work-id> <path> [--entry <file>] [--label v2] [--notes <text>] [--media html|image] [--capture]
  web-studio versions update <work-id> <label> <path> [--entry <file>] [--notes <text>]  # amend an unreviewed version in place
  web-studio versions upload <work-id> <archive.zip|file.html|image> [--entry <file>] [--label v2] [--notes <text>]
  web-studio versions list <work-id>
  web-studio versions source <work-id> <label> [file]  # read a published snapshot file (defaults to its entry)
  web-studio capture <work-id> <label> | <work-id>--<label> [--json]
  web-studio metrics <work-id> [--format table|json]
  web-studio compare <work-id> [--base <label>] [--compare <label>] [--json]
  web-studio brief <work-id> [<label>] [--json]
  web-studio briefs create FILE | list [--work ID] | get ID [--json]
  web-studio lab list | batch FILE | review FILE | schedule FILE | claim AGENT | complete ID FILE
  web-studio lab dispatch --dry-run | --run
  web-studio evidence list [--version-id ID] [--kind KIND] [--resource-id ID] [--revision REV] [--context work|showcase]
  web-studio evidence rate --file FILE
  web-studio inputs confirm <folder> <label> --uses FILE [--model PROVIDER/MODEL] [--execution RUN_ID]
    --plan and --uses take JSON arrays of {kind,resourceId,revision,reason}. Confirm replaces the full used list before sync.
    Rate with {versionId,kind,resourceId,revision,context,source,note} plus supported 1-5 ratings (fidelity, execution, effectiveness, reliability).
  web-studio inputs compose <folder> <label> (--brief FILE | --request ID) [--ambition standard|showpiece|first-principles] [--research online|local|off] [--motion auto|still|quiet|expressive|immersive] [--decisions FILE] [--direction FILE] [--grounding FILE] [--references FILE] [--kit FILE] [--skills LIST] [--plan FILE] [--agent NAME] [--posture adaptive] [--from work|work--label]
    Research defaults to online. Compose writes instructions for the designer without conducting research.
    Decisions JSON accepts {"version":1,"fields":[{"id":"density","label":"Density","group":"Layout","value":"compact","origin":"user"}]}.
    Values may be any JSON. Each field may include guidance and source strings.
  web-studio inputs show <work-id> <label> [--json]
  web-studio inputs record <work-id> <label> --file trace.json
  web-studio findings list <work-id> <label> [--json]
  web-studio findings add <work-id> <label> --title <text> [--severity blocker|high|medium|low]
                     [--facet <facet>] [--detail <text>] [--evidence <text>] [--fix <text>] [--skill <skill>]
  web-studio findings resolve <work-id> <label> <finding-id>
  web-studio findings reopen <work-id> <label> <finding-id>
  web-studio feedback show <work-id> <label> [--json]
  web-studio feedback record <work-id> <label> --verdict "Needs work|Promising|Approve" [--notes <text>]
                     [--scores clarity=8,art=9,motion=7,craft=8,conversion=7]
  web-studio feedback export <work-id> <label>
  web-studio decisions list [--json]
  web-studio decisions request <work-id> <label> --question <text> --recommendation <text>
                     [--rationale <text>] [--template ux-redesign|compare-before-after|choose-drafts|plan-tradeoffs|approve-action|batch-group|section-review]
                     [--packet <path>] [--form <hub-form.yaml>]
                     [--fidelity captured|composited|rendered|sketch] [--packet <path>] [--send | --record-only] [--dry-run]
  web-studio decisions show <id> [--json]
  web-studio decisions send <id> [--dry-run]
  web-studio decisions sync <id>
  web-studio decisions answer <id> <option-key>
  web-studio decisions page <id>
  web-studio review-queue [--json]
  web-studio quality [--json]
  web-studio seed
  web-studio version

Global environment:
  WEB_STUDIO_API_URL, API_BASE_URL, API_PORT, or --api-url locate the running scenario API.
`, appName)
}

func cmdReviewPayload(args []string) error {
	fs := newFS("review-payload")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	work := fs.String("work", "", "Narrow to one deliverable ID")
	asJSON := fs.Bool("json", false, "Print JSON")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: web-studio review-payload <folder> [--work <id>] [--json]")
	}
	q := url.Values{"folder": []string{fs.Arg(0)}}
	if *work != "" {
		q.Set("work", *work)
	}
	var out json.RawMessage
	if err := doReq(http.MethodGet, "/api/v1/review-payload?"+q.Encode(), nil, &out); err != nil {
		return err
	}
	if *asJSON {
		var value any
		if err := json.Unmarshal(out, &value); err != nil {
			return err
		}
		printJSON(value)
	} else {
		fmt.Println(string(out))
	}
	return nil
}

func cmdSettings(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: web-studio settings reviews|notifications get|set [options]")
	}
	kind, action := args[0], args[1]
	route := map[string]string{"reviews": "/api/v1/settings/reviews", "notifications": "/api/v1/settings/notifications"}[kind]
	if route == "" {
		return errors.New("settings kind must be reviews or notifications")
	}
	if action == "get" {
		return cmdSimpleGet(route, args[2:])
	}
	if action != "set" {
		return errors.New("settings action must be get or set")
	}
	fs := newFS("settings " + kind + " set")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	body := map[string]any{}
	if kind == "reviews" {
		enabled := fs.Bool("enabled", false, "Enable scheduled reviews")
		notifications := fs.Bool("notifications", false, "Enable reminders")
		sessions := fs.Int("sessions", 0, "Sessions per schedule")
		minutes := fs.Int("minutes-per-item", 0, "Minutes per item")
		maximum := fs.Int("max-minutes", 0, "Maximum minutes")
		if err := parseArgs(fs, args[2:]); err != nil {
			return err
		}
		present := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { present[f.Name] = true })
		for _, name := range []string{"enabled", "notifications", "sessions", "minutes-per-item", "max-minutes"} {
			if !present[name] {
				return fmt.Errorf("--%s is required", name)
			}
		}
		body = map[string]any{"enabled": *enabled, "notifications": *notifications, "sessions": *sessions, "minutesPerItem": *minutes, "maxMinutes": *maximum}
	} else {
		created := fs.Bool("created", false, "Notify on new works")
		updated := fs.Bool("updated", false, "Notify on work updates")
		decisions := fs.Bool("decisions", false, "Notify on decisions")
		if err := parseArgs(fs, args[2:]); err != nil {
			return err
		}
		present := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { present[f.Name] = true })
		for _, name := range []string{"created", "updated", "decisions"} {
			if !present[name] {
				return fmt.Errorf("--%s is required", name)
			}
		}
		body = map[string]any{"created": *created, "updated": *updated, "decisions": *decisions}
	}
	var out any
	if err := doReq(http.MethodPut, route, body, &out); err != nil {
		return err
	}
	printJSON(out)
	return nil
}

var apiOverride string

func apiBase() (string, error) {
	if apiOverride != "" {
		return strings.TrimRight(apiOverride, "/"), nil
	}
	for _, key := range []string{"WEB_STUDIO_API_URL", "API_BASE_URL"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return strings.TrimRight(v, "/"), nil
		}
	}
	if p := strings.TrimSpace(os.Getenv("API_PORT")); p != "" {
		if strings.HasPrefix(p, "http") {
			return strings.TrimRight(p, "/"), nil
		}
		return "http://127.0.0.1:" + p, nil
	}
	// Ask the Vrooli control plane for the running scenario's API port.
	if out, err := exec.Command("vrooli", "scenario", "port", "web-studio", "api", "--json").Output(); err == nil {
		var doc struct {
			Port int `json:"port"`
		}
		if json.Unmarshal(out, &doc) == nil && doc.Port > 0 {
			return fmt.Sprintf("http://127.0.0.1:%d", doc.Port), nil
		}
	}
	// Fall back to the running peer record.
	if record, err := peerRecordPath(); err == nil {
		raw, rerr := os.ReadFile(record)
		if rerr == nil {
			var peer struct {
				Ports map[string]int `json:"ports"`
			}
			if json.Unmarshal(raw, &peer) == nil && peer.Ports["api"] > 0 {
				return fmt.Sprintf("http://127.0.0.1:%d", peer.Ports["api"]), nil
			}
		}
	}
	return "", errors.New("cannot locate Web Studio API: set WEB_STUDIO_API_URL, API_PORT, or pass --api-url")
}

// peerRecordPath is where the running API writes down its ports.
func peerRecordPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	root, err := repocontract.VrooliUserRoot(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "peers", "web-studio.json"), nil
}

func doReq(method, path string, body any, out any) error {
	base, err := apiBase()
	if err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, base+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 180 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Error.Message != "" {
			return fmt.Errorf("%s (%s): %s", resp.Status, env.Error.Code, env.Error.Message)
		}
		return fmt.Errorf("HTTP %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

func doMultipart(path string, fields map[string]string, fileField, fileName string, fileData []byte, out any) error {
	base, err := apiBase()
	if err != nil {
		return err
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if strings.TrimSpace(v) == "" {
			continue
		}
		if err := mw.WriteField(k, v); err != nil {
			return err
		}
	}
	part, err := mw.CreateFormFile(fileField, fileName)
	if err != nil {
		return err
	}
	if _, err := part.Write(fileData); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, base+path, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	client := &http.Client{Timeout: 300 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Error.Message != "" {
			return fmt.Errorf("%s (%s): %s", resp.Status, env.Error.Code, env.Error.Message)
		}
		return fmt.Errorf("HTTP %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

func printJSON(v any) {
	raw, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(raw))
}

func newFS(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

func parseArgs(fs *flag.FlagSet, args []string) error {
	boolFlags := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			boolFlags[f.Name] = true
		}
	})
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") && arg != "-" && arg != "--" {
			flags = append(flags, arg)
			name := strings.TrimLeft(arg, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if !boolFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positional = append(positional, arg)
	}
	return fs.Parse(append(flags, positional...))
}

func cmdSimpleGet(path string, args []string) error {
	fs := newFS("get")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	var out map[string]any
	if err := doReq(http.MethodGet, path, nil, &out); err != nil {
		return err
	}
	if path != "/health" || *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("status=%v service=%v readiness=%v\n", out["status"], out["service"], out["readiness"])
	return nil
}

func cmdVersion(args []string) error {
	fmt.Println("web-studio 0.1.0")
	return nil
}

// ---------- projects ----------

func cmdProjects(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: web-studio projects list|create")
	}
	switch args[0] {
	case "list":
		var out map[string]any
		if err := doReq(http.MethodGet, "/api/v1/projects", nil, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	case "create":
		fs := newFS("projects create")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		name := fs.String("name", "", "Project name")
		desc := fs.String("description", "", "Project description")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/projects", map[string]any{"name": *name, "description": *desc}, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	}
	return fmt.Errorf("unknown projects subcommand %q", args[0])
}

// ---------- works ----------

func artifactLabels(artifact, scope string) (formatKey, formatLabel, scopeKey, scopeLabel string) {
	formatKey, formatLabel = "html", "HTML"
	switch artifact {
	case "image":
		formatKey, formatLabel = "image", "Images"
	case "component":
		formatLabel = "HTML component"
	}
	scopeKey = scope
	if scopeKey == "" {
		if artifact == "component" {
			scopeKey = "component"
		} else {
			scopeKey = "page"
		}
	}
	switch scopeKey {
	case "full":
		scopeLabel = "Full product"
	case "page":
		scopeLabel = "Page"
	case "pageset":
		scopeLabel = "Page set"
	case "component":
		scopeLabel = "Component"
	case "componentset":
		scopeLabel = "Component set"
	case "oneoff":
		scopeLabel = "One-off"
	default:
		scopeLabel = scopeKey
	}
	return
}

func cmdWorks(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: web-studio works list|create")
	}
	switch args[0] {
	case "resume":
		return cmdResume(args[1:])
	case "list":
		fs := newFS("works list")
		archived := fs.Bool("archived", false, "Show archived works")
		all := fs.Bool("all", false, "Include archived works")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out struct {
			Works []map[string]any `json:"works"`
			Total int              `json:"total"`
		}
		if err := doReq(http.MethodGet, "/api/v1/works", nil, &out); err != nil {
			return err
		}
		if !*all {
			visible := out.Works[:0]
			for _, w := range out.Works {
				if (w["archived"] == true) == *archived {
					visible = append(visible, w)
				}
			}
			out.Works = visible
			out.Total = len(visible)
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		for _, w := range out.Works {
			vers, _ := w["versions"].([]any)
			fmt.Printf("%-22v %-28v %-12v %-12v %v version(s)\n", w["id"], w["title"], w["formatLabel"], w["scopeLabel"], len(vers))
		}
		fmt.Printf("%d works\n", out.Total)
		return nil
	case "create":
		fs := newFS("works create")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		title := fs.String("title", "", "Work title")
		target := fs.String("target", "", "Target scenario or URL")
		project := fs.String("project", "", "Project id or name")
		artifact := fs.String("artifact", "html", "html|component|image")
		scope := fs.String("scope", "page", "full|page|pageset|component|componentset|oneoff")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		formatKey, formatLabel, scopeKey, scopeLabel := artifactLabels(*artifact, *scope)
		body := map[string]any{"title": *title, "target": *target, "projectId": *project, "formatKey": formatKey, "formatLabel": formatLabel, "scopeKey": scopeKey, "scopeLabel": scopeLabel}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/works", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("created work %v — %v\n", out["id"], out["title"])
		return nil
	case "sync":
		return cmdWorksSync(args[1:])
	case "submit":
		return cmdWorksSubmit(args[1:])
	case "archive", "unarchive":
		fs := newFS("works archive")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: works archive|unarchive <work-id>")
		}
		archived := args[0] == "archive"
		var out map[string]any
		if err := doReq(http.MethodPatch, "/api/v1/works/"+url.PathEscape(fs.Arg(0)), map[string]any{"archived": archived}, &out); err != nil {
			return err
		}
		if archived {
			fmt.Printf("archived %s\n", fs.Arg(0))
		} else {
			fmt.Printf("unarchived %s\n", fs.Arg(0))
		}
		return nil
	case "delete":
		fs := newFS("works delete")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		confirm := fs.Bool("yes", false, "Confirm permanent deletion")
		keepSource := fs.Bool("keep-source", false, "Keep any managed work folder (it will re-sync as a new work)")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("usage: works delete <work-id> --yes [--keep-source]")
		}
		if !*confirm {
			return fmt.Errorf("delete is permanent; re-run with --yes (or use `works archive` to hide it instead)")
		}
		var out map[string]any
		if err := doReq(http.MethodDelete, "/api/v1/works/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		fmt.Printf("deleted %s\n", fs.Arg(0))
		// Reconcile the managed-folder index so the work never silently reappears on the next sync.
		for _, note := range reconcileWorksIndex(fs.Arg(0), !*keepSource) {
			fmt.Printf("  %s\n", note)
		}
		return nil
	case "primary":
		fs := newFS("works primary")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 2 {
			return errors.New("usage: works primary <work-id> <version-label>")
		}
		var out map[string]any
		if err := doReq(http.MethodPatch, "/api/v1/works/"+url.PathEscape(fs.Arg(0)), map[string]any{"primaryLabel": fs.Arg(1)}, &out); err != nil {
			return err
		}
		fmt.Printf("%s entry point is now %s\n", fs.Arg(0), fs.Arg(1))
		return nil
	}
	return fmt.Errorf("unknown works subcommand %q", args[0])
}

func cmdWork(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: web-studio work open <path> | work show <id>")
	}
	switch args[0] {
	case "open":
		fs := newFS("work open")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		work := fs.String("work", "", "Existing work id")
		entry := fs.String("entry", "", "Entry HTML or image path inside folder")
		label := fs.String("label", "", "Version label (default next vN)")
		notes := fs.String("notes", "", "What changed")
		title := fs.String("title", "", "Work title (new work only)")
		target := fs.String("target", "", "Target scenario or URL")
		project := fs.String("project", "", "Project id or name")
		artifact := fs.String("artifact", "", "html|component|image")
		scope := fs.String("scope", "", "full|page|pageset|component|componentset|oneoff")
		author := fs.String("author", "", "Version author")
		doCapture := fs.Bool("capture", false, "Run a capture right after opening (gives the version a thumbnail + measured evidence)")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("path is required")
		}
		path, err := filepath.Abs(fs.Arg(0))
		if err != nil {
			return err
		}
		body := map[string]any{
			"path": path, "work": *work, "entry": *entry, "label": *label, "notes": *notes,
			"title": *title, "target": *target, "project": *project, "artifact": *artifact,
			"scope": *scope, "author": *author,
		}
		var out struct {
			Work    map[string]any `json:"work"`
			Version map[string]any `json:"version"`
		}
		if err := doReq(http.MethodPost, "/api/v1/works/open", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("opened %v as %v %v (sha %v)\n", path, out.Work["title"], out.Version["label"], out.Version["sourceHash"])
		if *doCapture {
			id, _ := out.Work["id"].(string)
			label, _ := out.Version["label"].(string)
			if id != "" && label != "" {
				if err := runCapture(id, label); err != nil {
					fmt.Fprintf(os.Stderr, "capture: %v\n", err)
				}
			}
		}
		return nil
	case "show":
		fs := newFS("work show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("work id is required")
		}
		var out map[string]any
		if err := doReq(http.MethodGet, "/api/v1/works/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		printWorkSummary(out)
		return nil
	}
	return fmt.Errorf("unknown work subcommand %q", args[0])
}

func printWorkSummary(w map[string]any) {
	fmt.Printf("%v — %v (%v · %v)\n", w["id"], w["title"], w["formatLabel"], w["scopeLabel"])
	if vers, ok := w["versions"].([]any); ok {
		for _, item := range vers {
			v, _ := item.(map[string]any)
			fmt.Printf("  %-8v %-10v sha=%v  findings=%v  feedback=%v\n", v["label"], v["status"], short(v["sourceHash"]), lenOf(v["findings"]), feedbackLine(v["feedback"]))
		}
	}
}

func short(v any) string {
	s, _ := v.(string)
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

func lenOf(v any) int {
	if a, ok := v.([]any); ok {
		return len(a)
	}
	return 0
}

func feedbackLine(v any) string {
	if m, ok := v.(map[string]any); ok {
		return fmt.Sprintf("%v recorded=%v", m["verdict"], m["recorded"])
	}
	return "—"
}

// ---------- versions ----------

func parseVersionRef(args []string) (workID, label string, err error) {
	if len(args) == 0 {
		return "", "", errors.New("version reference required: <work-id> <label> or <work-id>--<label>")
	}
	if strings.Contains(args[0], "--") {
		parts := strings.SplitN(args[0], "--", 2)
		return parts[0], parts[1], nil
	}
	if len(args) >= 2 {
		return args[0], args[1], nil
	}
	if strings.Contains(args[0], ":") {
		parts := strings.SplitN(args[0], ":", 2)
		return parts[0], parts[1], nil
	}
	return "", "", fmt.Errorf("version %q must be <work-id> <label> or <work-id>--<label>", args[0])
}

func versionID(workID, label string) string { return workID + "--" + label }

func cmdVersions(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: web-studio versions add|list")
	}
	switch args[0] {
	case "list":
		fs := newFS("versions list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("work id is required")
		}
		var out map[string]any
		if err := doReq(http.MethodGet, "/api/v1/works/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		printWorkSummary(out)
		return nil
	case "source":
		fs := newFS("versions source")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 2 || fs.NArg() > 3 {
			return errors.New("usage: web-studio versions source <work-id> <label> [file]")
		}
		workID, label := fs.Arg(0), fs.Arg(1)
		file := ""
		if fs.NArg() == 3 {
			file = fs.Arg(2)
			if !filepath.IsLocal(file) || filepath.Clean(file) != file {
				return fmt.Errorf("invalid snapshot file %q", file)
			}
		}
		var work struct {
			Versions []struct {
				Label string `json:"label"`
				Entry string `json:"entry"`
			} `json:"versions"`
		}
		if err := doReq(http.MethodGet, "/api/v1/works/"+url.PathEscape(workID), nil, &work); err != nil {
			return err
		}
		entry := ""
		for _, version := range work.Versions {
			if version.Label == label {
				entry = version.Entry
				break
			}
		}
		if entry == "" {
			return fmt.Errorf("work %s has no version %s", workID, label)
		}
		if fs.NArg() == 3 {
			entry = file
		}
		segments := strings.Split(filepath.ToSlash(entry), "/")
		for i := range segments {
			segments[i] = url.PathEscape(segments[i])
		}
		return writeRawGet("/preview/" + url.PathEscape(versionID(workID, label)) + "/" + strings.Join(segments, "/"))
	case "add":
		fs := newFS("versions add")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		entry := fs.String("entry", "", "Entry file")
		label := fs.String("label", "", "Version label")
		notes := fs.String("notes", "", "What changed")
		media := fs.String("media", "", "html|image")
		author := fs.String("author", "", "Author")
		doCapture := fs.Bool("capture", false, "Run a capture right after adding (gives the version a thumbnail + measured evidence)")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 2 {
			return errors.New("usage: versions add <work-id> <path> [--capture]")
		}
		path, _ := filepath.Abs(fs.Arg(1))
		body := map[string]any{"path": path, "entry": *entry, "label": *label, "notes": *notes, "media": *media, "author": *author}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/works/"+url.PathEscape(fs.Arg(0))+"/versions", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("added %v %v — sha %v\n", fs.Arg(0), out["label"], out["sourceHash"])
		if *doCapture {
			if labelStr, _ := out["label"].(string); labelStr != "" {
				if err := runCapture(fs.Arg(0), labelStr); err != nil {
					fmt.Fprintf(os.Stderr, "capture: %v\n", err)
				}
			}
		}
		return nil
	case "update":
		fs := newFS("versions update")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		entry := fs.String("entry", "", "Entry file")
		notes := fs.String("notes", "", "What changed")
		media := fs.String("media", "", "html|image")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 3 {
			return errors.New("usage: versions update <work-id> <label> <path>")
		}
		path, _ := filepath.Abs(fs.Arg(2))
		body := map[string]any{"path": path, "entry": *entry, "notes": *notes, "media": *media}
		var out map[string]any
		if err := doReq(http.MethodPut, "/api/v1/works/"+url.PathEscape(fs.Arg(0))+"/versions/"+url.PathEscape(fs.Arg(1)), body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("updated %v %v — sha %v\n", fs.Arg(0), out["label"], out["sourceHash"])
		return nil
	case "upload":
		fs := newFS("versions upload")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		entry := fs.String("entry", "", "Entry HTML or image path inside the archive")
		label := fs.String("label", "", "Version label")
		notes := fs.String("notes", "", "What changed")
		author := fs.String("author", "", "Author")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 2 {
			return errors.New("usage: versions upload <work-id> <archive.zip|file.html|image>")
		}
		filePath, err := filepath.Abs(fs.Arg(1))
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		fields := map[string]string{"entry": *entry, "label": *label, "notes": *notes, "author": *author}
		var out map[string]any
		if err := doMultipart("/api/v1/works/"+url.PathEscape(fs.Arg(0))+"/versions/upload", fields, "file", filepath.Base(filePath), data, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("uploaded %v %v — sha %v\n", fs.Arg(0), out["label"], out["sourceHash"])
		return nil
	}
	return fmt.Errorf("unknown versions subcommand %q", args[0])
}

func cmdCapture(args []string) error {
	fs := newFS("capture")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	workID, label, err := parseVersionRef(fs.Args())
	if err != nil {
		return err
	}
	var out map[string]any
	if err := doReq(http.MethodPost, "/api/v1/versions/"+url.PathEscape(versionID(workID, label))+"/capture", map[string]any{}, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	printCaptureSummary(workID, label, out)
	return nil
}

// runCapture captures one version and prints a one-line summary. Shared by `capture` and the
// `--capture` convenience flag on `versions add` / `work open`.
func runCapture(workID, label string) error {
	var out map[string]any
	if err := doReq(http.MethodPost, "/api/v1/versions/"+url.PathEscape(versionID(workID, label))+"/capture", map[string]any{}, &out); err != nil {
		return err
	}
	printCaptureSummary(workID, label, out)
	return nil
}

func printCaptureSummary(workID, label string, out map[string]any) {
	capDoc, _ := out["capture"].(map[string]any)
	metrics, _ := capDoc["metrics"].(map[string]any)
	if metrics == nil {
		fmt.Printf("capture stored without browser metrics: %v\n", capDoc["error"])
		return
	}
	d, _ := metrics["desktop"].(map[string]any)
	m, _ := metrics["mobile"].(map[string]any)
	fmt.Printf("captured %s %s — desktop LCP %vs, mobile LCP %vs, JS %v KiB, weight %v KiB\n", workID, label, d["lcp"], m["lcp"], metrics["jsKb"], metrics["weightKb"])
}

func cmdMetrics(args []string) error {
	fs := newFS("metrics")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	format := fs.String("format", "table", "table|json")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("work id is required")
	}
	var out struct {
		WorkID string `json:"workId"`
		Title  string `json:"title"`
		Series []struct {
			Label   string         `json:"label"`
			Date    string         `json:"date"`
			Metrics map[string]any `json:"metrics"`
			Capture map[string]any `json:"capture"`
		} `json:"series"`
	}
	if err := doReq(http.MethodGet, "/api/v1/works/"+url.PathEscape(fs.Arg(0))+"/metrics", nil, &out); err != nil {
		return err
	}
	if *format == "json" {
		printJSON(out)
		return nil
	}
	fmt.Printf("%s — %s\n", out.WorkID, out.Title)
	fmt.Printf("%-8s %-10s %-10s %-10s %-10s %-10s %-8s\n", "VERSION", "DATE", "LCP D", "LCP M", "CLS", "TBT M", "JS KiB")
	for _, row := range out.Series {
		if row.Metrics == nil {
			fmt.Printf("%-8s %-10s %-10s %-10s %-10s %-10s %-8s\n", row.Label, row.Date, "—", "—", "—", "—", "—")
			continue
		}
		d, _ := row.Metrics["desktop"].(map[string]any)
		m, _ := row.Metrics["mobile"].(map[string]any)
		fmt.Printf("%-8s %-10s %-10v %-10v %-10v %-10v %-8v\n", row.Label, row.Date, d["lcp"], m["lcp"], d["cls"], m["tbt"], row.Metrics["jsKb"])
	}
	return nil
}

func cmdCompare(args []string) error {
	fs := newFS("compare")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	base := fs.String("base", "", "Base version label")
	compare := fs.String("compare", "", "Compare version label")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("work id is required")
	}
	q := url.Values{}
	q.Set("base", *base)
	q.Set("compare", *compare)
	var out map[string]any
	if err := doReq(http.MethodGet, "/api/v1/works/"+url.PathEscape(fs.Arg(0))+"/compare?"+q.Encode(), nil, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	printJSON(out)
	return nil
}

// ---------- inputs / findings / feedback ----------

func cmdInputs(args []string) error {
	if len(args) > 0 && args[0] == "compose" {
		return composeInputs(args[1:])
	}
	if len(args) == 0 {
		return errors.New("usage: web-studio inputs compose|confirm|show|record")
	}
	switch args[0] {
	case "confirm":
		return confirmInputs(args[1:])
	case "show":
		fs := newFS("inputs show")
		fs.Bool("json", true, "JSON output")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		workID, label, err := parseVersionRef(fs.Args())
		if err != nil {
			return err
		}
		var out map[string]any
		if err := doReq(http.MethodGet, "/api/v1/versions/"+url.PathEscape(versionID(workID, label)), nil, &out); err != nil {
			return err
		}
		v, _ := out["version"].(map[string]any)
		printJSON(v["trace"])
		return nil
	case "record":
		fs := newFS("inputs record")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		file := fs.String("file", "", "JSON trace file (or - for stdin)")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		workID, label, err := parseVersionRef(fs.Args())
		if err != nil {
			return err
		}
		var raw []byte
		if *file == "-" {
			raw, err = io.ReadAll(os.Stdin)
		} else if *file != "" {
			raw, err = os.ReadFile(*file)
		} else {
			err = errors.New("--file is required")
		}
		if err != nil {
			return err
		}
		var trace map[string]any
		if err := json.Unmarshal(raw, &trace); err != nil {
			return err
		}
		var out map[string]any
		if err := doReq(http.MethodPut, "/api/v1/versions/"+url.PathEscape(versionID(workID, label))+"/inputs", trace, &out); err != nil {
			return err
		}
		fmt.Println("trace recorded")
		return nil
	}
	return fmt.Errorf("unknown inputs subcommand %q", args[0])
}

func cmdFindings(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: web-studio findings list|add|resolve|reopen")
	}
	switch args[0] {
	case "list":
		fs := newFS("findings list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		workID, label, err := parseVersionRef(fs.Args())
		if err != nil {
			return err
		}
		var out map[string]any
		if err := doReq(http.MethodGet, "/api/v1/versions/"+url.PathEscape(versionID(workID, label)), nil, &out); err != nil {
			return err
		}
		v, _ := out["version"].(map[string]any)
		if *asJSON {
			printJSON(v["findings"])
			return nil
		}
		if items, ok := v["findings"].([]any); ok {
			for _, item := range items {
				f, _ := item.(map[string]any)
				fmt.Printf("%-5v %-8v %-8v %-10v %v\n", f["id"], f["severity"], f["state"], f["facet"], f["title"])
			}
		}
		return nil
	case "add":
		fs := newFS("findings add")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		title := fs.String("title", "", "Finding title")
		sev := fs.String("severity", "medium", "blocker|high|medium|low")
		facet := fs.String("facet", "Craft", "Facet")
		detail := fs.String("detail", "", "Detail")
		evidence := fs.String("evidence", "", "Evidence")
		fix := fs.String("fix", "", "Fix")
		skill := fs.String("skill", "web-experience-design", "Owner skill")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		workID, label, err := parseVersionRef(fs.Args())
		if err != nil {
			return err
		}
		body := map[string]any{"title": *title, "severity": *sev, "facet": *facet, "detail": *detail, "evidence": *evidence, "fix": *fix, "skill": *skill}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/versions/"+url.PathEscape(versionID(workID, label))+"/findings", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("added %v — %v\n", out["id"], out["title"])
		return nil
	case "resolve", "reopen", "dismiss":
		fs := newFS("findings " + args[0])
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 3 {
			return errors.New("usage: findings resolve <work-id> <label> <finding-id>")
		}
		state := map[string]string{"resolve": "resolved", "reopen": "open", "dismiss": "dismissed"}[args[0]]
		var out map[string]any
		if err := doReq(http.MethodPatch, "/api/v1/versions/"+url.PathEscape(versionID(fs.Arg(0), fs.Arg(1)))+"/findings/"+url.PathEscape(fs.Arg(2)), map[string]any{"state": state}, &out); err != nil {
			return err
		}
		fmt.Printf("%v is now %v\n", out["id"], out["state"])
		return nil
	}
	return fmt.Errorf("unknown findings subcommand %q", args[0])
}

func cmdFeedback(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: web-studio feedback show|record|export")
	}
	switch args[0] {
	case "show", "export":
		fs := newFS("feedback " + args[0])
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		workID, label, err := parseVersionRef(fs.Args())
		if err != nil {
			return err
		}
		var out map[string]any
		if err := doReq(http.MethodGet, "/api/v1/versions/"+url.PathEscape(versionID(workID, label)), nil, &out); err != nil {
			return err
		}
		v, _ := out["version"].(map[string]any)
		printJSON(map[string]any{"work": workID, "version": label, "feedback": v["feedback"], "findings": v["findings"]})
		return nil
	case "record":
		fs := newFS("feedback record")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		verdict := fs.String("verdict", "Promising", "Needs work|Promising|Approve")
		notes := fs.String("notes", "", "Notes")
		scores := fs.String("scores", "", "comma list key=value")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		workID, label, err := parseVersionRef(fs.Args())
		if err != nil {
			return err
		}
		ratings := map[string]int{}
		for _, pair := range strings.Split(*scores, ",") {
			kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
			if len(kv) == 2 {
				n, err := strconv.Atoi(strings.TrimSpace(kv[1]))
				if err != nil {
					return fmt.Errorf("invalid rating %q", pair)
				}
				ratings[kv[0]] = n
			}
		}
		body := map[string]any{"body": *notes, "verdict": *verdict, "ratings": ratings}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/versions/"+url.PathEscape(versionID(workID, label))+"/feedback/entries", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		entry, _ := out["entry"].(map[string]any)
		fmt.Printf("recorded feedback %v on %v %v\n", entry["id"], workID, label)
		return nil
	}
	return fmt.Errorf("unknown feedback subcommand %q", args[0])
}

// ---------- decisions ----------

func cmdDecisions(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: web-studio decisions list|request|show|send|answer|page")
	}
	switch args[0] {
	case "list":
		fs := newFS("decisions list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := doReq(http.MethodGet, "/api/v1/decisions", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		if order, ok := out["order"].([]any); ok {
			decisions, _ := out["decisions"].(map[string]any)
			for _, id := range order {
				d, _ := decisions[id.(string)].(map[string]any)
				fmt.Printf("%-24v %-10v %-30v %v\n", d["id"], d["status"], d["template"], d["question"])
			}
		}
		return nil
	case "request":
		fs := newFS("decisions request")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		question := fs.String("question", "", "Question")
		rec := fs.String("recommendation", "", "Recommendation")
		rationale := fs.String("rationale", "", "Rationale")
		template := fs.String("template", "ux-redesign", "Decision template")
		fidelity := fs.String("fidelity", "captured", "captured|composited|rendered|sketch")
		packet := fs.String("packet", "", "Packet path")
		form := fs.String("form", "", "Notification Hub form file (YAML/JSON) for typed controls")
		recordOnly := fs.Bool("record-only", false, "Save locally without automatic delivery")
		send := fs.Bool("send", false, "Deliver through Notification Hub now")
		dryRun := fs.Bool("dry-run", false, "Validate with Notification Hub without sending")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		workID, label, err := parseVersionRef(fs.Args())
		if err != nil {
			return err
		}
		if *recordOnly && (*send || *dryRun) {
			return errors.New("--record-only cannot be combined with --send or --dry-run")
		}
		body := map[string]any{"recordOnly": *recordOnly, "workId": workID, "versionLabel": label, "template": *template, "question": *question, "recommendation": *rec, "rationale": *rationale, "fidelity": *fidelity, "packet": *packet, "form": *form, "send": *send, "dryRun": *dryRun}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/decisions", body, &out); err != nil {
			return err
		}
		if *asJSON || *dryRun {
			printJSON(out)
			return nil
		}
		fmt.Printf("decision %v recorded (%v)\n", out["id"], out["status"])
		if out["hubState"] == "failed" {
			return fmt.Errorf("automatic delivery failed. Check Notification Hub before retrying decision %v", out["id"])
		}
		return nil
	case "show":
		fs := newFS("decisions show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("decision id required")
		}
		var out map[string]any
		if err := doReq(http.MethodGet, "/api/v1/decisions/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	case "send":
		fs := newFS("decisions send")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		dry := fs.Bool("dry-run", false, "Validate with Notification Hub without sending")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("decision id required")
		}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/decisions/"+url.PathEscape(fs.Arg(0))+"/send", map[string]any{"dryRun": *dry}, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	case "sync":
		fs := newFS("decisions sync")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("decision id required")
		}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/decisions/"+url.PathEscape(fs.Arg(0))+"/sync", map[string]any{}, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		if changed, _ := out["changed"].(bool); changed {
			if d, ok := out["decision"].(map[string]any); ok {
				fmt.Printf("synced %v answer from Notification Hub: %v\n", d["id"], d["answer"])
				return nil
			}
		}
		fmt.Printf("no answer yet · Hub state=%v\n", out["hubState"])
		return nil
	case "answer":
		fs := newFS("decisions answer")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 2 {
			return errors.New("usage: decisions answer <id> <option-key>")
		}
		var out map[string]any
		if err := doReq(http.MethodPost, "/api/v1/decisions/"+url.PathEscape(fs.Arg(0))+"/answer", map[string]any{"answer": fs.Arg(1)}, &out); err != nil {
			return err
		}
		fmt.Printf("answered %v with %v\n", out["id"], out["answer"])
		return nil
	case "page":
		fs := newFS("decisions page")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 {
			return errors.New("decision id required")
		}
		base, err := apiBase()
		if err != nil {
			return err
		}
		resp, err := http.Get(base + "/api/v1/decisions/" + url.PathEscape(fs.Arg(0)) + "/page")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, err = io.Copy(os.Stdout, resp.Body)
		return err
	}
	return fmt.Errorf("unknown decisions subcommand %q", args[0])
}

func cmdReviewQueue(args []string) error {
	fs := newFS("review-queue")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	var out map[string]any
	if err := doReq(http.MethodGet, "/api/v1/review-queue", nil, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	if items, ok := out["items"].([]any); ok {
		for _, item := range items {
			m, _ := item.(map[string]any)
			v, _ := m["version"].(map[string]any)
			fmt.Printf("%-18v %-6v %-28v open=%v status=%v\n", m["workId"], v["label"], m["title"], m["openFindings"], v["status"])
		}
	}
	fmt.Printf("%v in review\n", out["total"])
	return nil
}

func cmdQuality(args []string) error {
	fs := newFS("quality")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	var out map[string]any
	if err := doReq(http.MethodGet, "/api/v1/quality", nil, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	printJSON(out)
	return nil
}

// ---------- seed ----------
// Seed asks the API to register available real design assets. The API owns the
// seed manifest; the CLI is only a thin trigger.
func cmdSeed(args []string) error {
	fs := newFS("seed")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	var out map[string]any
	if err := doReq(http.MethodPost, "/api/v1/seed", map[string]any{}, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	opened, _ := out["opened"].([]any)
	skipped, _ := out["skipped"].([]any)
	fmt.Printf("seed complete: %d opened, %d skipped\n", len(opened), len(skipped))
	return nil
}

func cmdDesignBriefs(args []string) error {
	usage := errors.New("usage: web-studio briefs create FILE | list [--work ID] | get ID [--json]")
	if len(args) == 0 {
		return usage
	}
	fs := newFS("briefs")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	work := fs.String("work", "", "Filter by work")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args[1:]); err != nil {
		return err
	}
	path := "/api/v1/briefs"
	method := http.MethodGet
	var body any
	switch args[0] {
	case "list":
		if fs.NArg() != 0 {
			return usage
		}
		var out struct {
			Briefs []map[string]any `json:"briefs"`
		}
		if err := doReq(method, path+"?workId="+url.QueryEscape(*work), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		for _, b := range out.Briefs {
			fmt.Printf("%v\t%v\t%v\n", b["id"], b["workId"], b["title"])
		}
		return nil
	case "get":
		if fs.NArg() != 1 {
			return usage
		}
		path += "/" + url.PathEscape(fs.Arg(0))
	case "create":
		if fs.NArg() != 1 {
			return usage
		}
		data, err := os.ReadFile(fs.Arg(0))
		if err != nil {
			return err
		}
		body = json.RawMessage(data)
		method = http.MethodPost
	default:
		return usage
	}
	var out map[string]any
	if err := doReq(method, path, body, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
	} else if method == http.MethodGet {
		fmt.Println(out["prompt"])
	} else {
		fmt.Printf("Created brief %v for work %v\n", out["id"], out["workId"])
	}
	return nil
}
