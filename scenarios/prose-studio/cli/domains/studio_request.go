package domains

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
)

func (o *studioOptions) requestBody() (any, error) {
	if o.is("recover", "handoff") {
		return o.recoveryBody()
	}
	if o.retryRemaining {
		return nil, errors.New("--retry-remaining is only for recover")
	}
	if o.requestJSON != "" {
		return o.jsonBody()
	}
	if err := o.revisionOptions(); err != nil {
		return nil, err
	}
	switch o.verb {
	case "write", "preview", "save":
		return o.brief()
	case "situations-upsert":
		return nil, errors.New("situations upsert requires --request-json with a Situation object")
	case "status":
		if o.id == "" {
			o.id = o.fs.Arg(0)
		}
	default:
		if _, ok := studioRoutes[o.verb]; !ok {
			return nil, fmt.Errorf("unknown write command %q; run 'prose-studio write --help'", o.verb)
		}
	}
	return nil, nil
}

func (o studioOptions) unsupported(allowed ...string) string {
	var bad string
	o.fs.Visit(func(f *flag.Flag) {
		if !slices.Contains(allowed, f.Name) {
			bad = f.Name
		}
	})
	return bad
}

func (o *studioOptions) recoveryBody() (any, error) {
	allowed := []string{"id", "json"}
	if o.verb == "recover" {
		allowed = append(allowed, "browser-source", "retry-remaining", "wait", "timeout")
	}
	if bad := o.unsupported(allowed...); bad != "" {
		return nil, fmt.Errorf("--%s is not valid for %s", bad, o.verb)
	}
	if o.fs.NArg() == 1 && o.id == "" {
		o.id = o.fs.Arg(0)
	} else if o.fs.NArg() != 0 {
		return nil, errors.New("supply one run ID")
	}
	if _, path := studioEndpoint(o.verb, o.id); path == "" {
		return nil, fmt.Errorf("usage: prose-studio write %s <run-id>", o.verb)
	}
	if o.verb == "handoff" {
		return nil, nil
	}
	if len(o.browserSources) == 0 {
		return nil, errors.New("supply --browser-source - and pipe an authorized observation as JSON")
	}
	return map[string]any{"browserSources": o.browserSources, "retryRemaining": o.retryRemaining}, nil
}

func (o studioOptions) jsonBody() (any, error) {
	if o.fs.NArg() != 0 {
		return nil, errors.New("put the message inside --request-json; positional text would be ignored")
	}
	if bad := o.unsupported("request-json", "json", "wait", "timeout", "preview"); bad != "" {
		return nil, fmt.Errorf("--%s cannot be combined with --request-json; put request fields inside the JSON", bad)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(o.requestJSON), &body); err != nil {
		return nil, fmt.Errorf("decode --request-json: %w", err)
	}
	if body == nil {
		return nil, errors.New("--request-json requires an object")
	}
	if o.is("write", "preview") {
		if err := validateJSONBrief(body); err != nil {
			return nil, err
		}
		if o.preview || o.verb == "preview" {
			body["preview"] = true
		}
	}
	return body, nil
}

func validateJSONBrief(body map[string]any) error {
	if body["localOnly"] == true && body["research"] == true {
		return errors.New("localOnly cannot be combined with research")
	}
	if count, exists := body["count"]; exists {
		if number, ok := count.(float64); !ok || (number != 1 && number != 2) {
			return errors.New("count must be 1 or 2")
		}
	}
	return nil
}

func (o *studioOptions) revisionOptions() error {
	set := map[string]bool{}
	o.fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if set["passage"] && (o.verb != "write" || o.revision == "" || strings.TrimSpace(o.passage) == "") {
		return errors.New("use --passage with --revision-of and a nonempty phrase to rewrite")
	}
	if !set["revision-of"] {
		if set["version"] {
			return errors.New("--version requires --revision-of for writing")
		}
		return nil
	}
	if strings.TrimSpace(o.revision) == "" {
		return errors.New("supply the saved run ID for --revision-of")
	}
	if err := o.validateRevision(); err != nil {
		return err
	}
	if !set["count"] {
		o.count = 1
	}
	return nil
}

func (o studioOptions) validateRevision() error {
	if !o.is("write", "save") || o.version < 1 || o.version > 2 {
		return errors.New("use --revision-of with write or save and select version 1 or 2")
	}
	if bad := o.unsupported("revision-of", "version", "passage", "message", "draft", "mode", "local-only", "wait", "timeout", "json", "count"); bad != "" {
		return fmt.Errorf("--%s cannot override a saved revision", bad)
	}
	return nil
}

func (o *studioOptions) researchOptions() error {
	if o.query != "" && len(o.urls) > 0 {
		return errors.New("choose --research-query or --source-url")
	}
	o.research = o.research || o.query != "" || len(o.urls) > 0
	if o.materialFrom != "" && (o.openingID != "" || len(o.factIDs) > 0 || o.research) {
		return errors.New("use --material-from on a new local brief without --revision-of, --opening, --fact, --research or --request-json")
	}
	return nil
}

func (o *studioOptions) validateBrief() error {
	o.localOnly = o.localOnly || o.voice != "" || o.materialFrom != ""
	if o.localOnly && o.research {
		return errors.New("--local-only cannot be combined with --research")
	}
	if o.count < 1 || o.count > 2 {
		return errors.New("--count must be 1 or 2")
	}
	return nil
}

func (o *studioOptions) brief() (any, error) {
	if err := o.researchOptions(); err != nil {
		return nil, err
	}
	if err := o.validateBrief(); err != nil {
		return nil, err
	}
	if o.message == "" {
		o.message = strings.Join(o.fs.Args(), " ")
	}
	if o.message == "" && o.verb != "save" {
		return nil, errors.New("write requires a message (or --message / --request-json)")
	}
	if o.verb == "save" && strings.TrimSpace(o.draft) == "" {
		return nil, errors.New("save requires --draft")
	}

	return o.briefFields(), nil
}

func (o studioOptions) briefFields() map[string]any {
	body := map[string]any{"message": o.message}
	for key, value := range map[string]string{
		"voice": o.voice, "materialFrom": o.materialFrom, "openingId": o.openingID, "situation": o.situation,
		"draft": o.draft, "context": o.contextText, "model": o.model, "researchQuery": o.query, "mode": o.mode, "passage": o.passage,
	} {
		if value != "" {
			body[key] = value
		}
	}
	for key, value := range map[string]bool{"localOnly": o.localOnly, "research": o.research, "preview": o.preview || o.verb == "preview", "showcase": o.showcase} {
		if value {
			body[key] = true
		}
	}
	if o.revision != "" {
		body["revisionOf"] = o.revision
		body["version"] = o.version
		body["count"] = o.count
	}
	if o.count != 2 {
		body["count"] = o.count
	}
	o.addSources(body)
	return body
}

func (o studioOptions) addSources(body map[string]any) {
	if len(o.urls) > 0 {
		body["sourceUrls"] = o.urls
	}
	if len(o.factIDs) > 0 {
		body["factIds"] = o.factIDs
	}
	if len(o.browserSources) > 0 {
		body["browserSources"] = o.browserSources
	}
}
