package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const appName = "video-studio"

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
	case "health":
		return cmdHealth(args[1:])
	case "library-targets":
		fs := newFS("library-targets")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		fs.Bool("json", true, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		type target struct {
			Title string   `json:"title"`
			URL   string   `json:"url"`
			Note  string   `json:"note"`
			Items []string `json:"items"`
		}
		var library struct {
			Targets []target `json:"targets"`
		}
		if err := doJSON(http.MethodGet, "/api/v1/library", nil, &library); err != nil {
			return err
		}
		var records []struct {
			Key   string   `json:"key"`
			Value []target `json:"value"`
		}
		if err := doJSON(http.MethodGet, "/api/v1/workspace?prefix=refs%3A", nil, &records); err != nil {
			return err
		}
		for _, record := range records {
			for _, ref := range record.Value {
				ref.Items = []string{strings.TrimPrefix(record.Key, "refs:")}
				library.Targets = append(library.Targets, ref)
			}
		}
		printJSON(library.Targets)
		return nil
	case "library-reviews":
		fs := newFS("library-reviews")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		fs.Bool("json", true, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var records []struct {
			Value map[string]json.RawMessage `json:"value"`
		}
		if err := doJSON(http.MethodGet, "/api/v1/workspace?key=studies", nil, &records); err != nil {
			return err
		}
		reviews := map[string]json.RawMessage{}
		if len(records) > 0 {
			reviews = records[0].Value
		}
		printJSON(reviews)
		return nil
	case "stats":
		return cmdStats(args[1:])
	case "list":
		return cmdList(args[1:])
	case "show":
		return cmdShow(args[1:])
	case "search":
		return cmdSearch(args[1:])
	case "import-catalog":
		return cmdImportCatalog(args[1:])
	case "review":
		return cmdReview(args[1:])
	case "review-queue":
		return cmdReviewQueue(args[1:])
	case "link-baseline":
		return cmdLinkBaseline(args[1:])
	case "showcases":
		return cmdShowcases(args[1:])
	case "classify":
		return cmdClassify(args[1:])
	case "verify":
		return cmdVerify(args[1:])
	case "promote":
		return cmdPromote(args[1:])
	case "promote-asset":
		return cmdPromoteAsset(args[1:])
	case "register-location":
		return cmdRegisterLocation(args[1:])
	case "create-work":
		return cmdCreateWork(args[1:])
	case "create-version":
		return cmdCreateVersion(args[1:])
	case "formats":
		return cmdFormats(args[1:])
	case "registries":
		return cmdRegistries(args[1:])
	case "productions":
		return cmdProductions(args[1:])
	case "kits":
		return cmdKits(args[1:])
	case "outcomes":
		return cmdOutcomes(args[1:])
	case "adapters":
		return cmdAdapters(args[1:])
	case "capabilities":
		return cmdCapabilities(args[1:])
	case "channels":
		return cmdChannels(args[1:])
	case "production-kits":
		return cmdProductionKits(args[1:])
	case "styles":
		return cmdStyles(args[1:])
	case "caption-kits":
		return cmdCaptionKits(args[1:])
	case "studio":
		return cmdStudio(args[1:])
	case "library":
		return cmdLibrary(args[1:])
	case "ad-formats":
		return cmdAdFormats(args[1:])
	case "quality":
		return cmdQuality(args[1:])
	default:
		return fmt.Errorf("unknown command %q; run `video-studio help`", args[0])
	}
}

func printHelp() {
	fmt.Printf(`%s — Video Studio library, location registry and review CLI

Usage:
  video-studio health
  video-studio stats [--json]
  video-studio library-reviews [--json]
  video-studio library-targets [--json]
  video-studio list [--purpose concept|showcase|supporting|unclassified] [--scope project|research|all] [--category X] [--lane X] [--status X]
                    [--format X] [--tag X] [--query X] [--sort title|rating|recent|duration]
                    [--limit N] [--offset N] [--json]
  video-studio show <work-id> [--json]
  video-studio search <query> [--scope all] [--json]
  video-studio import-catalog --catalog <path> [--source-root <dir>] [--mode managed|reference]
  video-studio review <version-id> --rating <0-10> [--decision <text>] [--feedback <text>]
                     [--reviewer <name>] [--scale <n>]
  video-studio review-queue [--purpose X] [--status unrated|needs_revision|needs_investigation|rated] [--category X]
                     [--lane X] [--query X] [--json]
  video-studio link-baseline <source-version-id> --manifest <video-manifest.json>
  video-studio showcases [--count N] [--format X] [--json]
  video-studio classify --file seeds/work-classifications.json [--dry-run] [--json]
  video-studio verify <location-id>
  video-studio promote <location-id>
  video-studio promote-asset <location-id> --alt-text <text> [--asset-studio-url <url>]
                     [--strategy rendered] [--media-type video/mp4] [--width W] [--height H]
                     [--model-backed --model M --prompt P] [--parameters JSON] [--json]
  video-studio register-location <version-id> --uri <uri> [--media-role picture]
                     [--label X] [--rights X] [--retention X] [--managed] [--no-verify]
  video-studio create-work [--purpose X] --title <title> [--id slug] [--category X] [--lane X]
                     [--summary X] [--format X] [--campaign X] [--tags a,b]
  video-studio create-version <work-id> [--id version-id] [--label X] [--role master]
                     [--status draft] [--uri storage://...|file://...]
                     [--models JSON] [--rights X] [--video-codec X] [--audio-codec X]
                     [--owner X] [--manifest PATH] [--duration N] [--width W] [--height H] [--fps N]
  video-studio formats list [--json]
  video-studio formats show <key> [--json]
  video-studio formats pick [--seed N] [--category X] [--format X] [--json]
  video-studio formats sync [--dir templates/video]
  video-studio registries sync [--dir templates/video]
  video-studio productions list [--campaign X] [--status X] [--lane X] [--stage X] [--query X] [--json]
  video-studio productions show <id> [--json]
  video-studio productions create --title <title> [--game minecraft|roblox] [--kit X] [--id slug] [--campaign X] [--category X]
                     [--lane X] [--format X] [--ad-format X] [--hook X] [--objective X]
                     [--audience X] [--offer X] [--success-metric X] [--seed N]
                     [--pins JSON] [--posture strict|adaptive|open] [--research first|local|none] [--guidance JSON-or-file]
                     [--ambition text] [--json]
  video-studio productions update <id> [--title X] [--status X] [--format X] [--seed N]
                     [--posture strict|adaptive|open] [--research first|local|none] [--guidance JSON-or-file] [--ambition text] ...
  video-studio productions stage <id> <stage> [--artifact file.json] [--status X] [--json]
  video-studio productions pick-format <id> [--seed N] [--format X] [--category X]
                     [--aesthetic X] [--hook X] [--json]
  video-studio productions directions <id> [--count 3] [--seed N] [--format X] [--category X]
                     [--pins JSON] [--json]
  video-studio productions select-direction <id> <index> [--json]
  video-studio productions variants <id> [--json]
  video-studio productions variant-add <id> --axis X --value X [--notes X] [--status planned] [--json]
  video-studio productions variant-generate <id> [--axes hook,opening_frame] [--json]
  video-studio productions variant-update <variant-id> [--status X] [--notes X]
                     [--outcome file.json] [--json]
  video-studio kits list [--json]
  video-studio kits show <format-key> [--json]
  video-studio outcomes [--format X] [--campaign X] [--json]
  video-studio adapters list [--kind X] [--status X] [--json]
  video-studio adapters show <id> [--json]
  video-studio capabilities list [--json]
  video-studio capabilities show <id> [--json]
  video-studio channels list [--kind X] [--json]
  video-studio channels show <id> [--json]
  video-studio production-kits list [--kind X] [--json]
  video-studio production-kits show <id> [--json]
  video-studio styles list [--json]
  video-studio styles show <id> [--json]
  video-studio caption-kits list [--json]
  video-studio caption-kits show <id> [--json]
  video-studio library coverage [--kind format|style|kit|capability|caption] [--missing] [--json]
  video-studio library item --kind X --id Y [--json]
  video-studio library references [--kind X] [--id Y] [--json]
  video-studio library attach --kind X --id Y --work W [--version V] [--role R] [--note N]
  video-studio library detach <reference-id>
  video-studio library prompt --kind X --id Y [--json]
  video-studio studio sources [--json]
  video-studio studio plan --channel X|--kit Y [--visual style|channel|kit] [--caption C] [--packaging P] [--topic T] [--seed N] [--json]
  video-studio studio episode plan --channel X|--kit Y [--visual V] [--caption C] [--topic T] [--runtime N] [--out F] [--json]
  video-studio studio episode validate <file.json> [--json]
  video-studio studio film build --plan P --script S --composition DIR --out F --title T [--citations C] [--voice V]
  video-studio studio film check --plan P --script S [--json]
  video-studio studio film scaffold-script --plan P --out F
  video-studio studio research new --topic T [--channel C] [--claims N] [--search] --out F
  video-studio studio research from-episode --plan P [--out F]
  video-studio studio research validate <dossier.json> [--allow-open] [--json]
  video-studio studio research to-citations <dossier.json> [--out F]
  video-studio studio validate
  video-studio ad-formats list [--family X] [--medium video|static] [--funnel X]
                     [--evidence-grade primary|directional] [--query X] [--json]
  video-studio ad-formats show <id> [--json]
  video-studio quality config [--json]
  video-studio quality prompt [--posture strict|adaptive|open] [--research first|local|none] [--format X] [--production ID]
                     [--skills a,b] [--deviations a,b] [--ambition text] [--json]
  video-studio quality snapshots [--scope project|research] [--refresh] [--json]
  video-studio quality snapshot <version-id> [--json]
  video-studio quality sync [--scope X] [--version-id ID] [--json]
  video-studio quality findings [--version ID] [--facet X] [--status X] [--severity X] [--kind X] [--json]
  video-studio quality finding <finding-id> [--json]
  video-studio quality add <version-id> "<statement>" [--facet X] [--severity X] [--decision X]
                     [--rating N] [--root-cause X] [--shared-entity X] [--desired-outcome X] [--json]
  video-studio quality update <finding-id> [--status X] [--decision X] [--resolution-note X] [--json]
  video-studio quality fix-queue [--severity X] [--facet X] [--json]
  video-studio quality resolve <finding-id> --fix-version <version-id> [--status fixed|verified]
                     [--note X] [--keep-flags-open] [--actor X] [--json]
  video-studio quality propagation <finding-id> [--json]
  video-studio quality propagate <finding-id> [--target production:<id>,version:<id>]
                     [--include-ineligible] [--note X] [--json]
  video-studio quality flags [--status X] [--target-kind X] [--target-id X] [--finding X] [--json]
  video-studio quality flag-update <flag-id> [--status X] [--note X] [--json]
  video-studio quality trust [--json]

Global environment:
  VIDEO_STUDIO_API_URL, API_BASE_URL, or API_PORT to locate the running scenario API.
`, appName)
}

var apiOverride string
var actorOverride string

func apiBase() (string, error) {
	if apiOverride != "" {
		return strings.TrimRight(apiOverride, "/"), nil
	}
	for _, key := range []string{"VIDEO_STUDIO_API_URL", "API_BASE_URL"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return strings.TrimRight(v, "/"), nil
		}
	}
	if p := strings.TrimSpace(os.Getenv("API_PORT")); p != "" {
		return "http://127.0.0.1:" + p, nil
	}
	if raw, err := exec.Command("vrooli", "scenario", "port", appName, "API_PORT").Output(); err == nil {
		if port, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 16); err == nil && port > 0 {
			return fmt.Sprintf("http://127.0.0.1:%d", port), nil
		}
	}
	return "", errors.New("cannot locate Video Studio API: set VIDEO_STUDIO_API_URL or API_PORT, or pass --api-url")
}

func doJSON(method, path string, body any, out any) error {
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
	if actorOverride != "" {
		req.Header.Set("X-Actor", actorOverride)
	}
	client := &http.Client{Timeout: 60 * time.Second}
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
			VerificationError string `json:"verification_error"`
		}
		if json.Unmarshal(raw, &env) == nil && (env.Error.Message != "" || env.VerificationError != "") {
			msg := env.Error.Message
			if msg == "" {
				msg = env.VerificationError
			}
			return fmt.Errorf("%s (%s): %s", resp.Status, env.Error.Code, msg)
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

type workListResponse struct {
	Items []struct {
		ID        string          `json:"id"`
		Title     string          `json:"title"`
		Category  string          `json:"category"`
		Lane      string          `json:"lane"`
		Status    string          `json:"status"`
		Scope     string          `json:"scope"`
		Purpose   string          `json:"purpose"`
		FormatKey string          `json:"format_key"`
		Tags      []string        `json:"tags"`
		Versions  []listedVersion `json:"versions"`
	} `json:"items"`
	Total int `json:"total"`
}

type listedVersion struct {
	WorkID    string            `json:"work_id"`
	Baseline  json.RawMessage   `json:"baseline,omitempty"`
	Models    map[string]string `json:"models,omitempty"`
	ID        string            `json:"id"`
	Role      string            `json:"role"`
	Status    string            `json:"status"`
	Duration  float64           `json:"duration_seconds"`
	Width     int               `json:"width"`
	Height    int               `json:"height"`
	SizeBytes int64             `json:"size_bytes"`
	Sha256    string            `json:"sha256"`
	Reviews   []struct {
		OperatorScore *float64 `json:"operator_score"`
	} `json:"reviews"`
	Media []struct {
		Role      string `json:"role"`
		Locations []struct {
			ID      string `json:"id"`
			URI     string `json:"uri"`
			Managed bool   `json:"managed"`
		} `json:"locations"`
	} `json:"media"`
}

func operatorScore(v listedVersion) *float64 {
	for _, r := range v.Reviews {
		if r.OperatorScore != nil {
			return r.OperatorScore
		}
	}
	return nil
}

// JSON clients need the same provenance, media and scales the server returned.
func readWorks(q url.Values, asJSON bool, out *workListResponse) error {
	var raw json.RawMessage
	if err := doJSON(http.MethodGet, "/api/v1/works?"+q.Encode(), nil, &raw); err != nil {
		return err
	}
	if asJSON {
		printJSON(raw)
		return nil
	}
	return json.Unmarshal(raw, out)
}

func cmdHealth(args []string) error {
	fs := newFS("health")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	var out any
	if err := doJSON(http.MethodGet, "/health", nil, &out); err != nil {
		return err
	}
	printJSON(out)
	return nil
}

func newFS(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

// parseArgs accepts flags before or after positional arguments. Go's flag
// package stops at the first positional; this reorder keeps CLI calls natural
// (for example `productions stage <id> format --json`).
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

func cmdStats(args []string) error {
	fs := newFS("stats")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	var out map[string]any
	if err := doJSON(http.MethodGet, "/api/v1/stats", nil, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("Works: %v  Versions: %v  Media: %v  Locations: %v  Reviews: %v  Formats: %v\n",
		out["works"], out["versions"], out["media"], out["locations"], out["reviews"], out["formats"])
	fmt.Printf("Managed locations: %v  Managed bytes: %v  Rated versions: %v\n",
		out["managed_locations"], out["managed_bytes"], out["rated_versions"])
	fmt.Printf("By scope: %v\nBy category: %v\nBy lane: %v\nBy scheme: %v\n",
		out["by_scope"], out["by_category"], out["by_lane"], out["by_scheme"])
	return nil
}

func cmdList(args []string) error {
	fs := newFS("list")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	scope := fs.String("scope", "project", "project|research|all")
	purpose := fs.String("purpose", "", "concept|showcase|supporting|unclassified")
	category := fs.String("category", "", "category filter")
	lane := fs.String("lane", "", "lane filter")
	status := fs.String("status", "", "status filter")
	format := fs.String("format", "", "format_key filter")
	tag := fs.String("tag", "", "tag filter")
	query := fs.String("query", "", "search text")
	sortBy := fs.String("sort", "title", "title|rating|recent|duration")
	limit := fs.Int("limit", 100, "limit")
	offset := fs.Int("offset", 0, "offset")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{}
	q.Set("scope", *scope)
	q.Set("purpose", *purpose)
	q.Set("sort", *sortBy)
	q.Set("limit", strconv.Itoa(*limit))
	q.Set("offset", strconv.Itoa(*offset))
	for k, v := range map[string]string{"category": *category, "lane": *lane, "status": *status, "format": *format, "tag": *tag, "q": *query} {
		if v != "" {
			q.Set(k, v)
		}
	}
	var out workListResponse
	if err := readWorks(q, *asJSON, &out); err != nil || *asJSON {
		return err
	}
	fmt.Printf("%d work(s)\n", out.Total)
	for _, w := range out.Items {
		primary := ""
		dur := 0.0
		res := ""
		rating := "-"
		if len(w.Versions) > 0 {
			if *sortBy == "rating" {
				// Show the actual cut which determined this work's position.
				for i := 1; i < len(w.Versions); i++ {
					a, b := operatorScore(w.Versions[i]), operatorScore(w.Versions[0])
					if a != nil && (b == nil || *a > *b) {
						w.Versions[0] = w.Versions[i]
					}
				}
			}
			primary = w.Versions[0].ID
			dur = w.Versions[0].Duration
			res = fmt.Sprintf("%dx%d", w.Versions[0].Width, w.Versions[0].Height)
			if n := operatorScore(w.Versions[0]); n != nil {
				rating = fmt.Sprintf("%.1f/10", *n)
			}
		}
		fmt.Printf("%-42s %-9s %-14s %-8s %6.1fs %-10s %-8s %s\n", w.ID, w.Scope+"/"+w.Purpose, w.Lane, w.Status, dur, res, rating, w.Title)
		if primary != "" {
			fmt.Printf("  version %s%s\n", primary, locSummary(w.Versions[0].Media))
		}
	}
	return nil
}

func locSummary(media []struct {
	Role      string `json:"role"`
	Locations []struct {
		ID      string `json:"id"`
		URI     string `json:"uri"`
		Managed bool   `json:"managed"`
	} `json:"locations"`
}) string {
	for _, m := range media {
		if m.Role != "picture" && m.Role != "video" {
			continue
		}
		for _, l := range m.Locations {
			if l.Managed {
				return "  loc=" + l.ID + " (" + l.URI + ")"
			}
		}
	}
	for _, m := range media {
		if len(m.Locations) > 0 {
			return "  loc=" + m.Locations[0].ID + " (" + m.Locations[0].URI + ")"
		}
	}
	return ""
}

func cmdShow(args []string) error {
	fs := newFS("show")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: video-studio show <work-id>")
	}
	var out map[string]any
	if err := doJSON(http.MethodGet, "/api/v1/works/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	printJSON(out)
	return nil
}

func cmdSearch(args []string) error {
	fs := newFS("search")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	scope := fs.String("scope", "all", "project|research|all")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("usage: video-studio search <query> [--scope all]")
	}
	query := strings.Join(fs.Args(), " ")
	q := url.Values{}
	q.Set("scope", *scope)
	q.Set("q", query)
	q.Set("limit", "50")
	var out workListResponse
	if err := readWorks(q, *asJSON, &out); err != nil || *asJSON {
		return err
	}
	fmt.Printf("%d match(es) for %q\n", out.Total, query)
	for _, w := range out.Items {
		fmt.Printf("- %s  [%s/%s]  %s\n", w.ID, w.Category, w.Lane, w.Title)
	}
	return nil
}

func cmdImportCatalog(args []string) error {
	fs := newFS("import-catalog")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	catalog := fs.String("catalog", "", "catalog JSON path")
	sourceRoot := fs.String("source-root", "", "root directory of catalog project_path files")
	mode := fs.String("mode", "managed", "managed|reference")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if *catalog == "" {
		return errors.New("--catalog is required")
	}
	absCatalog, err := filepath.Abs(*catalog)
	if err != nil {
		return err
	}
	root := *sourceRoot
	if root == "" {
		root = filepath.Dir(absCatalog)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	body := map[string]any{"catalog_path": absCatalog, "source_root": absRoot, "mode": *mode}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/import/catalog", body, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("Imported catalog (%s): works=%v versions=%v media=%v locations=%v reviews=%v copied_files=%v copied_bytes=%v partial_versions=%v unresolved=%v\n",
		out["mode"], out["works"], out["versions"], out["media"], out["locations"], out["reviews"],
		out["copied_files"], out["copied_bytes"], out["partial_versions"], out["unresolved"])
	return nil
}

func cmdReview(args []string) error {
	fs := newFS("review")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	rating := fs.Float64("rating", -1, "rating")
	scale := fs.Float64("scale", 10, "scale")
	reviewer := fs.String("reviewer", "operator", "reviewer")
	decision := fs.String("decision", "", "decision")
	feedback := fs.String("feedback", "", "feedback")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: video-studio review <version-id> --rating 9.5 [--feedback ...]")
	}
	if *rating < 0 {
		return errors.New("--rating is required")
	}
	body := map[string]any{"rating": *rating, "scale": *scale, "reviewer": *reviewer, "decision": *decision, "feedback": *feedback}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/versions/"+url.PathEscape(fs.Arg(0))+"/reviews", body, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("Review recorded for %s: rating=%v decision=%q\n", fs.Arg(0), *rating, *decision)
	return nil
}

func cmdVerify(args []string) error {
	fs := newFS("verify")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: video-studio verify <location-id>")
	}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/locations/"+url.PathEscape(fs.Arg(0))+"/verify", map[string]any{}, &out); err != nil {
		return err
	}
	if *asJSON || true {
		printJSON(out)
	}
	return nil
}

func cmdPromote(args []string) error {
	fs := newFS("promote")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: video-studio promote <location-id>")
	}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/locations/"+url.PathEscape(fs.Arg(0))+"/promote", map[string]any{}, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("Promoted source location %s to managed storage\n", fs.Arg(0))
	printJSON(out)
	return nil
}

func cmdPromoteAsset(args []string) error {
	fs := newFS("promote-asset")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	altText := fs.String("alt-text", "", "accessible description of the video")
	assetStudioURL := fs.String("asset-studio-url", "", "Asset Studio origin (defaults to ASSET_STUDIO_API_URL)")
	label := fs.String("label", "asset-studio", "location label")
	rights := fs.String("rights", "", "rights label")
	mediaType := fs.String("media-type", "", "media type (defaults to media metadata/extension)")
	width := fs.Int("width", 0, "pixel width (defaults to media metadata)")
	height := fs.Int("height", 0, "pixel height (defaults to media metadata)")
	actorID := fs.String("actor-id", "operator", "operator actor id")
	actorKind := fs.String("actor-kind", "operator", "operator/agent")
	strategy := fs.String("strategy", "rendered", "producer strategy")
	modelBacked := fs.Bool("model-backed", false, "declare generative-model provenance")
	model := fs.String("model", "", "model name when --model-backed")
	prompt := fs.String("prompt", "", "prompt when --model-backed")
	negativePrompt := fs.String("negative-prompt", "", "negative prompt")
	seed := fs.String("seed", "", "generation seed")
	parameters := fs.String("parameters", "", "opaque producer parameters JSON")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(*altText) == "" {
		return errors.New("usage: video-studio promote-asset <location-id> --alt-text <text> [--asset-studio-url <url>]")
	}
	body := map[string]any{
		"alt_text": *altText, "asset_studio_url": *assetStudioURL, "label": *label, "rights": *rights,
		"media_type": *mediaType, "width": *width, "height": *height, "actor_id": *actorID, "actor_kind": *actorKind,
		"strategy": *strategy, "model_backed": *modelBacked, "model": *model, "prompt": *prompt,
		"negative_prompt": *negativePrompt, "seed": *seed, "parameters": *parameters,
	}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/locations/"+url.PathEscape(fs.Arg(0))+"/promote-asset", body, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	loc := asObject(out["location"])
	asset := asObject(out["asset"])
	fmt.Printf("Promoted to Asset Studio: %v (%v) from location %s\n", loc["uri"], asset["status"], fs.Arg(0))
	return nil
}

func cmdRegisterLocation(args []string) error {
	fs := newFS("register-location")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	uri := fs.String("uri", "", "location URI")
	mediaRole := fs.String("media-role", "picture", "media role")
	label := fs.String("label", "", "label")
	rights := fs.String("rights", "", "rights")
	retention := fs.String("retention", "", "retention")
	managed := fs.Bool("managed", false, "mark as managed storage")
	noVerify := fs.Bool("no-verify", false, "skip local verification")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 || *uri == "" {
		return errors.New("usage: video-studio register-location <version-id> --uri storage://scenario/class/path")
	}
	body := map[string]any{"uri": *uri, "media_role": *mediaRole, "label": *label, "rights": *rights, "retention": *retention, "verify": !*noVerify}
	if *managed {
		body["managed"] = true
	}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/versions/"+url.PathEscape(fs.Arg(0))+"/locations", body, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("Location registered: %v (%v)\n", out["id"], out["uri"])
	return nil
}

func cmdCreateWork(args []string) error {
	fs := newFS("create-work")
	purpose := fs.String("purpose", "", "concept|showcase|supporting|unclassified")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	title := fs.String("title", "", "title")
	id := fs.String("id", "", "work id slug")
	category := fs.String("category", "", "category")
	lane := fs.String("lane", "", "lane")
	summary := fs.String("summary", "", "summary")
	format := fs.String("format", "", "format key")
	campaign := fs.String("campaign", "", "campaign")
	tags := fs.String("tags", "", "comma-separated tags")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if *title == "" {
		return errors.New("--title is required")
	}
	body := map[string]any{"purpose": *purpose, "title": *title, "id": *id, "category": *category, "lane": *lane, "summary": *summary, "format_key": *format, "campaign": *campaign}
	if *tags != "" {
		parts := strings.Split(*tags, ",")
		clean := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				clean = append(clean, s)
			}
		}
		body["tags"] = clean
	}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/works", body, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("Work created/updated: %v\n", out["id"])
	return nil
}

func cmdCreateVersion(args []string) error {
	fs := newFS("create-version")
	modelJSON := fs.String("models", "", "JSON map from task to model ID")
	rights := fs.String("rights", "", "rights for this location")
	audio := fs.String("audio-codec", "", "audio codec when audio is present")
	video := fs.String("video-codec", "", "video codec")
	owner := fs.String("owner", "", "responsible producer or agent")
	manifest := fs.String("manifest", "", "path to generation manifest with model and task provenance")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	id := fs.String("id", "", "version id")
	label := fs.String("label", "", "version label")
	role := fs.String("role", "master", "role")
	status := fs.String("status", "draft", "status")
	uri := fs.String("uri", "", "optional location URI")
	duration := fs.Float64("duration", 0, "duration seconds")
	width := fs.Int("width", 0, "width")
	height := fs.Int("height", 0, "height")
	fps := fs.Float64("fps", 0, "fps")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: video-studio create-version <work-id> [--id version-id] [--uri ...]")
	}
	var models map[string]string
	if *modelJSON != "" {
		if err := json.Unmarshal([]byte(*modelJSON), &models); err != nil {
			return err
		}
	}
	body := map[string]any{
		"video_codec": *video, "audio_codec": *audio, "rights": *rights, "models": models,
		"owner": *owner, "manifest_path": *manifest, "id": *id, "version_label": *label, "role": *role, "status": *status, "uri": *uri,
		"duration_seconds": *duration, "width": *width, "height": *height, "fps": *fps,
	}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/works/"+url.PathEscape(fs.Arg(0))+"/versions", body, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("Version created: %v on work %s\n", out["id"], fs.Arg(0))
	return nil
}

func cmdFormats(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio formats list|show|pick|sync")
	}
	switch args[0] {
	case "show":
		fs := newFS("formats show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio formats show <key>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/formats/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		_ = asJSON
		return nil
	case "pick":
		fs := newFS("formats pick")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		seed := fs.Int64("seed", 1, "deterministic seed")
		category := fs.String("category", "", "category filter")
		format := fs.String("format", "", "format key")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		q.Set("seed", strconv.FormatInt(*seed, 10))
		if *category != "" {
			q.Set("category", *category)
		}
		if *format != "" {
			q.Set("format", *format)
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/formats/pick?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	case "list":
		fs := newFS("formats list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out struct {
			Items []struct {
				Key      string `json:"key"`
				Name     string `json:"name"`
				Category string `json:"category"`
				Status   string `json:"status"`
			} `json:"items"`
			Total int `json:"total"`
		}
		if err := doJSON(http.MethodGet, "/api/v1/formats", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d format(s)\n", out.Total)
		for _, f := range out.Items {
			fmt.Printf("%-26s %-16s %-8s %s\n", f.Key, f.Category, f.Status, f.Name)
		}
		return nil
	case "sync":
		fs := newFS("formats sync")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		dir := fs.String("dir", "templates/video", "video template directory")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		records, err := loadFormatRecords(*dir)
		if err != nil {
			return err
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/formats/sync", map[string]any{"records": records}, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Synced %v format records (total %v)\n", out["synced"], out["total"])
		return nil
	default:
		return fmt.Errorf("unknown formats command %q", args[0])
	}
}

func readJSONFile(path string) (any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

func asObject(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func asText(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func asArray(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return []any{}
}

func cmdRegistries(args []string) error {
	if len(args) == 0 || args[0] != "sync" {
		return errors.New("usage: video-studio registries sync [--dir templates/video]")
	}
	fs := newFS("registries sync")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	dir := fs.String("dir", "templates/video", "video templates directory")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args[1:]); err != nil {
		return err
	}
	formats, err := loadFormatRecords(*dir)
	if err != nil {
		return fmt.Errorf("load formats: %w", err)
	}
	var formatOut map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/formats/sync", map[string]any{"records": formats}, &formatOut); err != nil {
		return err
	}
	stagesRaw, err := readJSONFile(filepath.Join(*dir, "craft", "pipeline", "stages.json"))
	if err != nil {
		return fmt.Errorf("load pipeline stages: %w", err)
	}
	axesRaw, err := readJSONFile(filepath.Join(*dir, "craft", "pipeline", "variant-axes.json"))
	if err != nil {
		return fmt.Errorf("load variant axes: %w", err)
	}
	hooksRaw, err := readJSONFile(filepath.Join(*dir, "marketing", "hooks.json"))
	if err != nil {
		return fmt.Errorf("load hooks: %w", err)
	}
	adFormatsRaw, err := readJSONFile(filepath.Join(*dir, "marketing", "ad-formats.json"))
	if err != nil {
		return fmt.Errorf("load ad formats: %w", err)
	}
	adapters, err := loadJSONRecordsDir(filepath.Join(*dir, "adapters"))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("load adapters: %w", err)
	}
	capabilities, err := loadJSONRecordsDir(filepath.Join(*dir, "capabilities"))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("load capabilities: %w", err)
	}
	channels, err := loadJSONRecordsDir(filepath.Join(*dir, "channels"))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("load channels: %w", err)
	}
	kits, err := loadJSONRecordsDir(filepath.Join(*dir, "kits"))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("load kits: %w", err)
	}
	stylesRaw, err := readJSONFile(filepath.Join(*dir, "styles", "catalog.json"))
	if err != nil {
		return fmt.Errorf("load styles: %w", err)
	}
	styleDimensions, err := loadStyleDimensions(*dir)
	if err != nil {
		return fmt.Errorf("load style dimensions: %w", err)
	}
	captionKits, err := loadCaptionKits(*dir)
	if err != nil {
		return fmt.Errorf("load caption kits: %w", err)
	}
	body := map[string]any{
		"stages": asArray(asObject(stagesRaw)["stages"]), "variant_axes": asArray(asObject(axesRaw)["axes"]),
		"hooks": asArray(asObject(hooksRaw)["archetypes"]), "ad_formats": asArray(asObject(adFormatsRaw)["formats"]),
		"adapters": adapters, "capabilities": capabilities, "channels": channels, "kits": kits,
		"styles":           asArray(asObject(stylesRaw)["styles"]),
		"caption_kits":     captionKits,
		"style_dimensions": styleDimensions,
	}
	var out map[string]any
	if err := doJSON(http.MethodPost, "/api/v1/registries/sync", body, &out); err != nil {
		return err
	}
	result := map[string]any{"formats": formatOut["synced"], "formats_total": formatOut["total"], "registries": out["synced"]}
	if *asJSON {
		printJSON(result)
		return nil
	}
	fmt.Printf("Synced %v format records and registries: %v\n", formatOut["synced"], out["synced"])
	return nil
}

func cmdProductions(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio productions list|show|create|update|stage|pick-format|variants|variant-add|variant-update")
	}
	switch args[0] {
	case "list":
		fs := newFS("productions list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		campaign := fs.String("campaign", "", "campaign")
		status := fs.String("status", "", "status")
		lane := fs.String("lane", "", "lane")
		stage := fs.String("stage", "", "stage")
		format := fs.String("format", "", "format key")
		query := fs.String("query", "", "search")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		for k, v := range map[string]string{"campaign": *campaign, "status": *status, "lane": *lane, "stage": *stage, "format": *format, "q": *query} {
			if v != "" {
				q.Set(k, v)
			}
		}
		var out struct {
			Items []map[string]any `json:"items"`
			Total int              `json:"total"`
		}
		if err := doJSON(http.MethodGet, "/api/v1/productions?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d production(s)\n", out.Total)
		for _, p := range out.Items {
			fmt.Printf("%-34s %-8s %-10s %-22s %s\n", p["id"], p["status"], p["stage"], p["campaign"], p["title"])
		}
		return nil
	case "show":
		fs := newFS("productions show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio productions show <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/productions/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		_ = asJSON
		return nil
	case "create":
		fs := newFS("productions create")
		game := fs.String("game", "", "game production skill: minecraft or roblox")
		kit := fs.String("kit", "", "production kit id (see production-kits list)")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		id := fs.String("id", "", "production id")
		title := fs.String("title", "", "title")
		summary := fs.String("summary", "", "summary")
		campaign := fs.String("campaign", "", "campaign")
		product := fs.String("product", "", "product")
		category := fs.String("category", "", "format category")
		lane := fs.String("lane", "", "lane")
		format := fs.String("format", "", "format key")
		adFormat := fs.String("ad-format", "", "ad format key")
		hook := fs.String("hook", "", "hook archetype")
		objective := fs.String("objective", "", "objective")
		audience := fs.String("audience", "", "audience")
		offer := fs.String("offer", "", "offer")
		successMetric := fs.String("success-metric", "", "success metric")
		seed := fs.Int64("seed", 1, "deterministic seed")
		pinsRaw := fs.String("pins", "", "pins JSON")
		research := fs.String("research", "", "research mode: first|local|none")
		posture := fs.String("posture", "", "guidance posture: strict|adaptive|open")
		guidancePath := fs.String("guidance", "", "guidance JSON object or file")
		ambition := fs.String("ambition", "", "ambition/craft goal recorded in guidance")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if *title == "" {
			return errors.New("--title is required")
		}
		body := map[string]any{
			"id": *id, "title": *title, "summary": *summary, "campaign": *campaign, "product": *product,
			"category": *category, "lane": *lane, "format_key": *format, "ad_format": *adFormat, "hook_archetype": *hook,
			"objective": *objective, "audience": *audience, "offer": *offer, "success_metric": *successMetric, "seed": *seed,
		}
		if *pinsRaw != "" {
			var pins map[string]any
			if err := json.Unmarshal([]byte(*pinsRaw), &pins); err != nil {
				return fmt.Errorf("--pins must be a JSON object: %w", err)
			}
			body["pins"] = pins
		}
		if *posture != "" {
			body["posture"] = *posture
		}
		guidance, err := guidanceFromArgs(*guidancePath, *ambition, "")
		if err == nil && *game != "" {
			guidance["game"] = *game
		}
		if err == nil && *kit != "" {
			guidance["kit"] = *kit
		}
		if err == nil && *research != "" {
			guidance["research"] = *research
		}
		if err != nil {
			return err
		}
		if len(guidance) > 0 {
			body["guidance"] = guidance
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/productions", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Production created: %v (stage %v, format %v)\n", out["id"], out["stage"], out["format_key"])
		return nil
	case "update":
		fs := newFS("productions update")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		title := fs.String("title", "", "title")
		summary := fs.String("summary", "", "summary")
		campaign := fs.String("campaign", "", "campaign")
		product := fs.String("product", "", "product")
		category := fs.String("category", "", "category")
		lane := fs.String("lane", "", "lane")
		format := fs.String("format", "", "format key")
		adFormat := fs.String("ad-format", "", "ad format")
		hook := fs.String("hook", "", "hook archetype")
		objective := fs.String("objective", "", "objective")
		audience := fs.String("audience", "", "audience")
		offer := fs.String("offer", "", "offer")
		successMetric := fs.String("success-metric", "", "success metric")
		status := fs.String("status", "", "status")
		seed := fs.Int64("seed", 0, "seed")
		research := fs.String("research", "", "research mode: first|local|none")
		posture := fs.String("posture", "", "guidance posture: strict|adaptive|open")
		guidancePath := fs.String("guidance", "", "guidance JSON object or file")
		ambition := fs.String("ambition", "", "ambition/craft goal recorded in guidance")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio productions update <id> [--title X ...]")
		}
		body := map[string]any{}
		for k, v := range map[string]string{
			"title": *title, "summary": *summary, "campaign": *campaign, "product": *product, "category": *category,
			"lane": *lane, "format_key": *format, "ad_format": *adFormat, "hook_archetype": *hook,
			"objective": *objective, "audience": *audience, "offer": *offer, "success_metric": *successMetric, "status": *status,
		} {
			if v != "" {
				body[k] = v
			}
		}
		if *seed != 0 {
			body["seed"] = *seed
		}
		if *posture != "" {
			body["posture"] = *posture
		}
		guidance, err := guidanceFromArgs(*guidancePath, *ambition, "")
		if err == nil && *research != "" {
			guidance["research"] = *research
		}
		if err != nil {
			return err
		}
		if len(guidance) > 0 {
			body["guidance"] = guidance
		}
		var out map[string]any
		if err := doJSON(http.MethodPatch, "/api/v1/productions/"+url.PathEscape(fs.Arg(0)), body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Updated production %v\n", out["id"])
		return nil
	case "stage":
		fs := newFS("productions stage")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		artifactPath := fs.String("artifact", "", "artifact JSON file")
		status := fs.String("status", "", "override status")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 2 {
			return errors.New("usage: video-studio productions stage <id> <stage> [--artifact file.json]")
		}
		body := map[string]any{"status": *status, "artifact": map[string]any{}}
		if *artifactPath != "" {
			raw, err := readJSONFile(*artifactPath)
			if err != nil {
				return err
			}
			body["artifact"] = raw
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/productions/"+url.PathEscape(fs.Arg(0))+"/stages/"+url.PathEscape(fs.Arg(1)), body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		stage := asObject(out["stage"])
		gate := asObject(out["gate"])
		prod := asObject(out["production"])
		fmt.Printf("Stage %v: %v · gate ok=%v · production stage=%v\n", stage["stage"], stage["status"], gate["ok"], prod["stage"])
		if gate["ok"] != true {
			fmt.Printf("Missing: %v\n", gate["missing"])
		}
		return nil
	case "pick-format":
		fs := newFS("productions pick-format")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		seed := fs.Int64("seed", 0, "seed")
		format := fs.String("format", "", "format key")
		category := fs.String("category", "", "category")
		aesthetic := fs.String("aesthetic", "", "pin aesthetic")
		hook := fs.String("hook", "", "pin hook archetype")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio productions pick-format <id> [...]")
		}
		pins := map[string]any{}
		if *aesthetic != "" {
			pins["aesthetic"] = *aesthetic
		}
		if *hook != "" {
			pins["hook_archetype"] = *hook
		}
		body := map[string]any{"seed": *seed, "format_key": *format, "category": *category}
		if len(pins) > 0 {
			body["pins"] = pins
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/productions/"+url.PathEscape(fs.Arg(0))+"/format/pick", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		card := asObject(out["style_card"])
		fmt.Printf("Picked %v for %v (seed %v, aesthetic %v, hook %v)\n", card["format"], out["id"], card["seed"], card["primary_aesthetic"], card["hook_archetype"])
		return nil
	case "directions":
		fs := newFS("productions directions")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		count := fs.Int("count", 3, "number of materially distinct directions")
		seed := fs.Int64("seed", 0, "seed (0 uses the production seed)")
		format := fs.String("format", "", "format key")
		category := fs.String("category", "", "format category")
		pinsRaw := fs.String("pins", "", "pins JSON")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio productions directions <id> [--count 3] [--seed N] [--format X]")
		}
		body := map[string]any{"count": *count, "seed": *seed, "format_key": *format, "category": *category}
		if *pinsRaw != "" {
			var pins map[string]any
			if err := json.Unmarshal([]byte(*pinsRaw), &pins); err != nil {
				return fmt.Errorf("--pins must be a JSON object: %w", err)
			}
			body["pins"] = pins
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/productions/"+url.PathEscape(fs.Arg(0))+"/directions", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d direction(s), seed %v\n", len(asArray(out["directions"])), out["seed"])
		for _, raw := range asArray(out["directions"]) {
			d := asObject(raw)
			fmt.Printf("  [%v] %-8s %-20s hook=%-20s story=%-24s\n", d["direction_index"], d["direction_role"], d["format"], d["hook_archetype"], dimensionID(d["story_device"]))
		}
		for _, warning := range asArray(out["warnings"]) {
			fmt.Printf("warning: %v\n", warning)
		}
		return nil
	case "select-direction":
		fs := newFS("productions select-direction")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 2 {
			return errors.New("usage: video-studio productions select-direction <id> <index>")
		}
		index, err := strconv.Atoi(fs.Arg(1))
		if err != nil || index < 0 {
			return errors.New("direction index must be a non-negative integer")
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/productions/"+url.PathEscape(fs.Arg(0))+"/directions/select", map[string]any{"index": index}, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		d := asObject(out["direction"])
		fmt.Printf("Selected direction %d: %v (%v), hook %v, story %v\n", index, d["direction_name"], d["direction_role"], d["hook_archetype"], dimensionID(d["story_device"]))
		return nil
	case "variants":
		fs := newFS("productions variants")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio productions variants <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/productions/"+url.PathEscape(fs.Arg(0))+"/variants", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		printJSON(out)
		return nil
	case "variant-add":
		fs := newFS("productions variant-add")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		axis := fs.String("axis", "", "axis")
		value := fs.String("value", "", "value")
		notes := fs.String("notes", "", "notes")
		status := fs.String("status", "planned", "status")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 || *axis == "" || *value == "" {
			return errors.New("usage: video-studio productions variant-add <id> --axis X --value X")
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/productions/"+url.PathEscape(fs.Arg(0))+"/variants", map[string]any{"axis": *axis, "value": *value, "notes": *notes, "status": *status}, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Variant %v added (%v=%v)\n", out["id"], out["axis"], out["value"])
		return nil
	case "variant-generate":
		fs := newFS("productions variant-generate")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		axes := fs.String("axes", "hook", "comma-separated axes")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio productions variant-generate <id> [--axes hook,opening_frame]")
		}
		axisList := []string{}
		for _, part := range strings.Split(*axes, ",") {
			if s := strings.TrimSpace(part); s != "" {
				axisList = append(axisList, s)
			}
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/productions/"+url.PathEscape(fs.Arg(0))+"/variants/generate", map[string]any{"axes": axisList}, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Generated %d variant(s), skipped %d existing\n", len(asArray(out["created"])), len(asArray(out["skipped"])))
		return nil
	case "variant-update":
		fs := newFS("productions variant-update")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		status := fs.String("status", "", "status")
		notes := fs.String("notes", "", "notes")
		outcomePath := fs.String("outcome", "", "outcome JSON file")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio productions variant-update <variant-id> [--status X]")
		}
		body := map[string]any{"status": *status, "notes": *notes}
		if *outcomePath != "" {
			raw, err := readJSONFile(*outcomePath)
			if err != nil {
				return err
			}
			body["outcome"] = raw
		}
		var out map[string]any
		if err := doJSON(http.MethodPatch, "/api/v1/variants/"+url.PathEscape(fs.Arg(0)), body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Variant %v updated: %v\n", out["id"], out["status"])
		return nil
	default:
		return fmt.Errorf("unknown productions command %q", args[0])
	}
}

func dimensionID(value any) string {
	if m, ok := value.(map[string]any); ok {
		return fmt.Sprint(m["id"])
	}
	return fmt.Sprint(value)
}

func cmdOutcomes(args []string) error {
	fs := newFS("outcomes")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	format := fs.String("format", "", "format key")
	campaign := fs.String("campaign", "", "campaign")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{}
	if *format != "" {
		q.Set("format", *format)
	}
	if *campaign != "" {
		q.Set("campaign", *campaign)
	}
	var out map[string]any
	if err := doJSON(http.MethodGet, "/api/v1/outcomes?"+q.Encode(), nil, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	fmt.Printf("%v measured outcome(s)\n", out["total"])
	for _, raw := range asArray(out["items"]) {
		item := asObject(raw)
		fmt.Printf("%-28s %-20s %s = %s %v\n", item["production_id"], item["format_key"], item["axis"], item["value"], item["outcome"])
	}
	return nil
}

func cmdKits(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio kits list|show <format-key>")
	}
	switch args[0] {
	case "list":
		fs := newFS("kits list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/kits", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d kit(s)\n", int(out["total"].(float64)))
		for _, raw := range asArray(out["items"]) {
			item := asObject(raw)
			fmt.Printf("%-28s %-18s %-8s proof=%v outcomes=%v\n", item["format_key"], item["category"], item["status"], item["proof_status"], item["outcome_count"])
		}
		return nil
	case "show":
		fs := newFS("kits show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio kits show <format-key>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/kits/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		printJSON(out)
		return nil
	default:
		return fmt.Errorf("unknown kits command %q", args[0])
	}
}

func cmdAdFormats(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio ad-formats list|show <id>")
	}
	switch args[0] {
	case "list":
		fs := newFS("ad-formats list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		family := fs.String("family", "", "family filter")
		medium := fs.String("medium", "", "medium filter (video|static)")
		funnel := fs.String("funnel", "", "funnel filter")
		grade := fs.String("evidence-grade", "", "evidence grade filter (primary|directional)")
		query := fs.String("query", "", "text search")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		for k, v := range map[string]string{"family": *family, "medium": *medium, "funnel": *funnel, "evidence_grade": *grade, "q": *query} {
			if v != "" {
				q.Set(k, v)
			}
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/ad-formats?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d ad format(s)\n", int(out["total"].(float64)))
		for _, raw := range asArray(out["items"]) {
			f := asObject(raw)
			score := ""
			if hr, ok := f["hit_rate_pct"].(float64); ok && hr > 0 {
				score = fmt.Sprintf(" hit=%.1f%%", hr)
			} else if rank, ok := f["leaderboard_rank"].(float64); ok && rank > 0 {
				score = fmt.Sprintf(" rank=#%.0f", rank)
			}
			fmt.Printf("%-30s %-18s %-14s %-10s%s\n", f["id"], f["family"], f["funnel"], f["evidence_grade"], score)
		}
		return nil
	case "show":
		fs := newFS("ad-formats show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio ad-formats show <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/ad-formats/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		printJSON(out)
		return nil
	default:
		return fmt.Errorf("unknown ad-formats command %q", args[0])
	}
}

func cmdAdapters(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio adapters list|show <id>")
	}
	switch args[0] {
	case "list":
		fs := newFS("adapters list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		kind := fs.String("kind", "", "kind filter")
		status := fs.String("status", "", "status filter")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		if *kind != "" {
			q.Set("kind", *kind)
		}
		if *status != "" {
			q.Set("status", *status)
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/adapters?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d adapter(s)\n", int(out["total"].(float64)))
		for _, raw := range asArray(out["items"]) {
			a := asObject(raw)
			fmt.Printf("%-24s %-16s %-12s %-10s %v\n", a["id"], a["kind"], a["status"], a["owner_type"], a["name"])
		}
		return nil
	case "show":
		fs := newFS("adapters show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio adapters show <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/adapters/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		_ = asJSON
		return nil
	default:
		return fmt.Errorf("unknown adapters command %q", args[0])
	}
}

func cmdCapabilities(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio capabilities list|show <id>")
	}
	switch args[0] {
	case "list":
		fs := newFS("capabilities list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/capabilities", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d capability(ies)\n", int(out["total"].(float64)))
		for _, raw := range asArray(out["items"]) {
			c := asObject(raw)
			fmt.Printf("%-12s %-18s %v\n", c["id"], c["skill"], c["name"])
		}
		return nil
	case "show":
		fs := newFS("capabilities show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio capabilities show <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/capabilities/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		_ = asJSON
		return nil
	default:
		return fmt.Errorf("unknown capabilities command %q", args[0])
	}
}

func cmdChannels(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio channels list|show <id>")
	}
	switch args[0] {
	case "list":
		fs := newFS("channels list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		kind := fs.String("kind", "", "kind filter")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		if *kind != "" {
			q.Set("kind", *kind)
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/channels?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d reference channel(s)\n", int(out["total"].(float64)))
		for _, raw := range asArray(out["items"]) {
			c := asObject(raw)
			fmt.Printf("%-24s %-14s %v\n", c["id"], c["kind"], c["name"])
		}
		return nil
	case "show":
		fs := newFS("channels show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio channels show <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/channels/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		_ = asJSON
		return nil
	default:
		return fmt.Errorf("unknown channels command %q", args[0])
	}
}

func cmdProductionKits(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio production-kits list|show <id>")
	}
	switch args[0] {
	case "list":
		fs := newFS("production-kits list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		kind := fs.String("kind", "", "kind filter")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		if *kind != "" {
			q.Set("kind", *kind)
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/production-kits?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d production kit(s)\n", int(out["total"].(float64)))
		for _, raw := range asArray(out["items"]) {
			k := asObject(raw)
			fmt.Printf("%-24s %-14s %v\n", k["id"], k["kind"], k["name"])
		}
		return nil
	case "show":
		fs := newFS("production-kits show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio production-kits show <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/production-kits/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		_ = asJSON
		return nil
	default:
		return fmt.Errorf("unknown production-kits command %q", args[0])
	}
}

func cmdStudio(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio studio plan|episode ... ; studio sources ; studio validate")
	}
	tool := filepath.Join("tools", "media-production", "studio_plan.py")
	if args[0] == "episode" {
		tool = filepath.Join("tools", "media-production", "episode_plan.py")
		args = args[1:]
		if len(args) == 0 {
			return errors.New("usage: video-studio studio episode plan --channel X|--kit Y [--runtime N] [--out F] | studio episode validate F")
		}
	}
	if args[0] == "film" {
		tool = filepath.Join("tools", "media-production", "film_assemble.py")
		args = args[1:]
		if len(args) == 0 {
			return errors.New("usage: video-studio studio film build|check|scaffold-script ...")
		}
	}
	if args[0] == "research" {
		tool = filepath.Join("tools", "media-production", "research_dossier.py")
		args = args[1:]
		if len(args) == 0 {
			return errors.New("usage: video-studio studio research new|from-episode|validate|to-citations ...")
		}
	}
	if _, err := os.Stat(tool); err != nil {
		return fmt.Errorf("studio tool not found at %q (run video-studio from the repository root)", tool)
	}
	command := exec.Command("python3", append([]string{tool}, args...)...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	return command.Run()
}

func cmdCaptionKits(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio caption-kits list|show <id>")
	}
	switch args[0] {
	case "list":
		fs := newFS("caption-kits list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/caption-kits", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d caption kit(s)\n", int(out["total"].(float64)))
		for _, raw := range asArray(out["items"]) {
			k := asObject(raw)
			fmt.Printf("%-24s %-20s %v\n", k["id"], k["caption_family"], k["name"])
		}
		return nil
	case "show":
		fs := newFS("caption-kits show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio caption-kits show <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/caption-kits/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		_ = asJSON
		return nil
	default:
		return fmt.Errorf("unknown caption-kits command %q", args[0])
	}
}

func guidanceFromArgs(path, ambition, posture string) (map[string]any, error) {
	guidance := map[string]any{}
	if raw := strings.TrimSpace(path); raw != "" {
		data := []byte(raw)
		if !strings.HasPrefix(raw, "{") {
			var err error
			data, err = os.ReadFile(path)
			if err != nil {
				return nil, err
			}
		}
		if err := json.Unmarshal(data, &guidance); err != nil || guidance == nil {
			return nil, errors.New("--guidance must contain a JSON object or name a file containing one")
		}
	}
	if strings.TrimSpace(ambition) != "" {
		guidance["ambition"] = strings.TrimSpace(ambition)
	}
	if strings.TrimSpace(posture) != "" {
		guidance["posture"] = strings.TrimSpace(posture)
	}
	return guidance, nil
}

func cmdReviewQueue(args []string) error {
	fs := newFS("review-queue")
	purpose := fs.String("purpose", "", "concept|showcase|supporting|unclassified")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	status := fs.String("status", "", "unrated|needs_revision|needs_investigation|rated|flagged")
	category := fs.String("category", "", "category filter")
	lane := fs.String("lane", "", "lane filter")
	query := fs.String("query", "", "search query")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{}
	for key, value := range map[string]string{
		"purpose": *purpose, "status": *status, "category": *category, "lane": *lane, "q": *query,
	} {
		if strings.TrimSpace(value) != "" {
			q.Set(key, strings.TrimSpace(value))
		}
	}
	path := "/api/v1/review/queue"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out map[string]any
	if err := doJSON(http.MethodGet, path, nil, &out); err != nil {
		return err
	}
	if *asJSON {
		printJSON(out)
		return nil
	}
	counts := asObject(out["counts"])
	fmt.Printf("Review queue: %v work(s) · unrated %v · needs revision %v · needs investigation %v · rated %v · publish ready %v\n",
		out["count"], counts["unrated"], counts["needs_revision"], counts["needs_investigation"], counts["rated"], counts["publish_ready"])
	for _, raw := range asArray(out["items"]) {
		row := asObject(raw)
		rating := "-"
		if row["latest_rating"] != nil {
			rating = fmt.Sprintf("%v", row["latest_rating"])
		}
		fmt.Printf("%-22v %-42v %s %-38v rating=%s flags=%v findings=%v\n",
			row["review_state"], asText(row["work_title"]), asText(row["version_id"]), asText(row["category"])+"/"+asText(row["lane"]),
			rating, row["open_flag_count"], row["open_finding_count"])
	}
	return nil
}

func cmdClassify(args []string) error {
	fs := newFS("classify")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	file := fs.String("file", "", "classification JSON file (schema vrooli.video.work-classifications/v1)")
	dryRun := fs.Bool("dry-run", false, "Print planned updates without patching works")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*file) == "" {
		return errors.New("usage: video-studio classify --file <classifications.json> [--dry-run]")
	}
	raw, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	var doc struct {
		Works map[string]map[string]any `json:"works"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("parse %s: %w", *file, err)
	}
	if len(doc.Works) == 0 {
		if err := json.Unmarshal(raw, &doc.Works); err != nil {
			return fmt.Errorf("parse %s: expected a 'works' map keyed by work id", *file)
		}
	}
	ids := make([]string, 0, len(doc.Works))
	for id := range doc.Works {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	updated, failed := 0, 0
	rows := []map[string]any{}
	allowed := map[string]bool{"purpose": true, "format_key": true, "campaign": true, "category": true, "lane": true, "status": true, "summary": true}
	for _, id := range ids {
		fields := map[string]any{}
		for key, value := range doc.Works[id] {
			if allowed[key] {
				fields[key] = value
			}
		}
		if len(fields) == 0 {
			continue
		}
		if *dryRun {
			rows = append(rows, map[string]any{"work_id": id, "fields": fields, "status": "planned"})
			continue
		}
		if err := doJSON(http.MethodPatch, "/api/v1/works/"+url.PathEscape(id), fields, nil); err != nil {
			failed++
			rows = append(rows, map[string]any{"work_id": id, "fields": fields, "status": "failed", "error": err.Error()})
			continue
		}
		updated++
		rows = append(rows, map[string]any{"work_id": id, "fields": fields, "status": "updated"})
	}
	result := map[string]any{
		"file": *file, "planned": len(rows), "updated": updated, "failed": failed,
		"dry_run": *dryRun, "items": rows,
	}
	if *asJSON {
		printJSON(result)
		return nil
	}
	if *dryRun {
		fmt.Printf("Would update %d work(s) from %s\n", len(rows), *file)
		for _, row := range rows {
			fmt.Printf("%-46v %v\n", row["work_id"], row["fields"])
		}
		return nil
	}
	fmt.Printf("Classified %d work(s) from %s (%d failed)\n", updated, *file, failed)
	if failed > 0 {
		return fmt.Errorf("%d work update(s) failed", failed)
	}
	return nil
}

func cmdQuality(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio quality <config|prompt|snapshots|snapshot|sync|findings|finding|add|update|resolve|fix-queue|propagation|propagate|flags|flag-update|trust>")
	}
	switch args[0] {
	case "config":
		fs := newFS("quality config")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/config", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Default research: %v\n", out["default_research"])
		fmt.Printf("Default posture: %v\n", out["default_posture"])
		fmt.Printf("Facets: %d · severities: %d · decisions: %d · statuses: %d\n",
			len(asArray(out["facets"])), len(asArray(out["severities"])), len(asArray(out["decisions"])), len(asArray(out["statuses"])))
		postures := asObject(out["postures"])
		for _, name := range []string{"strict", "adaptive", "open", "unrecorded"} {
			p := asObject(postures[name])
			fmt.Printf("\n%s — %v\n  %v\n  use when: %v\n  directive: %v\n",
				name, p["label"], p["summary"], p["use_when"], p["directive"])
		}
		fmt.Printf("\nHard invariants (bind in every posture):\n")
		for _, inv := range asArray(out["invariants"]) {
			fmt.Printf("- %v\n", inv)
		}
		fmt.Printf("\nUse `--json` for the full propagation rules, auto-flag policy and vocabularies.\n")
		return nil
	case "prompt":
		fs := newFS("quality prompt")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		research := fs.String("research", "", "research mode: first|local|none")
		posture := fs.String("posture", "", "strict|adaptive|open")
		format := fs.String("format", "", "format key")
		production := fs.String("production", "", "production id whose posture, guidance and flags to include")
		skills := fs.String("skills", "", "comma-separated extra skill IDs")
		deviations := fs.String("deviations", "", "comma-separated recorded departures")
		ambition := fs.String("ambition", "", "ambition statement")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		for key, value := range map[string]string{
			"research": *research, "posture": *posture, "format": *format, "production": *production,
			"skills": *skills, "deviations": *deviations, "ambition": *ambition,
		} {
			if strings.TrimSpace(value) != "" {
				q.Set(key, strings.TrimSpace(value))
			}
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/prompt?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Print(asText(out["prompt"]))
		return nil
	case "snapshots":
		fs := newFS("quality snapshots")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		scope := fs.String("scope", "", "scope filter: project|research")
		refresh := fs.Bool("refresh", false, "rebuild snapshots before listing")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		if *scope != "" {
			q.Set("scope", *scope)
		}
		if *refresh {
			q.Set("refresh", "1")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/snapshots?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		rows := asArray(out["snapshots"])
		fmt.Printf("%d snapshot(s)\n", len(rows))
		for _, raw := range rows {
			s := asObject(raw)
			fmt.Printf("%-12.12s %-34s %-10s %-9s audit=%-5v unknown=%-2v %v\n",
				fmt.Sprint(s["snapshot_id"]), fmt.Sprint(s["version_id"]), fmt.Sprint(s["posture"]),
				fmt.Sprint(s["production_stage"]), s["audit_passed"], s["unknown_count"], s["title"])
		}
		return nil
	case "snapshot":
		fs := newFS("quality snapshot")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio quality snapshot <version-id> [--json]")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/snapshots/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		version := asObject(out["version"])
		production := asObject(out["production"])
		recipe := asObject(out["recipe"])
		guidance := asObject(recipe["guidance"])
		evidence := asObject(out["evidence"])
		audit := asObject(evidence["audit"])
		fmt.Printf("Snapshot %v · version %v\n", out["snapshot_id"], version["id"])
		fmt.Printf("Title: %v · status %v · %v · %v\n", version["title"], version["status"], version["format_key"], version["sha256"])
		fmt.Printf("Production: %v · stage %v · status %v\n", production["id"], production["stage"], production["status"])
		fmt.Printf("Posture: %v (recorded=%v)\n", guidance["posture"], guidance["recorded"])
		if directive := fmt.Sprint(guidance["directive"]); directive != "" && directive != "<nil>" {
			fmt.Printf("Directive: %s\n", directive)
		}
		fmt.Printf("Skills:\n")
		for _, raw := range asArray(guidance["skills"]) {
			skill := asObject(raw)
			fmt.Printf("- %v (%v, source %v)\n", skill["id"], skill["usage"], skill["source"])
		}
		for _, raw := range asArray(guidance["inferred_skills"]) {
			skill := asObject(raw)
			fmt.Printf("- %v (inferred from %v)\n", skill["id"], skill["source"])
		}
		deviations := asArray(guidance["deviations"])
		if len(deviations) > 0 {
			fmt.Printf("Deviations:\n")
			for _, raw := range deviations {
				fmt.Printf("- %v\n", asObject(raw)["note"])
			}
		}
		setVsSeeded := asObject(recipe["set_vs_seeded"])
		fmt.Printf("Set vs seeded: %v\n", setVsSeeded["sources"])
		fmt.Printf("Selected direction: %v\n", setVsSeeded["selected_direction"])
		fmt.Printf("Audit: passed=%v reports=%v rules=%v failed=%v\n", audit["passed"], audit["report_count"], audit["rule_count"], audit["failed_rules"])
		if unknowns := asArray(out["unknowns"]); len(unknowns) > 0 {
			fmt.Printf("Unknowns:\n")
			for _, unknown := range unknowns {
				fmt.Printf("- %v\n", unknown)
			}
		}
		fmt.Printf("Use `--json` for the exact style card, stage artifacts, reviews, rights and evidence.\n")
		return nil
	case "sync":
		fs := newFS("quality sync")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		scope := fs.String("scope", "", "scope filter: project|research")
		versionID := fs.String("version-id", "", "single exact version id")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		body := map[string]any{}
		if *scope != "" {
			body["scope"] = *scope
		}
		if *versionID != "" {
			body["version_id"] = *versionID
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/quality/sync", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Snapshots: %v checked · %v changed\n", out["count"], out["changed"])
		return nil
	case "findings":
		fs := newFS("quality findings")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		versionID := fs.String("version", "", "version id filter")
		facet := fs.String("facet", "", "facet filter")
		status := fs.String("status", "", "status filter")
		severity := fs.String("severity", "", "severity filter")
		kind := fs.String("kind", "", "kind filter")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		for key, value := range map[string]string{"version_id": *versionID, "facet": *facet, "status": *status, "severity": *severity, "kind": *kind} {
			if value != "" {
				q.Set(key, value)
			}
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/findings?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		rows := asArray(out["findings"])
		fmt.Printf("%d finding(s)\n", len(rows))
		for _, raw := range rows {
			f := asObject(raw)
			fmt.Printf("%v %-8v %-8v %-13v %-30v %v\n", f["id"], f["facet"], f["severity"], f["status"], f["version_id"], f["title"])
		}
		return nil
	case "finding":
		fs := newFS("quality finding")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio quality finding <finding-id> [--json]")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/findings/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%v — %v\n", out["id"], out["title"])
		fmt.Printf("Version: %v · facet %v · kind %v · severity %v · status %v\n", out["version_id"], out["facet"], out["kind"], out["severity"], out["status"])
		fmt.Printf("Decision: %v · rating: %v · root cause: %v\n", out["decision"], out["rating"], out["root_cause"])
		fmt.Printf("\n%v\n", out["statement"])
		if desired := fmt.Sprint(out["desired_outcome"]); desired != "" && desired != "<nil>" {
			fmt.Printf("\nDesired outcome: %v\n", desired)
		}
		for _, raw := range asArray(out["flags"]) {
			flag := asObject(raw)
			fmt.Printf("\nFLAG %v → %v %v [%v] score %v\n  %v\n", flag["id"], flag["target_kind"], flag["target_id"], flag["status"], flag["score"], flag["why"])
		}
		fmt.Printf("\nUse `--json` for scope, evidence, tags and history.\n")
		return nil
	case "add":
		fs := newFS("quality add")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		facet := fs.String("facet", "other", "facet")
		kind := fs.String("kind", "defect", "kind")
		severity := fs.String("severity", "medium", "severity")
		decision := fs.String("decision", "", "decision")
		rating := fs.Float64("rating", -1, "rating 0-10")
		title := fs.String("title", "", "short title")
		desired := fs.String("desired-outcome", "", "desired outcome")
		rootCause := fs.String("root-cause", "", "root cause class")
		sharedEntity := fs.String("shared-entity", "", "shared entity key, e.g. aesthetic:japanese-swiss")
		rootNote := fs.String("root-note", "", "root cause note")
		tagsRaw := fs.String("tag", "", "comma-separated tags")
		scopeType := fs.String("scope-type", "", "version|timeline|shot|frame|artifact|channel")
		startSeconds := fs.Float64("start-seconds", -1, "scope start seconds")
		endSeconds := fs.Float64("end-seconds", -1, "scope end seconds")
		shot := fs.String("shot", "", "scope shot")
		artifact := fs.String("artifact", "", "scope artifact path")
		evidence := fs.String("evidence", "", "evidence note")
		actor := fs.String("actor", "", "actor name")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 2 {
			return errors.New("usage: video-studio quality add <version-id> \"<statement>\" [--facet X ...]")
		}
		payload := map[string]any{
			"version_id": fs.Arg(0), "statement": fs.Arg(1), "facet": *facet, "kind": *kind, "severity": *severity,
		}
		if *decision != "" {
			payload["decision"] = *decision
		}
		if *rating >= 0 {
			payload["rating"] = *rating
		}
		if *title != "" {
			payload["title"] = *title
		}
		if *desired != "" {
			payload["desired_outcome"] = *desired
		}
		if *rootCause != "" || *sharedEntity != "" || *rootNote != "" {
			root := map[string]any{}
			if *rootCause != "" {
				root["class"] = *rootCause
			}
			if *sharedEntity != "" {
				root["shared_entity"] = *sharedEntity
			}
			if *rootNote != "" {
				root["note"] = *rootNote
			}
			payload["root_cause"] = root
		}
		if *tagsRaw != "" {
			tags := []string{}
			for _, tag := range strings.Split(*tagsRaw, ",") {
				if trimmed := strings.TrimSpace(tag); trimmed != "" {
					tags = append(tags, trimmed)
				}
			}
			payload["tags"] = tags
		}
		scope := map[string]any{}
		if *scopeType != "" {
			scope["type"] = *scopeType
		}
		if *startSeconds >= 0 {
			scope["start_seconds"] = *startSeconds
		}
		if *endSeconds >= 0 {
			scope["end_seconds"] = *endSeconds
		}
		if *shot != "" {
			scope["shot"] = *shot
		}
		if *artifact != "" {
			scope["artifact"] = *artifact
		}
		if len(scope) > 0 {
			if _, ok := scope["type"]; !ok {
				scope["type"] = "timeline"
			}
			payload["scope"] = scope
		}
		if *evidence != "" {
			payload["evidence"] = []string{*evidence}
		}
		if *actor != "" {
			actorOverride = *actor
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/quality/findings", payload, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		finding := asObject(out["finding"])
		fmt.Printf("Created finding %v (%v · %v · %v)\n", finding["id"], finding["facet"], finding["severity"], finding["status"])
		fmt.Printf("Auto flags: %v\n", out["auto_flags"])
		for _, raw := range asArray(out["flags"]) {
			flag := asObject(raw)
			fmt.Printf("  flagged %v %v — %v (score %v): %v\n", flag["target_kind"], flag["target_id"], flag["target_title"], flag["score"], flag["why"])
		}
		return nil
	case "update":
		fs := newFS("quality update")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		status := fs.String("status", "", "status")
		facet := fs.String("facet", "", "facet")
		severity := fs.String("severity", "", "severity")
		decision := fs.String("decision", "", "decision")
		resolution := fs.String("resolution-note", "", "resolution note")
		desired := fs.String("desired-outcome", "", "desired outcome")
		title := fs.String("title", "", "title")
		statement := fs.String("statement", "", "statement")
		rating := fs.Float64("rating", -1, "rating 0-10")
		actor := fs.String("actor", "", "actor name")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio quality update <finding-id> [--status X ...]")
		}
		patch := map[string]any{}
		for key, value := range map[string]string{
			"status": *status, "facet": *facet, "severity": *severity, "decision": *decision,
			"resolution_note": *resolution, "desired_outcome": *desired, "title": *title, "statement": *statement,
		} {
			if value != "" {
				patch[key] = value
			}
		}
		if *rating >= 0 {
			patch["rating"] = *rating
		}
		if len(patch) == 0 {
			return errors.New("provide at least one field to update")
		}
		if *actor != "" {
			actorOverride = *actor
		}
		var out map[string]any
		if err := doJSON(http.MethodPatch, "/api/v1/quality/findings/"+url.PathEscape(fs.Arg(0)), patch, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Updated finding %v · status %v · decision %v\n", out["id"], out["status"], out["decision"])
		return nil
	case "fix-queue":
		fs := newFS("quality fix-queue")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		severity := fs.String("severity", "", "severity filter")
		facet := fs.String("facet", "", "facet filter")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		if *severity != "" {
			q.Set("severity", *severity)
		}
		if *facet != "" {
			q.Set("facet", *facet)
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/fix-queue?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		counts := asObject(out["counts"])
		fmt.Printf("%v work order(s) · open findings %v · open flags %v\n", out["count"], counts["open_findings"], counts["open_flags"])
		for _, raw := range asArray(out["items"]) {
			job := asObject(raw)
			fmt.Printf("\n[%v %v] %v — %v / %v · owner %v\n  %v\n", job["priority"], job["score"], job["kind"], job["facet"], job["severity"], job["owner"], job["title"])
			if statement := asText(job["statement"]); statement != "" {
				fmt.Printf("  %s\n", statement)
			}
			if desired := asText(job["desired_outcome"]); desired != "" {
				fmt.Printf("  desired: %s\n", desired)
			}
			for _, rawCommand := range asArray(job["commands"]) {
				fmt.Printf("  $ %v\n", rawCommand)
			}
		}
		return nil
	case "resolve":
		fs := newFS("quality resolve")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		fixVersion := fs.String("fix-version", "", "exact version id that fixes the finding")
		status := fs.String("status", "fixed", "fixed|verified")
		note := fs.String("note", "", "resolution note/evidence")
		keepFlags := fs.Bool("keep-flags-open", false, "do not resolve related flags")
		actor := fs.String("actor", "", "actor name")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 || strings.TrimSpace(*fixVersion) == "" {
			return errors.New("usage: video-studio quality resolve <finding-id> --fix-version <version-id> [--status fixed|verified] [--note X]")
		}
		body := map[string]any{
			"fix_version_id": *fixVersion, "status": *status, "note": *note,
			"resolve_flags": !*keepFlags,
		}
		if *actor != "" {
			actorOverride = *actor
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/quality/findings/"+url.PathEscape(fs.Arg(0))+"/resolve", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		finding := asObject(out["finding"])
		fmt.Printf("Resolved finding %v → %v · fix version %v\n", finding["id"], finding["status"], finding["fix_version_id"])
		if note := asText(finding["resolution_note"]); note != "" {
			fmt.Printf("  %s\n", note)
		}
		fmt.Printf("Related flags resolved: %v\n", out["resolved_flag_count"])
		return nil
	case "propagation":
		fs := newFS("quality propagation")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio quality propagation <finding-id> [--json]")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/findings/"+url.PathEscape(fs.Arg(0))+"/propagation", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%v candidate(s) · %v eligible for auto-flag\n", out["count"], out["eligible_count"])
		for _, raw := range asArray(out["candidates"]) {
			c := asObject(raw)
			fmt.Printf("\n%v %v — %v (score %v, eligible %v, existing flags %v)\n  %v\n",
				c["target_kind"], c["target_id"], c["title"], c["score"], c["eligible"], c["existing_flags"], c["why"])
		}
		return nil
	case "propagate":
		fs := newFS("quality propagate")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		targetsRaw := fs.String("target", "", "comma-separated kind:id targets, e.g. production:film-b")
		includeIneligible := fs.Bool("include-ineligible", false, "include non-eligible candidates when targets omitted")
		note := fs.String("note", "", "flag note")
		actor := fs.String("actor", "", "actor name")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio quality propagate <finding-id> [--target production:<id>] [--note X]")
		}
		targets := []map[string]any{}
		if strings.TrimSpace(*targetsRaw) != "" {
			for _, item := range strings.Split(*targetsRaw, ",") {
				parts := strings.SplitN(strings.TrimSpace(item), ":", 2)
				if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
					return fmt.Errorf("invalid --target %q; expected kind:id", item)
				}
				targets = append(targets, map[string]any{"kind": parts[0], "id": parts[1]})
			}
		}
		body := map[string]any{"targets": targets, "include_ineligible": *includeIneligible, "note": *note}
		if *actor != "" {
			actorOverride = *actor
		}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/quality/findings/"+url.PathEscape(fs.Arg(0))+"/propagate", body, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Selected %v candidate(s) · created %v new flag(s)\n", out["selected"], out["created"])
		for _, raw := range asArray(out["flags"]) {
			flag := asObject(raw)
			fmt.Printf("  %v %v — %v (status %v)\n", flag["target_kind"], flag["target_id"], flag["target_title"], flag["status"])
		}
		return nil
	case "flags":
		fs := newFS("quality flags")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		status := fs.String("status", "", "status filter")
		targetKind := fs.String("target-kind", "", "production|version")
		targetID := fs.String("target-id", "", "target id")
		finding := fs.String("finding", "", "finding id")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		for key, value := range map[string]string{"status": *status, "target_kind": *targetKind, "target_id": *targetID, "finding_id": *finding} {
			if value != "" {
				q.Set(key, value)
			}
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/flags?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		rows := asArray(out["flags"])
		fmt.Printf("%d flag(s)\n", len(rows))
		for _, raw := range rows {
			flag := asObject(raw)
			fmt.Printf("%v → %v %v · %v · %v · score %v\n  %v\n", flag["id"], flag["target_kind"], flag["target_id"], flag["status"], flag["target_title"], flag["score"], flag["why"])
		}
		return nil
	case "flag-update":
		fs := newFS("quality flag-update")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		status := fs.String("status", "", "status")
		note := fs.String("note", "", "note")
		actor := fs.String("actor", "", "actor name")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio quality flag-update <flag-id> [--status X] [--note X]")
		}
		patch := map[string]any{}
		if *status != "" {
			patch["status"] = *status
		}
		if *note != "" {
			patch["note"] = *note
		}
		if len(patch) == 0 {
			return errors.New("provide --status and/or --note")
		}
		if *actor != "" {
			actorOverride = *actor
		}
		var out map[string]any
		if err := doJSON(http.MethodPatch, "/api/v1/quality/flags/"+url.PathEscape(fs.Arg(0)), patch, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("Updated flag %v → %v\n", out["id"], out["status"])
		return nil
	case "trust":
		fs := newFS("quality trust")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/quality/trust", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		totals := asObject(out["totals"])
		fmt.Printf("Versions %v · findings %v (open %v, blockers %v) · open flags %v · rated %v · approved %v\n",
			totals["versions"], totals["findings"], totals["open_findings"], totals["blockers"], totals["open_flags"], totals["rated_versions"], totals["approved_versions"])
		fmt.Printf("%v\n", out["note"])
		for _, dim := range []string{"formats", "approaches", "aesthetics", "hooks", "story_devices", "palette_systems", "type_treatments", "motion_languages", "sound_palettes", "caption_kits", "ad_formats", "channels", "skills", "postures", "technologies"} {
			items := asArray(asObject(asObject(out["dimensions"])[dim])["items"])
			if len(items) == 0 {
				continue
			}
			fmt.Printf("\n%s (%d)\n", dim, len(items))
			for _, raw := range items {
				row := asObject(raw)
				fmt.Printf("  %-34v %-13v versions=%-2v audit_pass=%-2v rated=%-2v approved=%-2v open=%-2v blockers=%v\n",
					row["id"], row["trust_state"], row["versions"], row["audit_passed"], row["rated"], row["approved"], row["open_findings"], row["open_blockers"])
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown quality command %q", args[0])
	}
}

func loadStyleDimensions(dir string) ([]map[string]any, error) {
	out := []map[string]any{}
	raw, err := readJSONFile(filepath.Join(dir, "craft", "pipeline", "style-dimensions.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	obj := asObject(raw)
	for plural, kind := range map[string]string{
		"story_devices": "story_device", "palette_systems": "palette_system",
		"type_treatments": "type_treatment", "motion_languages": "motion_language", "sound_palettes": "sound_palette",
	} {
		for _, entry := range asArray(obj[plural]) {
			rec := map[string]any{}
			for k, v := range asObject(entry) {
				rec[k] = v
			}
			rec["kind"] = kind
			rec["payload"] = asObject(entry)
			out = append(out, rec)
		}
	}
	kitsRaw, err := readJSONFile(filepath.Join(dir, "craft", "text", "kits.json"))
	if err == nil {
		for _, entry := range asArray(asObject(kitsRaw)["kits"]) {
			rec := map[string]any{}
			for k, v := range asObject(entry) {
				rec[k] = v
			}
			rec["kind"] = "text_kit"
			rec["payload"] = asObject(entry)
			out = append(out, rec)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return out, nil
}

func loadJSONRecordsDir(dir string) ([]map[string]any, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	records := make([]map[string]any, 0, len(names))
	for _, name := range names {
		raw, err := readJSONFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if rec, ok := raw.(map[string]any); ok {
			records = append(records, rec)
		}
	}
	return records, nil
}

// loadCaptionKits reads the text/caption craft kits and normalizes them into
// library records (with a synthesized name and kind) so captions can carry
// reference evidence like formats, styles and kits.
func loadCaptionKits(dir string) ([]map[string]any, error) {
	raw, err := readJSONFile(filepath.Join(dir, "craft", "text", "kits.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return []map[string]any{}, nil
		}
		return nil, err
	}
	out := []map[string]any{}
	for _, entry := range asArray(asObject(raw)["kits"]) {
		rec := map[string]any{}
		for k, v := range asObject(entry) {
			rec[k] = v
		}
		if _, ok := rec["name"]; !ok {
			rec["name"] = humanizeID(fmt.Sprintf("%v", rec["id"])) + " Captions"
		}
		rec["kind"] = "caption"
		out = append(out, rec)
	}
	return out, nil
}

// humanizeID turns a slug (clean-explainer) into a label (Clean Explainer).
func humanizeID(id string) string {
	parts := strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '_' })
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}

func loadFormatRecords(dir string) ([]map[string]any, error) {
	formatsDir := filepath.Join(dir, "formats")
	if st, err := os.Stat(formatsDir); err != nil || !st.IsDir() {
		formatsDir = dir
	}
	entries, err := os.ReadDir(formatsDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	records := make([]map[string]any, 0, len(names))
	for _, name := range names {
		full := filepath.Join(formatsDir, name)
		raw, err := os.ReadFile(full)
		if err != nil {
			return nil, err
		}
		var rec map[string]any
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("%s: %w", full, err)
		}
		if _, ok := rec["_path"]; !ok {
			rec["_path"] = filepath.ToSlash(full)
		}
		records = append(records, rec)
	}
	return records, nil
}

func cmdShowcases(args []string) error {
	fs := newFS("showcases")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	count := fs.Int("count", 3, "batch size")
	format := fs.String("format", "", "format key")
	asJSON := fs.Bool("json", false, "include all routes")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	var result map[string]any
	q := url.Values{"count": {strconv.Itoa(*count)}, "format": {*format}}
	if err := doJSON(http.MethodGet, "/api/v1/quality/showcases?"+q.Encode(), nil, &result); err != nil {
		return err
	}
	if *asJSON {
		printJSON(result)
		return nil
	}
	batch, _ := result["batch"].([]any)
	for _, item := range batch {
		fmt.Println(item.(map[string]any)["prompt"])
	}
	return nil
}

func cmdLinkBaseline(args []string) error {
	fs := newFS("link-baseline")
	fs.StringVar(&apiOverride, "api-url", "", "API base URL")
	path := fs.String("manifest", "", "standalone video deliverable manifest")
	if err := parseArgs(fs, args); err != nil {
		return err
	}
	if *path == "" || fs.NArg() != 1 {
		return errors.New("provide a source version and --manifest")
	}
	abs, err := filepath.Abs(*path)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return err
	}
	var manifest struct {
		ID     string `json:"deliverable_id"`
		Kind   string `json:"kind"`
		At     string `json:"at"`
		Title  string `json:"title"`
		Note   string `json:"note"`
		SHA256 string `json:"sha256"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return err
	}
	if manifest.Kind != "video" || manifest.ID == "" {
		return errors.New("expected standalone video manifest with deliverable_id")
	}
	var result map[string]any
	body := map[string]any{"title": manifest.Title, "note": manifest.Note, "at": manifest.At, "sha256": manifest.SHA256, "manifest_path": abs, "version_id": fs.Arg(0)}
	if err := doJSON(http.MethodPost, "/api/v1/works/"+url.PathEscape(manifest.ID)+"/baselines", body, &result); err != nil {
		return err
	}
	printJSON(result)
	return nil
}

func cmdStyles(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio styles list|show <id>")
	}
	switch args[0] {
	case "list":
		fs := newFS("styles list")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/styles", nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Printf("%d style(s)\n", int(out["total"].(float64)))
		for _, raw := range asArray(out["items"]) {
			s := asObject(raw)
			fmt.Printf("%-24s %-18s %v\n", s["id"], s["category"], s["name"])
		}
		return nil
	case "show":
		fs := newFS("styles show")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio styles show <id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/styles/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		_ = asJSON
		return nil
	default:
		return fmt.Errorf("unknown styles command %q", args[0])
	}
}

func cmdLibrary(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: video-studio library coverage|item|references|attach|detach|prompt")
	}
	switch args[0] {
	case "coverage":
		fs := newFS("library coverage")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		kind := fs.String("kind", "format", "item kind: format|style|kit|capability|caption")
		missing := fs.Bool("missing", false, "only items with no reference")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		q.Set("kind", *kind)
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/library/coverage?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		for _, raw := range asArray(out["items"]) {
			it := asObject(raw)
			if *missing && it["has_reference"].(bool) {
				continue
			}
			fmt.Printf("%-18s %-30s refs=%-3v rated=%-3v best=%-4v %v\n",
				it["item_kind"], it["item_id"], it["references"], it["rated_references"], it["best_rating"], it["name"])
		}
		summary := asObject(out["summary"])
		fmt.Printf("summary: %v items, %v with reference, %v rated, %v missing\n",
			summary["items"], summary["with_reference"], summary["rated"], summary["missing"])
		return nil
	case "item":
		fs := newFS("library item")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		kind := fs.String("kind", "format", "item kind")
		id := fs.String("id", "", "item id")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if *id == "" {
			return errors.New("--id is required")
		}
		q := url.Values{"kind": {*kind}, "id": {*id}}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/library/item?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	case "references":
		fs := newFS("library references")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		kind := fs.String("kind", "", "item kind filter")
		id := fs.String("id", "", "item id filter")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		q := url.Values{}
		if *kind != "" {
			q.Set("kind", *kind)
		}
		if *id != "" {
			q.Set("id", *id)
		}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/library/references?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	case "attach":
		fs := newFS("library attach")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		kind := fs.String("kind", "", "item kind: format|style|kit|capability|caption")
		id := fs.String("id", "", "item id")
		work := fs.String("work", "", "work id")
		version := fs.String("version", "", "exact version id")
		role := fs.String("role", "reference", "reference role")
		note := fs.String("note", "", "note")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if *kind == "" || *id == "" || *work == "" {
			return errors.New("--kind, --id and --work are required")
		}
		body := map[string]any{"item_kind": *kind, "item_id": *id, "work_id": *work, "version_id": *version, "role": *role, "note": *note}
		var out map[string]any
		if err := doJSON(http.MethodPost, "/api/v1/library/references", body, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	case "detach":
		fs := newFS("library detach")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: video-studio library detach <reference-id>")
		}
		var out map[string]any
		if err := doJSON(http.MethodDelete, "/api/v1/library/references/"+url.PathEscape(fs.Arg(0)), nil, &out); err != nil {
			return err
		}
		printJSON(out)
		return nil
	case "prompt":
		fs := newFS("library prompt")
		fs.StringVar(&apiOverride, "api-url", "", "API base URL")
		kind := fs.String("kind", "format", "item kind")
		id := fs.String("id", "", "item id")
		asJSON := fs.Bool("json", false, "JSON output")
		if err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if *id == "" {
			return errors.New("--id is required")
		}
		q := url.Values{"kind": {*kind}, "id": {*id}}
		var out map[string]any
		if err := doJSON(http.MethodGet, "/api/v1/library/prompt?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		if *asJSON {
			printJSON(out)
			return nil
		}
		fmt.Println(out["prompt"])
		return nil
	default:
		return fmt.Errorf("unknown library command %q", args[0])
	}
}
