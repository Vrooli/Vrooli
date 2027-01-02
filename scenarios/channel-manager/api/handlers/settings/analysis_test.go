package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	credential "github.com/vrooli/vrooli/packages/credentialclient-go"
)

func ownerRequest(method, path string, data any) *http.Request {
	raw, _ := json.Marshal(data)
	req := httptest.NewRequest(method, prefix+path, bytes.NewReader(raw))
	return req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Subject: "owner", Verified: true, Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, ExpiresAt: time.Now().Add(time.Minute)}))
}
func mountedCall(h handler, method, path string, input any) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.serve(rec, ownerRequest(method, path, input))
	return rec
}

type reviewOwnerStub struct {
	t                                         *testing.T
	operation, fingerprint                    string
	runs, receipts, grants, withdrawals       atomic.Int32
	refused, denied, badReceipt, revokeFailed atomic.Bool
}

func (stub *reviewOwnerStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "" {
		stub.t.Error("unexpected bearer")
	}
	switch r.URL.Path {
	case analysisPath + "/preview":
		fmt.Fprintf(w, `{"fingerprint":%q,"output_tokens":384,"facts":{"issue":"unknown","locale":"en","action":"click","step":1,"steps":3,"elapsed_ms":500,"caption":"private"},"sources":[{"source":"local","max_cost_micros":0},{"source":"vrooli-credits","max_cost_micros":50000}]}`, stub.fingerprint)
	case "/api/v1/studio/account":
		fmt.Fprintf(w, `{"status":"connected","credit_access":%t,"consent_available":true}`, !stub.denied.Load())
	case grantsPath:
		stub.grant(w, r)
	case grantsPath + "/private-id":
		stub.withdraw(w, r)
	case analysisPath, analysisPath + "/receipt":
		stub.analysis(w, r)
	default:
		stub.t.Errorf("unexpected endpoint %s", r.URL.Path)
	}
}

func (stub *reviewOwnerStub) grant(w http.ResponseWriter, r *http.Request) {
	stub.grants.Add(1)
	var input map[string]any
	if !read(r.Body, &input) || input["expected_payer"] != "account" || input["expected_issuer"] != "https://billing.example" {
		stub.t.Error("wrong consent scope")
	}
	if stub.refused.Load() {
		w.WriteHeader(403)
		return
	}
	w.WriteHeader(201)
	fmt.Fprint(w, `{"grant":{"id":"private-id","source":"vrooli-credits"},"receipt":"private-receipt"}`)
}

func (stub *reviewOwnerStub) withdraw(w http.ResponseWriter, r *http.Request) {
	if r.Method != "DELETE" {
		stub.t.Error("expected withdrawal")
	}
	stub.withdrawals.Add(1)
	if stub.revokeFailed.Load() {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(204)
}

func (stub *reviewOwnerStub) analysis(w http.ResponseWriter, r *http.Request) {
	var payload selection
	if !read(r.Body, &payload) || r.Header.Get("Idempotency-Key") != stub.operation {
		stub.t.Error("missing operation")
	}
	paid := payload.Source == "vrooli-credits"
	if paid && (payload.Payer != "account" || payload.Issuer != "https://billing.example") {
		stub.t.Error("wrong billing scope")
	}
	if r.URL.Path == analysisPath {
		if !stub.run(w, r, paid) {
			return
		}
	} else {
		stub.receipts.Add(1)
		if r.Header.Get("X-Vrooli-AI-Consent-Grant") != "" {
			stub.t.Error("read used fresh grant")
		}
	}
	if stub.badReceipt.Load() {
		w.WriteHeader(409)
		return
	}
	fmt.Fprintf(w, `{"operation_id":%q,"source":%q,"hypothesis":"An element changed.","checks":["Inspect step 1."],"cost_micros":0,"credits_charged":0,"secret":"private"}`, stub.operation, payload.Source)
}

func (stub *reviewOwnerStub) run(w http.ResponseWriter, r *http.Request, paid bool) bool {
	stub.runs.Add(1)
	if paid {
		if r.Header.Get("X-Vrooli-AI-Consent-Grant") != "private-receipt" || r.Header.Get("X-Vrooli-AI-Max-Cost-Micros") != "50000" {
			stub.t.Error("missing grant or limit")
		}
		if !stub.revokeFailed.Load() {
			w.WriteHeader(502)
			return false
		}
	} else if r.Header.Get("X-Vrooli-AI-Consent-Grant") != "" {
		stub.t.Error("local run used consent")
	}
	return true
}

func TestReviewNeverReplaysUnknownInferenceOrLeaksGrant(t *testing.T) {
	fingerprint := strings.Repeat("b", 64)
	operation := uuid.NewString()
	stub := &reviewOwnerStub{t: t, operation: operation, fingerprint: fingerprint}
	owner := httptest.NewServer(stub)
	defer owner.Close()
	h := handler{review: deviceReview{base: owner.URL, client: owner.Client()}, billing: &billing{session: &credential.ConsumerSessionResolver{LPBSBaseURL: "https://billing.example"}}}
	data := reviewRequest{Action: "preview", selection: selection{reviewQuery: reviewQuery{Execution: uuid.NewString(), Issue: "unknown", Locale: "en"}}}
	call := func(input reviewRequest, status int) string {
		rec := mountedCall(h, "POST", "analysis", input)
		require.Equal(t, status, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "private")
		return rec.Body.String()
	}
	require.Contains(t, call(data, 200), stub.fingerprint)
	call(reviewRequest{}, 400)
	data.Action = "run"
	data.Source = "vrooli-credits"
	data.Max = 50000
	data.Fingerprint = fingerprint
	call(data, 409)
	data.Approved = true
	call(data, 400)
	data.Operation = operation
	call(data, 403)
	data.Payer = "account"
	data.Issuer = "https://other.example"
	data.Max = 50001
	call(data, 409)
	data.Max = 50000
	invalid := data
	invalid.Issue = "navigation"
	call(invalid, 409)
	stub.denied.Store(true)
	call(data, 403)
	stub.denied.Store(false)
	stub.refused.Store(true)
	call(data, 403)
	stub.refused.Store(false)
	require.Zero(t, stub.runs.Load())
	require.Contains(t, call(data, 502), "Outcome unknown")
	require.EqualValues(t, 1, stub.withdrawals.Load())
	data.Action = "receipt"
	first := call(data, 200)
	require.JSONEq(t, first, call(data, 200))
	require.EqualValues(t, 2, stub.receipts.Load())
	require.EqualValues(t, 1, stub.runs.Load())
	require.EqualValues(t, 2, stub.grants.Load())
	stub.badReceipt.Store(true)
	call(data, 409)
	stub.badReceipt.Store(false)
	data.Action = "run"
	stub.revokeFailed.Store(true)
	require.Contains(t, call(data, 200), `"consent_warning":true`)
	data.Source = "local"
	data.Max = 0
	call(data, 400)
	data.Payer = ""
	require.Contains(t, call(data, 200), "An element changed")
	require.EqualValues(t, 2, stub.withdrawals.Load())
}

func (s *fakeStore) Resolve(context.Context, string, string) (string, error) { return s.token, nil }

func TestOwnerSessionRotationPendingAndCancel(t *testing.T) {
	var slow, unavailable atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unavailable.Load() {
			http.Error(w, "private diagnostic", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/device":
			fmt.Fprint(w, `{"device_code":"private","user_code":"CODE","expires_in":60}`)
		case "/api/v1/auth/device/token":
			if slow.Load() {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"slow_down"}`)
				return
			}
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"access_denied"}`)
		case "/api/v1/auth/refresh":
			fmt.Fprint(w, `{"access_token":"private","refresh_token":"rotated","expires_at":"2099-01-01T00:00:00Z"}`)
		case "/api/v1/business-accounts":
			if r.Header.Get("Authorization") != "Bearer private" {
				t.Error("missing access token")
			}
			fmt.Fprint(w, `{"accounts":[]}`)
		}
	}))
	defer upstream.Close()
	store := &fakeStore{}
	h := handler{}
	require.Equal(t, 503, mountedCall(h, "GET", "billing", nil).Code)
	h.billing = &billing{session: &credential.ConsumerSessionResolver{Credentials: store, LPBSBaseURL: upstream.URL, HTTPClient: upstream.Client()}}
	require.JSONEq(t, `{"linked":false}`, mountedCall(h, "GET", "billing", nil).Body.String())
	sign := func(action string, status int) string {
		result := mountedCall(h, "POST", "signin", map[string]string{"action": action, "code": "CODE"})
		require.Equal(t, status, result.Code)
		require.NotContains(t, result.Body.String(), "private")
		return result.Body.String()
	}
	unavailable.Store(true)
	sign("begin", 503)
	unavailable.Store(false)
	sign("begin", 200)
	sign("invalid", 400)
	slow.Store(true)
	require.Contains(t, sign("check", 200), "pending")
	require.Contains(t, sign("check", 200), "pending")
	sign("cancel", 200)
	sign("check", 409)
	slow.Store(false)
	sign("begin", 200)
	sign("check", 409)
	store.token = "test"
	unavailable.Store(true)
	require.Equal(t, 503, mountedCall(h, "GET", "billing", nil).Code)
	unavailable.Store(false)
	require.Equal(t, 200, mountedCall(h, "GET", "billing", nil).Code)
	require.Equal(t, "rotated", store.token)
	unavailable.Store(true)
	require.Equal(t, 503, mountedCall(h, "GET", "billing", nil).Code)
}

func TestMountedSettingsRefuseUnknownOrUnverifiedRequests(t *testing.T) {
	t.Setenv("LPBS_URL", "http://not-local.invalid")
	router := mux.NewRouter()
	Module().Mount(router)
	for _, route := range []string{"billing", "analysis", "signin"} {
		method := "POST"
		if route == "billing" {
			method = "GET"
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, prefix+route, nil))
		require.Equal(t, 403, w.Code)
	}
	require.Equal(t, 404, mountedCall(handler{}, "GET", "unknown", nil).Code)
}

func TestTestWorkspaceCannotReachRealAccounts(t *testing.T) {
	var h handler
	for _, path := range []string{"analysis", "billing", "signin", "alerts"} {
		req := ownerRequest("POST", path, nil)
		rec := httptest.NewRecorder()
		h.serve(rec, req.WithContext(database.WithTestMode(req.Context())))
		require.Equal(t, 403, rec.Code)
	}
}
