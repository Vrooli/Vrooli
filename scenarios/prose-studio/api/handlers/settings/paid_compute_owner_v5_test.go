package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	"github.com/vrooli/vrooli/packages/monetization-go/accountview"
)

type paidHolder struct {
	ID        string
	Quantity  int64
	Status    string
	Actual    int64
	ExpiresAt time.Time
	Key       string
	FinalKey  string
}

type paidEvent struct {
	Path   string
	Key    string
	Status int
}

type paidOwnerFixture struct {
	mu      sync.Mutex
	t       *testing.T
	cap     int64
	lease   string
	keys    []byte
	holds   map[string]*paidHolder
	next    int
	used    int64
	checks  []int64
	events  []paidEvent
	failed  []string
	refresh int
	release int
}

func (f *paidOwnerFixture) remaining() int64 {
	held := int64(0)
	for _, h := range f.holds {
		if h.Status == "pending" {
			held += h.Quantity
		}
	}
	return f.cap - f.used - held
}

func (f *paidOwnerFixture) note(r *http.Request, status int) {
	f.events = append(f.events, paidEvent{Path: r.URL.Path, Key: r.Header.Get("Idempotency-Key"), Status: status})
}

func (f *paidOwnerFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := r.URL.Path
	reply := func(status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if body != nil {
			_ = json.NewEncoder(w).Encode(body)
		}
		f.note(r, status)
	}
	fail := func(format string, args ...any) {
		f.failed = append(f.failed, fmt.Sprintf(format, args...))
		reply(http.StatusBadRequest, map[string]string{"error": "fixture rejected request"})
	}
	if path != "/.well-known/jwks.json" && r.Header.Get("Authorization") != "Bearer fixture-session" {
		fail("wrong or missing bearer on %s", path)
		return
	}
	switch {
	case path == "/.well-known/jwks.json":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(f.keys)
		f.note(r, http.StatusOK)
	case path == "/api/v1/business-accounts":
		reply(http.StatusOK, map[string]any{"accounts": []map[string]string{{"id": "selected"}}})
	case path == "/api/v1/auth/me":
		reply(http.StatusOK, map[string]any{"user": map[string]string{
			"id": "account-a", "email": "reader@example.invalid",
		}})
	case path == "/api/v1/entitlements":
		reply(http.StatusOK, map[string]string{"lease": f.lease})
	case path == "/api/v1/usage/check":
		if r.Method != http.MethodGet || r.URL.Query().Get("limit_key") != "compute_minutes" {
			fail("bad usage check %s %s", r.Method, r.URL.RawQuery)
			return
		}
		remaining := f.remaining()
		f.checks = append(f.checks, remaining)
		reply(http.StatusOK, map[string]any{"limit_key": "compute_minutes", "remaining": remaining, "can_proceed": remaining != 0})
	case path == "/api/v1/usage/reservations" && r.Method == http.MethodPost:
		f.reserve(w, r, reply, fail)
	case strings.HasPrefix(path, "/api/v1/usage/reservations/"):
		parts := strings.Split(strings.TrimPrefix(path, "/api/v1/usage/reservations/"), "/")
		if len(parts) != 2 || r.Method != http.MethodPost {
			fail("bad reservation action %s %s", r.Method, path)
			return
		}
		id, action := parts[0], parts[1]
		hold := f.holds[id]
		if hold == nil {
			reply(http.StatusNotFound, map[string]string{"error": "unknown reservation"})
			return
		}
		switch action {
		case "finalize":
			f.finalize(w, r, hold, reply, fail)
		case "release":
			f.release++
			reply(http.StatusConflict, map[string]string{"error": "unexpected release"})
		case "refresh":
			f.refresh++
			reply(http.StatusConflict, map[string]string{"error": "unexpected refresh"})
		default:
			fail("unknown reservation action %q", action)
		}
	default:
		fail("unexpected route %s %s", r.Method, path)
	}
}

func (f *paidOwnerFixture) reserve(w http.ResponseWriter, r *http.Request, reply func(int, any), fail func(string, ...any)) {
	var payload struct {
		ExpectedUserID string `json:"expected_user_id"`
		LimitKey       string `json:"limit_key"`
		Amount         int64  `json:"amount"`
		WindowSeconds  int64  `json:"window_seconds"`
	}
	if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.ExpectedUserID != "account-a" || payload.LimitKey != "compute_minutes" || payload.Amount <= 0 || payload.WindowSeconds < 1 || payload.WindowSeconds > 86400 {
		fail("bad reservation payload for %s", r.URL.Path)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		fail("reservation without idempotency key")
		return
	}
	for _, existing := range f.holds {
		if existing.Key == key {
			reply(http.StatusOK, map[string]any{
				"reservation_id": existing.ID, "status": "pending", "limit_key": "compute_minutes",
				"amount": existing.Quantity, "expires_at": existing.ExpiresAt,
			})
			return
		}
	}
	if payload.Amount > f.remaining() {
		reply(http.StatusPaymentRequired, map[string]string{"error": "insufficient compute allowance"})
		return
	}
	f.next++
	hold := &paidHolder{
		ID: fmt.Sprintf("reservation-%d", f.next), Quantity: payload.Amount, Status: "pending",
		ExpiresAt: time.Now().UTC().Add(time.Duration(payload.WindowSeconds) * time.Second).Truncate(time.Second), Key: key,
	}
	f.holds[hold.ID] = hold
	// Lose the first successful reserve reply. The committed hold must be
	// returned unchanged for the same key on retry.
	if f.next == 1 {
		reply(http.StatusServiceUnavailable, map[string]string{"error": "reply lost"})
		return
	}
	reply(http.StatusOK, map[string]any{
		"reservation_id": hold.ID, "status": "pending", "limit_key": "compute_minutes",
		"amount": hold.Quantity, "expires_at": hold.ExpiresAt,
	})
}

func (f *paidOwnerFixture) finalize(w http.ResponseWriter, r *http.Request, hold *paidHolder, reply func(int, any), fail func(string, ...any)) {
	var payload struct {
		ActualAmount int64 `json:"actual_amount"`
	}
	if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.ActualAmount <= 0 || payload.ActualAmount > hold.Quantity {
		fail("bad finalize payload for %s", hold.ID)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		fail("finalize without idempotency key")
		return
	}
	if hold.Status == "finalized" {
		if hold.FinalKey != key || hold.Actual != payload.ActualAmount {
			fail("finalize retry changed key or amount for %s", hold.ID)
			return
		}
		reply(http.StatusOK, map[string]any{"reservation_id": hold.ID, "status": "finalized", "actual_amount": hold.Actual})
		return
	}
	hold.Status, hold.Actual, hold.FinalKey = "finalized", payload.ActualAmount, key
	f.used += hold.Actual
	// Lose the first finalize reply after the settlement committed.
	if f.used == hold.Actual {
		reply(http.StatusServiceUnavailable, map[string]string{"error": "reply lost"})
		return
	}
	reply(http.StatusOK, map[string]any{"reservation_id": hold.ID, "status": "finalized", "actual_amount": hold.Actual})
}

type paidSnapshot struct {
	holds   map[string]paidHolder
	used    int64
	checks  []int64
	events  []paidEvent
	failed  []string
	refresh int
	release int
	cap     int64
}

func (f *paidOwnerFixture) snapshot() paidSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := paidSnapshot{used: f.used, checks: append([]int64{}, f.checks...), events: append([]paidEvent{}, f.events...), failed: append([]string{}, f.failed...), refresh: f.refresh, release: f.release, cap: f.cap, holds: map[string]paidHolder{}}
	for id, h := range f.holds {
		out.holds[id] = *h
	}
	return out
}

func TestOptionalServicesPaidComputeSettlementAndCleanup(t *testing.T) {
	t.Run("proves capped authorized transaction settlement and cleanup through real owners [REQ:PS-P0-043]", func(t *testing.T) {
		_, source, _, ok := runtime.Caller(0)
		require.True(t, ok)
		dir := filepath.Dir(source)
		root := dir
		for {
			if _, err := os.Stat(filepath.Join(root, "scenarios", "compute-manager", "api", "go.mod")); err == nil {
				break
			}
			parent := filepath.Dir(root)
			if parent == root {
				t.Skip("Compute Manager API module is not present beside Prose Studio")
			}
			root = parent
		}
		cmAPI := filepath.Join(root, "scenarios", "compute-manager", "api")
		backing, err := filepath.Abs(filepath.Join(dir, "testdata", "paid_owner_integration_test.go"))
		require.NoError(t, err)

		const identity = "reader@example.invalid"
		const accountID = "account-a"
		const session = "fixture-session"
		const cap int64 = 60
		signer, err := consumeridentity.GenerateSigner("prose-fixture", "prose-fixture", time.Minute)
		require.NoError(t, err)
		keys, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey}).JWKS()
		require.NoError(t, err)
		lease, err := entitlementclient.Sign(entitlementclient.Payload{
			UserIdentity: identity, BusinessAccountID: "selected", Status: "active", NotAfter: time.Now().Add(time.Minute),
			AppEntitlements: []entitlementclient.AppEntitlement{{AppKey: "compute-manager", BundleKey: "business_suite", Status: "active", Limits: []entitlementclient.Limit{{Key: "compute_minutes", Value: cap, BundleKey: "business_suite"}}}},
		}, signer.KeyID, signer.Private)
		require.NoError(t, err)
		fixture := &paidOwnerFixture{t: t, cap: cap, lease: lease, keys: keys, holds: map[string]*paidHolder{}}
		server := httptest.NewServer(fixture)
		defer server.Close()

		// Prose Studio's production settings owner reads the same signed capped
		// allowance and refuses an unlinked account.
		s := setup(t)
		s.accountSession = func(ctx context.Context) (*accountview.View, error) {
			return accountview.Read(ctx, server.URL, session)
		}
		allowed := call(s, "GET", "entitlement?business_account_id=selected", "")
		require.Equal(t, http.StatusOK, allowed.Code, allowed.Body.String())
		var grant accountview.ComputeGrant
		require.NoError(t, json.Unmarshal(allowed.Body.Bytes(), &grant))
		require.Equal(t, "selected", grant.Account)
		require.Equal(t, cap, grant.Limit)
		require.NotContains(t, allowed.Body.String(), identity)
		require.NotContains(t, allowed.Body.String(), session)
		denied := call(s, "GET", "entitlement?business_account_id=other", "")
		require.Equal(t, http.StatusForbidden, denied.Code)

		overlay := filepath.Join(t.TempDir(), "overlay.json")
		raw, err := json.Marshal(map[string]any{"Replace": map[string]string{
			filepath.Join(cmAPI, "handlers", "rental", "prose_paid_owner_overlay_test.go"): backing,
		}})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(overlay, raw, 0o600))

		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		command := exec.CommandContext(ctx, "go", "test", "-overlay", overlay, "-run", "^TestProsePaidComputeEndToEnd$", "-count=1", "-v", "./handlers/rental")
		command.Dir = cmAPI
		command.Env = isolatedOwnerEnv(t, server.URL, accountID, session, cap)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("Compute Manager production owner journey failed: %v\n%s", err, output)
		}
		if !strings.Contains(string(output), "--- PASS: TestProsePaidComputeEndToEnd") {
			t.Fatalf("owner journey did not report a pass:\n%s", output)
		}

		state := fixture.snapshot()
		require.Empty(t, state.failed)
		require.Zero(t, state.release)
		require.Zero(t, state.refresh)
		require.Len(t, state.holds, 1)
		var hold paidHolder
		for _, h := range state.holds {
			hold = h
		}
		require.Greater(t, hold.Quantity, int64(0))
		require.LessOrEqual(t, hold.Quantity, cap)
		require.Equal(t, "finalized", hold.Status)
		require.Greater(t, hold.Actual, int64(0))
		require.LessOrEqual(t, hold.Actual, cap)
		require.Equal(t, hold.Actual, state.used)
		require.NotEmpty(t, hold.Key)
		require.Equal(t, "finalize:"+hold.ID, hold.FinalKey)
		require.GreaterOrEqual(t, len(state.checks), 2)
		require.Equal(t, cap, state.checks[0])
		require.Equal(t, cap-hold.Actual, state.checks[len(state.checks)-2])
		require.Equal(t, cap-hold.Actual, state.checks[len(state.checks)-1])

		var reserveKeys, finalizeKeys []string
		for _, event := range state.events {
			switch event.Path {
			case "/api/v1/usage/reservations":
				if event.Status != http.StatusPaymentRequired {
					require.NotEmpty(t, event.Key)
					reserveKeys = append(reserveKeys, event.Key)
				}
			case "/api/v1/usage/reservations/" + hold.ID + "/finalize":
				require.NotEmpty(t, event.Key)
				finalizeKeys = append(finalizeKeys, event.Key)
			}
		}
		require.Equal(t, 2, len(reserveKeys), "lost reserve reply must retry once with the same key")
		require.Equal(t, reserveKeys[0], reserveKeys[1])
		require.Equal(t, 2, len(finalizeKeys), "lost settle reply must retry once with the same key")
		require.Equal(t, finalizeKeys[0], finalizeKeys[1])
	})
}

func isolatedOwnerEnv(t *testing.T, fixtureURL, subject, session string, cap int64) []string {
	t.Helper()
	env := map[string]string{}
	for _, entry := range os.Environ() {
		if key, value, ok := strings.Cut(entry, "="); ok {
			env[key] = value
		}
	}
	scratch, err := filepath.Abs(t.TempDir())
	require.NoError(t, err)
	for _, path := range []string{"home", "storage", "resources"} {
		require.NoError(t, os.MkdirAll(filepath.Join(scratch, path), 0o700))
	}
	for key, value := range map[string]string{
		"VROOLI_HOME":                  filepath.Join(scratch, "home"),
		"VROOLI_STORAGE_ROOT":          filepath.Join(scratch, "storage"),
		"VROOLI_RESOURCE_STORAGE_ROOT": filepath.Join(scratch, "resources"),
		"VROOLI_CREDENTIAL_BACKEND":    "encrypted-file",
		"VROOLI_API_PORT":              "1",
		"DBUS_SESSION_BUS_ADDRESS":     "unix:path=/nonexistent",
		"VROOLI_AUTH_SOCKET":           filepath.Join(scratch, "auth.sock"),
		"GOWORK":                       "off",
		"PROSE_PAID_OWNER_FIXTURE":     fixtureURL,
		"PROSE_PAID_OWNER_SUBJECT":     subject,
		"PROSE_PAID_OWNER_TOKEN":       session,
		"PROSE_PAID_OWNER_CAP":         fmt.Sprint(cap),
	} {
		env[key] = value
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+env[key])
	}
	return out
}
