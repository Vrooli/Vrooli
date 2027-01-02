package agentaccess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

func TestPaneStreamReceiptAuthorityRejectsWrongBrokerBindingAndInactiveSession(t *testing.T) {
	runID := uuid.New()
	e := &entry{sessionID: "bas-session", leaseID: "lease-1", ownerID: "owner-1", callerID: "run:" + runID.String(),
		grantReceipt: "grant-1", permissionRef: "permission-ref", profile: sessionpermission.Profile{ProfileID: "profile-1", View: true}}
	authority := NewPaneStreamReceiptAuthority(&Broker{entries: map[string]*entry{e.sessionID: e}})
	if _, _, err := authority.IssueBrowserPaneReceipt(context.Background(), runID, e.grantReceipt, "profile-1", e.sessionID, "observe"); err == nil || !strings.Contains(err.Error(), "session") {
		t.Fatalf("session without a Device Control stream should fail closed, err=%v", err)
	}
	if _, _, err := authority.IssueBrowserPaneReceipt(context.Background(), uuid.New(), e.grantReceipt, "profile-1", e.sessionID, "observe"); err == nil {
		t.Fatal("wrong run unexpectedly received a pane receipt")
	}
}

func TestBrowserPaneCandidateFilteringBindsLiveViewGrantAndProfile(t *testing.T) {
	runID := uuid.New()
	newEntry := func() *entry {
		return &entry{sessionID: "session-a", callerID: "run:" + runID.String(), grantReceipt: "grant-a", permissionRef: "profile-a", profile: sessionpermission.Profile{ProfileID: "profile-a", View: true, Approval: sessionpermission.ApprovalNone}, session: &session.Session{}}
	}
	if !browserPaneEntryMatches(newEntry(), runID, "grant-a", "profile-a") {
		t.Fatal("exact active view binding should match")
	}
	cases := []struct {
		name   string
		mutate func(*entry)
	}{
		{"wrong run", func(e *entry) { e.callerID = "run:" + uuid.NewString() }},
		{"wrong grant", func(e *entry) { e.grantReceipt = "grant-b" }},
		{"wrong profile reference", func(e *entry) { e.permissionRef = "profile-b" }},
		{"wrong profile id", func(e *entry) { e.profile.ProfileID = "profile-b" }},
		{"no view", func(e *entry) { e.profile.View = false }},
		{"per-action approval", func(e *entry) { e.profile.Approval = sessionpermission.ApprovalEveryAction }},
		{"closed", func(e *entry) { e.closed = true }},
		{"revoking", func(e *entry) { e.revoking.Store(true) }},
		{"no owned session", func(e *entry) { e.session = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate := newEntry()
			tc.mutate(candidate)
			if browserPaneEntryMatches(candidate, runID, "grant-a", "profile-a") {
				t.Fatal("mismatched or inactive broker entry was listed")
			}
		})
	}
	if base := newEntry(); browserPaneEntryMatches(base, uuid.Nil, "grant-a", "profile-a") || browserPaneEntryMatches(base, runID, "", "profile-a") || browserPaneEntryMatches(base, runID, "grant-a", "") {
		t.Fatal("empty selector matched a broker entry")
	}
}

func TestBrowserPaneListRequiresManagerOwnedSession(t *testing.T) {
	runID := uuid.New()
	e := &entry{sessionID: "session-a", callerID: "run:" + runID.String(), grantReceipt: "grant-a", permissionRef: "profile-a", profile: sessionpermission.Profile{ProfileID: "profile-a", View: true, Approval: sessionpermission.ApprovalNone}, session: &session.Session{}}
	authority := NewPaneStreamReceiptAuthority(&Broker{entries: map[string]*entry{e.sessionID: e}})
	if candidates := authority.ListBrowserPaneSessions(runID, "grant-a", "profile-a"); len(candidates) != 0 {
		t.Fatalf("session without owner manager was listed: %#v", candidates)
	}
}

func TestPaneStreamReceiptIsRoleBoundAndSingleUse(t *testing.T) {
	runID := uuid.New()
	expires := time.Now().Add(time.Minute)
	receipt := "synthetic-owner-issued-opaque-receipt"
	digest := sha256.Sum256([]byte(receipt))
	key := hex.EncodeToString(digest[:])
	authority := NewPaneStreamReceiptAuthority(&Broker{})
	authority.records[key] = browserPaneReceiptRecord{runID: runID, redeemUntil: expires, claims: StreamReceiptClaims{
		SessionID: "session-1", LeaseID: "lease-1", OwnerID: "owner-1", CallerID: "run:" + runID.String(),
		PermissionRef: "profile-ref", Role: StreamObserve, ExpiresAt: expires,
	}}
	claims, err := authority.VerifyBrowserStreamReceipt(context.Background(), receipt, "session-1", StreamObserve)
	if err != nil || claims.LeaseID != "lease-1" || claims.Role != StreamObserve {
		t.Fatalf("valid receipt claims=%+v err=%v", claims, err)
	}
	if _, err := authority.VerifyBrowserStreamReceipt(context.Background(), receipt, "session-1", StreamObserve); err == nil {
		t.Fatal("receipt replay unexpectedly verified")
	}

	authority.records[key] = browserPaneReceiptRecord{runID: runID, redeemUntil: expires, claims: StreamReceiptClaims{SessionID: "session-1", Role: StreamControl, ExpiresAt: expires}}
	if _, err := authority.VerifyBrowserStreamReceipt(context.Background(), receipt, "session-1", StreamObserve); err == nil {
		t.Fatal("role-mismatched receipt unexpectedly verified")
	}
}

func TestPaneReceiptRouteRequiresDedicatedIssuerRole(t *testing.T) {
	router := chi.NewRouter()
	RegisterPaneStreamReceiptRoutes(router, NewPaneStreamReceiptAuthority(&Broker{}), nil)
	req := httptest.NewRequest(http.MethodPost, "/internal/pane-stream-receipts/issue", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer ignored")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured role should fail closed, status=%d body=%s", res.Code, res.Body.String())
	}

	verifier := browserEvidenceTestTokenVerifier{principal: identity.Principal{Kind: identity.ActorService, Subject: "agent-manager-browser-evidence-verifier", Verified: true}}
	router = chi.NewRouter()
	RegisterPaneStreamReceiptRoutes(router, NewPaneStreamReceiptAuthority(&Broker{}), verifier)
	req = httptest.NewRequest(http.MethodPost, "/internal/pane-stream-receipts/issue", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer test")
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("evidence verifier must not satisfy pane issuer: status=%d body=%s", res.Code, res.Body.String())
	}
	issuer := identity.Principal{Kind: identity.ActorService, Subject: BrowserPaneIssuerRole.Principal("agent-manager"), Verified: true, Audience: BrowserPaneIssuerRole.Audience, Scopes: []string{BrowserPaneIssuerRole.Scope}}
	router = chi.NewRouter()
	RegisterPaneStreamReceiptRoutes(router, NewPaneStreamReceiptAuthority(&Broker{}), browserEvidenceTestTokenVerifier{principal: issuer})
	req = httptest.NewRequest(http.MethodPost, "/internal/pane-stream-receipts/list", strings.NewReader(`{"run_id":"`+uuid.NewString()+`","grant_receipt":"grant","profile_id":"profile"}`))
	req.Header.Set("Authorization", "Bearer test")
	res = httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"sessions":[]`) {
		t.Fatalf("dedicated issuer should read only an empty safe candidate list: status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestPrivatePaneReceiptRoutes(t *testing.T) {
	handler := PrivatePaneReceiptHandler(NewPaneStreamReceiptAuthority(&Broker{}))
	const base = "/api/v1/browser/internal/pane-stream-receipts"
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", base + "/list", `{"run_id":"` + uuid.NewString() + `","grant_receipt":"grant","profile_id":"profile"}`, http.StatusOK},
		{"POST", base + "/issue", "{}", http.StatusBadRequest},
		{"GET", base + "/list", "", http.StatusMethodNotAllowed},
		{"POST", base + "/revoke", "", http.StatusNotFound},
		{"POST", "/browser/internal/pane-stream-receipts/list", "", http.StatusNotFound},
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if res.Code != tc.status {
			t.Errorf("%s %s got %d want %d", tc.method, tc.path, res.Code, tc.status)
		}
	}
}

func TestHumanPaneExcludesAgentUntilReturnOrExpiry(t *testing.T) { // [REQ:DVC-P0-021]
	e := &entry{sessionID: "a", humanControlUntil: time.Now().Add(time.Minute)}
	b := &Broker{entries: map[string]*entry{"a": e}}
	if err := b.lockEntry(t.Context(), e); err == nil {
		t.Fatal("agent entered during human input")
	}
	if err := b.lockStreamEntry(e); err != nil {
		t.Fatal(err)
	}
	e.humanControlUntil = time.Now().Add(-time.Second)
	e.opMu.Unlock()
	if err := b.lockEntry(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	e.opMu.Unlock()
}

type paneTestCookies struct{}

func (paneTestCookies) RevokeSessionStreamCookie(string) {}
func (paneTestCookies) IssueSessionStreamCookieRole(string, string, string, string, time.Time) (string, string, error) {
	return "stream", "test", nil
}

func TestPaneCookieRotationExcludesOnlyControllingSession(t *testing.T) {
	b, _, infos, _, callers := newCrossRunHarness(t, string(sessionpermission.BackendManaged))
	authority := NewPaneStreamReceiptAuthority(b)
	b.SetStreamAuthority(authority, paneTestCookies{})
	e := b.entries[infos["A"].SessionID]
	ctx := crossRunContext(callers["A"], e.permissionRef)
	issue := func(role StreamRole, until time.Time) (string, error) {
		receipt, _, err := authority.IssueBrowserPaneReceiptUntil(ctx, uuid.MustParse(strings.TrimPrefix(e.callerID, "run:")), e.grantReceipt, e.profile.ProfileID, e.sessionID, string(role), until)
		return receipt, err
	}
	rotate := func(role StreamRole, until time.Time) {
		receipt, err := issue(role, until)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = b.IssueStreamCookie(ctx, e.sessionID, receipt, role); err != nil {
			t.Fatal(err)
		}
	}
	stale, err := issue(StreamObserve, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Minute)
	rotate(StreamControl, deadline)
	if !e.humanControlUntil.Equal(deadline) {
		t.Fatal("human control ended at the shorter ticket lifetime")
	}
	if _, err := issue(StreamObserve, time.Time{}); err == nil {
		t.Fatal("passive observer could release private control")
	}
	if _, err := issue(StreamObserve, deadline.Add(-time.Second)); err == nil {
		t.Fatal("another yield could end this private step")
	}
	if _, err := b.IssueStreamCookie(ctx, e.sessionID, stale, StreamObserve); err == nil {
		t.Fatal("stale observer ticket released private control")
	}
	if _, err := b.Observe(ctx, e.sessionID, ObserveRequest{}); !errors.Is(err, errSessionBusy) {
		t.Fatalf("agent observation during control: %v", err)
	}
	if _, handled, err := b.ForwardControlInput(e.sessionID, []byte("{}")); !handled || err == nil || !strings.Contains(err.Error(), "trusted caller identity unavailable") {
		t.Fatalf("human input must reach the fixture's independent caller check: %v", err)
	}
	if _, err := b.Observe(crossRunContext(callers["B"], "profile:B"), infos["B"].SessionID, ObserveRequest{}); err != nil {
		t.Fatal(err)
	}
	rotate(StreamObserve, deadline)
	if _, err := b.Observe(ctx, e.sessionID, ObserveRequest{}); err != nil {
		t.Fatal(err)
	}
}

func TestPaneHandbackInvalidatesOverlappingReconnectsAndReleases(t *testing.T) {
	b, _, sessions, _, callers := newCrossRunHarness(t, string(sessionpermission.BackendManaged))
	authority := NewPaneStreamReceiptAuthority(b)
	b.SetStreamAuthority(authority, paneTestCookies{})
	e := b.entries[sessions["A"].SessionID]
	ctx := crossRunContext(callers["A"], e.permissionRef)
	// Two separate control windows for a shared tab may have the same
	// deadline because both are bounded by the original tab approval.
	deadline := time.Now().Add(4 * time.Minute)
	issue := func(role StreamRole) string {
		t.Helper()
		runID := uuid.MustParse(strings.TrimPrefix(e.callerID, "run:"))
		receipt, _, err := authority.IssueBrowserPaneReceiptUntil(ctx, runID, e.grantReceipt, e.profile.ProfileID, e.sessionID, string(role), deadline)
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
	rotate := func(role StreamRole) {
		t.Helper()
		if _, err := b.IssueStreamCookie(ctx, e.sessionID, issue(role), role); err != nil {
			t.Fatal(err)
		}
	}
	rotate(StreamControl)
	reconnect := issue(StreamControl)
	release := issue(StreamObserve)
	rotate(StreamObserve)
	if _, err := b.IssueStreamCookie(ctx, e.sessionID, reconnect, StreamControl); err == nil {
		t.Error("delayed reconnect took control after explicit handback")
	}
	rotate(StreamControl)
	if _, err := b.IssueStreamCookie(ctx, e.sessionID, release, StreamObserve); err == nil {
		t.Error("an old handback released a later private step with the same deadline")
	}
	if !e.humanControlUntil.Equal(deadline) {
		t.Error("current control changed after a stale handback")
	}
	rotate(StreamObserve)
}

func TestPanePairingRotatesOnlyNewestPendingCode(t *testing.T) {
	id := uuid.New()
	now := time.Now()
	pending := func(offset time.Duration) *entry {
		return &entry{backend: "user_attached", runID: id.String(), callerID: "run:" + id.String(), grantReceipt: "grant", permissionRef: "tab", profile: sessionpermission.Profile{ProfileID: "tab", View: true}, openedAt: now.Add(offset), pairingExpires: now.Add(time.Minute), pairingCodeHash: "old"}
	}
	older, current, paired, expired := pending(-time.Minute), pending(0), pending(time.Second), pending(time.Second)
	current.sessionID = "pending-session"
	paired.pairingConsumed = true
	expired.pairingExpires = now
	b := &Broker{pairingEnabled: true, bridgeOrigin: "http://127.0.0.1:5000", entries: map[string]*entry{"a": older, "b": current, "c": paired, "d": expired}}
	a := NewPaneStreamReceiptAuthority(b)
	for _, args := range []struct {
		id             uuid.UUID
		grant, profile string
	}{{uuid.New(), "grant", "tab"}, {id, "other", "tab"}, {id, "grant", "other"}} {
		if _, err := a.rotatePendingPairing(args.id, args.grant, args.profile, false, ""); err == nil {
			t.Fatal("wrong selector accepted")
		}
	}
	previous := "old"
	for i := 0; i < 2; i++ {
		res, err := a.rotatePendingPairing(id, "grant", "tab", i == 0, "")
		if current.dedicatedAgentTab != (i == 0) {
			t.Fatal("destination outlived its pairing code")
		}
		if err != nil || res["session_id"] != current.sessionID || res["expires_at"] != now.Add(time.Minute) || current.pairingCodeHash == previous || current.pairingCodeHash != bridgeDigest(res["pairing_code"].(string)) {
			t.Fatal("rotation failed")
		}
		previous = current.pairingCodeHash
	}
	if older.pairingCodeHash != "old" || paired.pairingCodeHash != "old" || expired.pairingCodeHash != "old" {
		t.Fatal("unrelated code rotated")
	}
	current.pairingConsumed = true
	older.revoking.Store(true)
	if _, err := a.rotatePendingPairing(id, "grant", "tab", false, ""); err == nil {
		t.Fatal("accepted inactive request")
	}
}

type paneOpenResolver struct {
	t      *testing.T
	caller string
}

func (r paneOpenResolver) ResolveBrowserOpen(ctx context.Context) (TrustedBrowserOpenContext, error) {
	c, err := credentialsFromContext(ctx)
	if err != nil || ctx.Value(selectedTabRequest{}) != true || c.identityToken != "signed:"+r.caller || c.grantReceipt != "grant:"+r.caller {
		r.t.Fatal("wrong managed credentials")
	}
	return TrustedBrowserOpenContext{RunID: strings.TrimPrefix(r.caller, "run:"), CallerID: r.caller, GrantReceipt: c.grantReceipt, IdentityToken: c.identityToken, PermissionRef: "tab"}, nil
}

func TestPanePairingOpensWithManagedOrDelegatedRunCredentials(t *testing.T) {
	b, _, _, _, callers := newCrossRunHarness(t, "managed")
	b.bridgeOrigin = "http://127.0.0.1:5000"
	b.pairingEnabled = true
	b.tabConsentIssuer = &bridgeConsentRecorder{}
	b.SetTrustedOpenContextResolver(paneOpenResolver{t, callers["A"]})
	profiles := b.profiles.(*crossRunProfileResolver)
	profile := sessionpermission.Profile{ID: "tab", ProfileID: "tab", ProfileMode: "user_attached", View: true, Control: true, Approval: sessionpermission.ApprovalNone, Effect: sessionpermission.EffectAct, URLAllow: []string{"https://safe.test/*"}}
	policy, err := sessionpermission.New(profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	profiles.rows["tab"], profiles.policies["tab"] = profile, policy
	a := NewPaneStreamReceiptAuthority(b)
	id := uuid.MustParse(strings.TrimPrefix(callers["A"], "run:"))
	if _, err := a.pairSelectedTab(context.Background(), id, "grant:"+callers["B"], "tab", "", false, ""); err == nil {
		t.Fatal("accepted foreign grant")
	}
	for _, cold := range []bool{false, true} {
		token := ""
		if cold {
			b.entries = make(map[string]*entry)
			token = "signed:" + callers["A"]
			if _, err := a.pairSelectedTab(context.Background(), uuid.New(), "grant:"+callers["A"], "tab", token, true, ""); err == nil || len(b.entries) != 0 {
				t.Fatal("accepted wrong run")
			}
		}
		initial := len(b.entries)
		for i := 0; i < 2; i++ {
			result, err := a.pairSelectedTab(context.Background(), id, "grant:"+callers["A"], "tab", token, cold, "owner-A")
			if err != nil || result["pairing_code"] == "" || len(b.entries) != initial+1 {
				t.Fatal("expected one pending request", err)
			}
			entry := b.entries[result["session_id"].(string)]
			if entry.dedicatedAgentTab != cold || entry.ownerKey != operator.SubjectKey("owner-A") {
				t.Fatal("pairing lost the requested destination or operator owner")
			}
		}
	}
}
