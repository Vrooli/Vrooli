package prose

import (
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
	"google.golang.org/protobuf/encoding/protojson"
)

func usd(micros int64) string { return fmt.Sprintf("$%.4f", float64(micros)/1_000_000) }

// shortStamp renders a creation time, or a dash when there is not one. Go's
// zero time serialises as a valid RFC3339 string rather than as an absent
// field, so a document written before creation times were recorded parses
// cleanly and would otherwise be displayed as a date in the year zero.
func shortStamp(rfc3339 string) string {
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(rfc3339))
	if err != nil || parsed.IsZero() || parsed.Year() < 2000 {
		return "-"
	}
	return parsed.Local().Format("2006-01-02 15:04")
}

func truncate(text string, width int) string {
	runes := []rune(strings.TrimSpace(strings.ReplaceAll(text, "\n", " ")))
	if len(runes) <= width {
		return string(runes)
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

// documentListReport renders a table a reader can scan, not a protojson dump.
// The identifier is shown in full because it is the argument to document-show,
// and an identifier the reader has to reassemble from a truncated column is not
// usable.
func documentListReport(_ cliapp.OperationContext, message *v1.ListDocumentsResponse) cliapp.ListReport {
	documents := message.GetDocuments()
	if len(documents) == 0 {
		return cliapp.ListReport{
			Summary:        []string{"No documents yet."},
			RetrievalHints: []string{"Generate one with 'prose-studio prose document-create'."},
		}
	}
	rows := []string{fmt.Sprintf("%-36s  %-10s  %6s  %8s  %8s  %9s  %-16s  %s", "ID", "STATUS", "WORDS", "SECTIONS", "COHERENT", "COST", "CREATED", "TITLE")}
	for _, doc := range documents {
		coherent := "no"
		if doc.GetCoherent() {
			coherent = "yes"
		}
		rows = append(rows, fmt.Sprintf("%-36s  %-10s  %6d  %8d  %8s  %9s  %-16s  %s",
			doc.GetId(), doc.GetStatus(), doc.GetWordCount(), doc.GetSectionCount(),
			coherent, usd(doc.GetTotalCostMicros()), shortStamp(doc.GetCreatedAt()), truncate(doc.GetTitle(), 60)))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d document(s), newest first", len(documents))},
		ResultsHeading: "Documents",
		Results:        rows,
		RetrievalHints: []string{"Read one with 'prose-studio prose document-show --id <ID>'."},
	}
}

// documentShowReport renders a document the way a person reads one: what it is,
// how it was planned, how it measured, and then the prose. --text-only prints
// the prose alone so the output can be piped into a file or an editor.
func documentShowReport(ctx cliapp.OperationContext, message *v1.GetDocumentResponse) cliapp.ListReport {
	doc := message.GetDocument()
	if doc == nil {
		return cliapp.ListReport{Summary: []string{"No document returned."}}
	}
	body := strings.TrimSpace(doc.GetAssembledText())
	if body == "" {
		body = "(no assembled text; the document is " + doc.GetStatus() + ")"
	}
	if ctx.BoolFlag("text-only") {
		// Still name the document. The renderer always emits its section
		// headings, so an empty summary reads as "(no summary available)" rather
		// than as bare prose, which is worse than one identifying line.
		return cliapp.ListReport{Summary: []string{truncate(doc.GetTitle(), 100)}, Results: []string{body}}
	}

	provenance := doc.GetDocumentProvenance()
	summary := []string{
		truncate(doc.GetTitle(), 100),
		fmt.Sprintf("status %s · profile %s · created %s", doc.GetStatus(), doc.GetProfileKey(), shortStamp(doc.GetCreatedAt())),
	}
	if provenance != nil {
		summary = append(summary, fmt.Sprintf("%d words across %d sections · %s · %s",
			provenance.GetWordCount(), provenance.GetSectionCount(), usd(provenance.GetTotalCostMicros()),
			strings.Join(append(provenance.GetProviders(), provenance.GetModels()...), " "))) //nolint:gocritic // provider and model read as one provenance line
	}

	results := documentDetails(doc)
	if doc.GetBookBrief() != nil {
		results = append(results, "Manuscript source", "")
	} else {
		results = append(results, "Article", "")
	}
	results = append(results, body)
	return cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: "Document",
		Results:        results,
		RetrievalHints: []string{"Print the prose alone with --text-only."},
	}
}

// documentAssetsReport shows a document's identity and its figures, without
// dumping image bytes into the terminal. It is what the asset add/remove
// commands print so the operator sees the figure set after a change.
func documentAssetsReport(label string) func(cliapp.OperationContext, *v1.Document) cliapp.ListReport {
	return func(_ cliapp.OperationContext, doc *v1.Document) cliapp.ListReport {
		if doc == nil {
			return cliapp.ListReport{Summary: []string{"No document returned."}}
		}
		summary := []string{
			truncate(doc.GetTitle(), 100),
			fmt.Sprintf("%s · %d figure(s)", doc.GetId(), len(doc.GetAssets())),
		}
		var rows []string
		for _, asset := range doc.GetAssets() {
			kind := asset.GetKind()
			detail := ""
			switch kind {
			case "chart":
				if chart := asset.GetChart(); chart != nil {
					points := 0
					for _, series := range chart.GetSeries() {
						points += len(series.GetPoints())
					}
					detail = fmt.Sprintf("%d series, %d point(s)", len(chart.GetSeries()), points)
				}
			case "image":
				detail = fmt.Sprintf("%s, %d bytes", asset.GetMediaType(), len(asset.GetContent()))
			}
			rows = append(rows, fmt.Sprintf("%-20s  %-8s  %-32s  %s", asset.GetId(), kind, truncate(asset.GetCaption(), 32), detail))
		}
		return cliapp.ListReport{Summary: summary, ResultsHeading: label, Results: rows}
	}
}

func addDocumentAssetReport(ctx cliapp.OperationContext, message *v1.AddDocumentAssetResponse) cliapp.ListReport {
	return documentAssetsReport("Figures")(ctx, message.GetDocument())
}

func removeDocumentAssetReport(ctx cliapp.OperationContext, message *v1.RemoveDocumentAssetResponse) cliapp.ListReport {
	return documentAssetsReport("Figures")(ctx, message.GetDocument())
}

// renderDeliverableReport names the durable files a render produced, so the
// operator can open the exact bytes rather than guess a location.
func renderDeliverableReport(_ cliapp.OperationContext, message *v1.RenderDeliverableResponse) cliapp.ListReport {
	d := message.GetDeliverable()
	if d == nil {
		return cliapp.ListReport{Summary: []string{"No deliverable returned."}}
	}
	rows := []string{
		"html:     " + d.GetHtml(),
		"markdown: " + d.GetMarkdown(),
	}
	if d.GetPdf() != "" {
		rows = append(rows, "pdf:      "+d.GetPdf())
	}
	for _, asset := range d.GetAssets() {
		rows = append(rows, "asset:    "+asset)
	}
	return cliapp.ListReport{
		Summary:        []string{truncate(d.GetTitle(), 100), fmt.Sprintf("%d words · rendered %s", d.GetWords(), shortStamp(d.GetCreatedAt()))},
		ResultsHeading: "Deliverable",
		Results:        rows,
	}
}

func bookBriefReportLines(brief *v1.BookBrief) []string {
	if brief == nil {
		return nil
	}
	lines := []string{"Book brief", "  title: " + brief.GetTitle(), "  creative direction: " + brief.GetCreativeDirection(), "  audience: " + brief.GetAudience(), "  reader promise: " + brief.GetReaderPromise(), "  structure: " + brief.GetStructure()}
	if brief.GetCpuOnly() {
		lines = append(lines, "  generation requires a verified CPU-only worker")
	}
	for i, intent := range brief.GetFrontMatterIntent() {
		lines = append(lines, fmt.Sprintf("  front matter intent %d: %s", i+1, intent))
	}
	for i, intent := range brief.GetChapterIntent() {
		lines = append(lines, fmt.Sprintf("  chapter intent %d: %s", i+1, intent))
	}
	for i, intent := range brief.GetBackMatterIntent() {
		lines = append(lines, fmt.Sprintf("  back matter intent %d: %s", i+1, intent))
	}
	if brief.GetAdditionalDirection() != "" {
		lines = append(lines, "  additional direction: "+brief.GetAdditionalDirection())
	}
	if metadata := brief.GetProductionMetadata(); metadata != nil {
		raw, err := (protojson.MarshalOptions{UseProtoNames: true, Indent: "    "}).Marshal(metadata)
		if err == nil {
			lines = append(lines, "  production metadata:")
			for _, line := range strings.Split(string(raw), "\n") {
				lines = append(lines, "    "+line)
			}
		} else {
			lines = append(lines, "  production metadata could not be displayed: "+err.Error())
		}
	}
	return append(lines, "")
}

// coherenceLines states each measure against its threshold, and says plainly
// when a measure was not taken. An unmeasured axis reported as a pass is the
// failure this surface exists to prevent.
func coherenceLines(coherence map[string]any) []string {
	thresholds, _ := coherence["thresholds"].(map[string]any)
	number := func(container map[string]any, key string) (float64, bool) {
		if container == nil {
			return 0, false
		}
		value, ok := container[key].(float64)
		return value, ok
	}
	line := func(label, valueKey, thresholdKey string) string {
		value, ok := number(coherence, valueKey)
		if !ok {
			return fmt.Sprintf("%-28s not measured", label)
		}
		limit, hasLimit := number(thresholds, thresholdKey)
		if !hasLimit {
			return fmt.Sprintf("%-28s %.4f", label, value)
		}
		verdict := "PASS"
		if value > limit {
			verdict = "FAIL"
		}
		return fmt.Sprintf("%-28s %.4f  (max %.2f)  %s", label, value, limit, verdict)
	}
	lines := []string{
		line("lexical repetition", "cross_section_repetition", "max_cross_section_repetition"),
		line("semantic repetition", "semantic_section_repetition", "max_semantic_section_repetition"),
		line("style drift", "style_drift", "max_style_drift"),
	}
	if reason, ok := coherence["semantic_unavailable"].(string); ok && reason != "" {
		lines = append(lines, "semantic measurement unavailable: "+truncate(reason, 90))
	}
	if verdict, ok := coherence["verdict"].(map[string]any); ok {
		if coherent, ok := verdict["coherent"].(bool); ok {
			state := "FAIL"
			if coherent {
				state = "PASS"
			}
			lines = append(lines, fmt.Sprintf("%-28s %s", "overall", state))
		}
	}
	return lines
}

func documentDetails(doc *v1.Document) []string {
	var results []string
	if brief := doc.GetBookBrief(); brief != nil {
		results = append(results, bookBriefReportLines(brief)...)
	}
	if outline := doc.GetOutline(); len(outline) > 0 {
		results = append(results, "Outline")
		for i, section := range outline {
			kind := section.GetKind()
			if kind == "" {
				kind = "chapter"
			}
			results = append(results, fmt.Sprintf("  %d. [%s] %s  [%dw]", i+1, kind, section.GetIntent(), section.GetTargetWords()))
		}
		results = append(results, "")
	}
	if coherence := doc.GetCoherence(); coherence != nil {
		results = append(results, "Coherence")
		for _, line := range coherenceLines(coherence.AsMap()) {
			results = append(results, "  "+line)
		}
		results = append(results, "")
	}
	if assets := doc.GetAssets(); len(assets) > 0 {
		results = append(results, "Figures")
		for _, asset := range assets {
			results = append(results, fmt.Sprintf("  %s  [%s] %s", asset.GetId(), asset.GetKind(), truncate(asset.GetCaption(), 70)))
		}
		results = append(results, "")
	}
	return results
}
