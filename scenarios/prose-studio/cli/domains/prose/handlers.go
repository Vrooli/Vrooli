package prose

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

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
