package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"web-console/internal/sessionstore"
)

type browserTargetHandoffSelection struct {
	ControlID      string    `json:"control_id"`
	SessionID      string    `json:"web_console_session_id"`
	RunID          uuid.UUID `json:"run_id,omitempty"`
	providerOrigin func(context.Context) (string, error)
}

type browserTargetDecision struct {
	TargetID            uuid.UUID `json:"target_id"`
	RunID               uuid.UUID `json:"run_id"`
	OwnerKey            string    `json:"owner_key"`
	GrantReceipt        string    `json:"grant_receipt"`
	ProfileID           string    `json:"profile_id"`
	AllowedOrigins      []string  `json:"allowed_origins"`
	MaxActions          int64     `json:"max_actions"`
	MaxBytes            int64     `json:"max_bytes"`
	ExpiresAt           time.Time `json:"expires_at"`
	InvocationStartedAt time.Time `json:"invocation_started_at"`
	Native              bool      `json:"native,omitempty"`
}

var errBrowserAuthorityUnavailable = errors.New("browser handoff authority unavailable")
var errBrowserRunUnavailable = errors.New("browser handoff requires an authorized turn")

var errNativeBrowserNeedsOrigin = errors.New("Open a website in this browser before sharing it with this Codex turn")

type browserTargetOwnerHandoff struct {
	ControlID string                 `json:"control_id"`
	Decision  *browserTargetDecision `json:"decision,omitempty"`
}

func (r *webConsoleBrowserPaneReceiptResolver) authorizeTargetHandoff(ctx context.Context, target uuid.UUID, selection browserTargetHandoffSelection) (browserTargetDecision, error) {
	var decision browserTargetDecision
	owner, err := r.requestWorkspaceHandoff(ctx, "/api/v1/browser/targets/authorize", target.String(), selection, &decision)
	if err != nil {
		return browserTargetDecision{}, err
	}
	if decision.TargetID != target || decision.InvocationStartedAt.IsZero() ||
		!decision.InvocationStartedAt.Before(decision.ExpiresAt) ||
		!matchesWorkspaceHandoff(selection, owner, decision.OwnerKey, decision.GrantReceipt, decision.RunID, decision.ExpiresAt) {
		return browserTargetDecision{}, errors.New("Agent Manager browser handoff decision did not match the target")
	}
	return decision, nil
}

func matchesWorkspaceHandoff(selection browserTargetHandoffSelection, owner, decisionOwner, receipt string, runID uuid.UUID, expiresAt time.Time) bool {
	return decisionOwner == owner && receipt != "" && runID != uuid.Nil &&
		(selection.RunID == uuid.Nil || runID == selection.RunID) && expiresAt.After(time.Now())
}

// requestWorkspaceHandoff derives the owner and thread from the live Web
// Console session before exchanging the target selector for a private decision.
func (r *webConsoleBrowserPaneReceiptResolver) requestWorkspaceHandoff(ctx context.Context, path, targetID string, selection browserTargetHandoffSelection, decision any) (string, error) {
	if r == nil || r.store == nil || r.resolve == nil || r.client == nil || r.tokens == nil {
		return "", errors.New("workspace handoff authority unavailable")
	}
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || principal.OwnerSubject() == "" {
		return "", errors.New("verified workspace owner required")
	}
	meta, err := r.store.Get(ctx, selection.SessionID)
	if err != nil || meta.ID != selection.SessionID || meta.Owner != principal.OwnerSubject() ||
		meta.Status != sessionstore.StatusLive || !meta.ArchivedAt.IsZero() {
		return "", errors.New("workspace handoff requires a live owned conversation")
	}
	thread := strings.TrimSpace(meta.NativeThreadID)
	if thread == "" {
		thread = strings.TrimSpace(meta.AgentSessionID)
	}
	native := workspaceNativeMetadata(meta, selection.SessionID)
	browserOrigin := ""
	if native && path == "/api/v1/browser/targets/authorize" {
		if selection.providerOrigin == nil {
			return "", errNativeBrowserNeedsOrigin
		}
		browserOrigin, err = selection.providerOrigin(ctx)
		if err != nil {
			return "", err
		}
	}
	if thread == "" {
		return "", errors.New("workspace handoff requires an owner-recorded thread")
	}
	base, err := r.resolve(ctx)
	if err != nil {
		return "", err
	}
	endpoint, err := url.Parse(base)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" ||
		endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return "", errors.New("Agent Manager URL unavailable")
	}
	body, err := json.Marshal(struct {
		TargetID      string    `json:"target_id"`
		RunID         uuid.UUID `json:"run_id"`
		Owner         string    `json:"owner_subject"`
		SessionID     string    `json:"web_console_session_id"`
		ThreadID      string    `json:"thread_id"`
		Native        bool      `json:"native,omitempty"`
		BrowserOrigin string    `json:"browser_origin,omitempty"`
	}{targetID, selection.RunID, principal.OwnerSubject(), meta.ID, thread, native, browserOrigin})
	if err != nil {
		return "", err
	}
	authorization, err := r.tokens.Authorization(ctx)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.JoinPath(path).String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authorization)
	response, err := r.client.Do(req)
	if err != nil {
		if _, browser := decision.(*browserTargetDecision); browser {
			return "", errors.Join(errBrowserAuthorityUnavailable, err)
		}
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if _, browser := decision.(*browserTargetDecision); browser {
			return "", browserHandoffRefusal(response)
		}
		return "", errors.New("Agent Manager refused handoff for this conversation")
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 64<<10))
	if decoder.Decode(decision) != nil || decoder.Decode(new(any)) != io.EOF {
		return "", errors.New("invalid Agent Manager workspace handoff decision")
	}
	if browser, ok := decision.(*browserTargetDecision); ok &&
		(browser.Native != native || native && (len(browser.AllowedOrigins) != 1 || browser.AllowedOrigins[0] != browserOrigin)) {
		return "", errors.New("Agent Manager browser authorization did not match the shared origin")
	}
	owner := sha256.Sum256([]byte(principal.OwnerSubject()))
	return hex.EncodeToString(owner[:]), nil
}

// Preserve actionable owner decisions without forwarding private response bodies.
func browserHandoffRefusal(response *http.Response) error {
	if response.StatusCode >= 500 {
		return errBrowserAuthorityUnavailable
	}
	var refusal struct {
		Error string `json:"error"`
	}
	if response.StatusCode == http.StatusForbidden && json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&refusal) == nil {
		switch refusal.Error {
		case "native_target_refused", "browser_target_run_binding_refused":
			return errBrowserRunUnavailable
		}
	}
	return errors.New("Agent Manager refused browser handoff")
}
