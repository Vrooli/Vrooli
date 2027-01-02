// Package concepts exposes Book Studio concepts (one book idea and all its retained editions)
// through the authenticated API: review queue, preferred cover, completion and reopening.
package concepts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

var conceptKey = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var editionID = regexp.MustCompile(`^[0-9a-f]{64}$`)

var keyArg = cliapp.Positional{Name: "key", Required: true, Description: "Concept key, e.g. the-very-best-puddle"}

func Register() cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name: "concepts", Description: "Browse concepts, work the review queue, choose covers and complete books", NeedsAPI: true,
		Subcommands: []cliapp.Command{
			{Name: "list", Description: "List concepts with featured edition, review state and cover", RunCtx: list, Args: cliapp.ArgSchema{
				Flags: []cliapp.Flag{{Name: "library", Bool: true, Description: "Only example library entries"}, {Name: "queue", Bool: true, Description: "Only the review queue (awaiting or attention), highest priority first"}},
			}},
			{Name: "show", Description: "Show one concept with every version and its book record", RunCtx: show, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
			}},
			{Name: "prefer-cover", Description: "Choose the concept's preferred cover direction, or clear it", RunCtx: preferCover, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
				Flags: []cliapp.Flag{
					{Name: "edition", Description: "Exact 64-character edition ID whose proof has the cover"},
					{Name: "cover", Description: "Cover slug from that edition's proof"},
					{Name: "clear", Bool: true, Description: "Clear the preferred cover"},
				},
			}},
			{Name: "complete", Description: "Mark the concept complete at one exact edition; records the operator's production-ready approval", RunCtx: complete, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
				Flags: []cliapp.Flag{
					{Name: "edition", Required: true, Description: "Exact 64-character edition ID to complete"},
					{Name: "note", Description: "Completion note"},
				},
			}},
			{Name: "reopen", Description: "Reopen a completed book as a concept; withdraws its approval", RunCtx: reopen, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
				Flags:       []cliapp.Flag{{Name: "note", Description: "Why the book was reopened"}},
			}},
		},
	}
}

type conceptSummary struct {
	Key              string `json:"key"`
	Title            string `json:"title"`
	Stage            string `json:"stage"`
	FeaturedVersion  string `json:"featured_version"`
	VersionCount     int    `json:"version_count"`
	PreviewEditionID string `json:"preview_edition_id"`
	Thumbnail        *struct {
		StyleName string `json:"style_name"`
		Source    string `json:"source"`
	} `json:"thumbnail"`
	Review struct {
		State    string   `json:"state"`
		Priority int      `json:"priority"`
		Reasons  []string `json:"reasons"`
	} `json:"review"`
}

func (c conceptSummary) line() string {
	cover := "no cover"
	if c.Thumbnail != nil {
		cover = c.Thumbnail.StyleName + " (" + c.Thumbnail.Source + ")"
	} else if c.PreviewEditionID != "" {
		cover = "bound PDF cover"
	}
	line := fmt.Sprintf("%s  %s · %s · %d version(s) · %s · %s", c.Key, c.Title, orDash(c.FeaturedVersion), c.VersionCount, c.Review.State, cover)
	if c.Stage == "showcase" {
		line += " · library"
	}
	if c.Stage == "book" {
		line += " · book"
	}
	if len(c.Review.Reasons) > 0 {
		line += " — " + strings.Join(c.Review.Reasons, "; ")
	}
	return line
}

func orDash(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

func checkKey(key string) error {
	if !conceptKey.MatchString(key) {
		return fmt.Errorf("concept key must be lowercase words joined by hyphens")
	}
	return nil
}

func list(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/concepts", nil)
	if err != nil {
		return err
	}
	var payload struct {
		SchemaVersion json.RawMessage `json:"schema_version,omitempty"`
		Counts        struct {
			Showcases int `json:"showcases"`
			Concepts  int `json:"concepts"`
			Awaiting  int `json:"awaiting"`
			Attention int `json:"attention"`
			Books     int `json:"books"`
		} `json:"counts"`
		Concepts []json.RawMessage `json:"concepts"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("decode concepts: %w", err)
	}
	rows := make([]conceptSummary, 0, len(payload.Concepts))
	raw := map[string]json.RawMessage{}
	for _, message := range payload.Concepts {
		var row conceptSummary
		if err := json.Unmarshal(message, &row); err != nil {
			return err
		}
		if ctx.BoolFlag("library") {
			if row.Stage != "showcase" {
				continue
			}
		} else if !ctx.BoolFlag("queue") && row.Stage == "showcase" {
			continue
		}
		rows = append(rows, row)
		raw[row.Key] = message
	}
	if ctx.BoolFlag("queue") {
		queue := rows[:0:0]
		for _, row := range rows {
			if row.Review.State == "awaiting" || row.Review.State == "attention" {
				queue = append(queue, row)
			}
		}
		sort.SliceStable(queue, func(i, j int) bool { return queue[i].Review.Priority > queue[j].Review.Priority })
		rows = queue
	}
	if ctx.JSON() {
		payload.Concepts = payload.Concepts[:0]
		for _, row := range rows {
			payload.Concepts = append(payload.Concepts, raw[row.Key])
		}
		return cliapp.PrintJSON(ctx.Stdout(), payload)
	}
	results := make([]string, 0, len(rows))
	for _, row := range rows {
		results = append(results, row.line())
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d concept(s) · %d library examples · %d awaiting review · %d need attention · %d book(s)",
			payload.Counts.Concepts, payload.Counts.Showcases, payload.Counts.Awaiting, payload.Counts.Attention, payload.Counts.Books)},
		Results: results, ListShaped: true, ResultCount: len(results),
	})
}

func printDetail(ctx cliapp.RunContext, data []byte, change string) error {
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var detail struct {
		conceptSummary
		Versions []struct {
			EditionID  string `json:"edition_id"`
			Version    string `json:"version"`
			Kind       string `json:"kind"`
			IsFeatured bool   `json:"is_featured"`
		} `json:"versions"`
		Book *struct {
			Lifecycle string `json:"lifecycle"`
			EditionID string `json:"edition_id"`
		} `json:"book"`
	}
	if err := json.Unmarshal(data, &detail); err != nil {
		return fmt.Errorf("decode concept: %w", err)
	}
	lines := []string{detail.line()}
	for _, version := range detail.Versions {
		marker := " "
		if version.IsFeatured {
			marker = "*"
		}
		lines = append(lines, fmt.Sprintf("%s %s  %s (%s)", marker, version.EditionID, orDash(version.Version), version.Kind))
	}
	if detail.Book != nil {
		lines = append(lines, fmt.Sprintf("book: %s at %s", detail.Book.Lifecycle, detail.Book.EditionID))
	}
	if change == "" {
		return ctx.RenderList(cliapp.ListReport{Results: lines})
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{change}, Changes: lines})
}

func show(ctx cliapp.RunContext) error {
	key := ctx.Positional("key")
	if err := checkKey(key); err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot("/api/concepts/"+key, nil)
	if err != nil {
		return err
	}
	return printDetail(ctx, data, "")
}

func preferCover(ctx cliapp.RunContext) error {
	key := ctx.Positional("key")
	if err := checkKey(key); err != nil {
		return err
	}
	edition, cover := strings.TrimSpace(ctx.Flag("edition")), strings.TrimSpace(ctx.Flag("cover"))
	payload := map[string]any{"cover_slug": nil}
	switch {
	case ctx.BoolFlag("clear"):
		if edition != "" || cover != "" {
			return fmt.Errorf("--clear cannot be combined with --edition or --cover")
		}
	case !editionID.MatchString(edition) || cover == "":
		return fmt.Errorf("pass --edition <64-hex edition ID> and --cover <slug>, or --clear")
	default:
		payload = map[string]any{"edition_id": edition, "cover_slug": cover}
	}
	data, err := ctx.Core().RequestRoot(http.MethodPut, "/api/concepts/"+key+"/preferred-cover", nil, payload)
	if err != nil {
		return err
	}
	return printDetail(ctx, data, "Updated preferred cover")
}

func complete(ctx cliapp.RunContext) error {
	key := ctx.Positional("key")
	if err := checkKey(key); err != nil {
		return err
	}
	edition := strings.TrimSpace(ctx.Flag("edition"))
	if !editionID.MatchString(edition) {
		return fmt.Errorf("--edition must be an exact 64-character hexadecimal ID")
	}
	payload := map[string]any{"edition_id": edition}
	if note := strings.TrimSpace(ctx.Flag("note")); note != "" {
		payload["note"] = note
	}
	data, err := ctx.Core().RequestRoot(http.MethodPost, "/api/concepts/"+key+"/complete", nil, payload)
	if err != nil {
		return err
	}
	return printDetail(ctx, data, "Completed as a book")
}

func reopen(ctx cliapp.RunContext) error {
	key := ctx.Positional("key")
	if err := checkKey(key); err != nil {
		return err
	}
	payload := map[string]any{}
	if note := strings.TrimSpace(ctx.Flag("note")); note != "" {
		payload["note"] = note
	}
	data, err := ctx.Core().RequestRoot(http.MethodPost, "/api/concepts/"+key+"/reopen", nil, payload)
	if err != nil {
		return err
	}
	return printDetail(ctx, data, "Reopened as a concept")
}
