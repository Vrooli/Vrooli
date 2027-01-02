package handlers

import (
	"net/http"

	"agent-inbox/domain"
	"agent-inbox/integrations"
	"agent-inbox/persistence"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/devrouting"
)

// IsolatedInbox uses the ordinary conversation repository against the exact
// leased database. The local responder acknowledges delivery without resolving
// a provider, touching a credential, naming chats, running agents or tools.
func IsolatedInbox(workspace devrouting.Workspace) http.Handler {
	h := &Handlers{Repo: persistence.NewRepository(workspace.Database), localModel: "local/delivery-receipt"}
	r := mux.NewRouter()
	h.registerInboxRoutes(r)
	r.HandleFunc("/api/v1/models", func(w http.ResponseWriter, r *http.Request) {
		h.JSONResponse(w, []integrations.ModelInfo{{ID: h.localModel, Name: "Local delivery receipt", Provider: "local"}}, http.StatusOK)
	}).Methods("GET")
	r.HandleFunc("/api/v1/chats/{id}/complete", h.confirmLocalDelivery).Methods("POST")
	return r
}

func (h *Handlers) confirmLocalDelivery(w http.ResponseWriter, r *http.Request) {
	id := h.ParseUUID(w, r, "id")
	if id == "" {
		return
	}
	ctx := r.Context()
	messages, err := h.Repo.GetMessages(ctx, id)
	if err != nil || len(messages) == 0 || messages[len(messages)-1].Role != domain.RoleUser {
		h.JSONError(w, "No pending user message", http.StatusConflict)
		return
	}
	const reply = "Delivered to the isolated inbox."
	saved, err := h.Repo.SaveAssistantMessage(ctx, id, h.localModel, reply, 0, messages[len(messages)-1].ID)
	if err != nil || h.Repo.SetActiveLeaf(ctx, id, saved.ID) != nil || h.Repo.UpdateChatPreview(ctx, id, reply, true) != nil {
		h.JSONError(w, "Unable to save local receipt", http.StatusInternalServerError)
		return
	}
	if r.URL.Query().Get("stream") != "true" {
		h.JSONResponse(w, saved, http.StatusOK)
		return
	}
	stream := SetupSSEResponse(w, r)
	if stream == nil {
		h.JSONError(w, "Streaming is unavailable", http.StatusInternalServerError)
		return
	}
	stream.WriteContentChunk(reply)
	stream.WriteDone()
}
