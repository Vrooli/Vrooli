// Package world provides CLI commands for prompt-manager's world display
// preferences. The same WorldService config backs the Settings display
// controls, so operators and agents can inspect or adjust it without opening
// the browser.
//
// DOC: docs/reference/cli-commands.md#world
package world

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"prompt-manager/cli/internal/appctx"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

// Config mirrors the WorldService.WorldConfig JSON projection.
type Config struct {
	Scene           string  `json:"scene"`
	QualityProfile  string  `json:"qualityProfile"`
	QualityAuto     bool    `json:"qualityAuto"`
	PeriodMode      string  `json:"periodMode"`
	TwoDMode        bool    `json:"twoDMode"`
	ShowDiagnostics bool    `json:"showDiagnostics"`
	Scale           float64 `json:"scale"`
	ZoomTarget      string  `json:"zoomTarget"`
	AmbientLife     *bool   `json:"ambientLife,omitempty"`
	UpdatedAt       string  `json:"updatedAt,omitempty"`
}

const help = `Usage: prompt-manager world <config|update> [options]

  config [--json]                       Show the current world display preferences
  update --ambient-life=on|off [--json] Update playful ambient world effects

Ambient life controls decorative wildlife, chases and reactions. Authoritative
agent work state and Attention requests remain visible when it is off.`

// Commands returns the world command group.
func Commands(ctx appctx.Context) cliapp.CommandGroup {
	return cliapp.CommandGroup{
		Title: "World",
		Commands: []cliapp.Command{
			{
				Name:        "world",
				NeedsAPI:    true,
				Description: "Inspect or update world display preferences (config|update)",
				Usage:       "prompt-manager world <config|update> [options]",
				HelpText:    help,
				Run: func(args []string) error {
					return route(ctx, args)
				},
			},
		},
	}
}

func route(ctx appctx.Context, args []string) error {
	if len(args) == 0 {
		fmt.Println(help)
		return nil
	}
	switch args[0] {
	case "config", "show":
		return cmdConfig(ctx, args[1:])
	case "update", "set":
		return cmdUpdate(ctx, args[1:])
	default:
		return fmt.Errorf("unknown world subcommand %q\n%s", args[0], help)
	}
}

func cmdConfig(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("world config", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: world config [--json]")
	}
	var cfg Config
	if err := ctx.Get("/world-config", &cfg); err != nil {
		return fmt.Errorf("read world config: %w", err)
	}
	if cfg.AmbientLife == nil {
		value := true
		cfg.AmbientLife = &value
	}
	if *jsonOut {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(cfg)
	}
	printConfig(cfg)
	return nil
}

func cmdUpdate(ctx appctx.Context, args []string) error {
	fs := flag.NewFlagSet("world update", flag.ContinueOnError)
	ambient := fs.String("ambient-life", "", "Enable decorative ambient life (on|off)")
	jsonOut := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 || strings.TrimSpace(*ambient) == "" {
		return fmt.Errorf("usage: world update --ambient-life=on|off [--json]")
	}
	value, err := parseOnOff(*ambient)
	if err != nil {
		return fmt.Errorf("--ambient-life: %w", err)
	}
	var current Config
	if err := ctx.Get("/world-config", &current); err != nil {
		return fmt.Errorf("read current world config: %w", err)
	}
	current.AmbientLife = &value
	var saved Config
	if err := ctx.Put("/world-config", current, &saved); err != nil {
		return fmt.Errorf("update world config: %w", err)
	}
	if saved.AmbientLife == nil {
		saved.AmbientLife = &value
	}
	if *jsonOut {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(saved)
	}
	fmt.Printf("Ambient life: %s\n", onOff(ambientLifeEnabled(saved)))
	return nil
}

func parseOnOff(raw string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "on", "true", "1", "yes", "enable", "enabled":
		return true, nil
	case "off", "false", "0", "no", "disable", "disabled":
		return false, nil
	default:
		return false, fmt.Errorf("expected on or off, got %q", raw)
	}
}

func onOff(value bool) string {
	if value {
		return "on"
	}
	return "off"
}

func ambientLifeEnabled(cfg Config) bool {
	return cfg.AmbientLife == nil || *cfg.AmbientLife
}

func printConfig(cfg Config) {
	fmt.Printf("Ambient life: %s\n", onOff(ambientLifeEnabled(cfg)))
	if cfg.Scene != "" {
		fmt.Printf("Scene: %s\n", cfg.Scene)
	}
	if cfg.QualityProfile != "" {
		fmt.Printf("Quality: %s (auto=%t)\n", cfg.QualityProfile, cfg.QualityAuto)
	}
	if cfg.PeriodMode != "" {
		fmt.Printf("Period: %s\n", cfg.PeriodMode)
	}
	if cfg.ZoomTarget != "" {
		fmt.Printf("Zoom target: %s\n", cfg.ZoomTarget)
	}
	if cfg.UpdatedAt != "" {
		fmt.Printf("Updated: %s\n", cfg.UpdatedAt)
	}
}
