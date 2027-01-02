package catalog

import (
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"

	"api-library/cli/internal/support"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

type rate struct {
	Input, Output string
	Conditional   bool
}

func modelRates(core *cliapp.ScenarioApp, args []string, w io.Writer) error {
	fs := support.NewFlagSet("catalog rates")
	changes := fs.Bool("changes", false, "Only show changes since the previous successful fetch")
	asJSON := cliutil.JSONFlag(fs)
	if err := support.ParseFlags(fs, args); err != nil {
		return err
	}
	raw, err := core.Get("/model-rates", url.Values{"q": {strings.Join(fs.Args(), " ")}, "changes": {strconv.FormatBool(*changes)}})
	if err != nil {
		return err
	}
	if *asJSON {
		_, err = fmt.Fprintln(w, string(raw))
		return err
	}
	return renderModelRates(w, raw)
}

func renderModelRates(w io.Writer, raw []byte) error {
	var data struct {
		Source, Status string
		Fetched        string `json:"fetched_at"`
		Previous       string `json:"previous_at"`
		Stale          bool
		Models         []struct {
			ID, Change        string
			Current, Previous *rate
		}
	}
	if err := support.Decode(raw, &data); err != nil {
		return err
	}
	fmt.Fprintf(w, "OpenRouter · %s · %s\n", data.Status, data.Source)
	if data.Fetched == "" {
		_, err := fmt.Fprintln(w, "No successful refresh yet.")
		return err
	}
	if data.Stale {
		fmt.Fprintln(w, "Stale snapshot. Check provider pricing before use.")
	}
	fmt.Fprintf(w, "Retrieved %s · default USD per million tokens · other charges may apply\n", data.Fetched)
	if data.Previous != "" {
		fmt.Fprintln(w, "Compared with", data.Previous)
	}
	if len(data.Models) == 0 {
		_, err := fmt.Fprintln(w, "No matching rates.")
		return err
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "MODEL\tINPUT\tOUTPUT\tCONDITIONAL\tCHANGE")
	value := func(v string) string {
		if v == "" {
			return "unknown"
		}
		return v
	}
	for _, row := range data.Models {
		printRate := func(r *rate, label string) {
			if r != nil {
				fmt.Fprintf(table, "%s\t%s\t%s\t%t\t%s\n", row.ID, value(r.Input), value(r.Output), r.Conditional, label)
			}
		}
		printRate(row.Current, row.Change)
		if row.Change == "removed" {
			printRate(row.Previous, "removed")
		} else {
			printRate(row.Previous, "previous")
		}
	}
	return table.Flush()
}
