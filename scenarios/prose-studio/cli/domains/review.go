package domains

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

type readerReview struct {
	WordCount int
	Findings  []struct {
		Line                    int
		Label, Detail, Evidence string
	}

	Providers []struct {
		Name      string
		Available bool
	}
	Detectors   []struct{ Name, Status, Summary, Detail string }
	Limitations []string
}

func (analysis readerReview) printFindings(w io.Writer) {
	for _, note := range analysis.Findings {
		if note.Line > 0 {
			fmt.Fprintf(w, "Line %d · %q · ", note.Line, note.Evidence)
		}
		fmt.Fprintf(w, "%s · %s\n", note.Label, note.Detail)
	}
}

func reviewCommand(core *cliapp.ScenarioApp, args []string) error {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	machine := cliutil.JSONFlag(fs)
	version := fs.Int("version", 1, "draft number")
	wait := fs.Bool("wait", false, "wait for the draft")
	timeout := fs.Duration("timeout", 65*time.Minute, "maximum wait")
	situation := fs.String("situation", "", "reader context for plain text")
	consent := fs.Bool("consent-external", false, "authorize this scan")
	names := []string{}
	fs.Func("detector", "external provider for this scan", func(name string) error {
		if strings.TrimSpace(name) == "" {
			return errors.New("name a detector")
		}
		names = append(names, strings.TrimSpace(name))
		return nil
	})
	if err := cliutil.ParseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("write review requires a run ID or - for plain text")
	}
	if *consent != (len(names) > 0) {
		return errors.New("use --detector NAME and --consent-external together for this scan")
	}
	if *wait && *consent {
		return errors.New("wait for the local review first, then authorize the completed draft")
	}
	body := map[string]any{"consentExternal": *consent, "detectors": names}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if fs.Arg(0) == "-" {
		if set["version"] || set["wait"] || set["timeout"] {
			return errors.New("version and wait options require a run ID")
		}
		raw, err := readBounded(os.Stdin, 512<<10)
		if err != nil {
			return err
		}
		if !validText(string(raw)) {
			return errors.New("provide nonempty UTF-8 plain text")
		}
		body["text"], body["situation"] = string(raw), *situation
	} else {
		if set["situation"] || *version < 1 || *version > 2 {
			return errors.New("use --version 1 or 2 with the saved situation")
		}
		if *timeout <= 0 || (!*wait && set["timeout"]) {
			return errors.New("use a positive --timeout with --wait")
		}
		if !*wait {
			*timeout = 0
		}
		draft, err := readVersion(core, fs.Arg(0), *version, *timeout)
		if err != nil {
			return err
		}
		body["draft"], body["situation"] = draft.text, draft.profile
	}
	raw, err := core.Request("POST", "/inspection/analyze", nil, body)
	if err != nil {
		return err
	}
	if *machine {
		return cliapp.PrintJSON(os.Stdout, json.RawMessage(raw))
	}
	var review readerReview
	if err := json.Unmarshal(raw, &review); err != nil {
		return err
	}
	fmt.Printf("%d words\n", review.WordCount)
	review.printFindings(os.Stdout)
	for _, d := range review.Detectors {
		if d.Status != "skipped" {
			fmt.Println(strings.TrimSpace(strings.Join([]string{d.Name, d.Status, d.Summary, d.Detail}, " ")))
		}
	}
	for _, p := range review.Providers {
		status := "unavailable"
		if p.Available {
			status = "configured"
		}
		fmt.Printf("External provider %s · %s\n", p.Name, status)
	}
	for _, note := range review.Limitations {
		fmt.Println(note)
	}
	return nil
}
