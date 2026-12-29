package storepackage

import (
	"deployment-manager/internal/authz"
	"deployment-manager/internal/storepackage"
	"deployment-manager/shared"
	"encoding/json"
	"io"
	"mime"
	"net/http"
)

func (h *Handler) signer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	target := storepackage.Target{App: q.Get("app"), Profile: q.Get("profile"), Shop: q.Get("shop")}
	if len(q["app"]) != 1 || len(q["profile"]) != 1 || len(q["shop"]) != 1 {
		shared.JSONError(w, storepackage.ErrTarget.Error(), 400)
		return
	}
	if target.Shop == "linux" {
		h.linuxSigner(w, r, target)
		return
	}
	if r.Method == http.MethodPut {
		h.selectSigner(w, r, target)
		return
	}
	if authz.RequireRead(r.Context()) != nil {
		shared.JSONError(w, "Sign in to see the signing identity.", 403)
		return
	}
	rec, err := h.store.Signer(r.Context(), target)
	signerResult(w, rec, err)
}

func decodeSignerEdit(w http.ResponseWriter, r *http.Request, limit int64, edit any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return media == "application/json" && dec.Decode(edit) == nil && dec.Decode(new(any)) == io.EOF
}

func (h *Handler) selectSigner(w http.ResponseWriter, r *http.Request, target storepackage.Target) {
	actor := authz.HumanReporter(r.Context())
	if actor == "" {
		shared.JSONError(w, "Sign in with write access to select a signing identity.", 403)
		return
	}
	var edit struct {
		Fingerprint *string `json:"fingerprint"`
		Revision    *int64  `json:"expected_revision"`
	}
	if !decodeSignerEdit(w, r, 512, &edit) || edit.Fingerprint == nil || edit.Revision == nil {
		shared.JSONError(w, "Send one public fingerprint and its expected revision.", 400)
		return
	}
	rec, err := h.store.SetSigner(r.Context(), target, actor, *edit.Revision, *edit.Fingerprint)
	signerResult(w, rec, err)
}

func signerResult(w http.ResponseWriter, rec storepackage.Signer, err error) {
	switch err {
	case nil:
		shared.JSONOK(w, rec)
	case storepackage.ErrTarget, storepackage.ErrFingerprint:
		shared.JSONError(w, err.Error(), 400)
	case storepackage.ErrRevision:
		shared.JSONError(w, "The signing identity changed. Reload before saving.", 409)
	default:
		shared.JSONError(w, "The signing identity is unavailable.", 503)
	}
}
