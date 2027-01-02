package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

// SkillGroup exposes the declared coordinate-free skill catalog. A skill is
// resolved with typed arguments and executed through a persistent agent
// session's ordinary flow owner; the catalog read itself never probes a device.
func SkillGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{Name: "skill", Description: "Query the declared coordinate-free device skill catalog", NeedsAPI: true, Subcommands: []cliapp.Command{
		command("list", "List declared coordinate-free device skills", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/skills", nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device skills")
		}),
		command("get", "Read one declared device skill with typed parameters and step templates", cliapp.ArgSchema{
			Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "skill id"}},
		}, func(ctx cliapp.RunContext) error {
			b, err := core.Request(http.MethodGet, "/skills/"+url.PathEscape(ctx.Positional("id")), nil, nil)
			if err != nil {
				return err
			}
			return emit(ctx, b, "Device skill")
		}),
	}}
}

func parseSkillArguments(ctx cliapp.RunContext) (map[string]any, error) {
	arguments := map[string]any{}
	if raw := strings.TrimSpace(ctx.Flag("args")); raw != "" {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			return nil, fmt.Errorf("--args must be a JSON object: %w", err)
		}
		for key, value := range parsed {
			arguments[key] = value
		}
	}
	for _, raw := range ctx.FlagValues("arg") {
		key, value, found := strings.Cut(strings.TrimSpace(raw), "=")
		key = strings.TrimSpace(key)
		if !found || key == "" {
			return nil, fmt.Errorf("skill argument %q must be key=value", raw)
		}
		if _, exists := arguments[key]; exists {
			return nil, fmt.Errorf("skill argument %q is repeated", key)
		}
		arguments[key] = parseSkillScalar(strings.TrimSpace(value))
	}
	return arguments, nil
}

func parseSkillScalar(raw string) any {
	var parsed any
	if raw != "" && json.Unmarshal([]byte(raw), &parsed) == nil {
		switch parsed.(type) {
		case string, float64, bool:
			return parsed
		}
	}
	return raw
}
