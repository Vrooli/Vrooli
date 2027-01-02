// Package editions exposes verified Book Studio proofs through its authenticated API.
package editions

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliapp"
)

var editionID = regexp.MustCompile(`^[a-f0-9]{64}$`)
var noteID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var revisionVersion = regexp.MustCompile(`^[0-9]{1,12}\.[0-9]{1,12}\.[0-9]{1,12}$`)

var editionArg = cliapp.Positional{Name: "edition", Required: true, Description: "Exact edition ID"}

func Register() cliapp.SubcommandGroup {
	withoutAPI := false
	return cliapp.SubcommandGroup{
		Name: "editions", Description: "List exact editions and download verified proofs", NeedsAPI: true,
		Subcommands: []cliapp.Command{
			{Name: "list", Description: "List private proof editions", RunCtx: list},
			{Name: "intake-pdf", Description: "Import a PDF as an immutable page-anchored review edition", RunCtx: intakePDF,
				Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "pdf", Required: true, Description: "PDF file to import"}}, Flags: []cliapp.Flag{{Name: "credits", Description: "JSON production credit sheet to record after intake"}}}},
			{Name: "credits", Description: "Record or correct production credits for an existing PDF edition", RunCtx: credits, Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{editionArg}, Flags: []cliapp.Flag{{Name: "credits", Required: true, Description: "JSON file with source and task credits"}}}},
			{Name: "anchors", Description: "List logical pages, mapped PDF pages, and note anchors", RunCtx: anchors,
				Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{editionArg}}},
			{Name: "notes", Description: "List notes on an exact edition", RunCtx: notes,
				Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{editionArg}}},
			{Name: "changes", Description: "Show changed proof pages against the exact base", RunCtx: changes,
				Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{editionArg}}},
			{Name: "promote", Description: "Set a reviewed candidate current against the supplied base", RunCtx: promote,
				Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{editionArg}, Flags: []cliapp.Flag{
					{Name: "base", Required: true, Description: "Exact current base edition ID"},
				}}},
			{Name: "build", Description: "Build and import a candidate PDF and EPUB from an anchored note", RunCtx: build,
				Args: cliapp.ArgSchema{
					Positionals: []cliapp.Positional{editionArg, {Name: "note", Required: true, Description: "Originating note ID"}},
					Flags: []cliapp.Flag{
						{Name: "version", Required: true, Description: "Three-part revision version"},
						{Name: "text-file", Required: true, Description: "Local UTF-8 file containing the replacement text"},
					},
				}},
			{Name: "add-note", Description: "Save a note on an exact edition", RunCtx: addNote,
				Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{editionArg}, Flags: []cliapp.Flag{
					{Name: "page", Required: true, Description: "Logical page number"},
					{Name: "block", Description: "Block or panel ID from editions anchors"},
					{Name: "text-file", Required: true, Description: "Local UTF-8 file containing the note"},
				}}},
			{Name: "verify-packet", Description: "Verify a downloaded publisher ZIP locally", RunCtx: verifyPacket,
				NeedsAPIOverride: &withoutAPI,
				Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{
					editionArg,
					{Name: "archive", Required: true, Description: "Downloaded publisher ZIP"},
				}, Flags: []cliapp.Flag{{Name: "sha256", Description: "Expected ZIP SHA-256 from a trusted receipt"}}}},
			{
				Name: "download", Description: "Download an exact edition proof or publisher packet to a new file",
				Args: cliapp.ArgSchema{Positionals: []cliapp.Positional{
					editionArg,
					{Name: "format", Required: true, Description: "pdf, epub, publisher-epub, publisher-packet, or reader-sample"},
					{Name: "output", Required: true, Description: "New file path"},
				}},
				RunCtx: download,
			},
		},
	}
}

func creditSheet(ctx cliapp.RunContext) (json.RawMessage, error) {
	data, err := os.ReadFile(ctx.Flag("credits"))
	if err != nil {
		return nil, err
	}
	if len(data) > 64<<10 || !json.Valid(data) {
		return nil, fmt.Errorf("expected a JSON credit sheet up to 64 KiB")
	}
	return data, nil
}

func writeCredits(ctx cliapp.RunContext, id string, sheet json.RawMessage) (json.RawMessage, error) {
	if !editionID.MatchString(id) {
		return nil, fmt.Errorf("invalid edition ID")
	}
	return ctx.Core().RequestRoot(http.MethodPut, "/api/quality/credits/"+id, nil, sheet)
}

func credits(ctx cliapp.RunContext) error {
	sheet, err := creditSheet(ctx)
	if err != nil {
		return err
	}
	result, err := writeCredits(ctx, ctx.Positional("edition"), sheet)
	if err != nil {
		return err
	}
	return cliapp.PrintJSON(ctx.Stdout(), result)
}

func intakePDF(ctx cliapp.RunContext) error {
	var sheet json.RawMessage
	if ctx.Flag("credits") != "" {
		var err error
		sheet, err = creditSheet(ctx)
		if err != nil {
			return err
		}
	}
	path := ctx.Positional("pdf")
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open PDF: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 80<<20+1))
	if err != nil {
		return err
	}
	if len(data) > 80<<20 {
		return fmt.Errorf("PDF exceeds 80 MiB intake limit")
	}
	hash := sha256.Sum256(data)
	body := map[string]string{"pdf_sha256": fmt.Sprintf("%x", hash), "pdf_base64": base64.StdEncoding.EncodeToString(data)}
	result, err := ctx.Core().RequestRoot(http.MethodPost, "/api/editions/intake-pdf", nil, body)
	if err != nil {
		return err
	}
	var receipt map[string]any
	if err := json.Unmarshal(result, &receipt); err != nil {
		return fmt.Errorf("decode intake receipt: %w", err)
	}
	if sheet != nil {
		id, _ := receipt["edition_id"].(string)
		credits, err := writeCredits(ctx, id, sheet)
		if err != nil {
			return fmt.Errorf("PDF retained as %s. Retry with editions credits %s --credits FILE: %w", id, id, err)
		}
		receipt["credits"] = credits
	}
	encoded, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(ctx.Stdout(), string(encoded))
	return err
}

func list(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/editions", nil)
	if err != nil {
		return err
	}
	var rows []struct {
		ID       string  `json:"edition_id"`
		Title    string  `json:"title"`
		Label    string  `json:"label"`
		Version  *string `json:"version"`
		Selected bool    `json:"selected"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return fmt.Errorf("decode edition catalog: %w", err)
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	results := make([]string, 0, len(rows))
	for _, row := range rows {
		title := row.Title
		if title == "" {
			title = row.Label
		}
		if row.Version != nil {
			title += " " + *row.Version
		}
		if row.Selected {
			title += " (current)"
		}
		results = append(results, fmt.Sprintf("%s  %s", row.ID, title))
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d retained proof edition(s)", len(rows))},
		Results: results, ListShaped: true, ResultCount: len(rows),
	})
}

func editionRoute(ctx cliapp.OperationContext) (string, error) {
	id := ctx.Positional("edition")
	if !editionID.MatchString(id) {
		return "", fmt.Errorf("edition must be an exact 64-character hexadecimal ID")
	}
	return "/api/editions/" + id, nil
}

type note struct {
	ID      string  `json:"id"`
	Page    int     `json:"page"`
	BlockID *string `json:"block_id"`
	Text    string  `json:"text"`
}

func (n note) location() string {
	location := fmt.Sprintf("Page %d", n.Page)
	if n.BlockID != nil {
		location += " · " + *n.BlockID
	}
	return location
}

func anchors(ctx cliapp.RunContext) error {
	route, err := editionRoute(ctx)
	if err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot(route+"/anchors", nil)
	if err != nil {
		return err
	}
	var rows []struct {
		Page   int   `json:"page"`
		PDF    []int `json:"pdf_pages"`
		Blocks []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var results []string
	for _, row := range rows {
		heading := fmt.Sprintf("Page %d", row.Page)
		if len(row.PDF) > 0 {
			heading += fmt.Sprintf(" · PDF pages %v", row.PDF)
		}
		results = append(results, heading)
		for _, block := range row.Blocks {
			results = append(results, fmt.Sprintf("  %s · %s", block.ID, block.Label))
		}
	}
	return ctx.RenderList(cliapp.ListReport{Results: results})
}

func notes(ctx cliapp.RunContext) error {
	route, err := editionRoute(ctx)
	if err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot(route+"/notes", nil)
	if err != nil {
		return err
	}
	var rows []note
	if err := json.Unmarshal(data, &rows); err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	results := make([]string, 0, len(rows))
	for _, row := range rows {
		results = append(results, fmt.Sprintf("%s · %s\n%s", row.location(), row.ID, row.Text))
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d note(s)", len(rows))},
		Results: results, ListShaped: true, ResultCount: len(rows),
	})
}

func readText(path string, limit int) (string, error) {
	source, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer source.Close()
	maxBytes := limit * utf8.UTFMax
	raw, err := io.ReadAll(io.LimitReader(source, int64(maxBytes+1)))
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(string(raw))
	if len(raw) > maxBytes || !utf8.Valid(raw) || text == "" || utf8.RuneCountInString(text) > limit {
		return "", fmt.Errorf("text must contain 1–%d valid UTF-8 characters", limit)
	}
	return text, nil
}

func changes(ctx cliapp.RunContext) error {
	route, err := editionRoute(ctx)
	if err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot(route+"/revision-pages", nil)
	if err != nil {
		return err
	}
	var rows []struct {
		ID        string `json:"id"`
		Base      *int   `json:"base_page"`
		Candidate *int   `json:"candidate_page"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	describe := func(page *int) string {
		if page == nil {
			return "—"
		}
		return strconv.Itoa(*page)
	}
	results := make([]string, 0, len(rows))
	for _, row := range rows {
		results = append(results, fmt.Sprintf("%s · base %s · candidate %s", row.ID, describe(row.Base), describe(row.Candidate)))
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d changed page(s)", len(rows))},
		Results: results, ListShaped: true, ResultCount: len(rows),
	})
}

func promote(ctx cliapp.RunContext) error {
	route, err := editionRoute(ctx)
	if err != nil {
		return err
	}
	candidate, base := ctx.Positional("edition"), ctx.Flag("base")
	if !editionID.MatchString(base) || base == candidate {
		return fmt.Errorf("base must be a distinct exact edition ID")
	}
	data, err := ctx.Core().RequestRoot(http.MethodPost, route+"/promote", nil,
		map[string]string{"base_edition_id": base})
	if err != nil {
		return err
	}
	var receipt struct {
		Selected string `json:"selected_edition_id"`
	}
	if err := json.Unmarshal(data, &receipt); err != nil {
		return err
	}
	if receipt.Selected != candidate {
		return fmt.Errorf("promotion returned an unexpected edition receipt")
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{"Set the reviewed candidate as current"},
		Changes: []string{candidate},
	})
}

func build(ctx cliapp.RunContext) error {
	route, err := editionRoute(ctx)
	if err != nil {
		return err
	}
	note, version := ctx.Positional("note"), ctx.Flag("version")
	if !noteID.MatchString(note) {
		return fmt.Errorf("note must be an exact 32-character hexadecimal ID")
	}
	if !revisionVersion.MatchString(version) {
		return fmt.Errorf("expected a three-part revision version")
	}
	text, err := readText(ctx.Flag("text-file"), 4000)
	if err != nil {
		return err
	}
	data, err := ctx.Core().RequestRoot(http.MethodPost, route+"/notes/"+note+"/build", nil,
		map[string]string{"replacement": text, "version": version})
	if err != nil {
		return err
	}
	var receipt struct {
		ID      string `json:"edition_id"`
		Base    string `json:"base_edition_id"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &receipt); err != nil {
		return err
	}
	if !editionID.MatchString(receipt.ID) || receipt.Base != ctx.Positional("edition") || receipt.Version != version {
		return fmt.Errorf("proof build returned an unexpected edition receipt")
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Built revision %s for review", version)},
		Changes:     []string{"Candidate edition " + receipt.ID},
		NextCommand: []string{fmt.Sprintf("book-studio editions download %s pdf <output>", receipt.ID)},
	})
}

func addNote(ctx cliapp.RunContext) error {
	route, err := editionRoute(ctx)
	if err != nil {
		return err
	}
	page, err := strconv.Atoi(ctx.Flag("page"))
	if err != nil || page < 1 {
		return fmt.Errorf("page must be a positive integer")
	}
	text, err := readText(ctx.Flag("text-file"), 2000)
	if err != nil {
		return err
	}
	body := struct {
		Page    int    `json:"page"`
		BlockID string `json:"block_id,omitempty"`
		Text    string `json:"text"`
	}{page, ctx.Flag("block"), text}
	data, err := ctx.Core().RequestRoot(http.MethodPost, route+"/notes", nil, body)
	if err != nil {
		return err
	}
	var saved note
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result: []string{fmt.Sprintf("Saved note %s on %s", saved.ID, saved.location())},
	})
}

func download(ctx cliapp.RunContext) error {
	route, err := editionRoute(ctx)
	if err != nil {
		return err
	}
	id, format, output := ctx.Positional("edition"), ctx.Positional("format"), ctx.Positional("output")
	if format != "pdf" && format != "epub" && format != "publisher-epub" && format != "publisher-packet" && format != "reader-sample" {
		return fmt.Errorf("proof format must be pdf, epub, publisher-epub, publisher-packet, or reader-sample")
	}
	request, err := http.NewRequest(http.MethodGet, route+"/proof/"+format, nil)
	if err != nil {
		return err
	}
	client, _ := cliapp.NewConnectHTTPClient(ctx.Core())
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if format == "publisher-packet" && response.StatusCode == http.StatusConflict {
			return fmt.Errorf("publisher packet has an incomplete or mismatched cover or reader sample receipt")
		}
		if format == "reader-sample" && response.StatusCode == http.StatusConflict {
			return fmt.Errorf("reader sample has an incomplete or mismatched receipt")
		}
		return fmt.Errorf("proof download returned HTTP %d", response.StatusCode)
	}
	expectedType := "application/pdf"
	switch format {
	case "epub", "publisher-epub":
		expectedType = "application/epub+zip"
	case "publisher-packet":
		expectedType = "application/zip"
	}
	if response.Header.Get("Content-Type") != expectedType {
		return fmt.Errorf("proof download returned an unexpected media type")
	}

	file, err := os.CreateTemp(filepath.Dir(output), ".book-studio-proof-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	hash := sha256.New()
	count, err := io.Copy(io.MultiWriter(file, hash), response.Body)
	if err != nil {
		return err
	}
	if count == 0 || (response.ContentLength >= 0 && response.ContentLength != count) {
		return fmt.Errorf("proof download did not contain a complete file")
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Link(file.Name(), output); err != nil {
		return err
	}
	sha := fmt.Sprintf("%x", hash.Sum(nil))
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), map[string]any{
			"edition_id": id, "format": format, "output": output, "bytes": count, "sha256": sha,
		})
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Downloaded %s proof to %s", format, output)},
		Changes: []string{fmt.Sprintf("SHA-256 %s", sha)},
	})
}
