package control

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

func (h *handler) audit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	history, err := h.service.ListAudit(r.Context(), q.Get("session_id"), q.Get("device_id"))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "audit_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, history)
}

func (h *handler) artifact(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	// Captures may contain content controlled by an application or retained
	// before typed receipts existed. Never interpret that content as a page on
	// the operator's origin, even when sniffing reports markup.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	stream, kind, err := h.service.OpenArtifact(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "artifact_not_found", "Evidence is unavailable for this request.")
		return
	}
	defer stream.Close()
	var prefix [512]byte
	n, err := stream.Read(prefix[:])
	if err != nil && err != io.EOF {
		writeError(w, http.StatusInternalServerError, "artifact_read_failed", "Could not read evidence.")
		return
	}
	if _, err := stream.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusInternalServerError, "artifact_read_failed", "Could not seek evidence.")
		return
	}
	media := http.DetectContentType(prefix[:n])
	switch {
	case kind == "log":
		media = "text/plain; charset=utf-8"
	case kind == "video":
		media = "video/mp4"
	case media == "image/png", media == "image/jpeg", media == "image/webp", media == "image/gif", media == "video/mp4":
	default:
		media = "application/octet-stream"
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Type", media)
	http.ServeContent(w, r, "", time.Time{}, stream)
}

func (h *handler) listAnchors(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, map[string]any{"anchors": h.anchors.List()})
}

func (h *handler) createAnchor(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name       string    `json:"name"`
		Target     string    `json:"target"`
		Bounds     []float64 `json:"bounds"`
		Confidence float64   `json:"confidence"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	a, err := h.anchors.Create(in.Name, in.Target, in.Bounds, in.Confidence)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_anchor", err.Error())
		return
	}
	write(w, http.StatusCreated, map[string]any{"anchor": a})
}

func (h *handler) deleteAnchor(w http.ResponseWriter, r *http.Request) {
	if err := h.anchors.Delete(mux.Vars(r)["id"]); err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
