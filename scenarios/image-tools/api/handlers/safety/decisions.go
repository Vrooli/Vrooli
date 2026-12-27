package safety

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gorilla/mux"
	"image-tools/internal/access"
	"image-tools/internal/httpx"
	"image-tools/internal/safety"
)

func mountDecisions(r *mux.Router, d *safety.Decisions) {
	api := r.PathPrefix("/api/v1/safety").Subrouter()
	api.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			if access.Guest(r.Context()) {
				httpx.WriteError(w, 403, httpx.CodeForbidden, "Guest view cannot open these controls")
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	api.HandleFunc("/rules", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(safety.RulesJSON())
	}).Methods("GET")
	api.HandleFunc("/decide", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Facts safety.Facts `json:"facts"`
		}
		if !decode(w, r, &input) {
			return
		}
		// A hypothetical answer is deliberately never a release receipt.
		respond(w, http.StatusOK, safety.Decide(input.Facts))
	}).Methods("POST")
	api.HandleFunc("/settings", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if access.Caller(ctx).Kind != "owner" {
			httpx.WriteError(w, 403, httpx.CodeForbidden, "Only the owner can open these settings")
			return
		}
		if r.Method == http.MethodPut {
			var settings safety.Settings
			if !decode(w, r, &settings) {
				return
			}
			if err := d.SaveSettings(ctx, settings, r.Header.Get("If-Match")); err != nil {
				switch {
				case errors.Is(err, safety.ErrSettingsChanged):
					httpx.WriteError(w, 412, httpx.CodeConflict, "Settings changed on another device. Review the latest settings before saving.")
				case errors.Is(err, safety.ErrInvalidSettings):
					httpx.WriteError(w, 400, httpx.CodeInvalidRequest, err.Error())
				default:
					httpx.WriteError(w, 500, httpx.CodeInternal, "Could not save permission settings.")
				}
				return
			}
		}
		settings, tag, err := d.VersionedSettings(ctx)
		if err != nil {
			httpx.WriteError(w, 500, httpx.CodeInternal, "Could not read permission settings")
			return
		}
		w.Header().Set("ETag", tag)
		respond(w, 200, settings)
	}).Methods("GET", "PUT")
	api.HandleFunc("/agreements", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if access.Caller(ctx).Kind != "owner" {
			httpx.WriteError(w, 403, httpx.CodeForbidden, "Only the owner can read or record agreements")
			return
		}
		if r.Method == "GET" {
			notes, err := d.Agreements(ctx, r.URL.Query().Get("asset_id"))
			if err != nil {
				httpx.WriteError(w, 404, httpx.CodeNotFound, "The original photo is unavailable")
				return
			}
			respond(w, 200, map[string]any{"agreements": notes})
			return
		}
		var a safety.Agreement
		if !decode(w, r, &a) {
			return
		}
		if err := d.UpdateAgreement(ctx, a, r.Method == "DELETE"); err != nil {
			if errors.Is(err, access.ErrPermissionDenied) {
				httpx.WriteError(w, 403, httpx.CodeForbidden, "Choose a person named in this photo")
				return
			}
			httpx.WriteError(w, 422, httpx.CodeInvalidRequest, err.Error())
			return
		}
		w.WriteHeader(204)
	}).Methods("GET", "POST", "DELETE")
	send := func(checkOnly bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var input safety.SendRequest
			if !decode(w, r, &input) {
				return
			}
			answer, body, mime, err := d.Send(r.Context(), input, checkOnly)
			if err != nil {
				httpx.WriteError(w, 422, httpx.CodeInvalidRequest, err.Error())
				return
			}
			w.Header().Set("X-Decision-ID", answer.ID)
			if checkOnly {
				respond(w, 200, answer)
				return
			}
			if answer.Verdict != "allow" {
				respond(w, 409, answer)
				return
			}
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Content-Disposition", `attachment; filename="picture.`+map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp"}[mime]+`"`)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(body)
		}
	}
	api.HandleFunc("/send/check", send(true)).Methods("POST")
	api.HandleFunc("/send", send(false)).Methods("POST")
}
func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "Send one settings or facts object with the documented fields")
		return false
	}
	return true
}
func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
