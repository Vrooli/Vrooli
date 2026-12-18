package control

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
)

type webViewDetachRequest struct {
	Actor        string `json:"actor"`
	AttachmentID string `json:"attachment_id"`
}

func (h *handler) detachWebView(w http.ResponseWriter, r *http.Request) {
	var in webViewDetachRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "WebView detach request is invalid")
		return
	}
	result, err := h.service.DetachWebView(r.Context(), mux.Vars(r)["id"], in.Actor, in.AttachmentID)
	if err != nil {
		write(w, http.StatusConflict, map[string]any{"result": result, "error": map[string]any{"code": "webview_detach_failed", "message": err.Error()}})
		return
	}
	write(w, http.StatusOK, result)
}
