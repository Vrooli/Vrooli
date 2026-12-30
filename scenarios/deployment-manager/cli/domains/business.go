package domains

import (
	"deployment-manager/cli/internal/documents"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

type streetAPI struct{ app *cliapp.ScenarioApp }
type handlers = map[string]func(cliapp.RunContext) error

func bindStreet(manifest *cliapp.Manifest, name string, commands handlers) cliapp.SubcommandGroup {
	group, err := manifest.BindGroup(name, commands)
	if err != nil {
		panic(err)
	}
	return group
}

func (api streetAPI) send(ctx cliapp.RunContext, method, path string, params url.Values, file string) error {
	var body any
	if method != "GET" {
		raw, err := documents.Read(file)
		if err != nil {
			return err
		}
		if !json.Valid(raw) {
			return fmt.Errorf("expected JSON in %s", file)
		}
		body = json.RawMessage(raw)
	}
	data, err := api.app.APIClient.Request(method, path, params, body)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(ctx.Stdout(), string(data))
	return err
}

func query(ctx cliapp.RunContext, names ...string) url.Values {
	q := url.Values{}
	for _, key := range names {
		if v := ctx.Positional(key); v != "" {
			q.Set(key, v)
		}
	}
	return q
}

func (api streetAPI) read(path string, keys ...string) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error { return api.send(ctx, "GET", path, query(ctx, keys...), "") }
}

func (api streetAPI) document(method, path, key string) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error { return api.send(ctx, method, path, nil, ctx.Positional(key)) }
}

// action issues a bodyless request to a path, substituting {name} segments
// from positionals. It is used for propose -> approve decisions that carry no
// document.
func (api streetAPI) action(method, path string, keys ...string) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error {
		for _, key := range keys {
			path = strings.ReplaceAll(path, "{"+key+"}", ctx.Positional(key))
		}
		data, err := api.app.APIClient.Request(method, path, nil, nil)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(ctx.Stdout(), string(data))
		return err
	}
}

func (api streetAPI) money(ctx cliapp.RunContext) error {
	month := ctx.Positional("month")
	if month == "" {
		month = time.Now().UTC().Format("2006-01")
	}
	if _, err := time.Parse("2006-01", month); err != nil {
		return fmt.Errorf("expected month YYYY-MM")
	}
	return api.send(ctx, "GET", "/api/v1/business/money", url.Values{"month": {month}}, "")
}

func (api streetAPI) groups(m *cliapp.Manifest) []cliapp.SubcommandGroup {
	const people = "/api/v1/business/people"
	const listing = "/api/v1/shops/listing"
	const office = "/api/v1/office"
	return []cliapp.SubcommandGroup{
		bindStreet(m, "people", handlers{
			"list":    api.read(people, "app"),
			"pending": api.read(people + "/pending"),
			"planner": api.read(people + "/planner"),
			"repairs": api.read(people+"/repairs", "app", "shop"),
			"refusals": func(ctx cliapp.RunContext) error {
				q := query(ctx, "app")
				q.Set("refusals_for", ctx.Positional("shop"))
				return api.send(ctx, "GET", people, q, "")
			},
			"add":  api.document("POST", people, "message"),
			"save": api.document("PUT", people, "answer"),
		}),
		bindStreet(m, "listing", handlers{
			"get": func(ctx cliapp.RunContext) error {
				q := query(ctx, "app")
				if ctx.BoolFlag("editor") {
					q.Set("view", "editor")
				}
				return api.send(ctx, "GET", listing, q, "")
			},
			"pages": func(ctx cliapp.RunContext) error {
				q := query(ctx, "app")
				q.Set("view", "pages")
				return api.send(ctx, "GET", listing, q, "")
			},
			"save": api.document("PUT", listing, "draft"),
		}),
		bindStreet(m, "office", handlers{
			"get":       api.read(office),
			"calendar":  api.calendar,
			"edit":      api.document("PUT", office, "change"),
			"propose":   api.document("PUT", office, "change"),
			"proposals": api.read(office + "/proposals"),
			"approve":   api.action("POST", office+"/proposals/{id}/approve", "id"),
			"reject":    api.action("POST", office+"/proposals/{id}/reject", "id"),
		}),
		bindStreet(m, "shops", api.shops()),
	}
}
