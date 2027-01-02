package control

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

// PackGroup exposes the data-driven device capability pack store: query,
// verify, activate, deactivate and invoke. Verification is declarative unless
// --replay-fixtures is supplied; physical actions need --allow-physical.
func PackGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "pack",
		Description: "Query, verify, activate and invoke data-driven device capability packs",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			command("list", "List device capability packs with validation and activation state", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
				b, err := core.Request(http.MethodGet, "/packs", nil, nil)
				if err != nil {
					return err
				}
				return emit(ctx, b, "Device packs")
			}),
			command("show", "Show one pack declaration and its activation", cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "pack id"}},
			}, func(ctx cliapp.RunContext) error {
				b, err := core.Request(http.MethodGet, "/packs/"+url.PathEscape(ctx.Positional("id")), nil, nil)
				if err != nil {
					return err
				}
				return emit(ctx, b, "Device pack")
			}),
			command("verify", "Verify a pack declaration and optionally replay its fixtures", cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "pack id"}},
				Flags: []cliapp.Flag{
					{Name: "replay-fixtures", Bool: true, Description: "execute declared fixture calls and compare their results"},
					{Name: "record", Bool: true, Description: "write EVIDENCE.md beside the pack"},
				},
			}, func(ctx cliapp.RunContext) error {
				path := "/packs/" + url.PathEscape(ctx.Positional("id")) + "/verify"
				b, err := core.Request(http.MethodPost, path, nil, mustJSON(map[string]any{
					"replay_fixtures": ctx.BoolFlag("replay-fixtures"),
					"record":          ctx.BoolFlag("record"),
				}))
				if err != nil {
					return err
				}
				return emit(ctx, b, "Pack verification")
			}),
			command("activate", "Activate a verified pack and select the capabilities to enable", cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "pack id"}},
				Flags: []cliapp.Flag{
					{Name: "capability", Repeated: true, Description: "capability id to enable (repeatable; omit for all declared)"},
				},
			}, func(ctx cliapp.RunContext) error {
				path := "/packs/" + url.PathEscape(ctx.Positional("id")) + "/activate"
				b, err := core.Request(http.MethodPost, path, nil, mustJSON(map[string]any{
					"capabilities": ctx.FlagValues("capability"),
				}))
				if err != nil {
					return err
				}
				return emit(ctx, b, "Pack activation")
			}),
			command("deactivate", "Remove a pack from the active set without touching any device", cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "id", Required: true, Description: "pack id"}},
			}, func(ctx cliapp.RunContext) error {
				path := "/packs/" + url.PathEscape(ctx.Positional("id")) + "/deactivate"
				b, err := core.Request(http.MethodPost, path, nil, []byte("{}"))
				if err != nil {
					return err
				}
				return emit(ctx, b, "Pack deactivation")
			}),
			command("invoke", "Invoke one bounded pack capability action under its safety policy", cliapp.ArgSchema{
				Positionals: []cliapp.Positional{
					{Name: "id", Required: true, Description: "pack id"},
					{Name: "capability", Required: true, Description: "capability id"},
					{Name: "action", Required: true, Description: "action name"},
				},
				Flags: []cliapp.Flag{
					{Name: "argument", Repeated: true, Description: "argument key=value (repeatable; JSON values parse when valid)"},
					{Name: "allow-physical", Bool: true, Description: "explicit grant for safety=ask physical actions"},
				},
			}, func(ctx cliapp.RunContext) error {
				arguments := map[string]any{}
				for _, raw := range ctx.FlagValues("argument") {
					key, value, ok := strings.Cut(raw, "=")
					if !ok || strings.TrimSpace(key) == "" {
						return fmt.Errorf("argument must be key=value: %s", raw)
					}
					var parsed any
					if json.Unmarshal([]byte(value), &parsed) == nil {
						arguments[key] = parsed
					} else {
						arguments[key] = value
					}
				}
				path := "/packs/" + url.PathEscape(ctx.Positional("id")) +
					"/capabilities/" + url.PathEscape(ctx.Positional("capability")) +
					"/actions/" + url.PathEscape(ctx.Positional("action"))
				b, err := core.Request(http.MethodPost, path, nil, mustJSON(map[string]any{
					"arguments":      arguments,
					"allow_physical": ctx.BoolFlag("allow-physical"),
				}))
				if err != nil {
					return err
				}
				return emit(ctx, b, "Pack action")
			}),
		},
	}
}
