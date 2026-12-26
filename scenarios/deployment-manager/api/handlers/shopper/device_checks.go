package shopper

import (
	"deployment-manager/internal/authz"
	"deployment-manager/internal/shopper"
	"deployment-manager/shared"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

func deviceWriter(r *http.Request) string {
	ctx := r.Context()
	actor, err := authn.RequireIndependentHuman(ctx)
	if err != nil || actor.Source == identity.SourceUIFailOpen || authz.RequireWrite(ctx) != nil {
		return ""
	}
	return strings.TrimSpace(actor.Subject)
}

func deviceInput(w http.ResponseWriter, r *http.Request, in any) string {
	w.Header().Set("Cache-Control", "no-store")
	writer := deviceWriter(r)
	if writer == "" {
		shared.JSONError(w, "Sign in with write permission to record a device check.", http.StatusForbidden)
		return ""
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if media != "application/json" || dec.Decode(in) != nil || dec.Decode(new(any)) != io.EOF {
		shared.JSONError(w, "Supply only the requested device check details.", http.StatusBadRequest)
		return ""
	}
	return writer
}

func (h *Handler) deviceChecks(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var d shopper.DeviceRequest
		if writer := deviceInput(w, r, &d); writer != "" {
			c, err := h.service.OpenDeviceCheck(r.Context(), d, writer)
			deviceResult(w, c, err)
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if authz.RequireRead(r.Context()) != nil {
		shared.JSONError(w, "Sign in with read permission to see device checks.", http.StatusForbidden)
		return
	}
	q := r.URL.Query()
	if q.Has("id") && (q.Get("id") == "" || len(q["id"]) != 1) {
		deviceResult(w, nil, shopper.ErrDeviceInput)
		return
	}
	scope := shopper.DeviceScope{App: q.Get("app"), Profile: q.Get("profile"), Shop: q.Get("shop")}
	checks, err := h.service.DeviceChecks(r.Context(), scope, q.Get("id"), deviceWriter(r))
	deviceResult(w, checks, err)
}

func (h *Handler) reportDeviceCheck(w http.ResponseWriter, r *http.Request) {
	var d shopper.DeviceSubmission
	if writer := deviceInput(w, r, &d); writer != "" {
		c, err := h.service.ReportDeviceCheck(r.Context(), d, writer)
		deviceResult(w, c, err)
	}
}

func deviceResult(w http.ResponseWriter, result any, err error) {
	switch err {
	case nil:
		shared.JSONOK(w, result)
	case shopper.ErrDeviceInput:
		shared.JSONError(w, err.Error(), http.StatusBadRequest)
	case shopper.ErrDeviceMissing:
		shared.JSONError(w, err.Error(), http.StatusNotFound)
	case shopper.ErrDeviceCreator:
		shared.JSONError(w, err.Error(), http.StatusForbidden)
	case shopper.ErrDeviceReported, shopper.ErrDevicePackage:
		shared.JSONError(w, err.Error(), http.StatusConflict)
	default:
		shared.JSONError(w, "Device checks are unavailable.", http.StatusServiceUnavailable)
	}
}
