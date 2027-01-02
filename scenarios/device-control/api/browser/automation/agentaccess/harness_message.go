package agentaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/harness"
)

type harnessDriver interface {
	InvokeHarness(context.Context, driver.HarnessCall, driver.HarnessDispatch) (json.RawMessage, error)
}

var errActiveHarnessRequired = errors.New("an active managed session and its current grant are required")
var errHarnessDenied = errors.New("browser tool is outside the selected harness")

// The CLI owns stdio and the JSON-RPC envelope. Neither client capabilities nor
// run credentials are forwarded to the private, single-operation adapter.
func (h *HTTPHandler) harnessMessage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	adapter, ok := h.Harnesses.Lookup(chi.URLParam(r, "adapterID"))
	if !ok || adapter.Transport != harness.TransportStdio || h.HarnessDriver == nil {
		writeErrorStatus(w, http.StatusBadRequest, errHarnessDenied)
		return
	}
	var req struct {
		Method string          `json:"method"`
		Name   string          `json:"name,omitempty"`
		Input  json.RawMessage `json:"input,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Method != "tools/list" && req.Method != "tools/call" || req.Method == "tools/list" && (req.Name != "" || len(req.Input) > 0) || req.Method == "tools/call" && req.Name == "" {
		writeErrorStatus(w, http.StatusBadRequest, errHarnessDenied)
		return
	}
	sessionID := chi.URLParam(r, "sessionID")
	ctx := r.Context()
	// A receipt is intentionally available to the original owner after close.
	// SettlementReceipt revalidates the run, caller and exact grant for this ID.
	receipt := req.Name == "browser_receipt" && adapter.ID != "accessibility-first"
	if !receipt {
		if err := h.Broker.allowHarness(ctx, sessionID); err != nil {
			writeErrorStatus(w, http.StatusForbidden, errActiveHarnessRequired)
			return
		}
	}
	call := driver.HarnessCall{Adapter: adapter.ID, Method: req.Method, Name: req.Name, Input: req.Input}
	result, err := h.HarnessDriver.InvokeHarness(ctx, call, func(command driver.HarnessCommand) (any, error) {
		if call.Method != "tools/call" || adapter.ID == "accessibility-first" && call.Name != "browser_snapshot" {
			return nil, errHarnessDenied
		}
		return h.Broker.dispatchHarness(ctx, sessionID, call.Name, command)
	})
	if err != nil {
		var rejection *driver.Error
		if errors.Is(err, ErrBrowserActionFailed) || errors.As(err, &rejection) {
			writeError(w, err)
			return
		}
		writeErrorStatus(w, http.StatusForbidden, errors.New("browser tool unavailable or denied by the session owner"))
		return
	}
	writeResponse(w, result, nil)
}

func (b *Broker) allowHarness(ctx context.Context, sessionID string) error {
	e, err := b.get(sessionID)
	if err != nil || e.session == nil {
		return ErrSessionNotOwned
	}
	if err := b.lockEntry(ctx, e); err != nil {
		return err
	}
	defer e.opMu.Unlock()
	return e.session.AuthorizeAction(ctx, "observe", "", "")
}

// Match the returned operation to the exact requested tool. The same broker
// paths as /task and /trace/draft revalidate the grant immediately before use.
func (b *Broker) dispatchHarness(ctx context.Context, id, name string, command driver.HarnessCommand) (any, error) {
	if name == "browser_draft_trace" {
		var draft traceDraftInput
		decoder := json.NewDecoder(bytes.NewReader(command.Draft))
		decoder.DisallowUnknownFields()
		if command.Task != nil || decoder.Decode(&draft) != nil {
			return nil, errHarnessDenied
		}
		return b.previewTrace(ctx, id, draft)
	}
	expected := map[string]string{
		"browser_snapshot": "read", "browser_click": "click", "browser_type": "fill",
		"browser_press_key": "keyboard", "browser_navigate": "navigate", "browser_receipt": "receipt",
	}[name]
	task := command.Task
	if expected == "" || task == nil || task.Operation != expected || task.Selector != "" || len(command.Draft) > 0 {
		return nil, errHarnessDenied
	}
	result, err := b.runTask(ctx, id, *task)
	if err != nil || task.Operation == "receipt" {
		return result, err
	}
	// The adapter renders an observation or acknowledges an action. The
	// session, page handles and raw action outcome stay with their owner.
	switch value := result.(type) {
	case *driver.AccessibilityTreeResponse:
		if value != nil && value.Tree != nil {
			return map[string]any{"tree": value.Tree}, nil
		}
	case ActionResult:
		if value.Outcome.Success {
			return map[string]bool{"accepted": true}, nil
		}
	}
	return nil, ErrBrowserActionFailed
}
