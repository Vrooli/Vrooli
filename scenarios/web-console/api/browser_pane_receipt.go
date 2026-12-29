package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"web-console/internal/sessionstore"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/api-core/workspaceipc"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

var webConsoleBrowserPaneRole = principalrole.NewRole("scenario-authenticator:agent-manager", "agent-manager:browser-pane.delegate",
	"agent-manager", "-browser-pane-delegator", "browser pane delegator")

type paneReceiptIssueRequest struct {
	Resume              bool   `json:"resume,omitempty"`
	RunID               string `json:"run_id"`
	WebConsoleSessionID string `json:"web_console_session_id"`
	ThreadID            string `json:"thread_id"`
	SessionID           string `json:"session_id"`
	Role                string `json:"role"`
	OwnerSubject        string `json:"owner_subject"`
	YieldReceipt        string `json:"yield_receipt,omitempty"`
}

type paneReceiptIssueResponse struct {
	SessionID    string    `json:"session_id"`
	Role         string    `json:"role"`
	Receipt      string    `json:"receipt"`
	YieldReceipt string    `json:"yield_receipt,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
}

type paneSessionSummary struct {
	ManagedExtensions map[string]string `json:"managed_extensions,omitzero"`
	Handle            string            `json:"pane_handle"`
	Mode              string            `json:"mode"`
	CanControl        bool              `json:"can_control"`
	Controller        bool              `json:"controller,omitempty"`
}
type paneSessionListResponse struct {
	Sessions    []paneSessionSummary `json:"sessions"`
	RunFinished bool                 `json:"run_finished,omitempty"`
}
type paneSessionInternal struct {
	ManagedExtensions map[string]string `json:"managed_extensions,omitzero"`
	UserSelected      bool              `json:"user_selected,omitempty"`
	SessionID         string            `json:"session_id"`
	Mode              string            `json:"mode"`
	CanControl        bool              `json:"can_control"`
	Controller        bool              `json:"controller,omitempty"`
}
type paneSessionInternalResponse struct {
	RunID    string                `json:"run_id"`
	ThreadID string                `json:"thread_id"`
	Sessions []paneSessionInternal `json:"sessions"`
}
type paneHandleRecord struct {
	Resume                                                bool
	WebSessionID, Owner, RunID, ThreadID, SessionID, Mode string
	CanControl                                            bool
	YieldReceipt                                          string
	ControlIssuePending                                   bool
	Expires                                               time.Time
}
type paneReceiptGrant struct{ SessionID, Receipt string }

type browserPaneReceiptResolver interface {
	Issue(context.Context, string, string, string, string) (string, error)
	List(context.Context, string) (paneSessionListResponse, error)
	IssueHandle(context.Context, string, string, bool) (paneReceiptGrant, error)
	ReturnHandle(context.Context, string) error
}

// A rejected service exchange is a deployment problem, independent of the
// human who owns this conversation. Keep credential and upstream details private.
var errPaneDelegation = errors.New("browser pane delegation unavailable")
var errPaneDiscovery = errors.New("browser pane discovery unavailable")

func browserPaneSessionsHandler(resolver browserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := paneSessionID(w, r, "browser_pane.sessions")
		if !ok {
			return
		}
		result, err := resolver.List(r.Context(), id)
		if errors.Is(err, errPaneDelegation) {
			writeRequestCatalogFailure(w, r, "browser_pane.delegation", "dependency_unavailable", "Browser viewing is not configured. Ask the workspace operator to check browser service permissions.", err)
			return
		}
		if errors.Is(err, errPaneDiscovery) {
			writeRequestCatalogFailure(w, r, "browser_pane.discovery", "dependency_unavailable", "The browser service could not check this conversation. Retry shortly.", err)
			return
		}
		if err != nil {
			writeRequestCatalogFailure(w, r, "browser_pane.sessions", "permission_denied", "The browser session is not available to this caller", err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func browserPaneReturnHandler(resolver browserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Handle string `json:"pane_handle"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			writeRequestBodyError(w, r, "browser_pane.return", err)
			return
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			if err == nil {
				err = errors.New("request body contains multiple JSON values")
			}
			writeRequestBodyError(w, r, "browser_pane.return", err)
			return
		}
		if !validBrowserPaneHandle(body.Handle) {
			writeRequestCatalogFailure(w, r, "browser_pane.return", "invalid_argument", "The browser pane handle is invalid", errors.New("pane_handle is invalid"))
			return
		}
		if err := resolver.ReturnHandle(r.Context(), body.Handle); err != nil {
			writeRequestCatalogFailure(w, r, "browser_pane.return", "permission_denied", "Browser control cannot be returned by this caller", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"returned": true})
	}
}

type webConsoleBrowserPaneReceiptResolver struct {
	hosts     *chromeHosts
	store     sessionstore.Store
	resolve   func(context.Context) (string, error)
	client    *http.Client
	private   *http.Client
	tokens    *servicetoken.Tokens
	handlesMu sync.Mutex
	handles   map[string]paneHandleRecord
}

func newWebConsoleBrowserPaneReceiptResolver(store sessionstore.Store) *webConsoleBrowserPaneReceiptResolver {
	credential := func(ctx context.Context) (string, error) {
		authority, err := credentialauthority.Default()
		if err != nil {
			return "", err
		}
		id, err := credentialauthority.ParseIdentity(webConsoleBrowserPaneRole.CredentialIdentity("web-console"))
		if err != nil {
			return "", err
		}
		return authority.Require(id, "credential")
	}
	return &webConsoleBrowserPaneReceiptResolver{private: workspaceipc.PrivateClient("agent-manager", "web-console", 8*time.Second), store: store, handles: make(map[string]paneHandleRecord), resolve: func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "agent-manager")
	}, client: &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns: 8, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 5 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		tokens: webConsoleBrowserPaneRole.NewTokens("web-console", credential)}
}

// A private renderer session is bound to the supervisor token's lifetime.
// Remote human identities must always supply a live expiry.
func validPaneHuman(p identity.Principal) bool {
	return p.IsHuman() && p.Source != identity.SourceUIFailOpen && ((p.ExpiresAt.IsZero() && p.Source == identity.SourcePersonalLocal) || time.Now().Before(p.ExpiresAt))
}

// Issue proves ownership through Web Console's live session store, derives the
// thread from that owner record, then calls AM with Web Console's dedicated
// service identity. No inbound bearer, thread assertion or owner header is
// forwarded. Device Control receipt material is returned only to the Web Console server.
func (r *webConsoleBrowserPaneReceiptResolver) Issue(ctx context.Context, webSessionID, runIDRaw, browserSessionID, role string) (string, error) {
	result, err := r.issue(ctx, webSessionID, runIDRaw, browserSessionID, role, paneHandleRecord{})
	return result.Receipt, err
}

func (r *webConsoleBrowserPaneReceiptResolver) issue(ctx context.Context, webSessionID, runIDRaw, browserSessionID, role string, record paneHandleRecord) (paneReceiptIssueResponse, error) {
	if r == nil || r.store == nil || r.resolve == nil || r.client == nil || r.tokens == nil {
		return paneReceiptIssueResponse{}, errors.New("browser pane owner unavailable")
	}
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !validPaneHuman(principal) {
		return paneReceiptIssueResponse{}, errors.New("browser pane human session is not verified")
	}
	meta, err := r.store.Get(ctx, webSessionID)
	if err != nil || meta.ID != webSessionID || strings.TrimSpace(meta.Owner) == "" || meta.Owner != principal.OwnerSubject() || meta.Status != sessionstore.StatusLive || !meta.ArchivedAt.IsZero() {
		return paneReceiptIssueResponse{}, errors.New("browser pane Web Console session is not live and human-owned")
	}
	threadID := strings.TrimSpace(meta.NativeThreadID)
	if threadID == "" {
		threadID = strings.TrimSpace(meta.AgentSessionID)
	}
	if threadID == "" {
		return paneReceiptIssueResponse{}, errors.New("browser pane session has no owner-recorded thread")
	}
	if _, err := uuid.Parse(strings.TrimSpace(runIDRaw)); err != nil || browserSessionID == "" || (role != "observe" && role != "control") {
		return paneReceiptIssueResponse{}, errors.New("browser pane selector is invalid")
	}
	payload, err := json.Marshal(paneReceiptIssueRequest{RunID: runIDRaw, WebConsoleSessionID: webSessionID, ThreadID: threadID,
		SessionID: browserSessionID, Role: role, OwnerSubject: principal.OwnerSubject(), Resume: role == "control" && record.Resume, YieldReceipt: record.YieldReceipt})
	if err != nil {
		return paneReceiptIssueResponse{}, errors.New("Agent Manager pane request invalid")
	}

	path := "/api/v1/browser/pane/resolve"
	if role == "control" {
		path = "/api/v1/browser/pane/yield"

	}
	response, err := workspaceipc.PostJSON(ctx, r.private, r.client, r.resolve, r.tokens.Token, path, payload)
	if err != nil {
		return paneReceiptIssueResponse{}, errors.New("Agent Manager pane request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return paneReceiptIssueResponse{}, fmt.Errorf("Agent Manager refused browser pane (HTTP %d)", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (8<<10)+1))
	if err != nil || len(body) > 8<<10 {
		return paneReceiptIssueResponse{}, errors.New("Agent Manager pane response exceeded limit")
	}
	var result paneReceiptIssueResponse
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return paneReceiptIssueResponse{}, errors.New("Agent Manager pane response invalid")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return paneReceiptIssueResponse{}, errors.New("Agent Manager pane response has trailing data")
	}
	if result.SessionID != browserSessionID || result.Role != role || strings.TrimSpace(result.Receipt) == "" || (role == "control" && (strings.TrimSpace(result.YieldReceipt) == "" || result.ExpiresAt.IsZero())) {
		return paneReceiptIssueResponse{}, errors.New("Agent Manager pane response binding mismatch")
	}
	return result, nil
}

func (r *webConsoleBrowserPaneReceiptResolver) requestPane(ctx context.Context, webSessionID, path string) (*http.Response, string, string, error) {
	if r == nil || r.store == nil || r.resolve == nil || r.client == nil || r.tokens == nil {
		return nil, "", "", fmt.Errorf("%w: browser pane owner unavailable", errPaneDiscovery)
	}
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !validPaneHuman(principal) {
		return nil, "", "", errors.New("browser pane human session is not verified")
	}
	return r.requestBoundPane(ctx, webSessionID, path, principal.OwnerSubject(), "")
}

// The human route pins the verified owner. Agent launches pin the signed run
// instead. Both use the live store's owner and thread, rechecked by AM.
func (r *webConsoleBrowserPaneReceiptResolver) requestBoundPane(ctx context.Context, webSessionID, path, expectedOwner, expectedRun string) (*http.Response, string, string, error) {
	if expectedOwner == "" && expectedRun == "" {
		return nil, "", "", errors.New("missing browser binding")
	}
	meta, err := r.store.Get(ctx, webSessionID)
	if err != nil || meta.ID != webSessionID || strings.TrimSpace(meta.Owner) == "" || (expectedOwner != "" && meta.Owner != expectedOwner) || meta.Status != sessionstore.StatusLive || !meta.ArchivedAt.IsZero() {
		return nil, "", "", errors.New("browser pane Web Console session is not live and human-owned")
	}
	thread := strings.TrimSpace(meta.NativeThreadID)
	if thread == "" {
		thread = strings.TrimSpace(meta.AgentSessionID)
	}
	if thread == "" {
		return nil, "", "", errors.New("browser pane session has no owner-recorded thread")
	}
	binding := map[string]string{"web_console_session_id": webSessionID, "thread_id": thread, "owner_subject": meta.Owner}
	if expectedRun != "" {
		binding["expected_run_id"] = expectedRun
	}
	if path == "/api/v1/browser/pane/pair" && expectedOwner == "" {
		binding["purpose"] = "agent-tab"
	}
	payload, err := json.Marshal(binding)
	if err != nil {
		return nil, "", "", errors.New("Agent Manager pane request invalid")
	}
	response, err := workspaceipc.PostJSON(ctx, r.private, r.client, r.resolve, r.tokens.Token, path, payload)
	if errors.Is(err, workspaceipc.ErrServiceIdentity) {
		return nil, "", "", errPaneDelegation
	}
	if err != nil {
		return nil, "", "", fmt.Errorf("%w: Agent Manager pane request failed", errPaneDiscovery)
	}
	return response, thread, meta.Owner, nil
}

func (r *webConsoleBrowserPaneReceiptResolver) List(ctx context.Context, webSessionID string) (paneSessionListResponse, error) {
	response, thread, owner, err := r.requestPane(ctx, webSessionID, "/api/v1/browser/pane/sessions")
	if err != nil {
		return paneSessionListResponse{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusGone {
		log.Printf("browser_pane upstream=agent-manager private=%t status=%d", r.private != nil, response.StatusCode)
	}
	if response.StatusCode == http.StatusGone {
		// AM's exact owner/thread lookup confirms there is no longer a running
		// eligible run. Do not collapse this into generic authorization failure:
		// Web Console must remove the cached-handle reconnect affordance.
		return paneSessionListResponse{Sessions: []paneSessionSummary{}, RunFinished: true}, nil
	}
	if response.StatusCode == http.StatusUnauthorized {
		return paneSessionListResponse{}, errPaneDelegation
	}
	if response.StatusCode >= 500 || response.StatusCode == http.StatusTooManyRequests {
		return paneSessionListResponse{}, fmt.Errorf("%w: HTTP %d", errPaneDiscovery, response.StatusCode)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return paneSessionListResponse{}, fmt.Errorf("Agent Manager refused browser pane (HTTP %d)", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (16<<10)+1))
	if err != nil || len(body) > 16<<10 {
		return paneSessionListResponse{}, fmt.Errorf("%w: Agent Manager pane response exceeded limit", errPaneDiscovery)
	}
	var result paneSessionInternalResponse
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if dec.Decode(&result) != nil {
		return paneSessionListResponse{}, fmt.Errorf("%w: Agent Manager pane response invalid", errPaneDiscovery)
	}
	var trailing any
	if dec.Decode(&trailing) != io.EOF {
		return paneSessionListResponse{}, fmt.Errorf("%w: Agent Manager pane response has trailing data", errPaneDiscovery)
	}
	if result.ThreadID != thread || strings.TrimSpace(result.RunID) == "" || len(result.Sessions) > 64 {
		return paneSessionListResponse{}, errors.New("Agent Manager pane session binding mismatch")
	}
	if len(result.Sessions) > 0 {
		log.Printf("browser_pane discovery private=%t sessions=%d", r.private != nil, len(result.Sessions))
	}
	public := paneSessionListResponse{Sessions: make([]paneSessionSummary, 0, len(result.Sessions))}
	for _, session := range result.Sessions {
		if !validBrowserSessionSelector(session.SessionID) || strings.TrimSpace(session.Mode) == "" {
			return paneSessionListResponse{}, fmt.Errorf("%w: Agent Manager pane session invalid", errPaneDiscovery)
		}
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			return paneSessionListResponse{}, fmt.Errorf("%w: browser pane handle unavailable", errPaneDiscovery)
		}
		handle := hex.EncodeToString(raw)
		r.handlesMu.Lock()
		for key, cached := range r.handles {
			if cached.Expires.Before(time.Now()) {
				delete(r.handles, key)
			}
		}
		if len(r.handles) >= 2048 {
			r.handlesMu.Unlock()
			return paneSessionListResponse{}, fmt.Errorf("%w: browser pane handle capacity reached", errPaneDiscovery)
		}
		r.handles[handle] = paneHandleRecord{WebSessionID: webSessionID, Owner: owner, RunID: result.RunID, ThreadID: thread, SessionID: session.SessionID, Mode: session.Mode, CanControl: session.CanControl, Resume: session.Controller, Expires: time.Now().Add(2 * time.Minute)}
		r.handlesMu.Unlock()
		public.Sessions = append(public.Sessions, paneSessionSummary{ManagedExtensions: session.ManagedExtensions, Handle: handle, Mode: session.Mode, CanControl: session.CanControl, Controller: session.Controller})
	}
	r.hosts.confirmTab(chromeRun{ID: result.RunID, Session: webSessionID}, chromeDigest(owner), result.Sessions)
	return public, nil
}

// IssueHandle resolves a short-lived Web Console alias server-side. Neither
// browser/run IDs nor the one-use Device Control receipt cross the browser boundary.
func (r *webConsoleBrowserPaneReceiptResolver) IssueHandle(ctx context.Context, handle, role string, releaseControl bool) (paneReceiptGrant, error) {
	if role != "observe" && role != "control" {
		return paneReceiptGrant{}, errors.New("browser pane role is invalid")
	}
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !validPaneHuman(principal) {
		return paneReceiptGrant{}, errors.New("browser pane human session is not verified")
	}
	r.handlesMu.Lock()
	record, ok := r.handles[handle]
	if ok && !record.Expires.After(time.Now()) {
		delete(r.handles, handle)
		ok = false
	}
	r.handlesMu.Unlock()
	if !ok || record.Owner != principal.OwnerSubject() {
		return paneReceiptGrant{}, errors.New("browser pane handle is missing or expired")
	}
	// Neither an automatic observer nor a lost WebSocket can request a
	// release. Only the exact controller alias can carry the server-held yield.
	if releaseControl != (record.YieldReceipt != "") || (releaseControl && role != "observe") {
		return paneReceiptGrant{}, errors.New("browser control handback does not match this pane")
	}
	if role == "control" && !record.CanControl {
		return paneReceiptGrant{}, errors.New("browser pane controller permission is unavailable")
	}
	if role == "control" {
		// A control yield is a one-use handoff. Reserve this alias before the
		// owner call so concurrent clicks cannot issue overlapping yield receipts.
		r.handlesMu.Lock()
		current, exists := r.handles[handle]
		if !exists || current.RunID != record.RunID || current.SessionID != record.SessionID || current.Owner != record.Owner || !current.Expires.After(time.Now()) {
			r.handlesMu.Unlock()
			return paneReceiptGrant{}, errors.New("browser pane handle changed before control yield")
		}
		if current.ControlIssuePending || strings.TrimSpace(current.YieldReceipt) != "" {
			r.handlesMu.Unlock()
			return paneReceiptGrant{}, errors.New("browser pane control yield is already active")
		}
		current.ControlIssuePending = true
		r.handles[handle] = current
		r.handlesMu.Unlock()
		defer r.finishControlIssue(handle, record)
	}
	webSessionID := record.WebSessionID
	meta, err := r.store.Get(ctx, webSessionID)
	if err != nil || meta.ID != webSessionID || meta.Owner != principal.OwnerSubject() || meta.Status != sessionstore.StatusLive || !meta.ArchivedAt.IsZero() {
		return paneReceiptGrant{}, errors.New("browser pane Web Console session is not live and human-owned")
	}
	thread := strings.TrimSpace(meta.NativeThreadID)
	if thread == "" {
		thread = strings.TrimSpace(meta.AgentSessionID)
	}
	if thread != record.ThreadID {
		return paneReceiptGrant{}, errors.New("browser pane thread association changed")
	}
	issued, err := r.issue(ctx, webSessionID, record.RunID, record.SessionID, role, record)
	if err != nil {
		return paneReceiptGrant{}, err
	}
	if role == "control" {
		if strings.TrimSpace(issued.YieldReceipt) == "" || issued.ExpiresAt.IsZero() {
			return paneReceiptGrant{}, errors.New("Agent Manager did not return an exclusive control yield")
		}
		r.handlesMu.Lock()
		current, exists := r.handles[handle]
		if !exists || current.RunID != record.RunID || current.SessionID != record.SessionID || current.Owner != record.Owner || !current.Expires.After(time.Now()) {
			r.handlesMu.Unlock()
			return paneReceiptGrant{}, errors.New("browser pane handle changed during control yield")
		}
		current.YieldReceipt = issued.YieldReceipt
		current.Resume = false
		current.ControlIssuePending = false
		// A late takeover needs the full, newly verified controller lifetime.
		current.Expires = issued.ExpiresAt
		r.handles[handle] = current
		r.handlesMu.Unlock()
	}
	return paneReceiptGrant{SessionID: record.SessionID, Receipt: issued.Receipt}, nil
}

func (r *webConsoleBrowserPaneReceiptResolver) finishControlIssue(handle string, record paneHandleRecord) {
	r.handlesMu.Lock()
	defer r.handlesMu.Unlock()
	if current, exists := r.handles[handle]; exists && current.RunID == record.RunID && current.SessionID == record.SessionID && current.Owner == record.Owner && current.ControlIssuePending {
		current.ControlIssuePending = false
		r.handles[handle] = current
	}
}

// ReturnHandle resumes the exact parked run only after the stream proxy has
// attached the observer role, which rotates Device Control's one-use controller cookie.
func (r *webConsoleBrowserPaneReceiptResolver) ReturnHandle(ctx context.Context, handle string) error {
	if r == nil || r.store == nil || r.resolve == nil || r.client == nil || r.tokens == nil {
		return errors.New("browser pane owner unavailable")
	}
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !validPaneHuman(principal) {
		return errors.New("browser pane human session is not verified")
	}
	r.handlesMu.Lock()
	record, ok := r.handles[handle]
	if ok && (!record.Expires.After(time.Now()) || record.Owner != principal.OwnerSubject() || strings.TrimSpace(record.YieldReceipt) == "") {
		if !record.Expires.After(time.Now()) {
			delete(r.handles, handle)
		}
		ok = false
	}
	r.handlesMu.Unlock()
	if !ok {
		return errors.New("browser pane control return is unavailable")
	}
	meta, err := r.store.Get(ctx, record.WebSessionID)
	if err != nil || meta.ID != record.WebSessionID || meta.Owner != principal.OwnerSubject() || meta.Status != sessionstore.StatusLive || !meta.ArchivedAt.IsZero() {
		return errors.New("browser pane Web Console session is not live and human-owned")
	}
	thread := strings.TrimSpace(meta.NativeThreadID)
	if thread == "" {
		thread = strings.TrimSpace(meta.AgentSessionID)
	}
	if thread != record.ThreadID {
		return errors.New("browser pane thread association changed")
	}
	payload, err := json.Marshal(paneReceiptIssueRequest{RunID: record.RunID, WebConsoleSessionID: record.WebSessionID, ThreadID: thread, SessionID: record.SessionID, Role: "observe", OwnerSubject: principal.OwnerSubject(), YieldReceipt: record.YieldReceipt})
	if err != nil {
		return errors.New("Agent Manager pane request invalid")
	}
	response, err := workspaceipc.PostJSON(ctx, r.private, r.client, r.resolve, r.tokens.Token, "/api/v1/browser/pane/return", payload)
	if err != nil {
		return errors.New("Agent Manager browser control return failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Agent Manager refused browser control return (HTTP %d)", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (2<<10)+1))
	if err != nil || len(body) > 2<<10 {
		return errors.New("Agent Manager browser control return response exceeded limit")
	}
	var returned struct {
		Returned bool `json:"returned"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&returned) != nil || !returned.Returned || decoder.Decode(new(any)) != io.EOF {
		return errors.New("Agent Manager browser control return response was not confirmed")
	}
	r.handlesMu.Lock()
	if current, exists := r.handles[handle]; exists && current.YieldReceipt == record.YieldReceipt {
		current.YieldReceipt = ""
		r.handles[handle] = current
	}
	r.handlesMu.Unlock()
	return nil
}

func paneSessionID(w http.ResponseWriter, r *http.Request, operation string) (string, bool) {
	var body struct {
		WebConsoleSessionID string `json:"web_console_session_id"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeRequestBodyError(w, r, operation, err)
		return "", false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = errors.New("request body contains multiple JSON values")
		}
		writeRequestBodyError(w, r, operation, err)
		return "", false
	}
	body.WebConsoleSessionID = strings.TrimSpace(body.WebConsoleSessionID)
	if body.WebConsoleSessionID == "" {
		writeRequestCatalogFailure(w, r, operation, "invalid_argument", "A Web Console session is required", errors.New("web_console_session_id is required"))
		return "", false
	}
	return body.WebConsoleSessionID, true
}

type panePairResponse struct {
	Return       *chromeRoute `json:"return_route,omitempty"`
	PairingCode  string       `json:"pairing_code"`
	BridgeOrigin string       `json:"bridge_origin"`
	ExpiresAt    time.Time    `json:"expires_at"`
}

func browserPanePairHandler(resolver *webConsoleBrowserPaneReceiptResolver) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const op = "browser_pane.pair"
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" || !webSocketSameOrigin(r) {
			writeRequestCatalogError(w, r, op, "permission_denied", "Pairing requires a same-origin browser request")
			return
		}
		id, ok := paneSessionID(w, r, op)
		if !ok {
			return
		}
		result, ok := resolver.pairForHost(w, r, id, "")
		if !ok {
			return
		}
		var code, origin string
		if resolver.hosts != nil {
			code, origin = resolver.hosts.offer(r, result.ExpiresAt)
		}
		writeNoStoreJSON(w, http.StatusOK, struct {
			panePairResponse
			Code   string `json:"registration_code,omitempty"`
			Origin string `json:"registration_origin,omitempty"`
		}{result, code, origin})
	}
}

type pairForHostFailure struct {
	code    string
	message string
}

func (failure *pairForHostFailure) Error() string { return failure.message }

func (resolver *webConsoleBrowserPaneReceiptResolver) pairForHost(w http.ResponseWriter, r *http.Request, id, host string) (panePairResponse, bool) {
	result, err := resolver.pairForHostRequest(r, id, host)
	if err != nil {
		var failure *pairForHostFailure
		if errors.As(err, &failure) {
			writeRequestCatalogError(w, r, "browser_pane.pair", failure.code, failure.message)
		} else {
			writeRequestCatalogError(w, r, "browser_pane.pair", "dependency_unavailable", "Browser pairing is unavailable")
		}
		return panePairResponse{}, false
	}
	return result, true
}

func (resolver *webConsoleBrowserPaneReceiptResolver) pairForHostRequest(r *http.Request, id, host string) (panePairResponse, error) {
	resp, _, owner, err := resolver.requestPane(r.Context(), id, "/api/v1/browser/pane/pair")
	if err != nil {
		if errors.Is(err, errPaneDelegation) || errors.Is(err, errPaneDiscovery) {
			return panePairResponse{}, &pairForHostFailure{code: "dependency_unavailable", message: "Browser pairing is unavailable"}
		}
		return panePairResponse{}, &pairForHostFailure{code: "permission_denied", message: "This browser session is unavailable"}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusConflict, http.StatusGone:
		var upstream struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 2<<10)).Decode(&upstream)
		switch {
		case resp.StatusCode == http.StatusGone || upstream.Error == "browser_run_not_active":
			return panePairResponse{}, &pairForHostFailure{code: "browser_run_not_active", message: "Start a message in this conversation before connecting Chrome"}
		case upstream.Error == "no_pending_browser_pairing":
			return panePairResponse{}, &pairForHostFailure{code: "browser_pairing_unavailable", message: "Ask the agent to start a browser in this conversation, then try again"}
		default:
			return panePairResponse{}, &pairForHostFailure{code: "session_state_conflict", message: "No pending browser connection"}
		}
	case http.StatusForbidden:
		return panePairResponse{}, &pairForHostFailure{code: "permission_denied", message: "This browser session is unavailable"}
	case http.StatusOK:
		// Never forward or log the raw response, including decoding errors.
		var result chromePairGrant
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
		if err == nil && len(body) <= 4096 && json.Unmarshal(body, &result) == nil && result.PairingCode != "" && result.BridgeOrigin != "" && result.ExpiresAt.After(time.Now()) {
			result.Return = nil
			if resolver.hosts != nil && (host != "" || localOperatorTransport(r)) {
				resolver.hosts.mu.Lock()
				result.Return = resolver.hosts.keepTabLocked(id, chromeDigest(owner), host, result.SessionID)
				resolver.hosts.mu.Unlock()
			}
			return result.panePairResponse, nil
		}
	}
	return panePairResponse{}, &pairForHostFailure{code: "dependency_unavailable", message: "Browser pairing is unavailable"}
}
