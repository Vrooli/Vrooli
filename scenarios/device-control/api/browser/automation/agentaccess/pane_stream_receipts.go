package agentaccess

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

const (
	BrowserPaneIssuerAudience = "scenario-authenticator:device-control"
	BrowserPaneIssuerScope    = "device-control:browser-pane.issue"
	BrowserPaneIssuerSuffix   = "-browser-pane-issuer"
	BrowserPaneReceiptTTL     = 2 * time.Minute
)

// BrowserPaneIssuerRole admits only Agent Manager's dedicated browser-pane
// delegation identity. It is intentionally separate from the closed-session
// evidence verifier identity and scope.
var BrowserPaneIssuerRole = principalrole.NewRole(BrowserPaneIssuerAudience, BrowserPaneIssuerScope,
	"device-control", BrowserPaneIssuerSuffix, "browser pane receipt issuer")

func NewBrowserPaneIssuerTokenVerifier() authn.TokenVerifier {
	return BrowserPaneIssuerRole.NewVerifier()
}

type paneReceiptIssueRequest struct {
	RunID        string    `json:"run_id"`
	GrantReceipt string    `json:"grant_receipt"`
	ProfileID    string    `json:"profile_id"`
	SessionID    string    `json:"session_id"`
	Role         string    `json:"role"`
	NotAfter     time.Time `json:"not_after,omitempty"`
}

type paneSessionListRequest struct {
	DedicatedAgentTab bool   `json:"dedicated_agent_tab,omitempty"`
	IdentityToken     string `json:"identity_token,omitempty"`
	RunID             string `json:"run_id"`
	GrantReceipt      string `json:"grant_receipt"`
	ProfileID         string `json:"profile_id"`
	OwnerSubject      string `json:"owner_subject,omitempty"`
}

const paneReceiptPath = "/internal/pane-stream-receipts"

// PrivatePaneReceiptHandler is exclusively for the workspaceipc listener
// that authenticates Agent Manager before dispatch.
func PrivatePaneReceiptHandler(authority *PaneStreamReceiptAuthority) http.Handler {
	r := chi.NewRouter()
	registerPaneReceiptHandlers(r, "/api/v1/browser"+paneReceiptPath, authority)
	return r
}

// RegisterPaneStreamReceiptRoutes adds the narrow AM delegation endpoint.
// Its verifier is nil-safe and the route stays unavailable until the dedicated
// Agent Manager principal is provisioned by the operator.
func RegisterPaneStreamReceiptRoutes(r chi.Router, authority *PaneStreamReceiptAuthority, verifier authn.TokenVerifier) {
	r.Route(paneReceiptPath, func(route chi.Router) {
		route.Use(paneIssuerMiddleware(verifier))
		registerPaneReceiptHandlers(route, "", authority)
	})
}

func registerPaneReceiptHandlers(route chi.Router, prefix string, authority *PaneStreamReceiptAuthority) {
	route.Post(prefix+"/issue", func(w http.ResponseWriter, req *http.Request) {
		if authority == nil {
			writeErrorStatus(w, http.StatusServiceUnavailable, errors.New("browser pane receipt authority unavailable"))
			return
		}
		var body paneReceiptIssueRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 8<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil {
			writeError(w, err)
			return
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			writeError(w, errors.New("request body must contain one JSON value"))
			return
		}
		runID, err := uuid.Parse(strings.TrimSpace(body.RunID))
		if err != nil {
			writeErrorStatus(w, http.StatusBadRequest, errors.New("run_id is invalid"))
			return
		}
		receipt, expiresAt, err := authority.IssueBrowserPaneReceiptUntil(req.Context(), runID, body.GrantReceipt, body.ProfileID, body.SessionID, body.Role, body.NotAfter)
		if err != nil {
			writeError(w, err)
			return
		}
		writeResponse(w, map[string]any{"session_id": body.SessionID, "role": body.Role, "receipt": receipt, "expires_at": expiresAt}, nil)
	})
	selector := func(pair bool) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			if authority == nil {
				writeErrorStatus(w, http.StatusServiceUnavailable, errors.New("browser pane receipt authority unavailable"))
				return
			}
			var body paneSessionListRequest
			decoder := json.NewDecoder(http.MaxBytesReader(w, req.Body, 8<<10))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&body); err != nil {
				writeError(w, err)
				return
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				writeError(w, errors.New("request body must contain one JSON value"))
				return
			}
			runID, err := uuid.Parse(strings.TrimSpace(body.RunID))
			if err != nil || strings.TrimSpace(body.GrantReceipt) == "" || strings.TrimSpace(body.ProfileID) == "" {
				writeErrorStatus(w, http.StatusBadRequest, errors.New("browser pane run selector invalid"))
				return
			}
			if pair {
				w.Header().Set("Cache-Control", "no-store")
				handoff, err := authority.pairSelectedTab(req.Context(), runID, body.GrantReceipt, body.ProfileID, body.IdentityToken, body.DedicatedAgentTab, body.OwnerSubject)
				if err != nil {
					writeErrorStatus(w, http.StatusConflict, err)
					return
				}
				writeResponse(w, handoff, nil)
				return
			}
			// Preserve the strict list schema for older Agent Manager clients.
			w.Header().Set("Vrooli-Browser-Exclusive-Control", "1")
			writeResponse(w, map[string]any{"sessions": authority.ListBrowserPaneSessions(runID, body.GrantReceipt, body.ProfileID)}, nil)
		}
	}
	route.Post(prefix+"/list", selector(false))
	route.Post(prefix+"/pair", selector(true))
}

func paneIssuerMiddleware(verifier authn.TokenVerifier) func(http.Handler) http.Handler {
	if verifier == nil {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeErrorStatus(w, http.StatusServiceUnavailable, errors.New("browser pane issuer identity is not configured"))
			})
		}
	}
	provider := authn.TokenProvider{ProviderSource: identity.SourceScenarioAuthenticator, Verifier: verifier,
		Extract: func(req *http.Request) string {
			value, found := strings.CutPrefix(strings.TrimSpace(req.Header.Get("Authorization")), "Bearer ")
			if !found {
				return ""
			}
			return strings.TrimSpace(value)
		}}
	return func(next http.Handler) http.Handler {
		return authn.Middleware(authn.Config{Providers: []authn.Provider{provider}})(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			principal, ok := identity.PrincipalFromContext(req.Context())
			if !ok || !principal.IsVerified() || principal.Kind != identity.ActorService {
				writeErrorStatus(w, http.StatusUnauthorized, errors.New("verified Agent Manager service identity required"))
				return
			}
			source, err := BrowserPaneIssuerRole.Source(principal)
			if err != nil || source != "agent-manager" {
				writeErrorStatus(w, http.StatusForbidden, errors.New("Agent Manager browser pane issuer role required"))
				return
			}
			if _, err := authn.RequireCapability(req.Context(), BrowserPaneIssuerScope); err != nil {
				writeErrorStatus(w, http.StatusForbidden, err)
				return
			}
			next.ServeHTTP(w, req)
		}))
	}
}

type browserPaneReceiptRecord struct {
	claims      StreamReceiptClaims
	redeemUntil time.Time
	runID       uuid.UUID
}

// PaneStreamReceiptAuthority stores only hashes of short-lived, single-use
// stream receipts. Device Control resolves the selected session against its own Broker
// before minting; AM's service identity proves that AM already checked its
// human/run/thread/grant/profile association.
type PaneStreamReceiptAuthority struct {
	pairMu  sync.Mutex
	broker  *Broker
	mu      sync.Mutex
	records map[string]browserPaneReceiptRecord
}

func NewPaneStreamReceiptAuthority(broker *Broker) *PaneStreamReceiptAuthority {
	return &PaneStreamReceiptAuthority{broker: broker, records: make(map[string]browserPaneReceiptRecord)}
}

func (a *PaneStreamReceiptAuthority) IssueBrowserPaneReceipt(ctx context.Context, runID uuid.UUID, grantReceipt, profileID, sessionID, role string) (string, time.Time, error) {
	return a.IssueBrowserPaneReceiptUntil(ctx, runID, grantReceipt, profileID, sessionID, role, time.Time{})
}

func (a *PaneStreamReceiptAuthority) IssueBrowserPaneReceiptUntil(_ context.Context, runID uuid.UUID, grantReceipt, profileID, sessionID, role string, notAfter time.Time) (string, time.Time, error) {
	if a == nil || a.broker == nil {
		return "", time.Time{}, errors.New("browser pane receipt authority unavailable")
	}
	if runID == uuid.Nil || strings.TrimSpace(sessionID) == "" || (role != string(StreamObserve) && role != string(StreamControl)) || strings.TrimSpace(grantReceipt) == "" || strings.TrimSpace(profileID) == "" {
		return "", time.Time{}, errors.New("browser pane receipt binding is incomplete")
	}
	e, err := a.broker.get(sessionID)
	if err != nil {
		return "", time.Time{}, err
	}
	if err := a.broker.lockStreamEntry(e); err != nil {
		return "", time.Time{}, err
	}
	defer e.opMu.Unlock()
	if (e.session == nil && (!activeTabPreview(e) || !e.profile.View)) || e.closed || e.callerID != "run:"+runID.String() || e.profile.ProfileID != profileID || subtle.ConstantTimeCompare([]byte(e.grantReceipt), []byte(grantReceipt)) != 1 {
		return "", time.Time{}, errors.New("selected browser session does not match the AM run grant and profile")
	}
	if e.profile.Approval != sessionpermission.ApprovalNone {
		return "", time.Time{}, errors.New("stream receipt cannot replace per-action approval")
	}
	if role == string(StreamObserve) && !e.profile.View {
		return "", time.Time{}, sessionpermission.ErrDenied
	}
	if role == string(StreamControl) && (!e.profile.Control || e.profile.Effect == sessionpermission.EffectObserve || e.handedOff) {
		return "", time.Time{}, sessionpermission.ErrDenied
	}
	ownerID, leaseID := e.ownerID, e.leaseID
	if e.session != nil {
		ownerID, leaseID = e.session.OwnerIdentity()
	}
	if ownerID == "" || leaseID == "" || e.callerID == "" || e.permissionRef == "" {
		return "", time.Time{}, errors.New("active browser session lacks broker-owned receipt bindings")
	}
	receipt, err := randomBridgeToken()
	if err != nil {
		return "", time.Time{}, err
	}
	// Keep the one-use exchange short. A controller can stay private until
	// the earlier of the original AM yield and the tab's own approval. Never
	// renew either deadline when a phone reconnects.
	now := time.Now()
	redeemUntil := now.Add(BrowserPaneReceiptTTL)
	expires := redeemUntil
	if role == string(StreamControl) && !notAfter.IsZero() {
		expires = now.Add(5 * time.Minute)
	}
	var releaseUntil time.Time
	if role == string(StreamObserve) {
		// Only AM's explicit handback exchange carries the active yield's
		// deadline. An ordinary viewer must never rotate away human control.
		releaseUntil = notAfter
		if !matchesControlReturn(now, e.humanControlUntil, releaseUntil) {
			return "", time.Time{}, sessionpermission.ErrDenied
		}
	}
	if e.session == nil && e.socketTicketExpiry.Before(expires) {
		expires = e.socketTicketExpiry
	}
	if !notAfter.IsZero() && notAfter.Before(expires) {
		expires = notAfter
	}
	if !expires.After(time.Now()) {
		return "", time.Time{}, errors.New("browser pane control lease has expired")
	}
	digest := sha256.Sum256([]byte(receipt))
	key := hex.EncodeToString(digest[:])
	a.mu.Lock()
	for existing, record := range a.records {
		if !record.redeemUntil.After(now) || !record.claims.ExpiresAt.After(now) {
			delete(a.records, existing)
		}
	}
	a.records[key] = browserPaneReceiptRecord{runID: runID, redeemUntil: redeemUntil, claims: StreamReceiptClaims{ReleaseControlUntil: releaseUntil, SessionID: sessionID, LeaseID: leaseID, OwnerID: ownerID, CallerID: e.callerID, PermissionRef: e.permissionRef, Role: StreamRole(role), ExpiresAt: expires}}
	a.mu.Unlock()
	return receipt, expires, nil
}

// ListBrowserPaneSessions returns only active, view-enabled owned sessions
// admitted for this exact run grant and profile. It is a server-side selector
// discovery method; clients receive no lease, owner, caller, URL, or receipt.
func (a *PaneStreamReceiptAuthority) ListBrowserPaneSessions(runID uuid.UUID, grantReceipt, profileID string) []map[string]any {
	if a == nil || a.broker == nil || runID == uuid.Nil || strings.TrimSpace(grantReceipt) == "" || strings.TrimSpace(profileID) == "" {
		return []map[string]any{}
	}
	a.broker.mu.RLock()
	entries := make([]*entry, 0, len(a.broker.entries))
	for _, e := range a.broker.entries {
		entries = append(entries, e)
	}
	a.broker.mu.RUnlock()
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if e == nil {
			continue
		}
		if err := a.broker.lockStreamEntry(e); err != nil {
			continue
		}
		active := browserPaneEntryMatches(e, runID, grantReceipt, profileID)
		if active && e.session != nil && a.broker.manager == nil {
			active = false
		}
		if active && e.session != nil {
			if owned, ok := a.broker.manager.Get(e.sessionID); !ok || owned != e.session {
				active = false
			}
		}
		if active {
			summary := map[string]any{"session_id": e.sessionID, "mode": e.backend, "can_control": e.profile.Control && e.profile.Effect != sessionpermission.EffectObserve && !e.handedOff}
			if e.session != nil {
				if versions := e.session.FirstPartyExtensions(); versions != nil {
					summary["managed_extensions"] = versions
				}
			}
			if e.session == nil && !e.dedicatedAgentTab {
				summary["user_selected"] = true
			}
			out = append(out, summary)
		}
		e.opMu.Unlock()
	}
	return out
}

func browserPaneEntryMatches(e *entry, runID uuid.UUID, grantReceipt, profileID string) bool {
	return e != nil && runID != uuid.Nil && strings.TrimSpace(grantReceipt) != "" && strings.TrimSpace(profileID) != "" && !e.closed && !e.revoking.Load() && e.callerID == "run:"+runID.String() &&
		subtle.ConstantTimeCompare([]byte(e.grantReceipt), []byte(grantReceipt)) == 1 && e.permissionRef == profileID &&
		e.profile.ProfileID == profileID && e.profile.View && e.profile.Approval == sessionpermission.ApprovalNone && (e.session != nil || activeTabPreview(e))
}

func (a *PaneStreamReceiptAuthority) VerifyBrowserStreamReceipt(_ context.Context, receipt, sessionID string, role StreamRole) (StreamReceiptClaims, error) {
	if a == nil || len(receipt) < 32 {
		return StreamReceiptClaims{}, errors.New("browser stream receipt invalid")
	}
	digest := sha256.Sum256([]byte(receipt))
	key := hex.EncodeToString(digest[:])
	a.mu.Lock()
	defer a.mu.Unlock()
	record, ok := a.records[key]
	if ok {
		delete(a.records, key)
	}
	if !ok || !record.redeemUntil.After(time.Now()) || !record.claims.ExpiresAt.After(time.Now()) || record.claims.SessionID != sessionID || record.claims.Role != role || record.claims.CallerID != "run:"+record.runID.String() {
		return StreamReceiptClaims{}, errors.New("browser stream receipt is missing, expired, consumed, or mismatched")
	}
	// After handback, no in-flight reconnect or duplicate release should be
	// able to reclaim or release this lease. Two takeovers of a shared tab
	// can have identical deadlines, both capped by its original approval.
	if !record.claims.ReleaseControlUntil.IsZero() {
		for other, pending := range a.records {
			if pending.runID == record.runID && pending.claims.SessionID == sessionID && pending.claims.LeaseID == record.claims.LeaseID {
				delete(a.records, other)
			}
		}
	}
	return record.claims, nil
}

// BrowserPaneIssuerPrincipalIdentity is documented for the corresponding
// Agent Manager service-principal declaration and credential packet.
const BrowserPaneIssuerPrincipalIdentity = "scenario-authenticator/service-principal/agent-manager-browser-pane-issuer/device-control"

// Rotate under the same lock as PairSelectedTab. A retry invalidates the old
// code without extending the original consent window or touching active tabs.
func (a *PaneStreamReceiptAuthority) rotatePendingPairing(runID uuid.UUID, grant, profile string, dedicated bool, ownerKey string) (map[string]any, error) {
	unavailable := errors.New("no pending selected-tab request")
	b := a.broker
	if b == nil || runID == uuid.Nil || grant == "" || profile == "" {
		return nil, unavailable
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.pairingEnabled || b.bridgeOrigin == "" {
		return nil, unavailable
	}
	now := time.Now()
	var newest *entry
	for _, e := range b.entries {
		if e == nil || e.backend != "user_attached" || e.runID != runID.String() || e.callerID != "run:"+runID.String() || e.permissionRef != profile || e.profile.ProfileID != profile || !e.profile.View || subtle.ConstantTimeCompare([]byte(e.grantReceipt), []byte(grant)) != 1 {
			continue
		}
		if e.pairingConsumed || e.pairingCodeHash == "" || !e.pairingExpires.After(now) || e.revoking.Load() || e.closed {
			continue
		}
		if ownerKey != "" && e.ownerKey != "" && e.ownerKey != ownerKey {
			continue
		}
		if newest == nil || e.openedAt.After(newest.openedAt) {
			newest = e
		}
	}
	if newest == nil {
		return nil, unavailable
	}
	if newest.ownerKey == "" && ownerKey != "" {
		newest.ownerKey = ownerKey
	}
	code, err := randomBridgeToken()
	if err != nil {
		return nil, unavailable
	}
	// Rotation invalidates the previous code and its intended destination.
	newest.dedicatedAgentTab = dedicated
	newest.pairingCodeHash = bridgeDigest(code)
	return map[string]any{"session_id": newest.sessionID, "pairing_code": code, "bridge_origin": b.bridgeOrigin, "expires_at": newest.pairingExpires}, nil
}

// Agent Manager can supply the current identity before a managed browser
// exists. Keep live managed credentials as a fallback for older senders.
func (a *PaneStreamReceiptAuthority) pairSelectedTab(ctx context.Context, id uuid.UUID, grant, profile, token string, dedicated bool, ownerSubject string) (map[string]any, error) {
	a.pairMu.Lock()
	defer a.pairMu.Unlock()
	ownerKey := operator.SubjectKey(strings.TrimSpace(ownerSubject))
	result, unavailable := a.rotatePendingPairing(id, grant, profile, dedicated, ownerKey)
	b := a.broker
	if unavailable == nil || b == nil || b.manager == nil || profile == "" || id == uuid.Nil || grant == "" {
		return result, unavailable
	}
	b.mu.RLock()
	var source *entry
	origin := b.bridgeOrigin
	if !b.pairingEnabled || origin == "" {
		b.mu.RUnlock()
		return nil, unavailable
	}
	if token == "" {
		for _, e := range b.entries {
			if e != nil && e.backend == "managed" && e.identityToken != "" && browserPaneEntryMatches(e, id, grant, e.permissionRef) && (source == nil || source.openedAt.Before(e.openedAt)) {
				source = e
			}
		}
	}
	b.mu.RUnlock()
	if token == "" {
		if source == nil || b.lockStreamEntry(source) != nil {
			return nil, unavailable
		}
		defer source.opMu.Unlock()
		if owned, ok := b.manager.Get(source.sessionID); !ok || owned != source.session {
			return nil, unavailable
		}
		if retry, err := a.rotatePendingPairing(id, grant, profile, dedicated, ownerKey); err == nil {
			return retry, nil
		}
		token = source.identityToken
	}
	credentials := WithBrowserAgentCredentials(ctx, token, grant)
	if ownerKey != "" {
		credentials = context.WithValue(credentials, operatorOwnerKeyKey{}, ownerKey)
	}
	info, err := b.openForRun(credentials, OpenRequest{Backend: "user_attached", PermissionRef: profile, GrantReceipt: grant}, id, dedicated)
	if err != nil || info.PairingCode == "" {
		return nil, unavailable
	}
	if ownerKey != "" {
		b.mu.Lock()
		if e := b.entries[info.SessionID]; e != nil && e.ownerKey == "" {
			e.ownerKey = ownerKey
		}
		b.mu.Unlock()
	}
	return map[string]any{"session_id": info.SessionID, "pairing_code": info.PairingCode, "bridge_origin": origin, "expires_at": info.PairingExpires}, nil
}
