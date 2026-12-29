package domains

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

func trainingCommand(core *cliapp.ScenarioApp, group, description string) cliapp.Command {
	return cliapp.Command{Name: group, NeedsAPI: true, PassHelpToRun: true, Description: description, Run: func(args []string) error { return trainingRequest(core, group, args) }}
}

var trainingOps = map[string]string{
	"voice show":                     "GET drafts/#/voice",
	"voice attach":                   "PUT drafts/#/voice",
	"voice detach":                   "DELETE drafts/#/voice",
	"voice rollback":                 "POST drafts/#/voice/rollback",
	"corpus list":                    "GET corpora",
	"corpus create":                  "POST corpora",
	"corpus show":                    "GET corpora/#",
	"corpus update":                  "PATCH corpora/#",
	"corpus delete":                  "DELETE corpora/#",
	"corpus restore":                 "POST corpora/#/restore",
	"corpus sample list":             "GET corpora/#/samples",
	"corpus sample add":              "POST corpora/#/samples",
	"corpus sample show":             "GET corpora/#/samples/#",
	"corpus sample update":           "PATCH corpora/#/samples/#",
	"corpus sample delete":           "DELETE corpora/#/samples/#",
	"corpus sample withdraw":         "POST corpora/#/samples/#/withdraw",
	"corpus sample restore":          "POST corpora/#/samples/#/restore",
	"corpus import":                  "POST corpora/#/imports",
	"corpus bulk":                    "POST corpora/#/bulk",
	"corpus export":                  "GET corpora/#/export",
	"corpus check":                   "POST corpora/#/check",
	"corpus build":                   "POST corpora/#/build",
	"corpus collect":                 "POST corpora/#/collections",
	"corpus collection status":       "GET collections/#",
	"corpus collection list":         "GET corpora/#/collections",
	"corpus collection capabilities": "GET collections/capabilities",
	"corpus collection resume":       "POST collections/#/resume",
	"corpus collection cancel":       "POST collections/#/cancel",
	"corpus collection finish":       "POST collections/#/finish",
	"corpus collection preview":      "POST corpora/#/imports/#/preview",
	"training recipes":               "GET recipes",
	"training readiness":             "GET readiness",
	"training prepare":               "POST jobs/prepare",
	"training preview":               "POST jobs/run",
	"training submit":                "POST jobs/run",
	"training status":                "GET jobs/#",
	"training watch":                 "GET jobs/#",
	"training cancel":                "POST jobs/#/cancel",
	"training compare":               "GET jobs/#/comparison",
	"training receipt":               "GET jobs/#/receipt",
	"training vote":                  "POST jobs/#/votes",
	"training promote":               "POST jobs/#/promote",
}

var modelID = regexp.MustCompile("^[a-z0-9][a-z0-9._-]{0,127}$")

type trainingOptions struct {
	op, method, path, key, rev, request, name, archive, file, commit string
	query                                                            url.Values
	wait                                                             time.Duration
	fromEvent, fromProgress                                          int
	dry                                                              bool
	body                                                             map[string]any
	out                                                              io.Writer
	core                                                             *cliapp.ScenarioApp
}

type trainingSend func(string, string, any, string) ([]byte, error)

func trainingRequest(core *cliapp.ScenarioApp, group string, args []string) error {
	if wantsHelp(args) {
		printTrainingHelp(group)
		return nil
	}
	var o trainingOptions
	if err := o.parse(group, args); err != nil {
		return err
	}
	o.out = os.Stdout
	o.core = core
	if err := o.decode(); err != nil {
		return err
	}
	if err := o.revision(core); err != nil {
		return err
	}
	send := func(method, path string, v any, suffix string) ([]byte, error) {
		if method == "GET" {
			v = nil
		}
		return core.RequestWithHeaders(method, path, o.query, v, map[string]string{"Idempotency-Key": o.key + suffix, "If-Match": o.rev})
	}
	if o.archive != "" {
		return collectXArchive(o.archive, o.path, o.body, &o.rev, send)
	}
	return o.run(send)
}

func printTrainingHelp(group string) {
	switch group {
	case "voice":
		fmt.Println(`prose-studio voice show|detach|rollback PIECE_ID
prose-studio voice attach PIECE_ID --request-json -
Supply jobId and receipt from a verified promotion.`)
	case "corpus":
		fmt.Println(`prose-studio corpus list
prose-studio corpus create --name NAME
prose-studio corpus show|update|delete|restore|check|build|bulk|export SET_ID
prose-studio corpus sample list|add SET_ID
prose-studio corpus sample show|update|delete|restore|withdraw SET_ID SAMPLE_ID
prose-studio corpus import SET_ID --jsonl PATH --dry-run
prose-studio corpus import SET_ID --commit DIGEST --if-revision N

Collect writing and review it before import
  corpus collect SET_ID --request-json - [--x-archive PATH]
  corpus collection capabilities
  corpus collection list SET_ID
  corpus collection status COLLECTION_ID [--wait 45s]
  corpus collection resume|finish|cancel COLLECTION_ID --if-revision N
  corpus collection preview SET_ID IMPORT_ID

Keep private offers off the command line. For an X ZIP, confirm authorId,
sourceKind, from, through, limit and deadline. Resume with the same ZIP
and the current collection revision. Use --wait 45s to observe one page.`)
	default:
		fmt.Println(`prose-studio training recipes|readiness
prose-studio training prepare|preview|submit --request-json -
prose-studio training status|watch JOB_ID [--wait 5m]
prose-studio training cancel|compare|vote|promote|receipt JOB_ID
Include jobId in preview and submission bodies. A timeout ends observation only.`)
	}
	fmt.Println("Output is JSON. Use --request-json - to read a JSON object from stdin.")
	fmt.Println("Retry a write with the same --idempotency-key KEY and unchanged inputs.")
}

func (o *trainingOptions) parse(group string, args []string) error {
	op := group + " " + args[0]
	args = args[1:]
	if (op == "corpus sample" || op == "corpus collection") && len(args) > 0 {
		op += " " + args[0]
		args = args[1:]
	}
	method, path, ok := strings.Cut(trainingOps[op], " ")
	if !ok {
		return errors.New("unknown operation. See " + group + " --help")
	}
	for strings.Contains(path, "#") {
		if len(args) == 0 || !modelID.MatchString(args[0]) {
			return errors.New("supply the required ID before flags")
		}
		path = strings.Replace(path, "#", args[0], 1)
		args = args[1:]
	}

	o.op, o.method, o.path = op, method, "/models/"+path
	return o.flags(args)
}

func (o *trainingOptions) flags(args []string) error {
	fs := flag.NewFlagSet(o.op, flag.ContinueOnError)
	fs.Bool("json", true, "Output JSON")
	fs.StringVar(&o.key, "idempotency-key", rand.Text(), "Replay key")
	fs.StringVar(&o.rev, "if-revision", "", "Current set revision")
	fs.StringVar(&o.request, "request-json", "{}", "JSON body")
	fs.StringVar(&o.name, "name", "", "Writing set name")
	fs.StringVar(&o.archive, "x-archive", "", "Local X archive ZIP")
	fs.StringVar(&o.file, "jsonl", "", "Sample JSONL file")
	fs.StringVar(&o.commit, "commit", "", "Reviewed import digest")
	fs.BoolVar(&o.dry, "dry-run", false, "Preview import or training")
	fs.DurationVar(&o.wait, "wait", 0, "Observation timeout")
	o.fromEvent, o.fromProgress = -1, -1
	fs.IntVar(&o.fromEvent, "from-event", -1, "Resume watch from event cursor")
	fs.IntVar(&o.fromProgress, "from-progress", -1, "Resume watch from progress cursor")
	o.query = url.Values{}
	for _, k := range []string{"q", "offset", "limit", "archived", "use", "text"} {
		fs.Func(k, "Result filter", func(v string) error { o.query.Set(k, v); return nil })
	}
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected arguments")
	}
	return o.validateInput()
}

func (o trainingOptions) validateInput() error {
	if o.dry && o.op != "corpus import" && o.op != "training preview" && o.op != "training submit" {
		return errors.New("dry-run is only supported for imports and training submission")
	}
	if o.archive != "" && o.op != "corpus collect" && o.op != "corpus collection resume" {
		return errors.New("use --x-archive with corpus collect or corpus collection resume")
	}
	return o.validateWatchOptions()
}

func (o trainingOptions) validateWatchOptions() error {
	if o.fromEvent < -1 || o.fromProgress < -1 {
		return errors.New("watch cursors must be nonnegative")
	}
	if (o.fromEvent >= 0 || o.fromProgress >= 0) && o.op != "training watch" {
		return errors.New("use watch cursor flags only with training watch")
	}
	return nil
}

func (o *trainingOptions) decode() error {
	if o.request == "-" {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20+1))
		if err != nil || len(data) > 1<<20 {
			return errors.New("could not read request of at most 1 MiB from stdin")
		}
		o.request = string(data)
	}
	o.body = map[string]any{}
	if json.Unmarshal([]byte(o.request), &o.body) != nil || o.body == nil {
		return errors.New("provide a JSON object")
	}
	if o.name != "" {
		o.body["name"] = o.name
	}
	if o.op == "training preview" || o.op == "training submit" {
		o.body["dryRun"] = o.dry || o.op == "training preview"
	}

	return nil
}

func (o *trainingOptions) revision(core *cliapp.ScenarioApp) error {
	if o.method == "GET" || o.rev != "" || o.op == "corpus check" {
		return nil
	}
	if strings.HasPrefix(o.path, "/models/collections/") {
		return errors.New("supply --if-revision from the latest collection status")
	}
	if !strings.HasPrefix(o.path, "/models/corpora/") {
		return nil
	}
	data, e := core.Request("GET", strings.Join(strings.Split(o.path, "/")[:4], "/"), nil, nil)
	if e != nil {
		return e
	}
	var c struct{ Revision int }
	if json.Unmarshal(data, &c) != nil || c.Revision < 1 {
		return errors.New("missing set revision")
	}
	o.rev = fmt.Sprint(c.Revision)
	return nil
}

func (o trainingOptions) run(send trainingSend) error {
	if o.op == "corpus import" {
		if err := o.prepareImport(send); err != nil {
			return err
		}
	}
	data, err := send(o.method, o.path, o.body, "")
	if err != nil {
		return err
	}
	if o.op == "training watch" && o.wait == 0 {
		o.wait = 5 * time.Minute
	}
	if o.op == "training watch" {
		return o.watchJob(o.core, data, send)
	}
	if o.wait > 0 {
		switch o.op {
		case "training status":
			return o.waitForJob(data, send)
		case "corpus collect", "corpus collection resume", "corpus collection status":
			return o.waitForPage(data, send)
		}
	}
	fmt.Println(string(data))
	return nil
}

func (o *trainingOptions) prepareImport(send trainingSend) error {
	if o.commit != "" {
		if o.dry || o.file != "" || len(o.commit) != 64 || !modelID.MatchString(o.commit) {
			return errors.New("commit requires a reviewed digest and no input file or dry run")
		}
		o.path += "/" + o.commit + "/commit"
		o.body["digest"] = o.commit

		return nil
	}
	if o.file == "" || !o.dry {
		return errors.New("preview with --jsonl PATH --dry-run before committing")
	}
	return o.stageImport(send)
}

func (o *trainingOptions) stageImport(send trainingSend) error {
	data, e := send("POST", o.path, nil, ".create")
	if e != nil {
		return e
	}
	var batch struct{ ID string }
	if json.Unmarshal(data, &batch) != nil || !modelID.MatchString(batch.ID) {
		return errors.New("missing import id")
	}
	o.path += "/" + batch.ID
	if e = uploadChunks(o.file, func(n int, rows []json.RawMessage) error {
		_, err := send("PUT", fmt.Sprintf("%s/chunks/%d", o.path, n), map[string]any{"rows": rows}, fmt.Sprintf(".%d", n))
		return err
	}); e != nil {
		return e
	}
	o.path += "/preview"
	return nil
}

func (o trainingOptions) waitForPage(data []byte, send trainingSend) error {
	var e error
	end := time.Now().Add(o.wait)
	for {
		var page struct{ ID, Status string }
		if json.Unmarshal(data, &page) != nil {
			return errors.New("invalid collection status")
		}
		if page.Status != "reading" {
			break
		}
		if !modelID.MatchString(page.ID) {
			return errors.New("missing collection id")
		}
		if time.Now().After(end) {
			return fmt.Errorf("timeout. Continue with prose-studio corpus collection status %s", page.ID)
		}
		time.Sleep(min(time.Second, time.Until(end)))
		data, e = send("GET", "/models/collections/"+page.ID, nil, "")
		if e != nil {
			return e
		}
	}
	fmt.Println(string(data))
	return nil
}

func (o trainingOptions) waitForJob(data []byte, send trainingSend) error {
	return o.waitForJobUntil(data, send, time.Now().Add(o.wait), o.output(), "")
}

func uploadChunks(file string, send func(int, []json.RawMessage) error) error {
	f, e := os.Open(file)
	if e != nil {
		return e
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 65536), 900000)
	var rows []json.RawMessage
	index, size, line := 0, 0, 0
	for scan.Scan() {
		line++
		row := json.RawMessage(scan.Text())
		if !json.Valid(row) {
			return fmt.Errorf("invalid JSON at row %d", line)
		}
		if size+len(row) > 900000 || len(rows) >= 500 {
			if e = send(index, rows); e != nil {
				return e
			}
			index++
			size = 0
			rows = nil
		}
		rows = append(rows, row)
		size += len(row) + 1
	}
	if e = scan.Err(); e != nil {
		return e
	}
	if len(rows) == 0 {
		return errors.New("empty input")
	}
	return send(index, rows)
}
