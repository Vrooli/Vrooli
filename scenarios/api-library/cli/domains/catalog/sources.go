package catalog

import (
	"fmt"
	"io"

	"api-library/cli/internal/support"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

type sourceDirectory struct {
	Expected int            `json:"expected"`
	Sources  []sourceStatus `json:"sources"`
}

type sourceStatus struct {
	Name, Source, Terms, Status, Comparison string
	Stale                                   bool
	Fetched                                 string             `json:"fetched_at"`
	Next                                    string             `json:"next_attempt"`
	Bundled                                 sourceFingerprint  `json:"bundled"`
	Observed                                *sourceFingerprint `json:"observed"`
}

type sourceFingerprint struct {
	SHA256  string `json:"sha256"`
	Entries int    `json:"entries"`
}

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
	var data sourceDirectory
	if err := support.Decode(raw, &data); err != nil {
		return err
	}
	if *asJSON {
		if _, err := fmt.Fprintln(w, string(raw)); err != nil {
			return err
		}
	}
	if !*asJSON {
		printSourceDirectory(w, data)
	}
	if *check && !sourceDirectoryCurrent(data) {
		return fmt.Errorf("directory checks incomplete, out of date or changed")
	}
	return nil
}

func sourceDirectoryCurrent(data sourceDirectory) bool {
	ok := data.Expected > 0 && data.Expected == len(data.Sources)
	seen := map[string]bool{}
	for _, item := range data.Sources {
		if !currentSource(item, seen) {
			ok = false
		}
		seen[item.Source] = true
	}
	return ok
}

func currentSource(item sourceStatus, seen map[string]bool) bool {
	return item.Source != "" && !seen[item.Source] && !item.Stale && item.Status == "current" && item.Comparison == "matches" && item.Fetched != "" && matchingFingerprints(item)
}

func matchingFingerprints(item sourceStatus) bool {
	return validFingerprint(item.Bundled) && item.Observed != nil && validFingerprint(*item.Observed) &&
		item.Bundled.SHA256 == item.Observed.SHA256 && item.Bundled.Entries == item.Observed.Entries
}

func validFingerprint(value sourceFingerprint) bool {
	if len(value.SHA256) != 64 || value.Entries <= 0 {
		return false
	}
	for _, char := range value.SHA256 {
		if char < '0' || char > '9' {
			if char < 'a' || char > 'f' {
				return false
			}
		}
	}
	return true
}

func printSourceDirectory(w io.Writer, data sourceDirectory) {
	for _, item := range data.Sources {
		fmt.Fprintf(w, "%s · %d bundled · %s · last comparison %s\n  %s\n  Terms %s\n", item.Name, item.Bundled.Entries, item.Status, item.Comparison, item.Source, item.Terms)
		printSourceTimes(w, item)
	}
}

func printSourceTimes(w io.Writer, item sourceStatus) {
	if item.Fetched != "" {
		fmt.Fprintln(w, "  Last success", item.Fetched)
	}
	if item.Next != "" {
		fmt.Fprintln(w, "  Next attempt", item.Next)
	}
}
