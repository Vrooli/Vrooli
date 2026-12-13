package catalog

import (
	"api-library/cli/internal/support"
	"fmt"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	"io"
)

func sources(core *cliapp.ScenarioApp, args []string, w io.Writer) error {
	fs := support.NewFlagSet("catalog sources")
	check := fs.Bool("check", false, "Fail unless every directory matches a current observation")
	asJSON := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument to catalog sources")
	}
	raw, err := core.Get("/integration-sources", nil)
	if err != nil {
		return err
	}
	var data struct {
		Expected int
		Sources  []struct {
			Name, Source, Terms, Status, Comparison string
			Stale                                   bool
			Fetched                                 string `json:"fetched_at"`
			Next                                    string `json:"next_attempt"`
			Bundled                                 struct{ Entries int }
		}
	}
	if err := support.Decode(raw, &data); err != nil {
		return err
	}
	if *asJSON {
		if _, err := fmt.Fprintln(w, string(raw)); err != nil {
			return err
		}
	}
	ok := data.Expected > 0 && data.Expected == len(data.Sources)
	seen := map[string]bool{}
	for _, item := range data.Sources {
		if seen[item.Source] || item.Source == "" || item.Stale || item.Status != "current" || item.Comparison != "matches" || item.Fetched == "" {
			ok = false
		}
		seen[item.Source] = true
		if !*asJSON {
			fmt.Fprintf(w, "%s · %d bundled · %s · last comparison %s\n  %s\n  Terms %s\n", item.Name, item.Bundled.Entries, item.Status, item.Comparison, item.Source, item.Terms)
			if item.Fetched != "" {
				fmt.Fprintln(w, "  Last success", item.Fetched)
			}
			if item.Next != "" {
				fmt.Fprintln(w, "  Next attempt", item.Next)
			}
		}
	}
	if *check && !ok {
		return fmt.Errorf("directory checks incomplete, out of date or changed")
	}
	return nil
}
