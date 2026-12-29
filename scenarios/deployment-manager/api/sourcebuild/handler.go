package sourcebuild

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"deployment-manager/shared"

	"github.com/gorilla/mux"
)

const sourceBuildRoute = "/api/v1/source-builds"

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
}

func (h *Handler) Build(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.service == nil {
		shared.JSONErrorCode(w, http.StatusServiceUnavailable, map[string]any{
			"error": "source build service is unavailable",
			"code":  CodePrerequisitesMissing,
			"prerequisites": []string{
				"deployment-manager source-build owner is not configured",
			},
		})
		return
	}
	if h.authorize != nil {
		if err := h.authorize(r.Context()); err != nil {
			shared.JSONErrorCode(w, http.StatusForbidden, map[string]any{
				"error": "source build requires work authorization",
				"code":  CodeUnauthorized,
			})
			return
		}
	}
	var req Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil || decoder.Decode(new(any)) != io.EOF {
		shared.JSONErrorCode(w, http.StatusBadRequest, map[string]any{
			"error": "invalid source build request",
			"code":  CodeInvalidRequest,
		})
		return
	}
	receipt, err := h.service.Build(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}
	shared.JSONOK(w, receipt)
}

func writeError(w http.ResponseWriter, err error) {
	code := CodeOf(err)
	status := http.StatusBadGateway
	switch code {
	case CodeInvalidRequest, CodeUnsupportedLocation:
		status = http.StatusBadRequest
	case CodeUnauthorized:
		status = http.StatusForbidden
	case CodeUnsafeSource:
		status = http.StatusUnprocessableEntity
	case CodeReferenceChanged:
		status = http.StatusConflict
	case CodePrerequisitesMissing:
		status = http.StatusPreconditionFailed
	case CodeAcquisitionFailed, CodeBuildFailed:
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
