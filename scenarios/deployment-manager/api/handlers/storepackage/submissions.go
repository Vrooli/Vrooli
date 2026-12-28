package storepackage

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/storepackage"
	"deployment-manager/shared"
)

func (h *Handler) submissions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPost {
		h.recordSubmission(w, r)
		return
	}
	if authz.RequireRead(r.Context()) != nil {
		shared.JSONError(w, "Sign in with read access to see store history.", 403)
		return
	}
	q := r.URL.Query()
	if len(q["app"]) != 1 || len(q["profile"]) != 1 || len(q["shop"]) != 1 {
		shared.JSONError(w, storepackage.ErrTarget.Error(), 400)
		return
	}
	t := storepackage.Target{App: q.Get("app"), Profile: q.Get("profile"), Shop: q.Get("shop")}
	data, err := h.store.History(r.Context(), t)
	submissionResult(w, data, err)
}

func (h *Handler) recordSubmission(w http.ResponseWriter, r *http.Request) {
	actor := authz.HumanReporter(r.Context())
	if actor == "" {
		shared.JSONError(w, "Sign in with write access to record what the store reported.", 403)
		return
	}
	var d struct {
		storepackage.Target
		storepackage.Submission
		Revision *int64 `json:"expected_revision"`
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if media != "application/json" || dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF || d.Revision == nil {
		shared.JSONError(w, "Send one store update with the expected revision.", 400)
		return
	}
	record, err := h.store.RecordSubmission(r.Context(), d.Target, actor, *d.Revision, d.Submission)
	submissionResult(w, record, err)
}

func submissionResult(w http.ResponseWriter, result any, err error) {
	switch err {
	case nil:
		shared.JSONOK(w, result)
	case storepackage.ErrTarget, storepackage.ErrReference, storepackage.ErrFollowUp, storepackage.ErrReason, storepackage.ErrSubmission:
		shared.JSONError(w, err.Error(), 400)
	case storepackage.ErrMSIX, storepackage.ErrRevision:
		shared.JSONError(w, err.Error(), 409)
	default:
		shared.JSONError(w, "Store history is unavailable. Check for a saved update before retrying.", 503)
	}
}
