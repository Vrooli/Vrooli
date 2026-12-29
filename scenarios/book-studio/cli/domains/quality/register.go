// Package quality exposes the Book Studio production snapshots, review findings and propagation ledger.
package quality

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

var editionID = regexp.MustCompile(`^[0-9a-f]{64}$`)
var findingID = regexp.MustCompile(`^[0-9a-f]{32}$`)
var filterValue = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

func Register() cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name: "quality", Description: "Query production snapshots, structured review findings, propagation and trust evidence", NeedsAPI: true,
		Subcommands: []cliapp.Command{
			{Name: "resources", Description: "List style recipes, method choices and revisioned skill sources", RunCtx: func(ctx cliapp.RunContext) error { return libraryData(ctx, "resources") }},
			{Name: "requests", Description: "Read saved private requests and their exact agent prompts", RunCtx: func(ctx cliapp.RunContext) error { return libraryData(ctx, "requests") }},
			{Name: "commission", Description: "Preview a book request from JSON, or save it with --mode save", RunCtx: commission, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "file", Required: true, Description: "Book request JSON path"}},
				Flags:       []cliapp.Flag{{Name: "mode", Description: "preview (default) or save"}},
			}},
			{Name: "config", Description: "Show the data-driven quality vocabulary and guidance postures", RunCtx: config},
			{Name: "snapshots", Description: "List production snapshots", RunCtx: snapshots},
			{Name: "snapshot", Description: "Show one production snapshot", RunCtx: snapshot, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "edition", Required: true, Description: "Exact 64-character edition ID"}},
			}},
			{Name: "findings", Description: "List structured review findings", RunCtx: findings, Args: cliapp.ArgSchema{
				Flags: []cliapp.Flag{
					{Name: "edition", Description: "Exact edition ID filter"},
					{Name: "facet", Description: "Quality facet filter"},
					{Name: "status", Description: "Finding status filter"},
					{Name: "severity", Description: "Severity filter"},
					{Name: "kind", Description: "Finding kind filter"},
				},
			}},
			{Name: "show", Description: "Show one finding", RunCtx: show, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "finding", Required: true, Description: "Exact 32-character finding ID"}},
			}},
			{Name: "add", Description: "Send a feedback message (a finding) on an exact edition: text, verdict, ratings, marks or attachments", RunCtx: add, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{
					{Name: "edition", Required: true, Description: "Exact 64-character edition ID"},
					{Name: "statement", Description: "Message text; optional when a verdict, rating, mark or attachment carries the message"},
				},
				Flags: []cliapp.Flag{
					{Name: "facet", Description: "Facet id or comma-separated facet ids in order; derived from marks, ratings and text when omitted"},
					{Name: "kind", Description: "defect, preference, decision or idea (defaults follow the verdict)"},
					{Name: "severity", Description: "blocker, high, medium, low or note (defaults follow the verdict)"},
					{Name: "title", Description: "Short finding title (derived when omitted)"},
					{Name: "desired-outcome", Description: "What should be true after the fix"},
					{Name: "rating", Description: "Overall score 0-10 (same as --ratings overall=N)"},
					{Name: "ratings", Description: "Comma-separated aspect=score pairs, e.g. overall=6,cover=4"},
					{Name: "marks", Description: `JSON list of marks, e.g. '[{"type":"spread","spread":2,"region":{"x":0.1,"y":0.2,"width":0.3,"height":0.2}}]'`},
					{Name: "attachments", Description: "Comma-separated attachment ids uploaded with POST /api/quality/attachments?edition=<id>"},
					{Name: "decision", Description: "keep, revise, reject or discuss"},
					{Name: "root-cause", Description: "Root cause class from quality config"},
					{Name: "shared-entity", Description: "Shared entity key such as cover-style:<id> or template:<id>"},
					{Name: "root-cause-owner", Description: "Owner of the shared fix"},
					{Name: "tags", Description: "Comma-separated tags"},
				},
			}},
			{Name: "attach", Description: "Upload a file for a quality finding on an exact edition", RunCtx: attach, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "edition", Required: true, Description: "Exact 64-character edition ID"}},
				Flags:       []cliapp.Flag{{Name: "file", Required: true, Description: "File to attach to a finding"}},
			}},
			{Name: "update", Description: "Update a finding; --facet, --ratings, --marks and --attachments replace that whole field", RunCtx: update, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "finding", Required: true, Description: "Exact 32-character finding ID"}},
				Flags: []cliapp.Flag{
					{Name: "status", Description: "New finding status"},
					{Name: "statement", Description: "Replacement message text"},
					{Name: "decision", Description: "keep, revise, reject or discuss"},
					{Name: "rating", Description: "Overall score 0-10; keeps per-facet ratings"},
					{Name: "facet", Description: "Comma-separated facet ids replacing the finding's facets"},
					{Name: "ratings", Description: "Comma-separated aspect=score pairs replacing all ratings"},
					{Name: "marks", Description: "JSON list of marks replacing all marks"},
					{Name: "attachments", Description: "Comma-separated attachment ids replacing all attachments"},
					{Name: "resolution-note", Description: "What changed"},
					{Name: "fix-edition", Description: "Exact edition ID containing the fix"},
					{Name: "linked-editions", Description: "Comma-separated exact edition IDs confirmed affected by this finding"},
					{Name: "root-cause", Description: "Root cause class from quality config"},
					{Name: "shared-entity", Description: "Shared entity key such as cover-style:<id>"},
					{Name: "root-cause-owner", Description: "Owner of the shared fix"},
					{Name: "title", Description: "Short finding title"},
				},
			}},
			{Name: "propagate", Description: "Find other editions that share production features with a finding", RunCtx: propagate, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "finding", Required: true, Description: "Exact 32-character finding ID"}},
			}},
			{Name: "flags", Description: "List automatic investigation flags on related editions", RunCtx: flags, Args: cliapp.ArgSchema{
				Flags: []cliapp.Flag{
					{Name: "status", Description: "Flag status filter"},
					{Name: "edition", Description: "Exact edition ID filter"},
					{Name: "finding", Description: "Exact finding ID filter"},
				},
			}},
			{Name: "flag-update", Description: "Update an investigation flag status or note", RunCtx: flagUpdate, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "flag", Required: true, Description: "Exact 32-character flag ID"}},
				Flags: []cliapp.Flag{
					{Name: "status", Description: "New flag status"},
					{Name: "note", Description: "Investigation note"},
					{Name: "resolution-note", Description: "Resolution note"},
				},
			}},
			{Name: "prompt", Description: "Resolve an agent guidance prompt for a posture and book context", RunCtx: prompt, Args: cliapp.ArgSchema{
				Flags: []cliapp.Flag{
					{Name: "posture", Description: "strict, adaptive or open"},
					{Name: "template", Description: "Book template ID"},
					{Name: "book-type", Description: "Book type ID"},
					{Name: "edition", Description: "Exact edition ID whose context and open findings to include"},
					{Name: "skills", Description: "Comma-separated extra skill IDs"},
					{Name: "deviations", Description: "Semicolon-separated recorded departures"},
					{Name: "ambition", Description: "Optional ambition statement"},
				},
			}},
			{Name: "check", Description: "Check one exact edition for own and shared open findings and provenance warnings", RunCtx: checkStatus, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "edition", Required: true, Description: "Exact 64-character edition ID"}},
			}},
			{Name: "causes", Description: "Group open findings by shared root cause, owner and affected editions", RunCtx: causes},
			{Name: "compare", Description: "Compare two exact production snapshots", RunCtx: compare, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{
					{Name: "from", Required: true, Description: "Exact base edition ID"},
					{Name: "to", Required: true, Description: "Exact target edition ID"},
				},
			}},
			{Name: "verify", Description: "Show review evidence for a finding's recorded fix edition", RunCtx: verify, Args: cliapp.ArgSchema{
				Positionals: []cliapp.Positional{{Name: "finding", Required: true, Description: "Exact 32-character finding ID"}},
			}},
			{Name: "batch", Description: "Plan unmade library studies by open reviews and evidence gaps", RunCtx: batch, Args: cliapp.ArgSchema{
				Flags: []cliapp.Flag{{Name: "limit", Description: "Number of studies (default 3)"}, {Name: "book-type", Description: "Only this book type"}},
			}},
			{Name: "trust", Description: "Summarize evidence and open findings by template, style, route, model, skill and posture", RunCtx: trust},
			{Name: "import-verdicts", Description: "Import exact operator/critic deliverable verdicts as structured findings", RunCtx: importVerdicts},
			{Name: "sync", Description: "Rebuild production snapshots and import exact verdicts from retained editions", RunCtx: syncSnapshots},
		},
	}
}

func attach(ctx cliapp.RunContext) error {
	edition := ctx.Positional("edition")
	if !editionID.MatchString(edition) {
		return fmt.Errorf("edition must be an exact 64-character hexadecimal ID")
	}
	path := ctx.Flag("file")
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open attachment file: %w", err)
	}
	defer file.Close()

	response, err := cliapp.UploadRootFile(ctx.Core(), "/api/quality/attachments?edition="+url.QueryEscape(edition), nil, cliapp.UploadedFile{
		Name: filepath.Base(path), Reader: file,
	})
	if err != nil {
		return cliapp.WrapAPIError("upload quality attachment", err, nil)
	}
	var receipt struct {
		ID        string `json:"id"`
		Edition   string `json:"edition_id"`
		Name      string `json:"name"`
		MediaType string `json:"media_type"`
		Size      int64  `json:"size"`
		SHA256    string `json:"sha256"`
	}
	if err := json.Unmarshal(response, &receipt); err != nil {
		return fmt.Errorf("decode quality attachment receipt: %w", err)
	}
	if receipt.ID == "" || receipt.Edition != edition {
		return fmt.Errorf("server returned an incomplete or mismatched quality attachment receipt")
	}
	return cliapp.PrintJSON(ctx.Stdout(), receipt)
}

func checkEdition(id string) error {
	if !editionID.MatchString(id) {
		return fmt.Errorf("edition must be an exact 64-character hexadecimal ID")
	}
	return nil
}

func checkFinding(id string) error {
	if !findingID.MatchString(id) {
		return fmt.Errorf("finding must be an exact 32-character hexadecimal ID")
	}
	return nil
}

// addMessageFields copies the feedback-message flags (facets, ratings, marks,
// attachments) into a create payload or patch. The server validates them against
// config/quality.json; the CLI only parses their shape.
func addMessageFields(ctx cliapp.RunContext, payload map[string]any) error {
	if facets := splitList(ctx.Flag("facet")); len(facets) > 0 {
		payload["facets"] = facets
	}
	if value := strings.TrimSpace(ctx.Flag("ratings")); value != "" {
		ratings := map[string]int{}
		for _, pair := range splitList(value) {
			aspect, score, ok := strings.Cut(pair, "=")
			number, err := strconv.Atoi(strings.TrimSpace(score))
			if !ok || strings.TrimSpace(aspect) == "" || err != nil {
				return fmt.Errorf("ratings must be aspect=score pairs such as overall=6,cover=4")
			}
			ratings[strings.TrimSpace(aspect)] = number
		}
		payload["ratings"] = ratings
	}
	if value := strings.TrimSpace(ctx.Flag("rating")); value != "" {
		rating, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("rating must be an integer from 0 to 10")
		}
		payload["rating"] = rating
	}
	if value := strings.TrimSpace(ctx.Flag("marks")); value != "" {
		var marks []map[string]any
		if err := json.Unmarshal([]byte(value), &marks); err != nil {
			return fmt.Errorf("marks must be a JSON list of mark objects: %w", err)
		}
		payload["marks"] = marks
	}
	if ids := splitList(ctx.Flag("attachments")); len(ids) > 0 {
		for _, id := range ids {
			if !findingID.MatchString(id) {
				return fmt.Errorf("attachment ids must be 32-character hexadecimal")
			}
		}
		payload["attachments"] = ids
	}
	return nil
}

func splitList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	return items
}

// ratingsText renders ratings with overall first, e.g. "overall 6/10, cover 4/10".
func ratingsText(ratings map[string]int) string {
	keys := make([]string, 0, len(ratings))
	for key := range ratings {
		if key != "overall" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if _, ok := ratings["overall"]; ok {
		keys = append([]string{"overall"}, keys...)
	}
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s %d/10", key, ratings[key]))
	}
	return strings.Join(parts, ", ")
}

func printData(ctx cliapp.RunContext, data []byte, listResult func(json.RawMessage) (cliapp.ListReport, error)) error {
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	if listResult != nil {
		report, err := listResult(json.RawMessage(data))
		if err != nil {
			return err
		}
		return ctx.RenderList(report)
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(ctx.Stdout(), string(encoded))
	return err
}

func config(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/quality/config", nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, nil)
}

func snapshots(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/quality/snapshots", nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, func(raw json.RawMessage) (cliapp.ListReport, error) {
		var payload struct {
			Count     int `json:"count"`
			Snapshots []struct {
				EditionID string `json:"edition_id"`
				Title     string `json:"title"`
				Version   string `json:"version"`
				Template  string `json:"template_id"`
				Posture   string `json:"posture"`
				Audit     *bool  `json:"audit_passed"`
				Unknowns  int    `json:"unknown_count"`
			} `json:"snapshots"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return cliapp.ListReport{}, err
		}
		results := make([]string, 0, len(payload.Snapshots))
		for _, row := range payload.Snapshots {
			audit := "audit?"
			if row.Audit != nil {
				audit = "audit-failed"
				if *row.Audit {
					audit = "audit-passed"
				}
			}
			results = append(results, fmt.Sprintf("%s  %s %s  (%s · posture %s · %s · %d unknowns)",
				row.EditionID, row.Title, row.Version, row.Template, row.Posture, audit, row.Unknowns))
		}
		return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d snapshot(s)", payload.Count)},
			Results: results, ListShaped: true, ResultCount: len(results)}, nil
	})
}

func snapshot(ctx cliapp.RunContext) error {
	id := ctx.Positional("edition")
	if err := checkEdition(id); err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot("/api/quality/snapshots/"+id, nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, nil)
}

func findings(ctx cliapp.RunContext) error {
	query := url.Values{}
	for _, field := range []string{"edition", "facet", "status", "severity", "kind"} {
		value := strings.TrimSpace(ctx.Flag(field))
		if value == "" {
			continue
		}
		if field == "edition" {
			if err := checkEdition(value); err != nil {
				return err
			}
		} else if !filterValue.MatchString(value) {
			return fmt.Errorf("%s must match [a-z0-9-]", field)
		}
		query.Set(field, value)
	}
	data, err := ctx.Core().GetRoot("/api/quality/findings", query)
	if err != nil {
		return err
	}
	return printData(ctx, data, func(raw json.RawMessage) (cliapp.ListReport, error) {
		var payload struct {
			Count    int `json:"count"`
			Findings []struct {
				ID          string            `json:"id"`
				EditionID   string            `json:"edition_id"`
				Facets      []string          `json:"facets"`
				Severity    string            `json:"severity"`
				Status      string            `json:"status"`
				Title       string            `json:"title"`
				Ratings     map[string]int    `json:"ratings"`
				Decision    *string           `json:"decision"`
				Marks       []json.RawMessage `json:"marks"`
				Attachments []json.RawMessage `json:"attachments"`
			} `json:"findings"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return cliapp.ListReport{}, err
		}
		results := make([]string, 0, len(payload.Findings))
		for _, row := range payload.Findings {
			extra := ""
			if text := ratingsText(row.Ratings); text != "" {
				extra += " · " + text
			}
			if row.Decision != nil && *row.Decision != "" {
				extra += " · " + *row.Decision
			}
			if len(row.Marks) > 0 {
				extra += fmt.Sprintf(" · %d mark(s)", len(row.Marks))
			}
			if len(row.Attachments) > 0 {
				extra += fmt.Sprintf(" · %d attachment(s)", len(row.Attachments))
			}
			results = append(results, fmt.Sprintf("%s  [%s/%s/%s] %s — %s%s",
				row.ID, strings.Join(row.Facets, "+"), row.Severity, row.Status, row.Title, row.EditionID[:12], extra))
		}
		return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d finding(s)", payload.Count)},
			Results: results, ListShaped: true, ResultCount: len(results)}, nil
	})
}

func show(ctx cliapp.RunContext) error {
	id := ctx.Positional("finding")
	if err := checkFinding(id); err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot("/api/quality/findings/"+id, nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, nil)
}

func add(ctx cliapp.RunContext) error {
	edition := ctx.Positional("edition")
	if err := checkEdition(edition); err != nil {
		return err
	}
	payload := map[string]any{"edition_id": edition}
	if statement := strings.TrimSpace(ctx.Positional("statement")); statement != "" {
		payload["statement"] = statement
	}
	for flag, key := range map[string]string{
		"kind": "kind", "severity": "severity", "title": "title", "decision": "decision",
	} {
		if value := strings.TrimSpace(ctx.Flag(flag)); value != "" {
			payload[key] = value
		}
	}
	if value := strings.TrimSpace(ctx.Flag("desired-outcome")); value != "" {
		payload["desired_outcome"] = value
	}
	if err := addMessageFields(ctx, payload); err != nil {
		return err
	}
	if value := strings.TrimSpace(ctx.Flag("tags")); value != "" {
		var tags []string
		for _, item := range strings.Split(value, ",") {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				tags = append(tags, trimmed)
			}
		}
		payload["tags"] = tags
	}
	rootCause := map[string]any{}
	if value := strings.TrimSpace(ctx.Flag("root-cause")); value != "" {
		rootCause["class"] = value
	}
	if value := strings.TrimSpace(ctx.Flag("shared-entity")); value != "" {
		rootCause["shared_entity"] = value
	}
	if value := strings.TrimSpace(ctx.Flag("root-cause-owner")); value != "" {
		rootCause["owner"] = value
	}
	if len(rootCause) > 0 {
		payload["root_cause"] = rootCause
	}
	data, err := ctx.Core().RequestRoot(http.MethodPost, "/api/quality/findings", nil, payload)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var finding struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &finding); err != nil {
		return err
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{"Created quality finding"},
		Changes: []string{finding.ID},
	})
}

func update(ctx cliapp.RunContext) error {
	id := ctx.Positional("finding")
	if err := checkFinding(id); err != nil {
		return err
	}
	patch := map[string]any{}
	for flag, key := range map[string]string{
		"status": "status", "decision": "decision", "resolution-note": "resolution_note",
		"fix-edition": "fix_edition_id", "title": "title", "statement": "statement",
	} {
		if value := strings.TrimSpace(ctx.Flag(flag)); value != "" {
			if key == "fix_edition_id" {
				if err := checkEdition(value); err != nil {
					return err
				}
			}
			patch[key] = value
		}
	}
	if err := addMessageFields(ctx, patch); err != nil {
		return err
	}
	if value := strings.TrimSpace(ctx.Flag("linked-editions")); value != "" {
		var links []string
		for _, item := range strings.Split(value, ",") {
			id := strings.TrimSpace(item)
			if id == "" {
				continue
			}
			if err := checkEdition(id); err != nil {
				return err
			}
			links = append(links, id)
		}
		patch["linked_editions"] = links
	}
	rootCause := map[string]any{}
	if value := strings.TrimSpace(ctx.Flag("root-cause")); value != "" {
		rootCause["class"] = value
	}
	if value := strings.TrimSpace(ctx.Flag("shared-entity")); value != "" {
		rootCause["shared_entity"] = value
	}
	if value := strings.TrimSpace(ctx.Flag("root-cause-owner")); value != "" {
		rootCause["owner"] = value
	}
	if len(rootCause) > 0 {
		patch["root_cause"] = rootCause
	}
	if len(patch) == 0 {
		return fmt.Errorf("provide at least one update flag")
	}
	data, err := ctx.Core().RequestRoot(http.MethodPatch, "/api/quality/findings/"+id, nil, patch)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{"Updated quality finding"},
		Changes: []string{id},
	})
}

func propagate(ctx cliapp.RunContext) error {
	id := ctx.Positional("finding")
	if err := checkFinding(id); err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot("/api/quality/findings/"+id+"/propagation", nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, func(raw json.RawMessage) (cliapp.ListReport, error) {
		var payload struct {
			Count      int `json:"count"`
			Candidates []struct {
				EditionID string  `json:"edition_id"`
				Title     string  `json:"title"`
				Version   string  `json:"version"`
				Score     float64 `json:"score"`
				Why       string  `json:"why"`
				Open      int     `json:"open_findings"`
			} `json:"candidates"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return cliapp.ListReport{}, err
		}
		results := make([]string, 0, len(payload.Candidates))
		for _, row := range payload.Candidates {
			results = append(results, fmt.Sprintf("%s  %s %s  score %.2f  open %d\n  %s",
				row.EditionID, row.Title, row.Version, row.Score, row.Open, row.Why))
		}
		return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d candidate(s) for %s", payload.Count, id)},
			Results: results, ListShaped: true, ResultCount: len(results)}, nil
	})
}

func flags(ctx cliapp.RunContext) error {
	query := url.Values{}
	for _, field := range []string{"status", "edition", "finding"} {
		value := strings.TrimSpace(ctx.Flag(field))
		if value == "" {
			continue
		}
		if field == "status" {
			if !filterValue.MatchString(value) {
				return fmt.Errorf("status must match [a-z0-9-]")
			}
		} else if field == "edition" {
			if err := checkEdition(value); err != nil {
				return err
			}
		} else if err := checkFinding(value); err != nil {
			return err
		}
		query.Set(field, value)
	}
	data, err := ctx.Core().GetRoot("/api/quality/flags", query)
	if err != nil {
		return err
	}
	return printData(ctx, data, func(raw json.RawMessage) (cliapp.ListReport, error) {
		var payload struct {
			Count int `json:"count"`
			Flags []struct {
				ID        string   `json:"id"`
				FindingID string   `json:"finding_id"`
				EditionID string   `json:"edition_id"`
				Title     string   `json:"edition_title"`
				Version   string   `json:"edition_version"`
				Facets    []string `json:"finding_facets"`
				Severity  string   `json:"finding_severity"`
				Status    string   `json:"status"`
				Score     *float64 `json:"score"`
				Why       string   `json:"why"`
			} `json:"flags"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return cliapp.ListReport{}, err
		}
		results := make([]string, 0, len(payload.Flags))
		for _, row := range payload.Flags {
			results = append(results, fmt.Sprintf("%s  [%s] %s %s — %s %s\n  %s\n  finding %s",
				row.ID, row.Status, row.Title, row.Version, strings.Join(row.Facets, "+"), row.Severity, row.Why, row.FindingID))
		}
		return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d investigation flag(s)", payload.Count)},
			Results: results, ListShaped: true, ResultCount: len(results)}, nil
	})
}

func flagUpdate(ctx cliapp.RunContext) error {
	id := ctx.Positional("flag")
	if err := checkFinding(id); err != nil {
		return err
	}
	patch := map[string]any{}
	for _, field := range []string{"status", "note", "resolution-note"} {
		value := strings.TrimSpace(ctx.Flag(field))
		if value == "" {
			continue
		}
		if field == "status" && !filterValue.MatchString(value) {
			return fmt.Errorf("status must match [a-z0-9-]")
		}
		key := strings.ReplaceAll(field, "-", "_")
		patch[key] = value
	}
	if len(patch) == 0 {
		return fmt.Errorf("provide at least one flag update: --status, --note or --resolution-note")
	}
	data, err := ctx.Core().RequestRoot(http.MethodPatch, "/api/quality/flags/"+id, nil, patch)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{"Updated investigation flag"},
		Changes: []string{id},
	})
}

func prompt(ctx cliapp.RunContext) error {
	query := url.Values{}
	for _, field := range []string{"posture", "template", "book-type", "ambition"} {
		value := strings.TrimSpace(ctx.Flag(field))
		if value == "" {
			continue
		}
		queryKey := field
		if field == "book-type" {
			queryKey = "book_type"
		}
		query.Set(queryKey, value)
	}
	if edition := strings.TrimSpace(ctx.Flag("edition")); edition != "" {
		if err := checkEdition(edition); err != nil {
			return err
		}
		query.Set("edition", edition)
	}
	if skills := strings.TrimSpace(ctx.Flag("skills")); skills != "" {
		query.Set("skills", skills)
	}
	if deviations := strings.TrimSpace(ctx.Flag("deviations")); deviations != "" {
		query.Set("deviations", deviations)
	}
	data, err := ctx.Core().GetRoot("/api/quality/prompt", query)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var result struct {
		Posture string `json:"posture"`
		Prompt  string `json:"prompt"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return err
	}
	_, err = fmt.Fprint(ctx.Stdout(), result.Prompt)
	return err
}

func checkStatus(ctx cliapp.RunContext) error {
	id := ctx.Positional("edition")
	if err := checkEdition(id); err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot("/api/quality/check/"+id, nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, nil)
}

func causes(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/quality/causes", nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, func(raw json.RawMessage) (cliapp.ListReport, error) {
		var payload struct {
			Count     int `json:"count"`
			OpenCount int `json:"open_findings"`
			Blockers  int `json:"blockers"`
			Causes    []struct {
				Key          string `json:"key"`
				Label        string `json:"label"`
				Owner        any    `json:"owner"`
				OpenFindings int    `json:"open_findings"`
				Blockers     int    `json:"blockers"`
				High         int    `json:"high_severities"`
				Affected     int    `json:"affected_edition_count"`
			} `json:"causes"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return cliapp.ListReport{}, err
		}
		results := make([]string, 0, len(payload.Causes))
		for _, row := range payload.Causes {
			results = append(results, fmt.Sprintf("%s  %s  open %d · blockers %d · high %d · affected editions %d  (%v)",
				row.Key, row.Label, row.OpenFindings, row.Blockers, row.High, row.Affected, row.Owner))
		}
		return cliapp.ListReport{
			Summary: []string{fmt.Sprintf("%d cause(s) from %d open finding(s), %d blocker(s)", payload.Count, payload.OpenCount, payload.Blockers)},
			Results: results, ListShaped: true, ResultCount: len(results),
		}, nil
	})
}

func compare(ctx cliapp.RunContext) error {
	from, to := ctx.Positional("from"), ctx.Positional("to")
	if err := checkEdition(from); err != nil {
		return err
	}
	if err := checkEdition(to); err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot("/api/quality/compare/"+from+"/"+to, nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, nil)
}

func verify(ctx cliapp.RunContext) error {
	id := ctx.Positional("finding")
	if err := checkFinding(id); err != nil {
		return err
	}
	data, err := ctx.Core().GetRoot("/api/quality/verify/"+id, nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, nil)
}

func trust(ctx cliapp.RunContext) error {
	data, err := ctx.Core().GetRoot("/api/quality/trust", nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, nil)
}

func importVerdicts(ctx cliapp.RunContext) error {
	data, err := ctx.Core().RequestRoot(http.MethodPost, "/api/quality/import-verdicts", nil, nil)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var result struct {
		CreatedCount  int `json:"created_count"`
		ExistingCount int `json:"existing_count"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return err
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Imported %d review verdict(s) into the quality ledger", result.CreatedCount)},
		Changes: []string{fmt.Sprintf("%d already imported", result.ExistingCount)},
	})
}

func syncSnapshots(ctx cliapp.RunContext) error {
	data, err := ctx.Core().RequestRoot(http.MethodPost, "/api/quality/sync", nil, nil)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), json.RawMessage(data))
	}
	var result struct {
		Count    int `json:"count"`
		Updated  int `json:"updated"`
		Verdicts struct {
			CreatedCount int `json:"created_count"`
		} `json:"verdicts"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return err
	}
	return ctx.RenderMutation(cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Synced %d production snapshot(s)", result.Count)},
		Changes: []string{fmt.Sprintf("%d updated", result.Updated), fmt.Sprintf("%d verdict finding(s) imported", result.Verdicts.CreatedCount)},
	})
}

func batch(ctx cliapp.RunContext) error {
	limit := 3
	if value := ctx.Flag("limit"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			return fmt.Errorf("limit must be a positive integer")
		}
		limit = n
	}
	data, err := ctx.Core().GetRoot("/api/quality/trust", nil)
	if err != nil {
		return err
	}
	type study struct {
		Key    string          `json:"key"`
		Title  string          `json:"title"`
		Type   string          `json:"book_type"`
		Task   string          `json:"task"`
		Style  string          `json:"cover_style"`
		Gaps   json.RawMessage `json:"gaps"`
		Prompt string          `json:"prompt"`
	}
	var result struct {
		Plan []study `json:"library_plan"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return err
	}
	selected := make([]study, 0)
	for _, job := range result.Plan {
		if filter := ctx.Flag("book-type"); filter != "" && job.Type != filter {
			continue
		}
		selected = append(selected, job)
		if len(selected) == limit {
			break
		}
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), selected)
	}
	for _, job := range selected {
		fmt.Fprintf(ctx.Stdout(), "%s · %s\n%s\n", job.Title, job.Type, job.Prompt)
	}
	if len(selected) == 0 {
		fmt.Fprintln(ctx.Stdout(), "No unmade library studies match the selected scope.")
	}
	return nil
}

func libraryData(ctx cliapp.RunContext, name string) error {
	data, err := ctx.Core().GetRoot("/api/quality/"+name, nil)
	if err != nil {
		return err
	}
	return printData(ctx, data, nil)
}

func commission(ctx cliapp.RunContext) error {
	payload, err := os.ReadFile(ctx.Positional("file"))
	if err != nil {
		return err
	}
	var input map[string]any
	if json.Unmarshal(payload, &input) != nil || input == nil {
		return fmt.Errorf("expected a JSON request object")
	}
	query := url.Values{}
	switch ctx.Flag("mode") {
	case "", "preview":
	case "save":
		query.Set("save", "true")
	default:
		return fmt.Errorf("expected preview or save")
	}
	data, err := ctx.Core().RequestRoot(http.MethodPost, "/api/quality/requests", query, input)
	if err != nil {
		return err
	}
	if ctx.JSON() {
		return printData(ctx, data, nil)
	}
	var receipt struct {
		Prompt string `json:"prompt"`
	}
	if err = json.Unmarshal(data, &receipt); err != nil {
		return err
	}
	_, err = fmt.Fprint(ctx.Stdout(), receipt.Prompt)
	return err
}
