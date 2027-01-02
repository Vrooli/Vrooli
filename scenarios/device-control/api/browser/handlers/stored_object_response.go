package handlers

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

// storedObjectRoute preserves the small differences between the artifact and
// screenshot URLs while routing their shared storage read and HTTP stream
// through one owner.
type storedObjectRoute struct {
	MissingField string
	Unavailable  string
	ReadError    string
	StreamError  string
	NotFound     func(string) *APIError
	Read         func(storage.StorageInterface, context.Context, string) (io.ReadCloser, *storage.ObjectInfo, error)
}

// serveStoredObject owns the common object-path validation, storage read,
// response headers, reader close, and HTTP streaming contract for stored
// artifact endpoints. Route adapters supply only their storage getter and
// established API error vocabulary.
func (h *Handler) serveStoredObject(w http.ResponseWriter, r *http.Request, route storedObjectRoute) {
	objectName := chi.URLParam(r, "*")
	if objectName == "" {
		h.respondError(w, ErrMissingRequiredField.WithDetails(map[string]string{"field": route.MissingField}))
		return
	}
	objectName = strings.TrimPrefix(objectName, "/")

	if h.storage == nil {
		h.respondError(w, ErrServiceUnavailable.WithMessage(route.Unavailable))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), config.Load().Timeouts.ExtendedRequest)
	defer cancel()

	objects, err := storage.ExecutionObjects(ctx, h.storage, h.recordingsRoot)
	if err != nil {
		h.respondError(w, ErrServiceUnavailable.WithMessage(route.Unavailable))
		return
	}
	object, info, err := route.Read(objects, ctx, objectName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, storage.ErrInvalidAsset) {
			h.respondError(w, route.NotFound(objectName))
			return
		}
		h.log.WithError(err).Error(route.ReadError)
		h.respondError(w, ErrServiceUnavailable.WithMessage(route.Unavailable))
		return
	}
	privateEvidence(w, info.ContentType)
	streamHTTPResponse(w, object, info.ContentType, info.Size, w.Header().Get("Cache-Control"), func(err error) {
		h.log.WithError(err).Error(route.StreamError)
	})
}

// Evidence may contain content supplied by the inspected website. Only inert
// media may render inline. Navigation to other files always downloads them.
func privateEvidence(w http.ResponseWriter, contentType string) {
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", contentType)
	switch contentType {
	case "image/png", "image/jpeg", "image/webp", "video/webm", "video/mp4":
	default:
		h.Set("Content-Disposition", "attachment")
	}
}
