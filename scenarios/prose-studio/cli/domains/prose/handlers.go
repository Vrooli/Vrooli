package prose

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose/prose_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type handlers struct {
	client connectv1.ProseStudioServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: connectv1.NewProseStudioServiceClient(httpClient, baseURL)}
}

func requestFromFlag[T proto.Message](ctx cliapp.OperationContext, message T) (T, error) {
	payload := ctx.Flag("request-json")
	if payload == "" {
		payload = `{}`
	}
	return decodeRequestPayload(payload, message)
}

func decodeRequestPayload[T proto.Message](payload string, message T) (T, error) {
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal([]byte(payload), message); err != nil {
		return message, fmt.Errorf("decode --json: %w", err)
	}
	return message, nil
}

func (h *handlers) registryCall(ctx cliapp.OperationContext) (*v1.RegistryResponse, error) {
	request, err := requestFromFlag(ctx, &v1.RegistryRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.Registry(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose Registry", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) createStyleCall(ctx cliapp.OperationContext) (*v1.CreateStyleResponse, error) {
	request, err := requestFromFlag(ctx, &v1.CreateStyleRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.CreateStyle(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose CreateStyle", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) resolveProfileCall(ctx cliapp.OperationContext) (*v1.ResolveProfileResponse, error) {
	request, err := requestFromFlag(ctx, &v1.ResolveProfileRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.ResolveProfile(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose ResolveProfile", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) generateCall(ctx cliapp.OperationContext) (*v1.GenerateResponse, error) {
	request, err := requestFromFlag(ctx, &v1.GenerateRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.Generate(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose Generate", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) rerollCall(ctx cliapp.OperationContext) (*v1.RerollResponse, error) {
	request, err := requestFromFlag(ctx, &v1.RerollRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.Reroll(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose Reroll", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) sessionActionCall(ctx cliapp.OperationContext) (*v1.SessionActionResponse, error) {
	request, err := requestFromFlag(ctx, &v1.SessionActionRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.SessionAction(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose SessionAction", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) reindexCall(ctx cliapp.OperationContext) (*v1.ReindexDeclarationsResponse, error) {
	request, err := requestFromFlag(ctx, &v1.ReindexDeclarationsRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.ReindexDeclarations(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose ReindexDeclarations", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) validateCall(ctx cliapp.OperationContext) (*v1.ValidateDeclarationsResponse, error) {
	request, err := requestFromFlag(ctx, &v1.ValidateDeclarationsRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.ValidateDeclarations(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose ValidateDeclarations", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) createDocumentCall(ctx cliapp.OperationContext) (*v1.CreateDocumentResponse, error) {
	request, err := requestFromFlag(ctx, &v1.CreateDocumentRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.CreateDocument(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose CreateDocument", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) generateApplicationDocumentCall(ctx cliapp.OperationContext) (*v1.GenerateApplicationDocumentResponse, error) {
	request, err := requestFromFlag(ctx, &v1.GenerateApplicationDocumentRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.GenerateApplicationDocument(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose GenerateApplicationDocument", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) assembleDocumentCall(ctx cliapp.OperationContext) (*v1.AssembleDocumentResponse, error) {
	request, err := requestFromFlag(ctx, &v1.AssembleDocumentRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.AssembleDocument(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose AssembleDocument", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) resumeDocumentCall(ctx cliapp.OperationContext) (*v1.ResumeDocumentResponse, error) {
	request, err := requestFromFlag(ctx, &v1.ResumeDocumentRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.ResumeDocument(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose ResumeDocument", err, nil)
	}
	return responseMessage(response)
}
func (h *handlers) conformanceCall(ctx cliapp.OperationContext) (*v1.ConformanceResponse, error) {
	request, err := requestFromFlag(ctx, &v1.ConformanceRequest{})
	if err != nil {
		return nil, err
	}
	response, err := h.client.Conformance(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose Conformance", err, nil)
	}
	return responseMessage(response)
}

// addDocumentAssetCall attaches a figure to a document. The figure is given as
// JSON, inline or from a file, so a chart spec or a generated image can be piped
// in without hand-editing the document record.
func (h *handlers) addDocumentAssetCall(ctx cliapp.OperationContext) (*v1.AddDocumentAssetResponse, error) {
	id := strings.TrimSpace(ctx.Flag("id"))
	if id == "" {
		return nil, fmt.Errorf("--id is required; run 'prose-studio prose document-list' to find one")
	}
	payload := strings.TrimSpace(ctx.Flag("asset-json"))
	if file := strings.TrimSpace(ctx.Flag("asset-file")); file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read --asset-file: %w", err)
		}
		payload = string(data)
	}
	if payload == "" {
		return nil, fmt.Errorf("--asset-json or --asset-file is required")
	}
	asset := &v1.DocumentAsset{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal([]byte(payload), asset); err != nil {
		return nil, fmt.Errorf("decode figure JSON: %w", err)
	}
	response, err := h.client.AddDocumentAsset(context.Background(), connect.NewRequest(&v1.AddDocumentAssetRequest{DocumentId: id, Asset: asset}))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose AddDocumentAsset", err, nil)
	}
	return responseMessage(response)
}

func (h *handlers) removeDocumentAssetCall(ctx cliapp.OperationContext) (*v1.RemoveDocumentAssetResponse, error) {
	id := strings.TrimSpace(ctx.Flag("id"))
	assetID := strings.TrimSpace(ctx.Flag("asset-id"))
	if id == "" || assetID == "" {
		return nil, fmt.Errorf("--id and --asset-id are required; run 'prose-studio prose document-show --id <ID>' to list figures")
	}
	response, err := h.client.RemoveDocumentAsset(context.Background(), connect.NewRequest(&v1.RemoveDocumentAssetRequest{DocumentId: id, AssetId: assetID}))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose RemoveDocumentAsset", err, nil)
	}
	return responseMessage(response)
}

func (h *handlers) renderDeliverableCall(ctx cliapp.OperationContext) (*v1.RenderDeliverableResponse, error) {
	id := strings.TrimSpace(ctx.Flag("id"))
	if id == "" {
		return nil, fmt.Errorf("--id is required; run 'prose-studio prose document-list' to find one")
	}
	response, err := h.client.RenderDeliverable(context.Background(), connect.NewRequest(&v1.RenderDeliverableRequest{
		Id:            id,
		Pdf:           ctx.BoolFlag("pdf"),
		TitleOverride: strings.TrimSpace(ctx.Flag("title")),
		Byline:        strings.TrimSpace(ctx.Flag("byline")),
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose RenderDeliverable", err, nil)
	}
	return responseMessage(response)
}

func responseMessage[T any](response *connect.Response[T]) (*T, error) {
	var zero *T
	if response == nil || response.Msg == nil {
		return zero, fmt.Errorf("server returned no prose response")
	}
	return response.Msg, nil
}

func protoReport[T proto.Message](label string) func(cliapp.OperationContext, T) cliapp.ListReport {
	return func(_ cliapp.OperationContext, message T) cliapp.ListReport {
		raw, _ := (protojson.MarshalOptions{UseProtoNames: true, Multiline: true, Indent: "  "}).Marshal(message)
		var pretty any
		if json.Unmarshal(raw, &pretty) == nil {
			raw, _ = json.MarshalIndent(pretty, "", "  ")
		}
		return cliapp.ListReport{Summary: []string{label}, ResultsHeading: "Response", Results: []string{string(raw)}}
	}
}

// listDocumentsCall answers "what has this scenario written?". The flags are
// decoded into the typed request here rather than through a generic dispatcher,
// which is why the manifest declares them local_only with a waiver.
func (h *handlers) listDocumentsCall(ctx cliapp.OperationContext) (*v1.ListDocumentsResponse, error) {
	request := &v1.ListDocumentsRequest{Status: strings.TrimSpace(ctx.Flag("status"))}
	if raw := strings.TrimSpace(ctx.Flag("limit")); raw != "" {
		// Parsed at 32 bits and range-checked against the server's own ceiling, so
		// the value can never overflow the typed request field it lands in.
		limit, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || limit < 0 || limit > maxListLimit {
			return nil, fmt.Errorf("--limit must be a whole number between 0 and %d, got %q", maxListLimit, raw)
		}
		request.Limit = int32(limit)
	}
	response, err := h.client.ListDocuments(context.Background(), connect.NewRequest(request))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose ListDocuments", err, nil)
	}
	return responseMessage(response)
}

func (h *handlers) getDocumentCall(ctx cliapp.OperationContext) (*v1.GetDocumentResponse, error) {
	id := strings.TrimSpace(ctx.Flag("id"))
	if id == "" {
		return nil, fmt.Errorf("--id is required; run 'prose-studio prose document-list' to find one")
	}
	response, err := h.client.GetDocument(context.Background(), connect.NewRequest(&v1.GetDocumentRequest{Id: id}))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose GetDocument", err, nil)
	}
	return responseMessage(response)
}

func (h *handlers) exportBookSourceCall(ctx cliapp.OperationContext) (*v1.ExportBookSourceResponse, error) {
	id := strings.TrimSpace(ctx.Flag("id"))
	if id == "" {
		return nil, fmt.Errorf("--id is required; run 'prose-studio prose document-list' to find one")
	}
	response, err := h.client.ExportBookSource(context.Background(), connect.NewRequest(&v1.ExportBookSourceRequest{Id: id}))
	if err != nil {
		return nil, cliapp.WrapAPIError("prose ExportBookSource", err, nil)
	}
	return responseMessage(response)
}

// maxListLimit mirrors the server's listing ceiling so the CLI rejects an
// out-of-range value with a clear message instead of sending one the server
// will silently clamp.
const maxListLimit = 200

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
