package prose

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"prose-studio/internal/module"
	internal "prose-studio/internal/prose"

	"connectrpc.com/connect"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose/prose_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

// Bind the legacy JSON shapes directly to the owning service methods. They
// predate Connect and several return a bare document or an array.
func jsonPost[I, O any](call func(context.Context, I) (O, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in I
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeError(w, connect.CodeInvalidArgument, err)
			return
		}
		result, err := call(r.Context(), in)
		if err != nil {
			writeError(w, codeFor(err), err)
			return
		}
		data, err := json.Marshal(result)
		if err != nil {
			writeError(w, connect.CodeInternal, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	}
}

type documentRef struct {
	ID string `json:"id"`
}

func documentPost(call func(context.Context, string) (internal.Document, error)) http.HandlerFunc {
	return jsonPost(func(ctx context.Context, in documentRef) (internal.Document, error) { return call(ctx, in.ID) })
}

type rootRef struct {
	Root string `json:"root"`
}

func declarationPost(call func(context.Context, string) ([]internal.Declaration, error)) http.HandlerFunc {
	return jsonPost(func(ctx context.Context, in rootRef) ([]internal.Declaration, error) { return call(ctx, in.Root) })
}

// Application documents share their protobuf JSON and enum spelling with Connect.
func (h *handler) applicationJSON(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var in v1.GenerateApplicationDocumentRequest
	if err := protojson.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	out, err := h.GenerateApplicationDocument(ctx, connect.NewRequest(&in))
	if err != nil {
		return nil, err
	}
	return (protojson.MarshalOptions{UseProtoNames: true}).Marshal(out.Msg)
}

func (h *handler) restRoutes() map[string]http.HandlerFunc {
	s := h.service
	type sessionAction struct {
		Action      string `json:"action"`
		SessionID   string `json:"session_id"`
		CandidateID string `json:"candidate_id"`
	}
	type reroll struct {
		SessionID         string `json:"session_id"`
		IncludeCandidates bool   `json:"include_candidates"`
	}
	type removeAsset struct {
		DocumentID string `json:"document_id"`
		AssetID    string `json:"asset_id"`
	}
	type conformance struct {
		StyleKey string `json:"style_key"`
		Text     string `json:"text"`
	}
	type createDocument struct {
		Document internal.Document  `json:"document"`
		Sections []internal.Section `json:"sections"`
	}
	type listDocuments struct {
		Limit  int    `json:"limit"`
		Status string `json:"status"`
	}
	type profile struct {
		Key string `json:"key"`
	}
	return map[string]http.HandlerFunc{
		"registry": jsonPost(func(context.Context, json.RawMessage) (any, error) { return s.Registry(), nil }),
		"styles":   jsonPost(s.CreateStyle),
		"profiles/resolve": jsonPost(func(ctx context.Context, in profile) (internal.ResolvedProfile, error) {
			return s.ResolveProfile(ctx, in.Key)
		}),
		"generate":                      jsonPost(s.Generate),
		"generate/application-document": jsonPost(h.applicationJSON),
		"sessions/action": jsonPost(func(ctx context.Context, in sessionAction) (internal.Session, error) {
			return s.SessionAction(ctx, in.Action, in.SessionID, in.CandidateID)
		}),
		"sessions/reroll": jsonPost(func(ctx context.Context, in reroll) (internal.GenerateResponse, error) {
			return s.Reroll(ctx, in.SessionID, in.IncludeCandidates)
		}),
		"declarations/reindex":  declarationPost(s.Reindex),
		"declarations/validate": declarationPost(s.ValidateDeclarations),
		"documents": jsonPost(func(ctx context.Context, in createDocument) (internal.Document, error) {
			return s.CreateDocument(ctx, in.Document, in.Sections)
		}),
		"documents/list": jsonPost(func(ctx context.Context, in listDocuments) (map[string]any, error) {
			docs, err := s.ListDocuments(ctx, in.Limit, in.Status)
			return map[string]any{"documents": docs}, err
		}),
		"documents/get":      documentPost(s.GetDocument),
		"documents/assemble": documentPost(s.AssembleDocument),
		"documents/resume":   documentPost(s.ResumeDocument),
		"documents/assets/add": jsonPost(func(ctx context.Context, in addDocumentAssetInput) (internal.Document, error) {
			return s.AddDocumentAsset(ctx, in.DocumentID, in.Asset)
		}),
		"documents/assets/remove": jsonPost(func(ctx context.Context, in removeAsset) (internal.Document, error) {
			return s.RemoveDocumentAsset(ctx, in.DocumentID, in.AssetID)
		}),
		"documents/render": jsonPost(func(ctx context.Context, in renderDeliverableInput) (map[string]any, error) {
			out, err := s.RenderDeliverable(ctx, in.ID, internal.RenderOptions{PDF: in.PDF, TitleOverride: in.TitleOverride, Byline: in.Byline})
			return map[string]any{"deliverable": out}, err
		}),
		"conformance": jsonPost(func(ctx context.Context, in conformance) (map[string]any, error) {
			return s.Conformance(ctx, in.StyleKey, in.Text)
		}),
	}
}

func codeFor(err error) connect.Code {
	switch {
	case errors.Is(err, internal.ErrStyleResolutionConflict), errors.Is(err, internal.ErrDeclarationCollision):
		return connect.CodeFailedPrecondition
	case errors.Is(err, internal.ErrProfileDeclared), errors.Is(err, internal.ErrProfileUnregistered), errors.Is(err, internal.ErrBudgetExceeded), errors.Is(err, internal.ErrContextInfeasible):
		return connect.CodeFailedPrecondition
	case errors.Is(err, internal.ErrDocumentBusy):
		return connect.CodeAborted
	case errors.Is(err, internal.ErrDocumentNotAssembled), errors.Is(err, internal.ErrDeliverablesUnavailable):
		return connect.CodeFailedPrecondition
	case errors.Is(err, internal.ErrDocumentExists):
		return connect.CodeAlreadyExists
	case errors.Is(err, internal.ErrDocumentNotFound), errors.Is(err, internal.ErrAssetNotFound):
		return connect.CodeNotFound
	default:
		return connect.CodeInvalidArgument
	}
}

func writeError(w http.ResponseWriter, code connect.Code, err error) {
	w.Header().Set("Content-Type", "application/json")
	status := http.StatusBadRequest
	if errors.Is(err, internal.ErrDocumentBusy) {
		status = http.StatusConflict
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code.String(), "error": err.Error()})
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "prose_registry", Path: connectv1.ProseStudioServiceRegistryProcedure, Method: http.MethodPost, Summary: "List governed sampler, policy, metric, and transform kinds", Category: "prose"},
	{ID: "prose_create_style", Path: connectv1.ProseStudioServiceCreateStyleProcedure, Method: http.MethodPost, Summary: "Create a versioned writing style", Category: "styles"},
	{ID: "prose_resolve_profile", Path: connectv1.ProseStudioServiceResolveProfileProcedure, Method: http.MethodPost, Summary: "Resolve a profile and inspect its exact instruction", Category: "profiles"},
	{ID: "prose_generate", Path: connectv1.ProseStudioServiceGenerateProcedure, Method: http.MethodPost, Summary: "Generate and measure a candidate set through ai-gateway", Category: "generation"},
	{ID: "prose_generate_application_document", Path: connectv1.ProseStudioServiceGenerateApplicationDocumentProcedure, Method: http.MethodPost, Summary: "Generate an ephemeral source-referenced cover letter or employer short answer", Category: "generation"},
	{ID: "prose_reroll", Path: connectv1.ProseStudioServiceRerollProcedure, Method: http.MethodPost, Summary: "Reroll a session with pinned and rejected context", Category: "sessions"},
	{ID: "prose_session_action", Path: connectv1.ProseStudioServiceSessionActionProcedure, Method: http.MethodPost, Summary: "Pin, unpin, reject, refine, or abandon a session", Category: "sessions"},
	{ID: "prose_reindex_declarations", Path: connectv1.ProseStudioServiceReindexDeclarationsProcedure, Method: http.MethodPost, Summary: "Register consumer-owned declaration files", Category: "declarations"},
	{ID: "prose_validate_declarations", Path: connectv1.ProseStudioServiceValidateDeclarationsProcedure, Method: http.MethodPost, Summary: "Validate declarations without test-genie", Category: "declarations"},
	{ID: "prose_list_documents", Path: connectv1.ProseStudioServiceListDocumentsProcedure, Method: http.MethodPost, Summary: "List generated documents, newest first", Category: "documents"},
	{ID: "prose_get_document", Path: connectv1.ProseStudioServiceGetDocumentProcedure, Method: http.MethodPost, Summary: "Read one document with its outline, coherence, and provenance", Category: "documents"},
	{ID: "prose_create_document", Path: connectv1.ProseStudioServiceCreateDocumentProcedure, Method: http.MethodPost, Summary: "Create a section-composed document", Category: "documents"},
	{ID: "prose_export_book_source", Path: connectv1.ProseStudioServiceExportBookSourceProcedure, Method: http.MethodPost, Summary: "Export committed document source as manuscript-source/v1", Category: "documents"},
	{ID: "prose_assemble_document", Path: connectv1.ProseStudioServiceAssembleDocumentProcedure, Method: http.MethodPost, Summary: "Assemble committed sections to ordered text", Category: "documents"},
	{ID: "prose_resume_document", Path: connectv1.ProseStudioServiceResumeDocumentProcedure, Method: http.MethodPost, Summary: "Resume a partially committed document", Category: "documents"},
	{ID: "prose_add_document_asset", Path: connectv1.ProseStudioServiceAddDocumentAssetProcedure, Method: http.MethodPost, Summary: "Attach or replace a supplemental figure (a chart or an image) on a document", Category: "documents"},
	{ID: "prose_remove_document_asset", Path: connectv1.ProseStudioServiceRemoveDocumentAssetProcedure, Method: http.MethodPost, Summary: "Remove a supplemental figure from a document", Category: "documents"},
	{ID: "prose_render_deliverable", Path: connectv1.ProseStudioServiceRenderDeliverableProcedure, Method: http.MethodPost, Summary: "Render a document and its figures into a durable HTML/Markdown/PDF deliverable", Category: "documents"},
	{ID: "prose_conformance", Path: connectv1.ProseStudioServiceConformanceProcedure, Method: http.MethodPost, Summary: "Report style targets and lexicon spans", Category: "styles"},
}
