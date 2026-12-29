package domains

import (
	"encoding/json"
	"errors"
	"flag"

	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const studioPath = "/studio"

func wantsHelp(args []string) bool {
	return len(args) == 0 || slices.Contains([]string{"help", "--help", "-h"}, args[0])
}

func runStudioCommand(core *cliapp.ScenarioApp, args []string) error {
	if wantsHelp(args) {
		printStudioHelp(os.Stdout)
		return nil
	}
	verb, rest := args[0], args[1:]
	if handled, err := runStudioVerb(core, verb, rest); handled {
		return err
	}
	o := studioOptions{}
	if err := o.parse(args); err != nil {
		return err
	}
	return o.execute(core)
}

func runStudioVerb(core *cliapp.ScenarioApp, verb string, rest []string) (bool, error) {
	switch verb {
	case "manuscript":
		return true, manuscriptCommand(studioDeskClient{core: core}, rest, os.Stdout)
	case "desk":
		return true, deskCommand(core, rest, os.Stdout)
	case "review":
		return true, reviewCommand(core, rest)
	case "models", "receipt":
		return true, modelInfo(core, verb, rest)
	case "export", "inspect":
		return true, documentCommand(core, verb, rest)
	case "showcase":
		return true, runShowcase(core, rest)
	}
	return false, nil
}

func runShowcase(core *cliapp.ScenarioApp, rest []string) error {
	if len(rest) != 0 && !slices.Equal(rest, []string{"--json"}) {
		return errors.New("usage: prose-studio write showcase [--json]")
	}
	return doStudioRequest(core, "GET", studioPath+"/showcase", nil, true, 0)
}

type studioOptions struct {
	verb           string
	fs             *flag.FlagSet
	jsonOutput     *bool
	factIDs, urls  []string
	browserSources []map[string]string
	materialFrom   string
	limit          time.Duration
	summary        bool
	requestJSON    string
	message        string
	passage        string
	revision       string
	version        int
	voice          string
	openingID      string
	showcase       bool
	situation      string
	draft          string
	contextText    string
	model          string
	localOnly      bool
	query          string
	retryRemaining bool
	research       bool
	count          int
	mode           string
	preview        bool
	wait           bool
	timeout        time.Duration
	id             string
}

func (o *studioOptions) parse(args []string) error {
	o.verb, args = args[0], args[1:]
	switch o.verb {
	case "situations":
		if len(args) == 0 {
			return errors.New("usage: prose-studio write situations <list|upsert> [flags]")
		}
		o.verb, args = "situations-"+args[0], args[1:]
	case "status", "handoff", "recover":
	default:
		if _, ok := studioRoutes[o.verb]; !ok || strings.HasPrefix(o.verb, "situations-") {
			args = append([]string{o.verb}, args...)
			o.verb = "write"
		}
	}
	o.bindFlags()
	if err := cliutil.ParseInterspersed(o.fs, args); err != nil {
		return err
	}
	return o.validateMode()
}

func (o studioOptions) validateMode() error {
	if o.materialFrom != "" && !o.is("write", "preview", "save") {
		return errors.New("use --material-from on a new local brief")
	}
	if o.summary && o.verb != "history" {
		return errors.New("--summary is only for history")
	}
	if o.showcase && (!o.is("write", "save") || o.situation == "" || o.preview) {
		return errors.New("--showcase requires writing or saving with --situation")
	}
	return nil
}

func (o *studioOptions) bindFlags() {
	fs := flag.NewFlagSet("prose-studio write "+o.verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	o.jsonOutput = cliutil.JSONFlag(fs)
	fs.BoolVar(&o.summary, "summary", false, "List short writing history entries")
	fs.StringVar(&o.requestJSON, "request-json", "", "JSON request body")
	fs.StringVar(&o.message, "message", "", "Writing request (write command)")
	fs.StringVar(&o.passage, "passage", "", "Replace just this unique phrase in a revision")
	fs.StringVar(&o.revision, "revision-of", "", "Reuse one completed run locally")
	fs.IntVar(&o.version, "version", 1, "Source draft number for --revision-of")
	fs.StringVar(&o.voice, "voice", "", "Saved writing style. Keeps inference local")

	fs.Func("material-from", "Reuse the saved job and evidence from a completed run", func(id string) error {
		if strings.TrimSpace(id) == "" {
			return errors.New("supply a run ID for --material-from")
		}
		o.materialFrom = id
		return nil
	})
	fs.StringVar(&o.openingID, "opening", "", "Saved job opening ID")

	fs.Func("fact", "Reusable evidence ID. Repeat to include several facts", func(id string) error { o.factIDs = append(o.factIDs, id); return nil })
	fs.BoolVar(&o.showcase, "showcase", false, "Store a writing example separately from history")
	fs.StringVar(&o.situation, "situation", "", "Situation slug")
	fs.StringVar(&o.draft, "draft", "", "Draft text (save command)")
	fs.StringVar(&o.contextText, "context", "", "Additional context")
	fs.StringVar(&o.model, "model", "", "Governed AI Gateway role")
	fs.BoolVar(&o.localOnly, "local-only", false, "Keep generation local")
	fs.StringVar(&o.query, "research-query", "", "Public question sent to Web Search")
	fs.BoolVar(&o.retryRemaining, "retry-remaining", false, "Allow fetching unread selected pages during recovery")

	fs.Func("browser-source", "Authorized excerpt JSON with url, retrievedAt and excerpt", o.addBrowserSource)

	fs.Func("source-url", "Read this URL instead of searching (repeat up to four times)", func(raw string) error { o.urls = append(o.urls, strings.TrimSpace(raw)); return nil })
	fs.BoolVar(&o.research, "research", false, "Allow research")
	fs.IntVar(&o.count, "count", 2, "Number of drafts (1 or 2)")
	fs.StringVar(&o.mode, "mode", "", "Generation mode: completion or agent")
	fs.BoolVar(&o.preview, "preview", false, "Resolve guidance without writing")
	fs.BoolVar(&o.wait, "wait", false, "Wait for the writing run to finish")
	fs.DurationVar(&o.timeout, "timeout", 65*time.Minute, "Maximum wait for this command")
	fs.StringVar(&o.id, "id", "", "Studio run ID")

	o.fs = fs
}

func (o *studioOptions) addBrowserSource(raw string) error {
	if raw == "-" {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 65537))
		if err != nil || len(data) > 65536 {
			return errors.New("read one browser observation of up to 64 KiB on stdin")
		}
		raw = string(data)
	}
	var src map[string]string
	if err := json.Unmarshal([]byte(raw), &src); err != nil || src["url"] == "" || src["retrievedAt"] == "" || src["excerpt"] == "" {
		return errors.New("include url, retrievedAt and excerpt in --browser-source JSON")
	}
	o.browserSources = append(o.browserSources, src)
	return nil
}

func (o studioOptions) is(verbs ...string) bool { return slices.Contains(verbs, o.verb) }

func (o studioOptions) execute(core *cliapp.ScenarioApp) error {
	if o.verb == "history" && (o.summary || !*o.jsonOutput) {
		if o.requestJSON != "" || o.wait || o.fs.NArg() > 0 {
			return errors.New("usage: prose-studio write history [--summary] [--json]")
		}
		return historySummary(core, *o.jsonOutput)
	}
	if err := o.waitLimit(); err != nil {
		return err
	}
	body, err := o.requestBody()
	if err != nil {
		return err
	}
	method, path := studioEndpoint(o.verb, o.id)
	return doStudioRequest(core, method, path, body, *o.jsonOutput, o.limit)
}

func (o *studioOptions) waitLimit() error {
	if !o.wait {
		if o.timeout != 65*time.Minute {
			return errors.New("use --timeout with --wait")
		}
		return nil
	}
	if !o.is("write", "preview", "status", "recover") {
		return errors.New("--wait works with writing, recovery, preview and status")
	}
	if o.timeout <= 0 {
		return errors.New("--timeout must be positive")
	}
	o.limit = o.timeout
	return nil
}

var studioRoutes = map[string]struct{ method, path string }{
	"write": {"POST", "/studio/write"}, "preview": {"POST", "/studio/write"}, "save": {"POST", "/studio/save"},
	"voices": {"GET", "/studio/voices"}, "facts": {"GET", "/jobs/facts"}, "openings": {"GET", "/jobs/openings"},
	"situations-list": {"GET", "/studio/situations"}, "situations-upsert": {"PUT", "/studio/situations"}, "history": {"GET", "/studio/runs"},
}

func studioEndpoint(verb, id string) (string, string) {
	if route, ok := studioRoutes[verb]; ok {
		return route.method, route.path
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/?#%") {
		return "", ""
	}
	path := studioPath + "/runs/" + id
	switch verb {
	case "status":
		return "GET", path
	case "recover":
		return "POST", path + "/recover"
	case "handoff":
		return "GET", path + "/handoff"
	default:
		return "", ""
	}
}
