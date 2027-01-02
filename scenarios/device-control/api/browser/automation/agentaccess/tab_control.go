package agentaccess

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

type TabInput struct {
	EntryID                                    string `json:"entryId,omitempty"`
	URL                                        string `json:"url"`
	Type, Operation, Action, Button, Key, Text string
	Modifiers                                  []string
	X, Y, X2, Y2                               *int32
	ClickCount                                 int    `json:"click_count"`
	DX                                         int32  `json:"delta_x"`
	DY                                         int32  `json:"delta_y"`
	Width                                      int    `json:"expected_viewport_width"`
	Height                                     int    `json:"expected_viewport_height"`
	Source                                     string `json:"expected_input_source"`
	ID                                         string `json:"input_id"`
}

func changedTabSource() error {
	return &driver.Error{Op: "tab_input", Status: 409, Message: `{"error":"INPUT_SOURCE_CHANGED"}`}
}

func (in TabInput) action(e *tabViewport, allowsURL func(string) bool) (TabAction, error) {
	var a TabAction
	if in.Source == "" || in.Source != e.tabInputSource || e.tabInputURL == "" {
		return a, changedTabSource()
	}
	if len(in.Modifiers) > 0 || len(in.ID) > 128 ||
		((in.X2 != nil || in.Y2 != nil) && (in.Type != "pointer" || in.Action != "drag")) ||
		(in.ClickCount != 0 && (in.Type != "pointer" || in.Action != "click" || in.ClickCount < 1 || in.ClickCount > 3)) {
		return a, sessionpermission.ErrDenied
	}
	a.URL, a.ViewportWidth, a.ViewportHeight = e.tabInputURL, e.tabViewportWidth, e.tabViewportHeight
	switch in.Type {
	case "history":
		switch in.Operation {
		case "go-back", "go-forward", "reload", "traverse", "list":
			a.EntryID = in.EntryID
			a.Type, a.Value = "history", in.Operation
			return a, nil
		}
	case "navigate":
		if len(in.URL) > 8192 || strings.TrimSpace(in.URL) != in.URL || strings.Contains(in.URL, "\\") || (allowsURL == nil || !allowsURL(in.URL)) {
			return a, sessionpermission.ErrDenied
		}
		a.Type, a.URL = "navigate", in.URL
		return a, nil
	case "pointer", "wheel":
		if in.Width != a.ViewportWidth || in.Height != a.ViewportHeight {
			return a, changedTabSource()
		}
		inside := func(x, y *int32) bool {
			return x != nil && y != nil && *x >= 0 && *y >= 0 && int(*x) < in.Width && int(*y) < in.Height
		}
		if !inside(in.X, in.Y) {
			return a, sessionpermission.ErrDenied
		}
		a.X, a.Y = *in.X, *in.Y
		if in.Type == "pointer" {
			// Never leave a button down between network requests.
			switch {
			case in.Action == "click" && in.Button == "left":
				a.Type, a.ClickCount = "pointer_click", in.ClickCount
			case in.Action == "click" && in.Button == "right" && in.ClickCount <= 1:
				a.Type = "pointer_context"
			case in.Action == "move" && in.Button == "left":
				a.Type = "pointer_move"
			case in.Action == "drag" && in.Button == "left" && inside(in.X2, in.Y2) && (*in.X2 != a.X || *in.Y2 != a.Y):
				a.Type, a.X2, a.Y2 = "pointer_drag", in.X2, in.Y2
			default:
				return a, sessionpermission.ErrDenied
			}
			return a, nil
		}
		if in.Type == "wheel" && (in.DX != 0 || in.DY != 0) && in.DX >= -10000 && in.DX <= 10000 && in.DY >= -10000 && in.DY <= 10000 {
			a.Type, a.DeltaX, a.DeltaY = "scroll", in.DX, in.DY
			return a, nil
		}
	case "keyboard":
		if in.Key == "" && len(in.Text) > 0 && len(in.Text) <= 4096 {
			a.Type, a.Value = "insert_text", in.Text
			return a, nil
		}
		if in.Text == "" {
			switch in.Key {
			case "Enter", "Escape", "Backspace", "Tab", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight":
				a.Type, a.Value = "press_key", in.Key
				return a, nil
			}
		}
	}
	return a, sessionpermission.ErrDenied
}

// ForwardTabControlInput rechecks the originating socket after waiting for the
// operation lock and external consent lookup. Rotation invalidates queued input.
func (b *Broker) ForwardTabControlInput(id string, raw []byte, current func() bool) (*driver.ForwardInputResponse, error) {
	e, err := b.get(id)
	if err != nil {
		return nil, err
	}
	// Tell the preview loop an input is waiting so it yields the next capture
	// slot instead of starving a human click behind repeated screenshots.
	e.inputPending.Add(1)
	defer e.inputPending.Add(-1)
	if err = b.lockStreamEntry(e); err != nil {
		return nil, err
	}
	defer e.opMu.Unlock()
	if !activeTabPreview(e) || e.handedOff || !e.profile.View || !e.profile.Control || e.profile.Effect == sessionpermission.EffectObserve || e.profile.Approval != sessionpermission.ApprovalNone || e.identityToken == "" || e.grantReceipt == "" || !time.Now().Before(e.humanControlUntil) || current == nil || !current() {
		return nil, sessionpermission.ErrDenied
	}
	var in TabInput
	if json.Unmarshal(raw, &in) != nil {
		return nil, sessionpermission.ErrDenied
	}
	action, err := in.action(&e.tabViewport, e.profile.AllowsURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithDeadline(WithBrowserAgentCredentials(context.Background(), e.identityToken, e.grantReceipt), e.humanControlUntil)
	defer cancel()
	ctx, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	b.addEvidenceBytes(e, len(raw))
	url, err := e.attachedTab.CurrentURL(ctx)
	if err != nil || url != e.tabInputURL || !e.profile.AllowsURL(url) {
		return nil, changedTabSource()
	}
	category := inputEvidenceCategory(raw)
	if category == "" {
		category = "type"
	}
	kind := "input"
	if action.Type == "navigate" || action.Type == "history" {
		kind, category = "navigate", "navigate"
	}
	err = b.authorize(ctx, e, sessionpermission.ActionRequest{Kind: kind, CurrentURL: url, TargetURL: action.URL})
	if err == nil {
		if !activeTabPreview(e) || ctx.Err() != nil || !current() {
			return nil, sessionpermission.ErrDenied
		}
		if action.Type == "history" && (action.Value == "list" || action.Value == "traverse") {
			socket, ok := e.attachedTab.(*webSocketTab)
			if !ok {
				return nil, sessionpermission.ErrDenied
			}
			history, err := socket.navigationHistory(ctx, url, e.profile.AllowsURL)
			if err != nil {
				return nil, err
			}
			if action.Value == "list" {
				streamHistoryOrigins(history)
				b.addEvidenceBytes(e, evidencePayloadSize(history))
				return &driver.ForwardInputResponse{Status: "ok", InputID: in.ID, NavigationHistory: history}, nil
			}
			// Revalidate the entry under the live tab scope, even if the caller
			// skipped the menu or the stack changed since it opened.
			found := false
			for i, entry := range history.Entries {
				if i != history.CurrentIndex && entry.ID == action.EntryID {
					found = true
					break
				}
			}
			if !found || !current() || ctx.Err() != nil {
				return nil, sessionpermission.ErrDenied
			}
		}
		err = e.attachedTab.Act(ctx, action)
	}
	if err != nil {
		_ = b.recordActionEvidence(ctx, e, category, "denied")
		return nil, err
	}
	if action.Type == "navigate" || action.Type == "history" {
		// Pending input for the old document must wait for a fresh preview.
		e.tabInputSource = ""
	}
	_ = b.recordActionEvidence(ctx, e, category, "completed")
	e.tabInputSequence++
	return &driver.ForwardInputResponse{Status: "applied", InputID: in.ID, AppliedSequence: e.tabInputSequence}, nil
}
