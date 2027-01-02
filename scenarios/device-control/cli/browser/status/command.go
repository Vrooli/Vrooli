// Package status reports the live browser runtime from its health owner.
package status

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"device-control/cli/browser/internal/appctx"
	"github.com/vrooli/cli-core/cliapp"
)

type healthReport struct {
	Status       string `json:"status"`
	Readiness    bool   `json:"readiness"`
	Dependencies map[string]struct {
		Connected bool `json:"connected"`
	} `json:"dependencies"`
}

func Commands(ctx *appctx.Context) cliapp.CommandGroup {
	return cliapp.CommandGroup{Title: "Health", Commands: []cliapp.Command{{
		Name: "status", Description: "Check the browser driver, workflow engine and evidence storage",
		Run: func(args []string) error {
			structured := false
			for _, arg := range args {
				if arg != "--json" {
					return fmt.Errorf("unknown option: %s", arg)
				}
				structured = true
			}
			body, err := ctx.Core.Get("/browser/health", nil)
			if err != nil {
				return fmt.Errorf("read browser health: %w", err)
			}
			var record healthReport
			if err := json.Unmarshal(body, &record); err != nil {
				return fmt.Errorf("decode browser health: %w", err)
			}
			lines := make([]string, 0, len(record.Dependencies))
			for component, check := range record.Dependencies {
				state := "unavailable"
				if check.Connected {
					state = "ready"
				}
				lines = append(lines, component+"  "+state)
			}
			sort.Strings(lines)
			if structured {
				if _, err := os.Stdout.Write(append(body, '\n')); err != nil {
					return err
				}
			} else if err := cliapp.RenderOperationalReport(os.Stdout, cliapp.OperationalReport{Status: lines}); err != nil {
				return err
			}
			if !record.Readiness || !record.Dependencies["playwright_driver"].Connected {
				return fmt.Errorf("browser driver unavailable")
			}
			return nil
		},
	}}}
}
