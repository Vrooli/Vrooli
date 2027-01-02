package prose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"prose-studio/internal/module"
	internal "prose-studio/internal/prose"

	"connectrpc.com/connect"

	"github.com/gorilla/mux"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose/prose_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type handler struct{ service *internal.Service }

func Module(service *internal.Service) module.Module {
	h := &handler{service: service}
	return module.Module{Name: "prose", Mount: func(r *mux.Router) {
		path, connectHandler := connectv1.NewProseStudioServiceHandler(h)
		r.PathPrefix(path).Handler(connectHandler)
		for op, handle := range h.restRoutes() {
			r.HandleFunc("/api/v1/prose/"+op, handle).Methods(http.MethodPost)
		}
	}, Endpoints: Endpoints}
}

func (h *handler) Registry(ctx context.Context, req *connect.Request[v1.RegistryRequest]) (*connect.Response[v1.RegistryResponse], error) {
	value := h.service.Registry()
	var out v1.RegistryResponse
	if err := encodeResponse(value, &out); err != nil {
		return nil, err
	}
	return connect.NewResponse(&out), nil
}

func (h *handler) CreateStyle(ctx context.Context, req *connect.Request[v1.CreateStyleRequest]) (*connect.Response[v1.CreateStyleResponse], error) {
	var in internal.Style
	if err := decodeMessage(req.Msg.GetStyle(), &in); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out, err := h.service.CreateStyle(ctx, in)
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.CreateStyleResponse
	if err := encodeResponse(map[string]any{"style": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) ResolveProfile(ctx context.Context, req *connect.Request[v1.ResolveProfileRequest]) (*connect.Response[v1.ResolveProfileResponse], error) {
	out, err := h.service.ResolveProfile(ctx, req.Msg.GetKey())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.ResolveProfileResponse
	if err := encodeResponse(out, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) Generate(ctx context.Context, req *connect.Request[v1.GenerateRequest]) (*connect.Response[v1.GenerateResponse], error) {
	var in internal.GenerateRequest
	if err := decodeMessage(req.Msg, &in); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out, err := h.service.Generate(ctx, in)
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.GenerateResponse
	if err := encodeResponse(out, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) GenerateApplicationDocument(ctx context.Context, req *connect.Request[v1.GenerateApplicationDocumentRequest]) (*connect.Response[v1.GenerateApplicationDocumentResponse], error) {
	in := req.Msg
	if !validApplication(in) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("contract_version 1, a supported application kind, profile_key, and instruction are required"))
	}
	sources := make(map[string]*v1.ApplicationSource, len(in.GetSources()))
	for _, source := range in.GetSources() {
		if !confirmedApplicationSource(source) {
			return connect.NewResponse(applicationRefusal(in.GetKind(), "sources must have unique IDs, supported kinds, nonempty literals, confirmed=true, and a confirmation_ref")), nil
		}
		if _, exists := sources[source.GetId()]; exists {
			return connect.NewResponse(applicationRefusal(in.GetKind(), "duplicate source ID")), nil
		}
		sources[source.GetId()] = source
	}
	if len(sources) == 0 {
		return connect.NewResponse(applicationRefusal(in.GetKind(), "no confirmed sources supplied")), nil
	}
	encodedSources, _ := json.Marshal(in.GetSources())
	query := fmt.Sprintf("Write an application document. Return only JSON with shape {\"sentences\":[{\"text\":string,\"source_ids\":[string]}]}. Every sentence must cite one or more supplied source IDs. Do not invent facts. Kind: %s. Instruction: %s. Confirmed sources: %s", in.GetKind().String(), in.GetInstruction(), encodedSources)
	out, err := h.service.Generate(ctx, internal.GenerateRequest{ProfileKey: in.GetProfileKey(), Query: query, IncludeCandidates: false, PersistenceMode: "private_ephemeral"})
	if err != nil {
		return connect.NewResponse(applicationRefusal(in.GetKind(), "provider or generation error")), nil
	}
	validated, reason := validateApplicationOutput(out.Selected, sources)
	if reason != "" {
		return connect.NewResponse(applicationRefusal(in.GetKind(), reason)), nil
	}
	return connect.NewResponse(&v1.GenerateApplicationDocumentResponse{ContractVersion: 1, Kind: in.GetKind(), Status: "draft", Sentences: validated}), nil
}

func validateApplicationOutput(candidate *internal.Candidate, sources map[string]*v1.ApplicationSource) ([]*v1.ApplicationSentence, string) {
	var payload struct {
		Sentences []struct {
			Text      string   `json:"text"`
			SourceIDs []string `json:"source_ids"`
		} `json:"sentences"`
	}
	if candidate == nil || json.Unmarshal([]byte(candidate.Text), &payload) != nil || len(payload.Sentences) == 0 {
		return nil, "provider output did not match the source-bound JSON contract"
	}
	result := make([]*v1.ApplicationSentence, 0, len(payload.Sentences))
	for _, sentence := range payload.Sentences {
		if strings.TrimSpace(sentence.Text) == "" || len(sentence.SourceIDs) == 0 {
			return nil, "every sentence must be nonempty and reference at least one source"
		}
		seen := map[string]bool{}
		for _, id := range sentence.SourceIDs {
			if sources[id] == nil || seen[id] {
				return nil, "sentence referenced an absent or duplicate source"
			}
			seen[id] = true
		}
		result = append(result, &v1.ApplicationSentence{Text: sentence.Text, SourceIds: sentence.SourceIDs})
	}
	return result, ""
}

func applicationRefusal(kind v1.ApplicationDocumentKind, reason string) *v1.GenerateApplicationDocumentResponse {
	return &v1.GenerateApplicationDocumentResponse{ContractVersion: 1, Kind: kind, Status: "refused", RefusalReason: reason}
}

func (h *handler) Reroll(ctx context.Context, req *connect.Request[v1.RerollRequest]) (*connect.Response[v1.RerollResponse], error) {
	out, err := h.service.Reroll(ctx, req.Msg.GetSessionId(), req.Msg.GetIncludeCandidates())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.RerollResponse
	if err := encodeResponse(map[string]any{"result": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) SessionAction(ctx context.Context, req *connect.Request[v1.SessionActionRequest]) (*connect.Response[v1.SessionActionResponse], error) {
	out, err := h.service.SessionAction(ctx, req.Msg.GetAction(), req.Msg.GetSessionId(), req.Msg.GetCandidateId())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.SessionActionResponse
	if err := encodeResponse(map[string]any{"session": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) ReindexDeclarations(ctx context.Context, req *connect.Request[v1.ReindexDeclarationsRequest]) (*connect.Response[v1.ReindexDeclarationsResponse], error) {
	out, err := h.service.Reindex(ctx, req.Msg.GetRoot())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.ReindexDeclarationsResponse
	if err := encodeResponse(map[string]any{"declarations": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) ValidateDeclarations(ctx context.Context, req *connect.Request[v1.ValidateDeclarationsRequest]) (*connect.Response[v1.ValidateDeclarationsResponse], error) {
	out, err := h.service.ValidateDeclarations(ctx, req.Msg.GetRoot())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.ValidateDeclarationsResponse
	if err := encodeResponse(map[string]any{"declarations": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) ListDocuments(ctx context.Context, req *connect.Request[v1.ListDocumentsRequest]) (*connect.Response[v1.ListDocumentsResponse], error) {
	out, err := h.service.ListDocuments(ctx, int(req.Msg.GetLimit()), req.Msg.GetStatus())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.ListDocumentsResponse
	if err := encodeResponse(map[string]any{"documents": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) GetDocument(ctx context.Context, req *connect.Request[v1.GetDocumentRequest]) (*connect.Response[v1.GetDocumentResponse], error) {
	out, err := h.service.GetDocument(ctx, req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.GetDocumentResponse
	if err := encodeResponse(map[string]any{"document": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) ExportBookSource(ctx context.Context, req *connect.Request[v1.ExportBookSourceRequest]) (*connect.Response[v1.ExportBookSourceResponse], error) {
	out, err := h.service.ExportBookSource(ctx, req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.ExportBookSourceResponse
	if err := encodeResponse(map[string]any{"source": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) CreateDocument(ctx context.Context, req *connect.Request[v1.CreateDocumentRequest]) (*connect.Response[v1.CreateDocumentResponse], error) {
	var in struct {
		Document internal.Document  `json:"document"`
		Sections []internal.Section `json:"sections"`
	}
	if err := decodeMessage(req.Msg, &in); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out, err := h.service.CreateDocument(ctx, in.Document, in.Sections)
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.CreateDocumentResponse
	if err := encodeResponse(map[string]any{"document": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

type addDocumentAssetInput struct {
	DocumentID string         `json:"document_id"`
	Asset      internal.Asset `json:"asset"`
}

func (h *handler) AddDocumentAsset(ctx context.Context, req *connect.Request[v1.AddDocumentAssetRequest]) (*connect.Response[v1.AddDocumentAssetResponse], error) {
	var in addDocumentAssetInput
	if err := decodeMessage(req.Msg, &in); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out, err := h.service.AddDocumentAsset(ctx, in.DocumentID, in.Asset)
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.AddDocumentAssetResponse
	if err := encodeResponse(map[string]any{"document": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) RemoveDocumentAsset(ctx context.Context, req *connect.Request[v1.RemoveDocumentAssetRequest]) (*connect.Response[v1.RemoveDocumentAssetResponse], error) {
	out, err := h.service.RemoveDocumentAsset(ctx, req.Msg.GetDocumentId(), req.Msg.GetAssetId())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.RemoveDocumentAssetResponse
	if err := encodeResponse(map[string]any{"document": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

type renderDeliverableInput struct {
	ID            string `json:"id"`
	PDF           bool   `json:"pdf"`
	TitleOverride string `json:"title_override"`
	Byline        string `json:"byline"`
}

func (h *handler) RenderDeliverable(ctx context.Context, req *connect.Request[v1.RenderDeliverableRequest]) (*connect.Response[v1.RenderDeliverableResponse], error) {
	var in renderDeliverableInput
	if err := decodeMessage(req.Msg, &in); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out, err := h.service.RenderDeliverable(ctx, in.ID, internal.RenderOptions{PDF: in.PDF, TitleOverride: in.TitleOverride, Byline: in.Byline})
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.RenderDeliverableResponse
	if err := encodeResponse(map[string]any{"deliverable": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) AssembleDocument(ctx context.Context, req *connect.Request[v1.AssembleDocumentRequest]) (*connect.Response[v1.AssembleDocumentResponse], error) {
	out, err := h.service.AssembleDocument(ctx, req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.AssembleDocumentResponse
	if err := encodeResponse(map[string]any{"document": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) ResumeDocument(ctx context.Context, req *connect.Request[v1.ResumeDocumentRequest]) (*connect.Response[v1.ResumeDocumentResponse], error) {
	out, err := h.service.ResumeDocument(ctx, req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.ResumeDocumentResponse
	if err := encodeResponse(map[string]any{"document": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func (h *handler) Conformance(ctx context.Context, req *connect.Request[v1.ConformanceRequest]) (*connect.Response[v1.ConformanceResponse], error) {
	out, err := h.service.Conformance(ctx, req.Msg.GetStyleKey(), req.Msg.GetText())
	if err != nil {
		return nil, connect.NewError(codeFor(err), err)
	}
	var response v1.ConformanceResponse
	if err := encodeResponse(map[string]any{"report": out}, &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func decodeMessage(message proto.Message, out any) error {
	if message == nil {
		return errors.New("request message is required")
	}
	raw, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(message)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func encodeResponse(value any, message proto.Message) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, message); err != nil {
		return err
	}
	return nil
}

func validApplication(in *v1.GenerateApplicationDocumentRequest) bool {
	kind := in.GetKind()
	supported := kind == v1.ApplicationDocumentKind_APPLICATION_DOCUMENT_KIND_COVER_LETTER || kind == v1.ApplicationDocumentKind_APPLICATION_DOCUMENT_KIND_SHORT_ANSWER
	return in.GetContractVersion() == 1 && supported && strings.TrimSpace(in.GetProfileKey()) != "" && strings.TrimSpace(in.GetInstruction()) != ""
}

func confirmedApplicationSource(source *v1.ApplicationSource) bool {
	if source == nil || !source.GetConfirmed() {
		return false
	}
	kind := source.GetKind()
	supported := kind == v1.ApplicationSourceKind_APPLICATION_SOURCE_KIND_CONFIRMED_FACT || kind == v1.ApplicationSourceKind_APPLICATION_SOURCE_KIND_LISTING_EVIDENCE
	return supported && strings.TrimSpace(source.GetId()) != "" && strings.TrimSpace(source.GetLiteral()) != "" && strings.TrimSpace(source.GetConfirmationRef()) != ""
}
