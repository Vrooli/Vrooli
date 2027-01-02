package agentaccess

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

var extensionActionName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

func (h *HTTPHandler) extensionAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string         `json:"action"`
		Args   map[string]any `json:"args"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	id := chi.URLParam(r, "sessionID")
	result, err := h.Broker.ExtensionAction(r.Context(), id, chi.URLParam(r, "extensionID"), req.Action, req.Args)
	writeResponse(w, map[string]any{"session_id": id, "result": result}, err)
}

func (b *Broker) ExtensionAction(ctx context.Context, id, extensionID, action string, args map[string]any) (json.RawMessage, error) {
	if strings.HasPrefix(action, "popup_") {
		return nil, sessionpermission.ErrDenied
	}
	e, err := b.get(id)
	if err != nil {
		return nil, err
	}
	if err = b.lockEntry(ctx, e); err != nil {
		return nil, err
	}
	defer e.opMu.Unlock()
	return b.extensionActionLocked(ctx, e, extensionID, action, args)
}

func (b *Broker) extensionActionLocked(ctx context.Context, e *entry, extensionID, action string, args map[string]any) (json.RawMessage, error) {
	if err := ensureManagedExtensionSession(e); err != nil {
		return nil, err
	}
	if err := e.session.AuthorizeActionRequest(ctx, sessionpermission.ActionRequest{Kind: "extension_load", ExtensionID: extensionID}); err != nil {
		return nil, err
	}
	artifact, ok := e.installedExtensions[extensionID]
	if !ok {
		return nil, errors.New("extension has no broker-verified artifact install receipt")
	}
	binding, err := b.extensionSessionBinding(e)
	if err != nil {
		return nil, err
	}
	b.mu.RLock()
	controller, ok := b.extensions.(interface {
		Action(context.Context, ExtensionLifecycleRequest, string, map[string]any) (json.RawMessage, error)
	})
	b.mu.RUnlock()
	if !ok {
		return nil, errors.New("extension action controller unavailable")
	}
	return controller.Action(ctx, ExtensionLifecycleRequest{Binding: binding, Artifact: artifact}, action, args)
}

func (c *ManagedExtensionController) Action(ctx context.Context, request ExtensionLifecycleRequest, action string, args map[string]any) (json.RawMessage, error) {
	binding := request.Binding
	if err := validateExtensionBinding(binding); err != nil {
		return nil, err
	}
	c.mu.Lock()
	staged, ok := c.staged[stagedExtensionKey(binding, request.Artifact)]
	c.mu.Unlock()
	if !ok {
		return nil, sessionpermission.ErrDenied
	}
	return invokeStagedExtension(ctx, binding, staged, action, args, func(ctx context.Context, body []byte) (*http.Response, error) {
		return c.manager.ManagedExtensionRequest(ctx, binding.SessionID, binding.OwnerID, binding.LeaseID, binding.ProfileID, binding.PermissionRef, binding.CallerID, http.MethodPost, "/extensions/action", body)
	})
}

func (c *ManagedExtensionController) WorkspaceExtensionAction(ctx context.Context, target *session.Session, id, action string, args map[string]any, send func(context.Context, []byte) (*http.Response, error)) (json.RawMessage, error) {
	owner, lease := target.OwnerIdentity()
	binding := ExtensionSessionBinding{SessionID: target.ID(), OwnerID: owner, LeaseID: lease, Backend: string(sessionpermission.BackendManaged)}
	c.mu.Lock()
	staged, ok := stagedExtensionForID(c.staged, binding, id)
	c.mu.Unlock()
	if !ok || target.FirstPartyExtensions()[id] == "" || staged.artifact.ExtensionID != id {
		return nil, sessionpermission.ErrDenied
	}
	return invokeStagedExtension(driver.WithOwnerPopup(ctx), binding, staged, action, args, send)
}

func invokeStagedExtension(ctx context.Context, binding ExtensionSessionBinding, staged stagedExtension, action string, args map[string]any, send func(context.Context, []byte) (*http.Response, error)) (json.RawMessage, error) {
	if !extensionActionName.MatchString(action) {
		return nil, errors.New("invalid extension action name")
	}
	payload := extensionArtifactPayload(staged.path, staged.artifact)
	payload["action"] = action
	if args != nil {
		payload["args"] = args
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	resp, err := send(ctx, body)
	if err != nil {
		return nil, err
	}
	var receipt struct {
		SessionID string          `json:"session_id"`
		Result    json.RawMessage `json:"result"`
	}
	limit := int64(1 << 20)
	if strings.HasPrefix(action, "popup_") {
		limit = 8 << 20
	}
	if err := decodeDriverResponseLimit(resp, &receipt, limit); err != nil {
		return nil, err
	}
	if receipt.SessionID != binding.SessionID || len(receipt.Result) == 0 {
		return nil, errors.New("invalid extension action receipt for managed session")
	}
	return receipt.Result, nil
}
