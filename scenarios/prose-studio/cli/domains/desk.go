package domains

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"time"
)

type deskClient interface {
	RequestWithHeaders(string, string, url.Values, interface{}, map[string]string) ([]byte, error)
}

const deskHelp = `prose-studio write desk <operation> [flags]
  list [--q TEXT] [--status review] [--cursor ID]
  search --q TEXT
  open|versions|requests --piece ID
  feedback --piece ID --message TEXT [--passage TEXT] [--count 1|2] [--save-only] [--route instructional]
  request --request ID [--events --timeout 5m]
  diff --piece ID --request ID [--version 1|2] [--select ID,ID]
  accept --request ID --token PREVIEW [--version 1|2] [--select ID,ID]
  discard|cancel --request ID
  restore --piece ID --revision ID
  handback --piece ID

Supply --generation N for diff and all changes. Supply --key UNIQUE for changes.
Use the same selection and generation for diff and accept. Omit --select to
preview all changes. Output is JSON. --events emits JSON lines on status changes.`

var deskFlags = map[string]string{
	"list": "q status cursor", "search": "q", "open": "piece", "versions": "piece", "requests": "piece",
	"feedback": "piece message passage count save-only route generation key", "request": "request events timeout",
	"diff": "piece request version select generation", "accept": "request version select token generation key",
	"cancel": "request generation key", "discard": "request generation key", "restore": "piece revision generation key", "handback": "piece generation key",
}

type deskOptions struct {
	verb                                                                                        string
	piece, request, revision, q, status, cursor, key, token, selection, message, passage, route string
	generation, version, count                                                                  int
	saveOnly, events                                                                            bool
	timeout                                                                                     time.Duration
	selected                                                                                    []string
}

func deskCommand(client deskClient, args []string, out io.Writer) error {
	if wantsHelp(args) {
		fmt.Fprintln(out, deskHelp)
		return nil
	}
	o := deskOptions{verb: args[0]}
	if err := o.parse(args[1:], out); err != nil {
		return err
	}
	r := deskRequest{method: "GET", headers: map[string]string{}, query: url.Values{}}
	if err := o.prepare(&r); err != nil {
		return err
	}
	return r.execute(client, out, o.events, o.timeout)
}

func (o deskOptions) has(key string) bool {
	return slices.Contains(strings.Fields(deskFlags[o.verb]), key)
}

func (o *deskOptions) parse(args []string, out io.Writer) error {
	if _, ok := deskFlags[o.verb]; !ok {
		return fmt.Errorf("unknown desk operation %q", o.verb)
	}
	f := flag.NewFlagSet("desk "+o.verb, flag.ContinueOnError)
	f.SetOutput(out)
	f.Usage = func() { fmt.Fprintln(out, deskHelp) }
	f.StringVar(&o.piece, "piece", "", "piece")
	f.StringVar(&o.request, "request", "", "request")
	f.StringVar(&o.revision, "revision", "", "revision")
	f.StringVar(&o.q, "q", "", "q")
	f.StringVar(&o.status, "status", "", "status")
	f.StringVar(&o.cursor, "cursor", "", "cursor")
	f.StringVar(&o.key, "key", "", "key")
	f.StringVar(&o.token, "token", "", "token")
	f.StringVar(&o.selection, "select", "", "selection")
	f.StringVar(&o.message, "message", "", "message")
	f.StringVar(&o.passage, "passage", "", "passage")
	f.StringVar(&o.route, "route", "", "rewrite route")
	f.IntVar(&o.generation, "generation", -1, "working generation")
	f.IntVar(&o.version, "version", 1, "candidate number")
	f.IntVar(&o.count, "count", 1, "candidate count")
	f.BoolVar(&o.saveOnly, "save-only", false, "store a note without generating")
	f.BoolVar(&o.events, "events", false, "watch request")
	f.DurationVar(&o.timeout, "timeout", 5*time.Minute, "watch deadline")
	f.Bool("json", true, "JSON output")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", f.Arg(0))
	}

	var bad error
	f.Visit(func(v *flag.Flag) {
		if v.Name != "json" && !o.has(v.Name) {
			bad = fmt.Errorf("--%s does not apply to %s", v.Name, o.verb)
		}
		if v.Name == "select" {
			o.selected = strings.Split(o.selection, ",")
		}
	})
	if bad != nil {
		return bad
	}
	return o.validate()
}

func validDeskID(id string) bool {
	id = strings.TrimSpace(id)
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/?#%\\")
}

func (o deskOptions) validate() error {
	for name, id := range map[string]string{"piece": o.piece, "request": o.request, "revision": o.revision} {
		if o.has(name) && !validDeskID(id) {
			return fmt.Errorf("valid --%s required", name)
		}
	}
	return o.validateSelection()
}

func (o deskOptions) validateSelection() error {
	for _, id := range o.selected {
		if strings.TrimSpace(id) == "" {
			return errors.New("empty selection, use discard to reject all")
		}
	}
	if o.version < 1 || o.version > 2 || o.count < 1 || o.count > 2 {
		return errors.New("version and count must be 1 or 2")
	}
	if o.timeout <= 0 {
		return errors.New("positive timeout required")
	}
	return nil
}

type deskRequest struct {
	method, path string
	query        url.Values
	headers      map[string]string
	body         map[string]any
}

func (o deskOptions) prepare(r *deskRequest) error {
	if !o.has("generation") {
		return o.read(r)
	}
	if o.generation < 0 {
		return errors.New("--generation required, open the piece to check it")
	}
	r.headers["If-Match"] = fmt.Sprintf("\"%d\"", o.generation)
	if o.has("key") {
		if strings.TrimSpace(o.key) == "" {
			return errors.New("--key required for safe retry")
		}
		r.headers["Idempotency-Key"] = o.key
	}
	r.method = "POST"
	r.body = map[string]any{}
	if o.selected != nil {
		r.body["selected"] = o.selected
	}
	return o.write(r)
}

func (o deskOptions) read(r *deskRequest) error {
	r.path = "/pieces/" + url.PathEscape(o.piece)
	switch o.verb {
	case "list", "search":
		r.path = "/projects"
		if o.verb == "search" {
			if strings.TrimSpace(o.q) == "" {
				return errors.New("search needs --q")
			}
			r.path = "/search"
		}
		for k, v := range map[string]string{"q": o.q, "status": o.status, "cursor": o.cursor} {
			if v != "" {
				r.query.Set(k, v)
			}
		}
	case "versions", "requests":
		r.path += "/" + o.verb
	case "request":
		r.path = "/requests/" + url.PathEscape(o.request)
	}
	return nil
}

func (o deskOptions) write(r *deskRequest) error {
	r.path = "/pieces/" + url.PathEscape(o.piece)
	switch o.verb {
	case "handback":
		r.path += "/handback"
	case "restore":
		r.path += "/restore"
		r.body["revisionId"] = o.revision
	case "feedback":
		if strings.TrimSpace(o.message) == "" {
			return errors.New("feedback needs --message")
		}
		r.path += "/requests"
		r.body = map[string]any{"message": o.message, "passage": o.passage, "count": o.count, "saveOnly": o.saveOnly}
		if o.route != "" {
			r.body["route"] = o.route
		}
	case "diff":
		r.path += "/compare"
		r.body["requestId"] = o.request
		r.body["version"] = o.version
	case "accept", "cancel", "discard":
		r.path = "/requests/" + url.PathEscape(o.request) + "/decisions"
		r.body["action"] = o.verb
		if o.verb == "accept" {
			if o.token == "" {
				return errors.New("accept needs --token from diff")
			}
			r.body["action"] = "apply"
			r.body["version"] = o.version
			r.body["token"] = o.token
		}
	}

	return nil
}

func (r deskRequest) send(client deskClient) ([]byte, error) {
	var payload any
	if r.body != nil {
		payload = r.body
	}
	return client.RequestWithHeaders(r.method, studioPath+r.path, r.query, payload, r.headers)
}

func (r deskRequest) execute(client deskClient, out io.Writer, events bool, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	last := ""
	for {
		data, err := r.send(client)
		if err != nil {
			return err
		}
		if !events {
			return json.NewEncoder(out).Encode(json.RawMessage(data))
		}
		status, err := requestStatus(data)
		if err != nil {
			return err
		}
		if status != last {
			if err := json.NewEncoder(out).Encode(json.RawMessage(data)); err != nil {
				return err
			}
		}
		if status != "running" && status != "queued" {
			return nil
		}
		last = status
		if time.Until(deadline) <= time.Second {
			return errors.New("watch timed out, request continues on server")
		}
		time.Sleep(time.Second)
	}
}

func requestStatus(data []byte) (string, error) {
	var state struct{ Status string }
	if err := json.Unmarshal(data, &state); err != nil {
		return "", err
	}
	if state.Status == "" {
		return "", errors.New("missing request status")
	}
	return state.Status, nil
}
