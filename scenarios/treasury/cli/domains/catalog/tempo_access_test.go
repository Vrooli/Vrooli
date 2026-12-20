package catalog

import (
	"github.com/vrooli/cli-core/cliutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRunAccess(t *testing.T) {
	now := time.Unix(100, 0)
	result := &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run", ExpiresAt: 101}}
	check := func(want string) {
		t.Helper()
		if got := assessRun(result, now, "session", "one"); got.State != want || got.Next == "" {
			t.Fatal(want, got)
		}
	}
	check("owner_missing")
	result.Claims.Subject = "owner"
	check("capability_missing")
	result.Claims.Scopes = []string{"treasury:read", "other:write"}
	check("capability_missing")
	for _, scope := range []string{"treasury:write", "treasury:*", "*:write", "*:*", "*"} {
		result.Claims.Scopes = []string{scope}
		check("identity_checked")
	}
	if assessRun(result, now, "session", "*").State != "budget_missing" || assessRun(result, now, "", "one").State != "session_missing" {
		t.Fatal("missing selector accepted")
	}
	result.Claims.ExpiresAt = 100
	check("identity_unverified")
	result.Claims.ExpiresAt = 101
	result.Valid = false
	check("identity_unverified")
	result = nil
	check("identity_unverified")
}

func TestReviewStopsBeforeQuoteForOwnerlessRun(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/identity/verify" {
			t.Errorf("unexpected route %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"valid":true,"claims":{"run_id":"test","exp":4102444800,"scopes":["treasury:write"]}}`))
	}))
	defer server.Close()
	t.Setenv("AGENT_MANAGER_API_BASE", server.URL)
	t.Setenv("AGENT_MANAGER_API_URL", server.URL)
	t.Setenv(cliutil.EnvIdentityToken, "fixture")
	t.Setenv("VROOLI_AGENT_SESSION", "session")
	t.Setenv("TREASURY_BUDGET_ID", "budget")
	t.Setenv("PATH", t.TempDir())
	err := tempoPlan([]string{"openrouter", "test", "--review"})
	if err == nil || !strings.Contains(err.Error(), "owner_missing") {
		t.Fatal(err)
	}
}

func TestVerifiedRunLeaseSelector(t *testing.T) {
	const id = "a95ffcba-1287-416b-b703-55bfd4f6183f"
	result := &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: id, Subject: "owner", Scopes: []string{"treasury:write"}, ExpiresAt: 101}}
	const lease = `{"lease_status":"active","owner":{"kind":"agent-manager-run","ref":"` + id + `"}}`
	for _, item := range []string{lease, lease + "," + lease, strings.Replace(lease, "active", "expired", 1), strings.Replace(lease, id, "other", 1), strings.Replace(lease, "agent-manager-run", "terminal", 1), "invalid", ""} {
		access := resolveRunSelector(result, time.Unix(100, 0), "", "one", func() ([]byte, error) { return []byte(`{"sessions":[` + item + `]}`), nil })
		if access.RunID != id || (access.State == "identity_checked") != (item == lease) || (access.selector == id) != (item == lease) {
			t.Fatal(item, access)
		}
	}
}
