// Package books exposes completed Book Studio books through the authenticated API:
// lifecycle, listings, analytics sources and release-ledger events.
package books

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

var bookKey = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var itemID = regexp.MustCompile(`^[0-9a-f]{32}$`)

var keyArg = cliapp.Positional{Name: "key", Required: true, Description: "Book key (the concept key)"}

func Register() cliapp.SubcommandGroup {
	idArg := func(what string) cliapp.Positional {
		return cliapp.Positional{Name: "id", Required: true, Description: "Exact 32-character " + what + " ID"}
	}
	return cliapp.SubcommandGroup{
		Name: "books", Description: "Track completed books: lifecycle, listings, analytics sources and sales events", NeedsAPI: true,
		Subcommands: []cliapp.Command{
			{Name: "config", Description: "Show lifecycle states, channels, analytics source kinds, event kinds and shelf groupings", RunCtx: config},
			{Name: "list", Description: "List books on the shelf", RunCtx: list},
			{Name: "show", Description: "Show one book with listings, sources, events, files and release state", RunCtx: show, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
			}},
			{Name: "set", Description: "Set a book's lifecycle, category or note", RunCtx: set, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
				Flags: []cliapp.Flag{
					{Name: "lifecycle", Description: "Lifecycle id from `books config` (published needs a listing)"},
					{Name: "category", Description: "Free shelf category, e.g. Children's"},
					{Name: "clear-category", Bool: true, Description: "Remove the category"},
					{Name: "note", Description: "Book note"},
				},
			}},
			{Name: "add-listing", Description: "Link a publishing listing URL to a book", RunCtx: addListing, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
				Flags: []cliapp.Flag{
					{Name: "channel", Required: true, Description: "Channel id from `books config`"},
					{Name: "url", Required: true, Description: "http: or https: listing URL"},
					{Name: "label", Description: "Listing label, e.g. Amazon paperback"},
					{Name: "published-at", Description: "ISO 8601 date the listing went live"},
				},
			}},
			{Name: "remove-listing", Description: "Remove a listing from a book", RunCtx: removeItem("listings", "listing"), Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg, idArg("listing")},
			}},
			{Name: "add-source", Description: "Add an analytics source (only manual entry is implemented)", RunCtx: addSource, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
				Flags: []cliapp.Flag{
					{Name: "kind", Required: true, Description: "Source kind id from `books config`"},
					{Name: "label", Required: true, Description: "Source label, e.g. KDP royalty report"},
					{Name: "channel", Description: "Channel id the source reports on"},
					{Name: "url", Description: "http: or https: dashboard or report URL"},
				},
			}},
			{Name: "remove-source", Description: "Remove an analytics source from a book", RunCtx: removeItem("analytics-sources", "analytics source"), Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg, idArg("analytics source")},
			}},
			{Name: "record-event", Description: "Record a sale, royalty, review, listing or marketing event (labelled as operator-recorded)", RunCtx: recordEvent, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{keyArg},
				Flags: []cliapp.Flag{
					{Name: "kind", Required: true, Description: "Event kind id from `books config`"},
					{Name: "at", Description: "ISO 8601 timestamp; defaults to now"},
					{Name: "channel", Description: "Channel id"},
					{Name: "quantity", Description: "Units (sales default to 1)"},
					{Name: "amount", Description: "Money amount"},
					{Name: "currency", Description: "ISO 4217 currency code, required with --amount"},
					{Name: "note", Description: "Event note"},
					{Name: "evidence", Description: "Receipt, report or order reference"},
					{Name: "url", Description: "http: or https: URL for the event"},
				},
			}},
		},
	}
}

func checkKey(key string) error {
	if !bookKey.MatchString(key) {
		return fmt.Errorf("book key must be lowercase words joined by hyphens")
	}
	return nil
}

func config(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/portfolio/config", nil)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var payload map[string][]struct {
		ID    string `json:"id"`
		Label string `json:"label"`
	}
	_ = json.Unmarshal(data, &payload)
	var lines []string
	for _, section := range []string{"lifecycle", "channels", "source_kinds", "event_kinds", "groupings"} {
		ids := make([]string, 0, len(payload[section]))
		for _, row := range payload[section] {
			ids = append(ids, row.ID)
		}
		lines = append(lines, fmt.Sprintf("%s: %s", section, strings.Join(ids, ", ")))
	}
	return ctx.RenderList(cliapp.ListReport{Results: lines})
}

type bookSummary struct {
	Key            string `json:"key"`
	Title          string `json:"title"`
	Version        string `json:"version"`
	Lifecycle      string `json:"lifecycle"`
	Category       string `json:"category"`
	ListingCount   int    `json:"listing_count"`
	PrimaryListing *struct {
		URL string `json:"url"`
	} `json:"primary_listing"`
	Metrics struct {
		Units   int `json:"units"`
		Revenue struct {
			Amount   *float64 `json:"amount"`
			Currency string   `json:"currency"`
		} `json:"revenue"`
		Reviews  int    `json:"reviews"`
		Evidence string `json:"evidence"`
	} `json:"metrics"`
}

func (b bookSummary) line() string {
	line := fmt.Sprintf("%s  %s %s · %s · %d listing(s) · %d unit(s)", b.Key, b.Title, b.Version, b.Lifecycle, b.ListingCount, b.Metrics.Units)
	if b.Metrics.Revenue.Amount != nil && b.Metrics.Revenue.Currency != "" {
		line += fmt.Sprintf(" · %.2f %s", *b.Metrics.Revenue.Amount, b.Metrics.Revenue.Currency)
	}
	if b.Metrics.Evidence != "" && b.Metrics.Evidence != "none" {
		line += " (" + b.Metrics.Evidence + ")"
	}
	if b.Category != "" {
		line += " · " + b.Category
	}
	return line
}

func list(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/books", nil)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var payload struct {
		Counts struct {
			Books int `json:"books"`
		} `json:"counts"`
		Books []bookSummary `json:"books"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("decode books: %w", err)
	}
	results := make([]string, 0, len(payload.Books))
	for _, book := range payload.Books {
		results = append(results, book.line())
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d book(s) on the shelf", payload.Counts.Books)},
		Results: results, ListShaped: true, ResultCount: len(results),
	})
}

func printBook(ctx cliapp.RunContext, data []byte, change string) error {
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var detail struct {
		bookSummary
		Listings []struct {
			ID      string `json:"id"`
			Channel string `json:"channel"`
			URL     string `json:"url"`
		} `json:"listings"`
		Sources []struct {
			ID     string `json:"id"`
			Kind   string `json:"kind"`
			Label  string `json:"label"`
			Status string `json:"status"`
		} `json:"analytics_sources"`
		Events []struct {
			Kind          string `json:"kind"`
			At            string `json:"at"`
			EvidenceLabel string `json:"evidence_label"`
		} `json:"events"`
	}
	if err := json.Unmarshal(data, &detail); err != nil {
		return fmt.Errorf("decode book: %w", err)
	}
	lines := []string{detail.line()}
	for _, listing := range detail.Listings {
		lines = append(lines, fmt.Sprintf("listing %s  %s %s", listing.ID, listing.Channel, listing.URL))
	}
	for _, source := range detail.Sources {
		lines = append(lines, fmt.Sprintf("source %s  %s %s (%s)", source.ID, source.Kind, source.Label, source.Status))
	}
	for _, event := range detail.Events {
		lines = append(lines, fmt.Sprintf("event %s %s (%s)", event.At, event.Kind, event.EvidenceLabel))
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
	data, err := ctx.Core().GetRoot("/api/books/"+key, nil)
	if err != nil {
		return err
	}
	return printBook(ctx, data, "")
}

// optional copies non-empty flags into the payload under their JSON names.
func optional(ctx cliapp.RunContext, payload map[string]any, fields map[string]string) {
	for flag, field := range fields {
		if value := strings.TrimSpace(ctx.Flag(flag)); value != "" {
			payload[field] = value
		}
	}
}

func mutate(ctx cliapp.RunContext, method, path string, payload any, change string) error {
	data, err := ctx.Core().RequestRoot(method, path, nil, payload)
	if err != nil {
		return err
	}
	return printBook(ctx, data, change)
}

func set(ctx cliapp.RunContext) error {
	key := ctx.Positional("key")
	if err := checkKey(key); err != nil {
		return err
	}
	payload := map[string]any{}
	optional(ctx, payload, map[string]string{"lifecycle": "lifecycle", "category": "category", "note": "note"})
	if ctx.BoolFlag("clear-category") {
		if _, both := payload["category"]; both {
			return fmt.Errorf("--clear-category cannot be combined with --category")
		}
		payload["category"] = nil
	}
	if len(payload) == 0 {
		return fmt.Errorf("pass at least one of --lifecycle, --category, --clear-category or --note")
	}
	return mutate(ctx, http.MethodPatch, "/api/books/"+key, payload, "Updated book")
}

func addListing(ctx cliapp.RunContext) error {
	key := ctx.Positional("key")
	if err := checkKey(key); err != nil {
		return err
	}
	payload := map[string]any{}
	optional(ctx, payload, map[string]string{"channel": "channel", "url": "url", "label": "label", "published-at": "published_at"})
	return mutate(ctx, http.MethodPost, "/api/books/"+key+"/listings", payload, "Added listing")
}

func addSource(ctx cliapp.RunContext) error {
	key := ctx.Positional("key")
	if err := checkKey(key); err != nil {
		return err
	}
	payload := map[string]any{}
	optional(ctx, payload, map[string]string{"kind": "kind", "label": "label", "channel": "channel", "url": "url"})
	return mutate(ctx, http.MethodPost, "/api/books/"+key+"/analytics-sources", payload, "Added analytics source")
}

func removeItem(collection, what string) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error {
		key, id := ctx.Positional("key"), ctx.Positional("id")
		if err := checkKey(key); err != nil {
			return err
		}
		if !itemID.MatchString(id) {
			return fmt.Errorf("%s id must be an exact 32-character hexadecimal ID", what)
		}
		return mutate(ctx, http.MethodDelete, "/api/books/"+key+"/"+collection+"/"+id, nil, "Removed "+what)
	}
}

func recordEvent(ctx cliapp.RunContext) error {
	key := ctx.Positional("key")
	if err := checkKey(key); err != nil {
		return err
	}
	payload := map[string]any{}
	optional(ctx, payload, map[string]string{"kind": "kind", "at": "at", "channel": "channel", "currency": "currency",
		"note": "note", "evidence": "evidence", "url": "url"})
	if value := strings.TrimSpace(ctx.Flag("quantity")); value != "" {
		quantity, err := strconv.Atoi(value)
		if err != nil || quantity < 0 {
			return fmt.Errorf("--quantity must be a non-negative integer")
		}
		payload["quantity"] = quantity
	}
	if value := strings.TrimSpace(ctx.Flag("amount")); value != "" {
		amount, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return fmt.Errorf("--amount must be a number")
		}
		payload["amount"] = amount
	}
	return mutate(ctx, http.MethodPost, "/api/books/"+key+"/events", payload, "Recorded event")
}
