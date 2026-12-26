package handlers

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"
	runidentity "agent-manager/internal/identity"
	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

const browserTargetAuthorizePath = "/api/v1/browser/targets/authorize"

type browserTargetAuthorizationRequest struct {
	TargetID            uuid.UUID `json:"target_id"`
	RunID               uuid.UUID `json:"run_id,omitempty"`
	WebConsoleSessionID string    `json:"web_console_session_id,omitempty"`
	ThreadID            string    `json:"thread_id,omitempty"`
	OwnerSubject        string    `json:"owner_subject,omitempty"`
	Native              bool      `json:"native,omitempty"`
	BrowserOrigin       string    `json:"browser_origin,omitempty"`
}

type browserTargetAuthorization struct {
	TargetID            uuid.UUID `json:"target_id"`
	RunID               uuid.UUID `json:"run_id"`
	OwnerKey            string    `json:"owner_key"`
	GrantReceipt        string    `json:"grant_receipt"`
	ProfileID           string    `json:"profile_id"`
	AllowedOrigins      []string  `json:"allowed_origins"`
	View                bool      `json:"view"`
	MaxActions          int64     `json:"max_actions"`
	MaxBytes            int64     `json:"max_bytes"`
	ExpiresAt           time.Time `json:"expires_at"`
	InvocationStartedAt time.Time `json:"invocation_started_at"`
	Native              bool      `json:"native,omitempty"`
}

var errBrowserTargetRun = errors.New("browser target run is unavailable or not authorized")

// AuthorizeBrowserTarget authenticates the run and constrains its browser
// policy. Device Control still requires a matching provider-owned assignment to this
// exact target before the run can inspect or control any browser.
func (h *Handler) AuthorizeBrowserTarget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h == nil || h.svc.RunService == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_target_authority_unavailable"})
		return
	}
	var request browserTargetAuthorizationRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF || request.TargetID == uuid.Nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_browser_target_selector"})
		return
	}
	now := time.Now().UTC()
	principal, _ := identity.PrincipalFromContext(r.Context())
	agentTokens := r.Header.Values(cliutil.HeaderAgentIdentityToken)
	nativeTokens := r.Header.Values(cliutil.HeaderWorkspaceTargetCredential)
	if request.Native || request.BrowserOrigin != "" || len(nativeTokens) != 0 {
		receipts := r.Header.Values(browserGrantReceiptHeader)
		authority := h.nativeTargetAuthority()
		err := orchestration.ErrNativeTargetRefused
		var grant orchestration.NativeTargetAuthorization
		switch {
		case authority == nil:
			err = orchestration.ErrNativeTargetUnavailable
		case request.Native && len(nativeTokens) == 0 && len(agentTokens) == 0 && len(receipts) == 0 &&
			isBrowserPaneDelegator(principal) && exactBrowserTargetOrigin(request.BrowserOrigin):
			if _, authErr := authn.RequireCapability(r.Context(), browserPaneDelegatorScope); authErr == nil {
				grant, err = authority.AuthorizeNativeTargetShare(r.Context(), orchestration.NativeTargetSelection{
					Kind: "browser", TargetID: request.TargetID.String(), RunID: request.RunID, OwnerSubject: request.OwnerSubject,
					WebConsoleSessionID: request.WebConsoleSessionID, ThreadID: request.ThreadID, BrowserOrigin: request.BrowserOrigin,
				})
			}
		case !request.Native && request.BrowserOrigin == "" && isNativeTargetVerification(r) &&
			len(receipts) == 1 &&
			request.RunID == uuid.Nil && request.OwnerSubject == "" && request.WebConsoleSessionID == "" && request.ThreadID == "":
			grant, err = authority.VerifyNativeTargetGrant(r.Context(), "browser", request.TargetID.String(), nativeTokens[0], receipts[0])
		}
		if err != nil {
			writeNativeTargetRefusal(w, err)
			return
		}
		writeJSON(w, http.StatusOK, nativeBrowserDecision(grant, request))
		return
	}
	var run *domain.Run
	var err error
	switch {
	case len(agentTokens) == 0 && isBrowserPaneDelegator(principal):
		if _, err = authn.RequireCapability(r.Context(), browserPaneDelegatorScope); err == nil {
			run, err = h.browserTargetDelegatedRun(r, request)
		}
	case len(agentTokens) == 1 && !isBrowserPaneDelegator(principal):
		run, err = h.browserTargetAgentRun(r, request, strings.TrimSpace(agentTokens[0]))
	default:
		err = errBrowserTargetRun
	}
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_target_run_binding_refused"})
		return
	}
	decision, err := authorizeBrowserTargetRun(run, request.TargetID, now)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_target_run_policy_refused"})
		return
	}
	writeJSON(w, http.StatusOK, decision)
}

func (h *Handler) browserTargetDelegatedRun(r *http.Request, request browserTargetAuthorizationRequest) (*domain.Run, error) {
	if request.OwnerSubject == "" || request.WebConsoleSessionID == "" || request.ThreadID == "" || len(r.Header.Values(browserGrantReceiptHeader)) != 0 {
		return nil, errBrowserTargetRun
	}
	if request.RunID != uuid.Nil {
		run, err := h.svc.RunService.GetRun(r.Context(), request.RunID)
		if err != nil || run == nil || run.ID != request.RunID || !matchesBrowserTargetThread(run, request) {
			return nil, errBrowserTargetRun
		}
		return run, nil
	}
	lookup, ok := h.svc.RunService.(browserPaneRunLookup)
	if !ok {
		return nil, errBrowserTargetRun
	}
	runs, err := lookup.ListRunsByWebConsoleThread(r.Context(), request.WebConsoleSessionID, request.ThreadID)
	if err != nil {
		return nil, errBrowserTargetRun
	}
	var selected *domain.Run
	for _, run := range runs {
		if run == nil || !matchesBrowserTargetThread(run, request) || run.Status != domain.RunStatusRunning {
			continue
		}
		if selected != nil {
			return nil, errBrowserTargetRun
		}
		selected = run
	}
	return selected, nil
}

func matchesBrowserTargetThread(run *domain.Run, request browserTargetAuthorizationRequest) bool {
	return run.OwnerSubject == request.OwnerSubject && run.WebConsoleSessionID == request.WebConsoleSessionID &&
		run.SessionID == request.ThreadID && run.ExecutionMode.Normalized() == domain.ExecutionModeInteractive
}

func (h *Handler) browserTargetAgentRun(r *http.Request, request browserTargetAuthorizationRequest, token string) (*domain.Run, error) {
	receipts := r.Header.Values(browserGrantReceiptHeader)
	if request.RunID != uuid.Nil || request.OwnerSubject != "" || request.WebConsoleSessionID != "" || request.ThreadID != "" ||
		token == "" || len(receipts) != 1 || h.svc.IdentityService == nil {
		return nil, errBrowserTargetRun
	}
	verified, err := h.svc.VerifyIdentityToken(orchestration.WithSessionBindingVerification(r.Context()), token)
	if err != nil || verified == nil || !verified.Valid || verified.Claims == nil || verified.RunStatus != domain.RunStatusRunning ||
		verified.Claims.Meta["authorization_id"] != "" {
		return nil, errBrowserTargetRun
	}
	run, err := h.svc.RunService.GetRun(r.Context(), verified.Claims.RunID)
	if err != nil || run == nil || run.ID != verified.Claims.RunID || run.ResolvedConfig == nil ||
		run.IdentityTokenHash != runidentity.HashToken(token) || run.OwnerSubject != verified.Claims.Subject ||
		run.WebConsoleSessionID != verified.Claims.Meta["verified_web_console_session_id"] {
		return nil, errBrowserTargetRun
	}
	receipt := browserGrantReceipt(run.ResolvedConfig.Features.BrowserCapability)
	if receipt == "" || subtle.ConstantTimeCompare([]byte(receipts[0]), []byte(receipt)) != 1 {
		return nil, errBrowserTargetRun
	}
	return run, nil
}

func authorizeBrowserTargetRun(run *domain.Run, targetID uuid.UUID, now time.Time) (browserTargetAuthorization, error) {
	if run == nil || run.ID == uuid.Nil || run.Status != domain.RunStatusRunning || run.OwnerSubject == "" ||
		run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive || run.StartedAt == nil || run.ResolvedConfig == nil ||
		run.InteractiveInvocationStartedAt == nil || run.InteractiveInvocationStartedAt.IsZero() ||
		run.InteractiveInvocationStartedAt.After(now) || run.IdentityTokenHash == "" ||
		run.CancelRequestedAt != nil || run.IdentityTokenRevokedAt != nil ||
		(run.ApprovalState != "" && run.ApprovalState != domain.ApprovalStateNone) {
		return browserTargetAuthorization{}, errBrowserTargetRun
	}
	capability := run.ResolvedConfig.Features.BrowserCapability
	receipt := browserGrantReceipt(capability)
	if receipt == "" || browsercapability.Validate(*capability) != nil || capability.Mode != browsercapability.ModeManaged {
		return browserTargetAuthorization{}, errBrowserTargetRun
	}
	permissions := capability.Permissions
	// The workspace adapter does not inherit browser session privileges. In
	// particular an approval-required profile cannot be used as a raw grant.
	if !permissions.Control || permissions.Level == browsercapability.ProfileObserve ||
		len(permissions.AllowedOrigins) == 0 || len(permissions.RequireApprovalFor) != 0 {
		return browserTargetAuthorization{}, errBrowserTargetRun
	}
	if role, ok := selectBrowserResourceRole(*capability, string(run.ResolvedConfig.RunnerType), browsercapability.ResourceRoleSession); !ok || role != browsercapability.ResourceRoleSession {
		return browserTargetAuthorization{}, errBrowserTargetRun
	}
	deadline := run.StartedAt.Add(time.Duration(capability.Budget.SessionMinutes) * time.Minute)
	if expiry := run.InteractiveInvocationStartedAt.Add(runidentity.DefaultTTL); expiry.Before(deadline) {
		deadline = expiry
	}
	if run.OwnerExpiresAt != nil && run.OwnerExpiresAt.Before(deadline) {
		deadline = *run.OwnerExpiresAt
	}
	if !deadline.After(now) {
		return browserTargetAuthorization{}, errBrowserTargetRun
	}
	owner := sha256.Sum256([]byte(run.OwnerSubject))
	return browserTargetAuthorization{
		TargetID: targetID, RunID: run.ID, OwnerKey: hex.EncodeToString(owner[:]), GrantReceipt: receipt,
		ProfileID: permissions.ProfileID, AllowedOrigins: permissions.AllowedOrigins, View: permissions.View,
		MaxActions: capability.Budget.Actions, MaxBytes: capability.Budget.Bytes, ExpiresAt: deadline.UTC(),
		InvocationStartedAt: run.InteractiveInvocationStartedAt.UTC(),
	}, nil
}
