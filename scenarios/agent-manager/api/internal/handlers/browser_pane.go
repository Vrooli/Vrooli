package handlers

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
)

const browserPaneDelegatorScope = "agent-manager:browser-pane.delegate"

var BrowserPaneDelegatorRole = principalrole.NewRole("scenario-authenticator:agent-manager", browserPaneDelegatorScope,
	"agent-manager", "-browser-pane-delegator", "Web Console browser pane delegator")

func isBrowserPaneDelegator(principal identity.Principal) bool {
	source, err := BrowserPaneDelegatorRole.Source(principal)
	return err == nil && source == "web-console"
}

// BrowserPaneReceiptIssuer is the server-to-server Device Control boundary. Device Control must
// independently resolve the supplied session selector against its live broker
// and bind the result to this run, grant, profile and requested role.
type BrowserPaneReceiptIssuer interface {
	IssueBrowserPaneReceipt(context.Context, uuid.UUID, string, string, string, string) (BrowserPaneReceipt, error)
	IssueBrowserPaneReceiptUntil(context.Context, uuid.UUID, string, string, string, string, time.Time) (BrowserPaneReceipt, error)
	ListBrowserPaneSessions(context.Context, uuid.UUID, string, string) ([]BrowserPaneSession, error)
}

type browserPaneControlReader interface {
	CurrentBrowserPaneControl(orchestration.BrowserPaneControlBinding) (orchestration.BrowserPaneControlYield, bool)
}

func paneControlBinding(run *domain.Run, owner, thread, session string) orchestration.BrowserPaneControlBinding {
	c := run.ResolvedConfig.Features.BrowserCapability
	binding := orchestration.BrowserPaneControlBinding{RunID: run.ID, OwnerSubject: owner, WebConsoleSessionID: run.WebConsoleSessionID,
		ThreadID: thread, BrowserSessionID: session, GrantReceipt: c.GrantReceipt, ProfileID: c.Permissions.ProfileID}
	if run.ExecutionMode == domain.ExecutionModeAttached {
		binding.AttachedLeaseID = run.HarnessSessionID
	}
	return binding
}

func (h *Handler) currentPaneControl(binding orchestration.BrowserPaneControlBinding) (orchestration.BrowserPaneControlYield, bool) {
	reader, ok := h.svc.RunService.(browserPaneControlReader)
	if !ok {
		return orchestration.BrowserPaneControlYield{}, false
	}
	return reader.CurrentBrowserPaneControl(binding)
}

type BrowserPaneControlOwner interface {
	ConfirmBrowserPaneControl(orchestration.BrowserPaneControlBinding, string, time.Time) error
	YieldBrowserPaneControl(context.Context, orchestration.BrowserPaneControlBinding) (orchestration.BrowserPaneControlYield, error)
	ReturnBrowserPaneControl(context.Context, orchestration.BrowserPaneControlBinding, string) error
}

// browserPaneRunLookup is implemented by the orchestration owner using its
// repository's Web Console session index. Keeping the selector here narrow
// prevents browser discovery from scanning a capped, user-facing run list.
type browserPaneRunLookup interface {
	ListRunsByWebConsoleThread(context.Context, string, string) ([]*domain.Run, error)
}

type paneDiscovery interface {
	ListBrowserPaneRuns(context.Context, string, string) ([]*domain.Run, error)
}

// The dedicated Web Console service verifies the human against the live
// session and pins the native thread in the opaque pane handle. Attached
// launchers have a different lease ID and may lack delegated agent scopes.
// ListBrowserPaneRuns verifies their process lease against this exact session.
// This assertion identifies the human and never grants authority to the agent.
func paneMatches(run *domain.Run, owner, session, thread string, delegated bool) bool {
	if run == nil || run.WebConsoleSessionID != session || run.ResolvedConfig == nil || run.ResolvedConfig.Features.BrowserCapability == nil {
		return false
	}
	if delegated && run.ExecutionMode == domain.ExecutionModeAttached {
		return run.Status == domain.RunStatusRunning && run.HarnessSessionID != "" && (run.OwnerSubject == "" || run.OwnerSubject == owner)
	}
	return run.OwnerSubject == owner && orchestration.BrowserPaneThread(run) == thread
}

func uniquePaneRun(runs []*domain.Run, owner, session, thread string, delegated bool) (*domain.Run, bool) {
	var selected *domain.Run
	for _, run := range runs {
		if !paneMatches(run, owner, session, thread, delegated) || (run.Status != domain.RunStatusRunning && !orchestration.BrowserPaneParked(run, time.Now())) {
			continue
		}
		if selected != nil {
			return nil, false
		}
		selected = run
	}
	return selected, true
}

type BrowserPaneSession struct {
	UserSelected     bool   `json:"user_selected,omitempty"`
	Controller       bool   `json:"controller,omitempty"`
	SessionID        string `json:"session_id"`
	Mode             string `json:"mode"`
	ExclusiveControl bool   `json:"-"`
	CanControl       bool   `json:"can_control"`
}

type BrowserPaneReceipt struct {
	SessionID    string    `json:"session_id"`
	Role         string    `json:"role"`
	Receipt      string    `json:"receipt"`
	YieldReceipt string    `json:"yield_receipt,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
}

type browserPaneResolveRequest struct {
	Resume              bool   `json:"resume,omitempty"`
	RunID               string `json:"run_id"`
	WebConsoleSessionID string `json:"web_console_session_id"`
	ThreadID            string `json:"thread_id"`
	SessionID           string `json:"session_id"`
	Role                string `json:"role"`
	OwnerSubject        string `json:"owner_subject,omitempty"`
	YieldReceipt        string `json:"yield_receipt,omitempty"`
}

type browserPaneListRequest struct {
	Purpose             string  `json:"purpose,omitempty"`
	ExpectedRunID       *string `json:"expected_run_id,omitempty"`
	WebConsoleSessionID string  `json:"web_console_session_id"`
	ThreadID            string  `json:"thread_id"`
	OwnerSubject        string  `json:"owner_subject,omitempty"`
}

// The Web Console requires one unambiguous target. Prefer active shared
// previews, keeping managed sessions available when no tab is shared.
func (h *Handler) sharedPaneSessions(ctx context.Context, runID uuid.UUID, c *browsercapability.Capability) ([]BrowserPaneSession, error) {
	if !c.SelectedTabBrowser || c.Mode != browsercapability.ModeManaged {
		return nil, nil
	}
	tab := browsercapability.ForMode(c, browsercapability.ModeAttached)
	if tab.Mode != browsercapability.ModeAttached {
		return nil, nil
	}
	sessions, err := h.browserPaneReceipts.ListBrowserPaneSessions(ctx, runID, tab.GrantReceipt, tab.Permissions.ProfileID)
	for i := range sessions {
		sessions[i].CanControl = sessions[i].CanControl && sessions[i].ExclusiveControl && sessions[i].Mode == string(browsercapability.SessionProfileUserAttached)
	}
	return sessions, err
}

// ListBrowserPaneSessions discovers sessions only inside the one exact, running
// human-owned run. Device Control independently filters its live broker by that run grant.
func (h *Handler) ListBrowserPaneSessions(w http.ResponseWriter, r *http.Request) {
	h.browserPaneDiscovery(w, r, false)
}

func (h *Handler) PairBrowserPane(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	h.browserPaneDiscovery(w, r, true)
}

func (h *Handler) browserPaneDiscovery(w http.ResponseWriter, r *http.Request, pair bool) {
	if h == nil || h.svc.RunService == nil || h.browserPaneReceipts == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pane_authority_unavailable"})
		return
	}
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !principal.IsVerified() {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "verified_pane_caller_required"})
		return
	}
	owner := ""
	if principal.Kind == identity.ActorHuman {
		if _, err := authn.RequireIndependentHuman(r.Context()); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "independent_human_required"})
			return
		}
		if _, err := authn.RequireCapability(r.Context(), "agent-manager:write"); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_capability_required"})
			return
		}
		owner = principal.Subject
	} else if principal.Kind == identity.ActorService && isBrowserPaneDelegator(principal) {
		if _, err := authn.RequireCapability(r.Context(), browserPaneDelegatorScope); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_delegation_scope_required"})
			return
		}
	} else {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_caller_refused"})
		return
	}
	var body browserPaneListRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	// Checking which run is active does not grant permission to open
	// long-lived personal tabs. Only the opted-in host relay requests one.
	if body.Purpose != "" && (!pair || body.Purpose != "agent-tab" || body.ExpectedRunID == nil || principal.Kind != identity.ActorService) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_browser_pairing_purpose"})
		return
	}
	body.WebConsoleSessionID = strings.TrimSpace(body.WebConsoleSessionID)
	body.ThreadID = strings.TrimSpace(body.ThreadID)
	if principal.Kind == identity.ActorService {
		owner = strings.TrimSpace(body.OwnerSubject)
	} else if strings.TrimSpace(body.OwnerSubject) != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "owner_subject_not_accepted"})
		return
	}
	if body.WebConsoleSessionID == "" || body.ThreadID == "" || owner == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_browser_pane_selector"})
		return
	}
	lookup, ok := h.svc.RunService.(paneDiscovery)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pane_run_lookup_unavailable"})
		return
	}
	runs, err := lookup.ListBrowserPaneRuns(r.Context(), body.WebConsoleSessionID, body.ThreadID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pane_run_lookup_unavailable"})
		return
	}
	selected, unique := uniquePaneRun(runs, owner, body.WebConsoleSessionID, body.ThreadID, principal.Kind == identity.ActorService)
	if !unique {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "ambiguous_browser_pane_run"})
		return
	}
	if selected == nil || (selected.Status != domain.RunStatusRunning && (pair || body.ExpectedRunID != nil)) {
		// This authenticated, exact-thread lookup had no eligible running run.
		// Signal terminal/unavailable run state distinctly so clients can remove
		// reconnect actions that depend on a cached pane selector.
		writeJSON(w, http.StatusGone, map[string]string{"error": "browser_run_not_active"})
		return
	}
	if body.ExpectedRunID != nil && *body.ExpectedRunID != selected.ID.String() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "browser_pane_run_mismatch"})
		return
	}
	capability := selected.ResolvedConfig.Features.BrowserCapability
	if !capability.Enabled || strings.TrimSpace(capability.GrantReceipt) == "" || strings.TrimSpace(capability.Permissions.ProfileID) == "" || !capability.Permissions.View {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_permission_refused"})
		return
	}
	if pair {
		tab := browsercapability.ForMode(capability, browsercapability.ModeAttached)
		if !capability.SelectedTabBrowser || tab.Mode != browsercapability.ModeAttached {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "selected_tab_permission_refused"})
			return
		}
		issuer, ok := h.browserPaneReceipts.(interface {
			PairBrowserPane(context.Context, uuid.UUID, string, string, string, bool, string) (panePairing, error)
		})
		if !ok {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pairing_unavailable"})
			return
		}
		var token string
		if provider, ok := lookup.(interface{ BrowserPaneIdentity(*domain.Run) string }); ok {
			token = provider.BrowserPaneIdentity(selected)
		}
		// Selected-tab approvals and opted-in hosts both pin the active run.
		dedicated := body.Purpose == "agent-tab"
		result, err := issuer.PairBrowserPane(r.Context(), selected.ID, tab.GrantReceipt, tab.Permissions.ProfileID, token, dedicated, owner)
		if err == errNoPendingPairing {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "no_pending_browser_pairing"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pairing_unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	sessions, err := h.sharedPaneSessions(r.Context(), selected.ID, capability)
	if err == nil && len(sessions) == 0 {
		sessions, err = h.browserPaneReceipts.ListBrowserPaneSessions(r.Context(), selected.ID, capability.GrantReceipt, capability.Permissions.ProfileID)
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pane_session_lookup_unavailable"})
		return
	}
	for index := range sessions {
		sessions[index].CanControl = sessions[index].CanControl && capability.Permissions.Control && (selected.ExecutionMode.Normalized() == domain.ExecutionModeInteractive ||
			(principal.Kind == identity.ActorService && selected.ExecutionMode == domain.ExecutionModeAttached && sessions[index].ExclusiveControl))
		if sessions[index].CanControl {
			_, sessions[index].Controller = h.currentPaneControl(paneControlBinding(selected, owner, body.ThreadID, sessions[index].SessionID))
		}
	}
	if selected.Status == domain.RunStatusParked {
		// Only the tab that parked this exact turn can be resumed.
		active := sessions[:0]
		for _, session := range sessions {
			if session.Controller {
				active = append(active, session)
			}
		}
		sessions = active
	}
	writeJSON(w, http.StatusOK, map[string]any{"run_id": selected.ID.String(), "thread_id": body.ThreadID, "sessions": sessions})
}

// ResolveBrowserPane exchanges a human-owned Web Console/run/thread tuple for
// a short-lived Device Control-owned stream receipt. Browser-supplied values are selectors
// only: AM proves ownership and saved permissions, then Device Control attests the active
// session/lease. Neither raw grant nor lease identity is returned to the client.
func (h *Handler) ResolveBrowserPane(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.svc.RunService == nil || h.browserPaneReceipts == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pane_authority_unavailable"})
		return
	}
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !principal.IsVerified() {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "verified_pane_caller_required"})
		return
	}
	ownerSubject := ""
	if principal.Kind == identity.ActorHuman {
		if _, err := authn.RequireIndependentHuman(r.Context()); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "independent_human_required"})
			return
		}
		if _, err := authn.RequireCapability(r.Context(), "agent-manager:write"); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_capability_required"})
			return
		}
		ownerSubject = principal.Subject
	} else if principal.Kind == identity.ActorService && isBrowserPaneDelegator(principal) {
		if _, err := authn.RequireCapability(r.Context(), browserPaneDelegatorScope); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_delegation_scope_required"})
			return
		}
	} else {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_caller_refused"})
		return
	}
	var request browserPaneResolveRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	if principal.Kind == identity.ActorService {
		ownerSubject = strings.TrimSpace(request.OwnerSubject)
		if ownerSubject == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "owner_subject_required"})
			return
		}
	} else if strings.TrimSpace(request.OwnerSubject) != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "owner_subject_not_accepted"})
		return
	}
	request.RunID = strings.TrimSpace(request.RunID)
	request.WebConsoleSessionID = strings.TrimSpace(request.WebConsoleSessionID)
	request.ThreadID = strings.TrimSpace(request.ThreadID)
	request.SessionID = strings.TrimSpace(request.SessionID)
	request.Role = strings.TrimSpace(request.Role)
	runID, err := uuid.Parse(request.RunID)
	if err != nil || request.WebConsoleSessionID == "" || request.ThreadID == "" || request.SessionID == "" || (request.Role != "observe" && request.Role != "control") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_browser_pane_selector"})
		return
	}
	run, err := readBrowserRun(h.svc.RunService, r.Context(), runID)
	activeForRole := run != nil && run.Status == domain.RunStatusRunning
	if request.Role == "observe" && orchestration.BrowserPaneParked(run, time.Now()) {
		activeForRole = true
	}
	delegatedAttachment := principal.Kind == identity.ActorService && request.Role == "observe" && run != nil && run.ExecutionMode == domain.ExecutionModeAttached
	if delegatedAttachment && err == nil {
		// Repeat discovery at issue time to reject stale or ambiguous leases.
		lookup, ok := h.svc.RunService.(paneDiscovery)
		run = nil
		if ok {
			var runs []*domain.Run
			runs, err = lookup.ListBrowserPaneRuns(r.Context(), request.WebConsoleSessionID, request.ThreadID)
			run, _ = uniquePaneRun(runs, ownerSubject, request.WebConsoleSessionID, request.ThreadID, true)
		}
	}
	if err != nil || !activeForRole || !paneMatches(run, ownerSubject, request.WebConsoleSessionID, request.ThreadID, delegatedAttachment) || run.ID != runID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_run_binding_refused"})
		return
	}
	capability := run.ResolvedConfig.Features.BrowserCapability
	if !capability.Enabled || strings.TrimSpace(capability.GrantReceipt) == "" || strings.TrimSpace(capability.Permissions.ProfileID) == "" || !capability.Permissions.View || (request.Role == "control" && (!capability.Permissions.Control || (run.ApprovalState != "" && run.ApprovalState != domain.ApprovalStateNone))) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_permission_refused"})
		return
	}
	if request.Role == "control" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser control requires the exclusive yield route"})
		return
	}
	// Resolve the session's profile from Device Control again. A client cannot choose a
	// different profile or substitute another tab for a cached session ID.
	shared, err := h.sharedPaneSessions(r.Context(), runID, capability)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pane_session_lookup_unavailable"})
		return
	}
	profileID := capability.Permissions.ProfileID
	for _, session := range shared {
		if session.SessionID == request.SessionID {
			profileID = browsercapability.SelectedTabProfileID
			break
		}
	}
	// A passive observer or a stale phone cannot release another private
	// step. Only the server holding this exact yield may request the rotation.
	held, active := h.currentPaneControl(paneControlBinding(run, ownerSubject, request.ThreadID, request.SessionID))
	if request.Resume || active != (request.YieldReceipt != "") ||
		(active && subtle.ConstantTimeCompare([]byte(held.Receipt), []byte(request.YieldReceipt)) != 1) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "browser_private_step_active"})
		return
	}
	var issued BrowserPaneReceipt
	if active {
		issued, err = h.browserPaneReceipts.IssueBrowserPaneReceiptUntil(r.Context(), runID, capability.GrantReceipt, profileID, request.SessionID, request.Role, held.ExpiresAt)
	} else {
		issued, err = h.browserPaneReceipts.IssueBrowserPaneReceipt(r.Context(), runID, capability.GrantReceipt, profileID, request.SessionID, request.Role)
	}
	if err != nil || issued.SessionID != request.SessionID || issued.Role != request.Role || strings.TrimSpace(issued.Receipt) == "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_session_refused"})
		return
	}
	writeJSON(w, http.StatusOK, issued)
}

func (h *Handler) controlRun(ctx context.Context, id uuid.UUID, owner string, req browserPaneResolveRequest) (*domain.Run, string) {
	run, err := h.svc.RunService.GetRun(ctx, id)
	if err != nil || run == nil || run.ID != id {
		return nil, ""
	}
	if run.ExecutionMode == domain.ExecutionModeAttached {
		principal, _ := identity.PrincipalFromContext(ctx)
		lookup, ok := h.svc.RunService.(paneDiscovery)
		if !ok || principal.Kind != identity.ActorService {
			return nil, ""
		}
		runs, err := lookup.ListBrowserPaneRuns(ctx, req.WebConsoleSessionID, req.ThreadID)
		selected, unique := uniquePaneRun(runs, owner, req.WebConsoleSessionID, req.ThreadID, true)
		if err != nil || !unique || selected == nil || selected.ID != id || selected.ExecutionMode != domain.ExecutionModeAttached || selected.HarnessSessionID != run.HarnessSessionID {
			return nil, ""
		}
		return selected, selected.HarnessSessionID
	}
	if run.ExecutionMode.Normalized() != domain.ExecutionModeInteractive || run.OwnerSubject != owner || run.WebConsoleSessionID != req.WebConsoleSessionID || run.SessionID != req.ThreadID || run.ResolvedConfig == nil || run.ResolvedConfig.Features.BrowserCapability == nil {
		return nil, ""
	}
	return run, ""
}

// YieldBrowserPaneControl stops the exact interactive turn through AM's park
// owner before Device Control grants the human's control stream. The yield receipt is
// returned only to Web Console's server-side resolver, never to its browser.
func (h *Handler) YieldBrowserPaneControl(w http.ResponseWriter, r *http.Request) {
	request, ownerSubject, ok := h.browserPaneRequest(w, r, true)
	if !ok {
		return
	}
	if h == nil || h.svc.RunService == nil || h.browserPaneReceipts == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pane_authority_unavailable"})
		return
	}
	if request.Role != "control" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "browser_control_role_required"})
		return
	}
	runID, _ := uuid.Parse(request.RunID)
	run, leaseID := h.controlRun(r.Context(), runID, ownerSubject, request)
	if run == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_run_binding_refused"})
		return
	}
	capability := run.ResolvedConfig.Features.BrowserCapability
	if !capability.Enabled || !capability.Permissions.View || !capability.Permissions.Control || strings.TrimSpace(capability.GrantReceipt) == "" || strings.TrimSpace(capability.Permissions.ProfileID) == "" || (run.ApprovalState != "" && run.ApprovalState != domain.ApprovalStateNone) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_permission_refused"})
		return
	}
	// AM binds yield and return to the persisted run profile. Only the Device Control
	// receipt uses the selected tab projection, verified live before parking.
	profileID := capability.Permissions.ProfileID
	sessions, err := h.sharedPaneSessions(r.Context(), runID, capability)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_pane_session_lookup_unavailable"})
		return
	}
	if len(sessions) > 0 {
		profileID = browsercapability.SelectedTabProfileID
	} else if leaseID != "" || capability.Mode == browsercapability.ModeAttached {
		sessions, err = h.browserPaneReceipts.ListBrowserPaneSessions(r.Context(), runID, capability.GrantReceipt, profileID)
	}
	if len(sessions) > 0 || leaseID != "" || capability.Mode == browsercapability.ModeAttached {
		supported := false
		for _, session := range sessions {
			if session.SessionID == request.SessionID && session.CanControl && session.ExclusiveControl {
				supported = true
			}
		}
		if err != nil || !supported {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "exclusive_browser_control_unavailable"})
			return
		}
	}
	controlOwner, ok := h.svc.RunService.(BrowserPaneControlOwner)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_control_owner_unavailable"})
		return
	}
	binding := paneControlBinding(run, ownerSubject, request.ThreadID, request.SessionID)
	var yield orchestration.BrowserPaneControlYield
	if request.Resume {
		var active bool
		yield, active = h.currentPaneControl(binding)
		if !active {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "browser_control_no_longer_active"})
			return
		}
	} else {
		yield, err = controlOwner.YieldBrowserPaneControl(r.Context(), binding)
	}
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "browser_control_yield_refused"})
		return
	}
	issued, err := h.browserPaneReceipts.IssueBrowserPaneReceiptUntil(r.Context(), runID, capability.GrantReceipt, profileID, request.SessionID, "control", yield.ExpiresAt)
	if err != nil || issued.SessionID != request.SessionID || issued.Role != "control" || strings.TrimSpace(issued.Receipt) == "" || issued.ExpiresAt.IsZero() || issued.ExpiresAt.After(yield.ExpiresAt) {
		// A receipt cannot be delivered without matching Device Control lease proof. Return
		// the exact AM run immediately; its bounded timeout remains the backstop.
		if !yield.Reused {
			_ = controlOwner.ReturnBrowserPaneControl(context.Background(), binding, yield.Receipt)
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_control_receipt_unavailable"})
		return
	}
	if controlOwner.ConfirmBrowserPaneControl(binding, yield.Receipt, issued.ExpiresAt) != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "browser_control_yield_refused"})
		return
	}
	issued.YieldReceipt = yield.Receipt
	writeJSON(w, http.StatusOK, issued)
}

// ReturnBrowserPaneControl is called by the same-origin Web Console owner only
// after Device Control has replaced the control stream cookie with observe and connected
// the observer stream. The opaque yield receipt binds the exact human/run/
// thread/session/profile; WakeRun restores only the same persisted run.
func (h *Handler) ReturnBrowserPaneControl(w http.ResponseWriter, r *http.Request) {
	request, ownerSubject, ok := h.browserPaneRequest(w, r, true)
	if !ok {
		return
	}
	if h == nil || h.svc.RunService == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_control_owner_unavailable"})
		return
	}
	if strings.TrimSpace(request.YieldReceipt) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "browser_control_yield_receipt_required"})
		return
	}
	if request.Role != "observe" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "browser_observer_stream_required_before_return"})
		return
	}
	runID, _ := uuid.Parse(request.RunID)
	run, _ := h.controlRun(r.Context(), runID, ownerSubject, request)
	if run == nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_run_binding_refused"})
		return
	}
	capability := (*browsercapability.Capability)(nil)
	if run.ResolvedConfig != nil {
		capability = run.ResolvedConfig.Features.BrowserCapability
	}
	if capability == nil || !capability.Enabled || !capability.Permissions.Control || strings.TrimSpace(capability.Permissions.ProfileID) == "" || strings.TrimSpace(capability.GrantReceipt) == "" || (run.ApprovalState != "" && run.ApprovalState != domain.ApprovalStateNone) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_permission_refused"})
		return
	}
	controlOwner, ok := h.svc.RunService.(BrowserPaneControlOwner)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "browser_control_owner_unavailable"})
		return
	}
	binding := paneControlBinding(run, ownerSubject, request.ThreadID, request.SessionID)
	if err := controlOwner.ReturnBrowserPaneControl(r.Context(), binding, request.YieldReceipt); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "browser_control_return_refused"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"returned": true})
}

func (h *Handler) browserPaneRequest(w http.ResponseWriter, r *http.Request, allowOwnerFromService bool) (browserPaneResolveRequest, string, bool) {
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !principal.IsVerified() {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "verified_pane_caller_required"})
		return browserPaneResolveRequest{}, "", false
	}
	owner := ""
	if principal.Kind == identity.ActorHuman {
		if _, err := authn.RequireIndependentHuman(r.Context()); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "independent_human_required"})
			return browserPaneResolveRequest{}, "", false
		}
		if _, err := authn.RequireCapability(r.Context(), "agent-manager:write"); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_capability_required"})
			return browserPaneResolveRequest{}, "", false
		}
		owner = principal.Subject
	} else if principal.Kind != identity.ActorService || !isBrowserPaneDelegator(principal) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_caller_refused"})
		return browserPaneResolveRequest{}, "", false
	} else if _, err := authn.RequireCapability(r.Context(), browserPaneDelegatorScope); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_pane_delegation_scope_required"})
		return browserPaneResolveRequest{}, "", false
	}
	var request browserPaneResolveRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return browserPaneResolveRequest{}, "", false
	}
	if principal.Kind == identity.ActorService && allowOwnerFromService {
		owner = strings.TrimSpace(request.OwnerSubject)
	} else if strings.TrimSpace(request.OwnerSubject) != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "owner_subject_not_accepted"})
		return browserPaneResolveRequest{}, "", false
	}
	request.RunID = strings.TrimSpace(request.RunID)
	request.WebConsoleSessionID = strings.TrimSpace(request.WebConsoleSessionID)
	request.ThreadID = strings.TrimSpace(request.ThreadID)
	request.SessionID = strings.TrimSpace(request.SessionID)
	request.Role = strings.TrimSpace(request.Role)
	if _, err := uuid.Parse(request.RunID); err != nil || request.WebConsoleSessionID == "" || request.ThreadID == "" || request.SessionID == "" || owner == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_browser_pane_selector"})
		return browserPaneResolveRequest{}, "", false
	}
	return request, owner, true
}

// RegisterPrivateBrowserViewer is mounted exclusively on Web Console's
// verified IPC listener. Its peer identity comes from the transport, never
// a request header. The public routes retain their own token verification.
func (h *Handler) RegisterPrivateBrowserViewer(mux *http.ServeMux) {
	role := BrowserPaneDelegatorRole
	bind := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
				http.Error(w, "unexpected caller credentials", http.StatusBadRequest)
				return
			}
			peer := identity.Principal{Kind: identity.ActorService, Source: identity.SourcePersonalLocal, Subject: role.Principal("web-console"), Verified: true, Audience: role.Audience, Scopes: []string{role.Scope}}
			next(w, r.WithContext(identity.WithPrincipal(r.Context(), peer)))
		}
	}
	mux.HandleFunc("POST /api/v1/browser/pane/pair", bind(h.PairBrowserPane))
	mux.HandleFunc("POST /api/v1/browser/pane/sessions", bind(h.ListBrowserPaneSessions))
	mux.HandleFunc("POST /api/v1/browser/pane/yield", bind(h.YieldBrowserPaneControl))
	mux.HandleFunc("POST /api/v1/browser/pane/return", bind(h.ReturnBrowserPaneControl))
	mux.HandleFunc("POST /api/v1/browser/pane/resolve", bind(h.ResolveBrowserPane))
}
