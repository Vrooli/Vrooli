package business

import (
	"context"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/business"
	"deployment-manager/internal/testutil"
	"encoding/json"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func operator(req *http.Request) *http.Request {
	return req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{authz.WriteCapability, authz.ReadCapability}}))
}
func TestCommerceRequiresAuthority(t *testing.T) {
	r := mux.NewRouter()
	Handler{}.RegisterRoutes(r)
	for _, route := range [][2]string{{"GET", "money?month=2026-03"}, {"GET", "people"}, {"GET", "people/pending"}, {"GET", "people/planner"}, {"GET", "people/repairs"}, {"POST", "people"}, {"PUT", "people"}} {
		method, path := route[0], route[1]
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/business/"+path, nil))
		if w.Code != 403 {
			t.Fatalf("%s %s returned %d", method, path, w.Code)
		}
	}
}
func TestOneComplaintOnce(t *testing.T) {
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(business.Schema()); err != nil {
		t.Fatal(err)
	}
	r := mux.NewRouter()
	Handler{Inbox: business.Inbox{DB: db}}.RegisterRoutes(r)
	call := func(method, body string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/business/people?app=hidden", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, operator(req))
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	item := `{"app":"hidden","shop":"website","key":"ticket","kind":"Refund","body":"help","due":"2027-01-01T00:00:00Z"}`
	call("POST", strings.Replace(item, "2027-01-01T00:00:00Z", "", 1), 400)
	call("POST", item, 200)
	call("POST", item, 200)
	call("POST", strings.Replace(item, "help", "other", 1), 409)
	if got := call("GET", "", 200); strings.Count(got, "ticket") != 1 || !strings.Contains(got, "2027-01-01") {
		t.Fatal(got)
	}
	pending := httptest.NewRecorder()
	r.ServeHTTP(pending, operator(httptest.NewRequest("GET", "/api/v1/business/people/pending", nil)))
	if pending.Code != 200 || pending.Header().Get("Cache-Control") != "no-store" || strings.TrimSpace(pending.Body.String()) != `[{"app":"hidden","count":1,"refunds":1,"refusals":0,"due":"2027-01-01T00:00:00Z"}]` {
		t.Fatalf("unexpected workload summary %d %s", pending.Code, pending.Body)
	}
	draft := `{"app":"hidden","id":1,"revision":1,"draft":"Thank you","answered":true}`
	call("PUT", draft, 200)
	call("PUT", draft, 409)
	call("POST", item, 200)
	if got := call("GET", "", 200); !strings.Contains(got, `"answered":true`) || !strings.Contains(got, "Thank you") {
		t.Fatal(got)
	}
	call("POST", `{"app":"hidden","shop":"App Store","key":"apple","kind":"Store refusal","body":"missing screen"}`, 200)
	call("POST", `{"app":"hidden","shop":"App Store","key":"review","kind":"Review","body":"nice"}`, 200)
	call("POST", `{"app":"other","shop":"App Store","key":"apple","kind":"Store refusal","body":"another app"}`, 200)
	call("POST", `{"app":"hidden","shop":"Play","key":"play","kind":"Store refusal","body":"another shop"}`, 200)
	read := func(query string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, operator(httptest.NewRequest("GET", "/api/v1/business/people?"+query, nil)))
		if w.Code != code {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return strings.TrimSpace(w.Body.String())
	}
	read("refusals_for=App+Store", 400)
	read("app=hidden&refusals_for=", 400)
	const scope = "app=hidden&refusals_for=app+store"
	if got := read(scope, 200); strings.Count(got, `"body"`) != 1 || !strings.Contains(got, "missing screen") {
		t.Fatal(got)
	}
	call("PUT", `{"app":"hidden","id":2,"revision":1,"draft":"clarified","answered":true}`, 200)
	if got := read(scope, 200); got != "[]" {
		t.Fatal(got)
	}
}
func TestMoneyRequiresMatchingPeriodAndMode(t *testing.T) {
	live := true
	count := int64(1)
	report := Sales{Month: "2026-12", Sales: []Total{{App: "hidden", Shop: "website", Currency: "usd", Gross: 501, Orders: 1, Matched: &count, Live: &live}}}
	r := mux.NewRouter()
	Handler{Read: func(context.Context, string) (Sales, error) { return report, nil }}.RegisterRoutes(r)
	check := func(month string, want int) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, operator(httptest.NewRequest("GET", "/api/v1/business/money?month="+month, nil)))
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	check("bad", 400)
	check("2026-11", 503)
	check("2026-12", 200)
	fee := int64(0)
	report.Sales[0].Fees = &fee
	check("2026-12", 200)
	fee = 502
	check("2026-12", 502)
	fee = -1
	check("2026-12", 502)
	fee = 30
	report.Sales[0].Live = nil
	check("2026-12", 502)
}

func TestPlannerResolvesOnlyTheOwnerPage(t *testing.T) {
	for _, tc := range []struct{ base, want string }{
		{"https://planner.example/", `{"url":"https://planner.example/authoring"}`},
		{"", `{}`},
	} {
		r := mux.NewRouter()
		Handler{Planner: func(*http.Request) (string, error) { return tc.base, nil }}.RegisterRoutes(r)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, operator(httptest.NewRequest("GET", "/api/v1/business/people/planner?title=private", nil)))
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.TrimSpace(w.Body.String()) != tc.want {
			t.Fatalf("unexpected planner response: %d %s", w.Code, w.Body)
		}
	}
}

func TestCheckoutCohortsNeverDefaultMissingCountsToZero(t *testing.T) {
	zero, tooMany := int64(0), int64(4)
	row := Checkout{App: "hidden", Shop: "website", Started: 3, Paid: &zero}
	report := Sales{Checkouts: []Checkout{row}}
	report.filterCheckouts()
	if len(report.Checkouts) != 1 {
		t.Fatal("lost a confirmed zero")
	}
	for _, bad := range []Checkout{row, {App: "other", Shop: "website", Started: 3}, {App: "other", Shop: "play", Started: 3, Paid: &zero}, {App: "other", Shop: "website", Started: 3, Paid: &tooMany}, {App: "other", Shop: "website", Started: 0, Paid: &zero}} {
		report.Checkouts = []Checkout{row, bad}
		report.filterCheckouts()
		if report.Checkouts != nil {
			t.Fatal("accepted inconsistent session counts", bad)
		}
	}
}

func TestMoneyForwardsMeasuredZeroAndDropsPrivateCheckoutFields(t *testing.T) {
	var report Sales
	if err := json.Unmarshal([]byte(`{"month":"2026-12","sales":[],"checkouts":[{"app":"hidden","shop":"website","started":2,"paid":0,"session_id":"private-session"}]}`), &report); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Handler{Read: func(context.Context, string) (Sales, error) { return report, nil }}.RegisterRoutes(router)
	read := func() string {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, operator(httptest.NewRequest("GET", "/api/v1/business/money?month=2026-12", nil)))
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Header())
		}
		return w.Body.String()
	}
	if got := read(); !strings.Contains(got, `"paid":0`) || strings.Contains(got, "private-session") {
		t.Fatal(got)
	}
	report.Checkouts[0].Paid = nil
	if got := read(); strings.Contains(got, "checkouts") || !strings.Contains(got, `"sales":[]`) {
		t.Fatal(got)
	}
}

func TestAgentCannotConfirmReviewerSignIn(t *testing.T) {
	req := httptest.NewRequest("PUT", "/api/v1/business/people", strings.NewReader(`{"confirm_sign_in":{"version":"1.2"}}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorAgent, Subject: "writer", Verified: true, Scopes: []string{authz.WriteCapability}}))
	w := httptest.NewRecorder()
	Handler{}.people(w, req)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}

func TestPlannerDiscoveryFailureIsUnavailable(t *testing.T) {
	r := mux.NewRouter()
	Handler{Planner: func(*http.Request) (string, error) { return "https://stale.example", context.DeadlineExceeded }}.RegisterRoutes(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, operator(httptest.NewRequest(http.MethodGet, "/api/v1/business/people/planner", nil)))
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "stale.example") {
		t.Fatalf("unexpected planner response: %d %s", w.Code, w.Body)
	}
}
