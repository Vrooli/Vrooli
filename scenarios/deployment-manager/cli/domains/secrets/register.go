package secrets

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"

	"github.com/vrooli/cli-core/cliapp"
)

var scenarioName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]*$")

func Register(app *cliapp.ScenarioApp, m *cliapp.Manifest) cliapp.SubcommandGroup {
	group, err := m.BindGroup("secrets", map[string]func(cliapp.RunContext) error{
		"plan": func(ctx cliapp.RunContext) error {
			scenario := ctx.Flag("scenario")
			if !scenarioName.MatchString(scenario) {
				return errors.New("provide a valid --scenario")
			}
			body, err := app.APIClient.Get("/api/v1/deployment/secrets/"+scenario, url.Values{"tier": {ctx.Flag("tier")}, "resources": {ctx.Flag("resources")}, "include_optional": {fmt.Sprint(ctx.BoolFlag("include-optional"))}})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(ctx.Stdout(), string(body))
			return err
		},
	})
	if err != nil {
		panic(err)
	}
	return group
}
