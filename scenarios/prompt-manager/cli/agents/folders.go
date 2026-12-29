package agents

import (
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path"
	"strings"

	"prompt-manager/cli/internal/appctx"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const folderHelp = `Usage: prompt-manager agent-folder <subcommand> [args]

  list [--json]                List approved folders and their IDs
  preview <root-id> [--json]   Inspect matches without linking
  check <root-id> <candidate-id> [--json]
                               Recheck one directory and print a shareable summary
  link <root-id> [--json]      Save a read-only connection
  unlink <root-id> [--json]    Remove the connection and keep the files

Use a root ID from list and a candidate ID from preview. An independent human
operator must run check. It confirms a marker filename at the selected location,
not file contents, identity, or runtime access. The summary omits paths and IDs.
The server reads approved folders without executing their contents.`

func folderCommand(ctx appctx.Context) cliapp.Command {
	return cliapp.Command{
		Name: "agent-folder", Usage: "prompt-manager agent-folder <subcommand> [args]",
		Description: "Manage approved agent folders (list|preview|check|link|unlink)",
		HelpText:    folderHelp, NeedsAPI: true,
		Run: func(args []string) error { return runFolder(ctx, args) },
	}
}

type folderRoot struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Linked bool   `json:"linked"`
}

func (r folderRoot) print() {
	fmt.Printf("%s  %q  linked=%t\n", r.ID, r.Name, r.Linked)
}

func runFolder(ctx appctx.Context, args []string) error {
	if len(args) == 0 {
		fmt.Println(folderHelp)
		return nil
	}
	verb := args[0]
	fs := flag.NewFlagSet(verb, flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Output as JSON")
	if err := cliutil.ParseInterspersed(fs, args[1:]); err != nil {
		return err
	}
	var raw json.RawMessage
	switch verb {
	case "check":
		if fs.NArg() != 2 || !folderID(fs.Arg(0)) || !folderID(fs.Arg(1)) {
			return fmt.Errorf("usage: agent-folder check <root-id> <candidate-id> [--json]")
		}
		return checkFolder(ctx, fs.Arg(0), fs.Arg(1), *asJSON)
	case "list":
		if fs.NArg() != 0 {
			return fmt.Errorf("usage: agent-folder list [--json]")
		}
		if err := ctx.Get("/agent-folders", &raw); err != nil {
			return err
		}
	case "preview", "link", "unlink":
		if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
			return fmt.Errorf("usage: agent-folder %s <root-id> [--json]", verb)
		}
		if err := ctx.Post("/agent-folders/"+verb, map[string]string{"id": fs.Arg(0)}, &raw); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown agent-folder subcommand %q\n%s", verb, folderHelp)
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(raw)
	}
	if verb == "list" {
		var list struct {
			Enabled bool
			Roots   []folderRoot
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		if !list.Enabled {
			fmt.Println("Agent folder discovery is disabled.")
		}
		if list.Enabled && len(list.Roots) == 0 {
			fmt.Println("No approved folders.")
		}
		for _, root := range list.Roots {
			root.print()
		}
		return nil
	}
	var report struct {
		Root       folderRoot
		Status     string
		Matches    []struct{ ID, Name, Path string }
		Duplicates int
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return err
	}
	report.Root.print()
	fmt.Printf("%s  matches=%d  duplicates=%d\n", report.Status, len(report.Matches), report.Duplicates)
	for _, match := range report.Matches {
		fmt.Printf("%s  %q  %q\n", match.ID, match.Name, match.Path)
	}
	return nil
}

func folderID(id string) bool {
	if len(id) != 64 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && strings.ToLower(id) == id
}

// The preview uses operator-scoped IDs derived from directories. A match
// confirms only that a recognized marker is present there at scan time.
func checkFolder(ctx appctx.Context, rootID, candidateID string, asJSON bool) error {
	var report struct {
		Root     folderRoot
		Status   string
		ReadOnly bool
		Matches  []struct{ ID, Path string }
	}
	if err := ctx.Post("/agent-folders/preview", map[string]string{"id": rootID}, &report); err != nil {
		return err
	}
	if report.Root.ID != rootID || !report.ReadOnly || report.Status != "available" || report.Matches == nil {
		return fmt.Errorf("cannot verify this location from an incomplete folder preview")
	}
	marker := ""
	for _, candidate := range report.Matches {
		if candidate.ID != candidateID {
			continue
		}
		if marker != "" {
			return fmt.Errorf("ambiguous folder candidate")
		}
		marker = path.Base(candidate.Path)
		if marker != "agent.json" && marker != "AGENT.md" {
			return fmt.Errorf("unrecognized definition marker")
		}
	}
	if marker == "" {
		return fmt.Errorf("definition no longer found here; preview the folder again")
	}
	if asJSON {
		return json.NewEncoder(os.Stdout).Encode(struct {
			Adapter  string `json:"adapter"`
			Evidence string `json:"evidence"`
			Marker   string `json:"marker"`
			ReadOnly bool   `json:"readOnly"`
		}{"folder/v1", "filename", marker, true})
	}
	fmt.Printf("Found %s by filename only. Read-only discovery. File contents and runtime access are unverified.\n", marker)
	return nil
}
