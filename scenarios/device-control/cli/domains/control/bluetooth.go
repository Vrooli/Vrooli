package control

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

// BluetoothGroup drives the host Bluetooth adapter surface: bounded discovery,
// controller listing, explicit pairing and forgetting.
func BluetoothGroup(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name:        "bluetooth",
		Description: "Inspect the host Bluetooth adapter, discover controllers, pair and forget",
		NeedsAPI:    true,
		Subcommands: []cliapp.Command{
			command("status", "Show the host Bluetooth adapter state and discovery window", cliapp.ArgSchema{}, func(ctx cliapp.RunContext) error {
				b, err := core.Request(http.MethodGet, "/bluetooth", nil, nil)
				if err != nil {
					return err
				}
				return emit(ctx, b, "Bluetooth")
			}),
			command("devices", "List nearby controllers and paired Bluetooth devices", cliapp.ArgSchema{
				Flags: []cliapp.Flag{{Name: "all", Bool: true, Description: "include every nearby Bluetooth device, not only controllers"}},
			}, func(ctx cliapp.RunContext) error {
				path := "/bluetooth/devices"
				if ctx.BoolFlag("all") {
					path += "?all=1"
				}
				b, err := core.Request(http.MethodGet, path, nil, nil)
				if err != nil {
					return err
				}
				return emit(ctx, b, "Bluetooth devices")
			}),
			command("discover", "Start or stop a bounded Bluetooth discovery window", cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "action", Required: true, Description: "start or stop"}},
			}, func(ctx cliapp.RunContext) error {
				action := strings.ToLower(strings.TrimSpace(ctx.Positional("action")))
				if action != "start" && action != "stop" {
					return fmt.Errorf("action must be start or stop")
				}
				b, err := core.Request(http.MethodPost, "/bluetooth/discovery", nil, mustJSON(map[string]any{"action": action}))
				if err != nil {
					return err
				}
				return emit(ctx, b, "Bluetooth discovery")
			}),
			command("pair", "Pair, trust and connect one Bluetooth device by MAC address", cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "address", Required: true, Description: "Bluetooth MAC address"}},
			}, func(ctx cliapp.RunContext) error {
				b, err := core.Request(http.MethodPost, "/bluetooth/pair", nil, mustJSON(map[string]any{"address": ctx.Positional("address")}))
				if err != nil {
					return err
				}
				return emit(ctx, b, "Bluetooth pairing")
			}),
			command("forget", "Remove one paired Bluetooth device from the host adapter", cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "address", Required: true, Description: "Bluetooth MAC address"}},
			}, func(ctx cliapp.RunContext) error {
				path := "/bluetooth/devices/" + url.PathEscape(ctx.Positional("address"))
				b, err := core.Request(http.MethodDelete, path, nil, nil)
				if err != nil {
					return err
				}
				return emit(ctx, b, "Bluetooth forget")
			}),
		},
	}
}
