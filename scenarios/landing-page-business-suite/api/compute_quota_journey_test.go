//go:build lpbs_qualification

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/mux"
	"landing-page-business-suite-api/internal/commerce"
)

// Qualify the real manager client against the registered LPBS routes, an
// isolated PostgreSQL store, seeded plan, and ephemeral local user session.
// Lose the first successful reply after each subscription mutation commits.
func TestComputeQuotaOrderJourney(t *testing.T) {
	t.Setenv("TEST_DATABASE_URL", "")
	t.Setenv("BUNDLE_KEY", "business_suite")
	t.Setenv("GOWORK", "off")
	ctx := t.Context()
	executable := filepath.Join(t.TempDir(), "compute-qualification")
	build := exec.CommandContext(ctx, "go", "test", "-p", "1", "-c", "-tags", "compute_qualification", "-o", executable, "./handlers/instance")
	build.Dir = "../../compute-manager/api"
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build Compute Manager fixture: %s %v", out, err)
	}
	db := setupTestDB(t)
	if err := seedTierLimitsDefaults(db); err != nil {
		t.Fatal(err)
	}
	auth := newUserAuthServiceForTest(db, nil)
	user, err := auth.GetOrCreateUser(ctx, "compute-journey@example.test")
	if err != nil {
		t.Fatal(err)
	}
	pair, err := auth.CreateSession(ctx, user, "127.0.0.1", "compute-quota-journey")
	if err != nil {
		t.Fatal(err)
	}
	plans := NewPlanService(db)
	limits := commerce.NewLimitsService(db, "postgres", nil)
	s := setupMinimalAuthServer(t, auth)
	s.router = mux.NewRouter()
	s.accountService = newAccountService(db, plans, limits)
	s.usageService = newRuntimeUsageService(db, limits, "postgres", plans.BundleKey())
	s.limitsService = limits
	s.router.HandleFunc("/api/v1/auth/me", s.requireUserAuth(handleAuthMe(auth))).Methods(http.MethodGet)
	registerCreditsRoutes(s)
	if _, err := db.ExecContext(ctx, `INSERT INTO subscriptions(subscription_id,customer_email,status,plan_tier,bundle_key,created_at,updated_at)
 VALUES ('quota-test',$1,'active','solo',$2,NOW(),NOW()),
 ('another-bundle',$1,'active','business','unrelated',NOW(),NOW()+INTERVAL '1 minute')`, user.Email, plans.BundleKey()); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	keys := make(map[string]string)
	attempts := make(map[string]int)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			s.router.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		s.router.ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			t.Errorf("LPBS refused %q with %d", r.URL.Path, rec.Code)
			w.WriteHeader(rec.Code)
			return
		}
		key := r.Header.Get("Idempotency-Key")
		action := filepath.Base(r.URL.Path)
		mu.Lock()
		defer mu.Unlock()
		attempts[action]++
		if key == "" || keys[action] != "" && key != keys[action] {
			t.Errorf("changed replay key for %s", action)
		}
		keys[action] = key
		if attempts[action] == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.Copy(w, rec.Body)
	}))
	defer server.Close()
	fixture, err := json.Marshal(map[string]string{"subject": user.ID, "session": pair.AccessToken})
	if err != nil {
		t.Fatal(err)
	}
	run := exec.CommandContext(ctx, executable, "-test.run=^TestSubscriptionComputeAdmissionJourney$", "-test.v", "-test.timeout=1m")
	run.Env = []string{"VROOLI_COMPUTE_QUOTA_JOURNEY=" + server.URL}
	run.Stdin = bytes.NewReader(fixture)
	out, err := run.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestSubscriptionComputeAdmissionJourney") {
		t.Fatalf("manager journey: %s %v", out, err)
	}
	t.Log(strings.TrimSpace(string(out)))
	server.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(attempts) != 3 || attempts["reservations"] != 2 || attempts["refresh"] != 2 || attempts["finalize"] != 2 {
		t.Fatalf("lost replies were not retried: %v", attempts)
	}
	var holds, actual, usage, rows int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*),SUM(actual_amount) FROM credit_reservations WHERE user_identity=$1 AND app_bundle_key=$2 AND limit_key='compute_minutes' AND status='finalized' AND reserved_amount=60`, user.Email, plans.BundleKey()).Scan(&holds, &actual); err != nil || holds != 1 || actual != 1 {
		t.Fatalf("holds=%d actual=%d err=%v", holds, actual, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*),SUM(usage_amount) FROM usage_records WHERE user_identity=$1 AND app_bundle_key=$2 AND limit_key='compute_minutes'`, user.Email, plans.BundleKey()).Scan(&rows, &usage); err != nil || rows != 1 || usage != 1 {
		t.Fatalf("usage rows=%d minutes=%d err=%v", rows, usage, err)
	}
	// A connected customer can still have a cached paid display status
	// immediately after cancellation. It cannot authorize further capacity.
	if _, err := db.ExecContext(ctx, "UPDATE subscriptions SET status='canceled' WHERE subscription_id='another-bundle'"); err != nil {
		t.Fatal(err)
	}
	if status, err := s.accountService.GetSubscriptionContext(ctx, user.Email); err != nil || status.GetPlanTier() != "solo" {
		t.Fatalf("prime display cache: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE subscriptions SET status='canceled' WHERE subscription_id='quota-test'"); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/usage/check?limit_key=compute_minutes&tier=business", nil)
	request.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, request)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"can_proceed":false`) {
		t.Fatalf("canceled plan authorized compute: %d %s", rec.Code, rec.Body)
	}
	t.Logf("lost replies %v, one finalized hold, one PostgreSQL usage row, canceled tier blocked", attempts)
}
