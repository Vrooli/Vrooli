package sourcebuild

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
)

const (
	sourceBuildRoute    = "/api/v1/source-builds"
	sourceInspectRoute  = "/api/v1/source-builds/inspect"
	sourceBindRoute     = "/api/v1/source-builds/bind"
	sourceStageRoute    = "/api/v1/source-builds/stage"
	maxBindBodyBytes    = 720 << 20
	maxStageRequestBody = 64 << 10
)

// Handler exposes the callable source-build owner entry point over the narrow
// deployment-manager HTTP surface. Work authorization is required before any
// validation or acquisition.
type Handler struct {
	service   *Service
	authorize func(context.Context) error
}

func NewHandler(service *Service, authorize func(context.Context) error) *Handler {
	return &Handler{service: service, authorize: authorize}
}

func (h *Handler) RegisterRoutes(router *mux.Router) {
	if router == nil {
		return
	}
	router.HandleFunc(sourceBuildRoute, h.Build).Methods(http.MethodPost)
	router.HandleFunc(sourceInspectRoute, h.Inspect).Methods(http.MethodPost)
	router.HandleFunc(sourceBindRoute, h.Bind).Methods(http.MethodPost)
	router.HandleFunc(sourceStageRoute, h.Stage).Methods(http.MethodPost)
}

func (h *Handler) authorizeRequest(w http.ResponseWriter, r *http.Request) bool {
	if h == nil || h.service == nil {
		shared.JSONErrorCode(w, http.StatusServiceUnavailable, map[string]any{
			"error": "source build service is unavailable",
			"code":  CodePrerequisitesMissing,
			"prerequisites": []string{
				"deployment-manager source-build owner is not configured",
			},
		})
		return false
	}
	if h.authorize == nil {
		shared.JSONErrorCode(w, http.StatusForbidden, map[string]any{
			"error": "source build requires work authorization",
			"code":  CodeUnauthorized,
		})
		return false
	}
	if err := h.authorize(r.Context()); err != nil {
		shared.JSONErrorCode(w, http.StatusForbidden, map[string]any{
			"error": "source build requires work authorization",
			"code":  CodeUnauthorized,
		})
		return false
	}
	return true
}

func decodeStrictBody[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, bool) {
	var req T
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil || decoder.Decode(new(any)) != io.EOF {
		shared.JSONErrorCode(w, http.StatusBadRequest, map[string]any{
			"error": "invalid source build request",
			"code":  CodeInvalidRequest,
		})
		return req, false
	}
	return req, true
}

// Inspect pins and inspects the source without executing any build command.
func (h *Handler) Inspect(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeRequest(w, r) {
		return
	}
	req, ok := decodeStrictBody[Request](w, r, 32<<10)
	if !ok {
		return
	}
	inspection, err := h.service.Inspect(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	shared.JSONOK(w, inspection)
}

// Build executes the reviewed source build and returns the unsigned stage receipt.
func (h *Handler) Build(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeRequest(w, r) {
		return
	}
	req, ok := decodeStrictBody[Request](w, r, 32<<10)
	if !ok {
		return
	}
	receipt, err := h.service.Build(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	shared.JSONOK(w, receipt)
}

// Bind imports an already-signed release as content and binds it to the exact
// pinned source stage. No server paths are accepted or returned.
func (h *Handler) Bind(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeRequest(w, r) {
		return
	}
	req, ok := decodeStrictBody[BindRequest](w, r, maxBindBodyBytes)
	if !ok {
		return
	}
	receipt, err := h.service.Bind(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	shared.JSONOK(w, receipt)
}

// Stage returns only verified signed package content for one opaque, single-use
// stage handle. No path or arbitrary digest is accepted.
func (h *Handler) Stage(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeRequest(w, r) {
		return
	}
	req, ok := decodeStrictBody[StageTransferRequest](w, r, maxStageRequestBody)
	if !ok {
		return
	}
	transfer, err := h.service.TransferStage(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	shared.JSONOK(w, transfer)
}

func writeError(w http.ResponseWriter, err error) {
	code := CodeOf(err)
	status := http.StatusBadGateway
	switch code {
	case CodeInvalidRequest, CodeUnsupportedLocation:
		status = http.StatusBadRequest
	case CodeUnauthorized:
		status = http.StatusForbidden
	case CodeUnsafeSource, CodeVerificationFailed:
		status = http.StatusUnprocessableEntity
	case CodeReferenceChanged, CodeExecutionReviewMismatch:
		status = http.StatusConflict
	case CodeExecutionReviewRequired:
		status = http.StatusPreconditionRequired
	case CodePrerequisitesMissing:
		status = http.StatusPreconditionFailed
	case CodeAcquisitionFailed, CodeBuildFailed, CodeSigningFailed:
		status = http.StatusBadGateway
	default:
		code = CodeBuildFailed
	}
	payload := map[string]any{"error": err.Error(), "code": code}
	if prerequisites := PrerequisitesOf(err); len(prerequisites) > 0 {
		payload["prerequisites"] = prerequisites
	}
	shared.JSONErrorCode(w, status, payload)
}
