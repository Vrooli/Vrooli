package readiness

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/hostbroker"
	"vrooli-bridge/internal/onboard"
	internalreadiness "vrooli-bridge/internal/readiness"

	"github.com/gorilla/mux"
	_ "modernc.org/sqlite"
)

type readyPinger struct{ err error }

func (p readyPinger) PingContext(context.Context) error { return p.err }

func newReadinessStore(t *testing.T, endpoint internalreadiness.Endpoint) *internalreadiness.Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(internalreadiness.Schema()); err != nil {
		t.Fatal(err)
	}
	return internalreadiness.NewStore(db, endpoint)
}

type stubOnboard struct {
	onboard.Service
	ops    []onboard.Op
	events []onboard.StepEvent
}

type stubBroker struct {
	result   hostbroker.Result
	requests []hostbroker.Request
	err      error
}

func (s *stubBroker) Call(_ context.Context, request hostbroker.Request) (hostbroker.Result, error) {
	s.requests = append(s.requests, request)
	return s.result, s.err
}

func TestConfigureEndpointPersistsAndRejectsUnsafeURL(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "derived"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, store, true, Dependencies{}).Mount(router)
	request := httptest.NewRequest(http.MethodPut, "/api/v1/readiness/endpoint", strings.NewReader(`{"endpoint":"https://bridge.example.test","reachability_mode":"manual"}`))
	request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("configure status=%d body=%s", response.Code, response.Body.String())
	}
	selected, err := store.Resolve(context.Background())
	if err != nil || selected.URL != "https://bridge.example.test" || selected.Mode != "manual" {
		t.Fatalf("saved=%#v err=%v", selected, err)
	}
	unsafe := httptest.NewRequest(http.MethodPut, "/api/v1/readiness/endpoint", strings.NewReader(`{"endpoint":"http://127.0.0.1:18767","reachability_mode":"lan"}`))
	unsafe = unsafe.WithContext(auth.WithIdentity(unsafe.Context(), auth.Identity{OwnerID: "owner"}))
	blocked := httptest.NewRecorder()
	router.ServeHTTP(blocked, unsafe)
	if blocked.Code != http.StatusBadRequest {
		t.Fatalf("unsafe status=%d", blocked.Code)
	}
}

func TestInstallScriptBaseURLTracksRepositoryOverride(t *testing.T) {
	t.Setenv("VROOLI_GITHUB_REPOSITORY", "")
	t.Setenv("VROOLI_RELEASE_BASE_URL", "")
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", "")
	t.Setenv("VROOLI_RELEASE_VERSION", "")
	if got := installScriptBaseURL(""); got != "https://raw.githubusercontent.com/Vrooli/Vrooli/main/install" {
		t.Fatalf("default install base = %q", got)
	}
	t.Setenv("VROOLI_GITHUB_REPOSITORY", "Fork/Vrooli")
	if got := installScriptBaseURL(""); got != "https://raw.githubusercontent.com/Fork/Vrooli/main/install" {
		t.Fatalf("fork install base = %q", got)
	}
	// When the control plane serves its own release, scripts travel with it.
	t.Setenv("VROOLI_RELEASE_BASE_URL", "https://bridge.example.test/releases/v1.2.3")
	if got := installScriptBaseURL("http://192.168.1.173:18767"); got != "https://bridge.example.test/releases/v1.2.3/install" {
		t.Fatalf("controller-served install base = %q", got)
	}
}

func TestLegacySSHConnectionSourceDoesNotProduceSelfIPFirewallRule(t *testing.T) {
	got := remediationCandidateIP("192.168.1.176", "192.168.1.173", "http://192.168.1.173:18767")
	if got != "192.168.1.176" {
		t.Fatalf("candidate remediation IP = %q", got)
	}
}

func (s stubOnboard) ListOps(context.Context, onboard.ListFilter) ([]onboard.Op, error) {
	return s.ops, nil
}

func (s stubOnboard) GetOp(context.Context, string) (onboard.Op, []onboard.StepEvent, error) {
	return s.ops[0], s.events, nil
}

func TestReadinessIsOwnerGatedAndReportsDurableAdmission(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	broker := &stubBroker{result: hostbroker.Result{Version: "v1", Status: "verified", Evidence: hostbroker.Evidence{Available: true, Active: true}}}
	mod := Module(readyPinger{}, stubOnboard{ops: []onboard.Op{{ID: "op", Host: "mini", ControlPlaneURL: "http://192.168.1.173:18767", ReachabilityMode: "lan", State: onboard.StateFailed, FailureReason: onboard.FailureControlPlaneUnreachable}}, events: []onboard.StepEvent{{StepID: onboard.StepAdmission, Detail: "endpoint http://192.168.1.173:18767; candidate source 192.168.1.176; curl-exit-28"}}}, store, true, Dependencies{Broker: broker})
	router := mux.NewRouter()
	mod.Mount(router)
	unauth := httptest.NewRecorder()
	router.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d", unauth.Code)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil)
	request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	for _, expected := range []string{"\"status\":\"candidate_blocked\"", "\"endpoint\":\"http://192.168.1.173:18767\"", "\"listener\":true", "\"auth\":true", "\"storage\":true", "\"keys\":true", "\"host\":\"mini\"", "\"broker_available\":true", "\"candidate_ip\":\"192.168.1.176\""} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Fatalf("body %q missing %q", response.Body.String(), expected)
		}
	}
}

func TestReadinessDoesNotMislabelNonFirewallOnboardingFailureAsCandidateBlocked(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{ops: []onboard.Op{{ID: "op", Host: "mini", ControlPlaneURL: "http://192.168.1.173:18767", State: onboard.StateFailed, FailureReason: onboard.FailureEndpointNameUnresolvable}}}, store, true, Dependencies{}).Mount(router)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), `"status":"candidate_blocked"`) {
		t.Fatalf("non-firewall admission failure was mislabeled: %s", response.Body.String())
	}
}

type stubPendingJoinSource struct {
	candidate PendingJoinCandidate
	ok        bool
	err       error
}

func (s stubPendingJoinSource) PendingJoinCandidate(context.Context) (PendingJoinCandidate, bool, error) {
	return s.candidate, s.ok, s.err
}

func TestFirewallAdmissionAcceptsExplicitOwnerConfirmedCandidateWithoutOnboardingRecord(t *testing.T) {
	broker := &stubBroker{result: hostbroker.Result{Version: "v1", Status: "changed", Changed: true}}
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, newReadinessStore(t, internalreadiness.Endpoint{}), true, Dependencies{Broker: broker}).Mount(router)
	post := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(body)).
			WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	if response := post(`{"action":"allow","candidate_ip":"192.168.1.176"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("unconfirmed allow status=%d", response.Code)
	}
	if response := post(`{"action":"allow","confirm":true,"candidate_ip":"127.0.0.1"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("loopback allow status=%d", response.Code)
	}
	if response := post(`{"action":"allow","confirm":true,"candidate_ip":"192.168.1.0/24"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("cidr allow status=%d", response.Code)
	}
	if response := post(`{"action":"allow","confirm":true}`); response.Code != http.StatusConflict {
		t.Fatalf("missing candidate status=%d", response.Code)
	}
	response := post(`{"action":"allow","confirm":true,"candidate_ip":"192.168.1.176"}`)
	if response.Code != http.StatusOK || len(broker.requests) != 1 || broker.requests[0].Action != "bridge.ufw.allow" || broker.requests[0].Subject.CandidateIP != "192.168.1.176" {
		t.Fatalf("status=%d body=%s requests=%#v", response.Code, response.Body.String(), broker.requests)
	}
	preview := post(`{"action":"preview","candidate_ip":"192.168.1.176"}`)
	if preview.Code != http.StatusOK || len(broker.requests) != 1 || !strings.Contains(preview.Body.String(), `"candidate_ip":"192.168.1.176"`) {
		t.Fatalf("preview=%d body=%s requests=%d", preview.Code, preview.Body.String(), len(broker.requests))
	}
}

func TestFirewallAdmissionFallsBackToPendingJoinCandidate(t *testing.T) {
	broker := &stubBroker{result: hostbroker.Result{Version: "v1", Status: "verified", Evidence: hostbroker.Evidence{Available: true, Active: true, RuleFound: true}}}
	pending := stubPendingJoinSource{candidate: PendingJoinCandidate{Name: "win-laptop", Endpoint: "192.168.1.177", State: "pending"}, ok: true}
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"}), true, Dependencies{Broker: broker, PendingJoins: pending}).Mount(router)
	ready := httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	readyResponse := httptest.NewRecorder()
	router.ServeHTTP(readyResponse, ready)
	if readyResponse.Code != http.StatusOK {
		t.Fatalf("readiness status=%d body=%s", readyResponse.Code, readyResponse.Body.String())
	}
	for _, expected := range []string{`"pending_join"`, `"host":"win-laptop"`, `"source_ip":"192.168.1.177"`, `"rule_found":true`, `"broker_available":true`} {
		if !strings.Contains(readyResponse.Body.String(), expected) {
			t.Fatalf("body %q missing %q", readyResponse.Body.String(), expected)
		}
	}
	preview := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(`{"action":"preview"}`)).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	previewResponse := httptest.NewRecorder()
	router.ServeHTTP(previewResponse, preview)
	if previewResponse.Code != http.StatusOK || !strings.Contains(previewResponse.Body.String(), `"candidate_ip":"192.168.1.177"`) {
		t.Fatalf("preview=%d body=%s", previewResponse.Code, previewResponse.Body.String())
	}
}

func TestFirewallMutationRequiresOwnerAndConfirmation(t *testing.T) {
	broker := &stubBroker{result: hostbroker.Result{Version: "v1", Status: "changed", Changed: true}}
	onboardStub := stubOnboard{ops: []onboard.Op{{ID: "op", Host: "192.168.1.176", ControlPlaneURL: "http://192.168.1.173:18767", State: onboard.StateFailed, FailureReason: onboard.FailureControlPlaneUnreachable}}, events: []onboard.StepEvent{{StepID: onboard.StepAdmission, Detail: "candidate source 192.168.1.176"}}}
	router := mux.NewRouter()
	Module(readyPinger{}, onboardStub, newReadinessStore(t, internalreadiness.Endpoint{}), true, Dependencies{Broker: broker}).Mount(router)
	noConfirm := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(`{"action":"allow","candidate_ip":"192.168.1.176"}`)).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	blocked := httptest.NewRecorder()
	router.ServeHTTP(blocked, noConfirm)
	if blocked.Code != http.StatusBadRequest || len(broker.requests) != 0 {
		t.Fatalf("blocked=%d requests=%d", blocked.Code, len(broker.requests))
	}
	confirmed := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(`{"action":"allow","confirm":true,"candidate_ip":"192.168.1.176"}`)).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	ok := httptest.NewRecorder()
	router.ServeHTTP(ok, confirmed)
	if ok.Code != http.StatusOK || len(broker.requests) != 1 || broker.requests[0].Action != "bridge.ufw.allow" {
		t.Fatalf("status=%d requests=%#v", ok.Code, broker.requests)
	}
	wrong := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(`{"action":"allow","confirm":true,"candidate_ip":"192.168.1.177"}`)).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	wrongResponse := httptest.NewRecorder()
	router.ServeHTTP(wrongResponse, wrong)
	if wrongResponse.Code != http.StatusBadRequest || len(broker.requests) != 1 {
		t.Fatalf("wrong=%d requests=%d", wrongResponse.Code, len(broker.requests))
	}
	preview := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(`{"action":"preview","candidate_ip":"192.168.1.176"}`)).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	previewResponse := httptest.NewRecorder()
	router.ServeHTTP(previewResponse, preview)
	if previewResponse.Code != http.StatusOK || len(broker.requests) != 1 || !strings.Contains(previewResponse.Body.String(), `"status":"preview"`) {
		t.Fatalf("preview=%d body=%s requests=%d", previewResponse.Code, previewResponse.Body.String(), len(broker.requests))
	}
}

func TestReadinessPrefersPendingJoinOverStaleSSHForSingleScopedInspection(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	broker := &stubBroker{result: hostbroker.Result{Version: "v1", Status: "verified", Evidence: hostbroker.Evidence{Available: true, Active: true, RuleFound: true}}}
	onboardStub := stubOnboard{ops: []onboard.Op{{ID: "op", Host: "mini", ControlPlaneURL: "http://192.168.1.173:18767", State: onboard.StateFailed, FailureReason: onboard.FailureControlPlaneUnreachable}}, events: []onboard.StepEvent{{StepID: onboard.StepAdmission, Detail: "candidate source 192.168.1.176"}}}
	pending := stubPendingJoinSource{candidate: PendingJoinCandidate{Name: "win-laptop", Endpoint: "192.168.1.177", State: "pending"}, ok: true}
	router := mux.NewRouter()
	Module(readyPinger{}, onboardStub, store, true, Dependencies{Broker: broker, PendingJoins: pending}).Mount(router)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if len(broker.requests) != 1 || broker.requests[0].Action != "bridge.ufw.inspect" || broker.requests[0].Subject.CandidateIP != "192.168.1.177" {
		t.Fatalf("inspection requests=%#v", broker.requests)
	}
	body := response.Body.String()
	for _, expected := range []string{`"status":"ready"`, `"last_candidate"`, `"source_ip":"192.168.1.176"`, `"pending_join"`, `"source_ip":"192.168.1.177"`, `"rule_found":true`, `"managed":false`, `"candidate_ip":"192.168.1.177"`} {
		if !strings.Contains(body, expected) {
			t.Fatalf("body %q missing %q", body, expected)
		}
	}
	if strings.Count(body, `"candidate_ip"`) != 1 {
		t.Fatalf("expected one scoped firewall candidate_ip: %s", body)
	}
}

func TestReadinessPendingWithoutUsableIPDoesNotFallBackToStaleSSH(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	broker := &stubBroker{result: hostbroker.Result{Version: "v1", Status: "verified", Evidence: hostbroker.Evidence{Available: true, Active: true}}}
	onboardStub := stubOnboard{ops: []onboard.Op{{ID: "op", Host: "mini", ControlPlaneURL: "http://192.168.1.173:18767", State: onboard.StateFailed, FailureReason: onboard.FailureControlPlaneUnreachable}}, events: []onboard.StepEvent{{StepID: onboard.StepAdmission, Detail: "candidate source 192.168.1.176"}}}
	pending := stubPendingJoinSource{candidate: PendingJoinCandidate{Name: "win-laptop", Endpoint: "win-laptop.local", State: "pending"}, ok: true}
	router := mux.NewRouter()
	Module(readyPinger{}, onboardStub, store, true, Dependencies{Broker: broker, PendingJoins: pending}).Mount(router)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	if len(broker.requests) != 0 {
		t.Fatalf("stale SSH evidence was inspected instead of pending join: %#v", broker.requests)
	}
	body := response.Body.String()
	for _, expected := range []string{`"status":"ready"`, `"last_candidate"`, `"pending_join"`, `"broker_available":true`} {
		if !strings.Contains(body, expected) {
			t.Fatalf("body %q missing %q", body, expected)
		}
	}
	if strings.Contains(body, `"candidate_ip"`) {
		t.Fatalf("unscoped inspection emitted candidate_ip: %s", body)
	}
}

func TestFirewallMachineOriginReplacesStaleSSHHistory(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	broker := &stubBroker{result: hostbroker.Result{Version: "v1", Status: "changed", Changed: true}}
	onboardStub := stubOnboard{ops: []onboard.Op{{ID: "op", Host: "192.168.1.176", ControlPlaneURL: "http://192.168.1.173:18767", State: onboard.StateFailed, FailureReason: onboard.FailureControlPlaneUnreachable}}, events: []onboard.StepEvent{{StepID: onboard.StepAdmission, Detail: "candidate source 192.168.1.176"}}}
	pending := stubPendingJoinSource{candidate: PendingJoinCandidate{Name: "win-laptop", Endpoint: "192.168.1.177", State: "pending"}, ok: true}
	router := mux.NewRouter()
	Module(readyPinger{}, onboardStub, store, true, Dependencies{Broker: broker, PendingJoins: pending}).Mount(router)
	post := func(body string, owner bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(body))
		if owner {
			request = request.WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	if response := post(`{"action":"allow","confirm":true,"candidate_ip":"192.168.1.180","candidate_origin":"machine"}`, false); response.Code != http.StatusUnauthorized || len(broker.requests) != 0 {
		t.Fatalf("unauthenticated status=%d requests=%d", response.Code, len(broker.requests))
	}
	if response := post(`{"action":"allow","candidate_ip":"192.168.1.180","candidate_origin":"machine"}`, true); response.Code != http.StatusBadRequest || len(broker.requests) != 0 {
		t.Fatalf("unconfirmed status=%d requests=%d", response.Code, len(broker.requests))
	}
	if response := post(`{"action":"preview","candidate_ip":"192.168.1.180","candidate_origin":"machine"}`, true); response.Code != http.StatusOK || len(broker.requests) != 0 || !strings.Contains(response.Body.String(), `"candidate_ip":"192.168.1.180"`) {
		t.Fatalf("preview=%d body=%s requests=%d", response.Code, response.Body.String(), len(broker.requests))
	}
	response := post(`{"action":"allow","confirm":true,"candidate_ip":"192.168.1.180","candidate_origin":"machine"}`, true)
	var receipt firewallReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil || receipt.Subject.CandidateIP != "192.168.1.180" || receipt.Subject.Port != fixedAPIPort || receipt.Status != "changed" {
		t.Fatalf("action lost the reviewed subject: %v %s", err, response.Body)
	}
	if response.Code != http.StatusOK || len(broker.requests) != 1 || broker.requests[0].Action != "bridge.ufw.allow" || broker.requests[0].Subject.CandidateIP != "192.168.1.180" {
		t.Fatalf("machine allow status=%d body=%s requests=%#v", response.Code, response.Body.String(), broker.requests)
	}
	if response := post(`{"action":"allow","confirm":true,"candidate_ip":"192.168.1.180"}`, true); response.Code != http.StatusBadRequest || len(broker.requests) != 1 {
		t.Fatalf("legacy mismatch status=%d body=%s requests=%d", response.Code, response.Body.String(), len(broker.requests))
	}
	if response := post(`{"action":"allow","confirm":true,"candidate_ip":"192.168.1.180","candidate_origin":"browser"}`, true); response.Code != http.StatusBadRequest || len(broker.requests) != 1 {
		t.Fatalf("unknown origin status=%d body=%s requests=%d", response.Code, response.Body.String(), len(broker.requests))
	}
}

func TestFirewallMachineOriginValidationRejectsUnsafeCandidatesAndNonLANMode(t *testing.T) {
	broker := &stubBroker{result: hostbroker.Result{Version: "v1", Status: "changed", Changed: true}}
	lanStore := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, lanStore, true, Dependencies{Broker: broker}).Mount(router)
	post := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(body)).
			WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	for _, candidate := range []string{"", "8.8.8.8", "127.0.0.1", "::ffff:192.168.1.180", "224.0.0.1", "192.168.1.173", "192.168.001.180", "fd00::1", "169.254.1.5", "192.168.1.0/24"} {
		body := `{"action":"allow","confirm":true,"candidate_origin":"machine"}`
		if candidate != "" {
			body = `{"action":"allow","confirm":true,"candidate_origin":"machine","candidate_ip":"` + candidate + `"}`
		}
		if response := post(body); response.Code != http.StatusBadRequest {
			t.Fatalf("candidate %q status=%d body=%s", candidate, response.Code, response.Body.String())
		}
	}
	if len(broker.requests) != 0 {
		t.Fatalf("unsafe candidates reached broker: %#v", broker.requests)
	}
	for _, candidate := range []string{"10.1.2.3", "172.20.5.6"} {
		if response := post(`{"action":"preview","candidate_origin":"machine","candidate_ip":"` + candidate + `"}`); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), candidate) {
			t.Fatalf("valid private %q status=%d body=%s", candidate, response.Code, response.Body.String())
		}
	}
	tunnelStore := newReadinessStore(t, internalreadiness.Endpoint{URL: "https://bridge.example.test", Mode: "tunnel", Source: "configured"})
	tunnelRouter := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, tunnelStore, true, Dependencies{Broker: broker}).Mount(tunnelRouter)
	tunnelRequest := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/firewall", strings.NewReader(`{"action":"allow","confirm":true,"candidate_origin":"machine","candidate_ip":"192.168.1.180"}`)).
		WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	tunnelResponse := httptest.NewRecorder()
	tunnelRouter.ServeHTTP(tunnelResponse, tunnelRequest)
	if tunnelResponse.Code != http.StatusConflict || len(broker.requests) != 0 {
		t.Fatalf("tunnel status=%d body=%s requests=%d", tunnelResponse.Code, tunnelResponse.Body.String(), len(broker.requests))
	}
}

func TestReadinessPublishesCanonicalSetupProfiles(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, store, true, Dependencies{}).Mount(router)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	for _, expected := range []string{`"profiles"`, `"name":"minimal"`, `"name":"development"`, `"name":"production"`, `"bridge-node"`, `"skip_generated_packages":true`} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Fatalf("body %q missing %q", response.Body.String(), expected)
		}
	}
}

func TestJoinCommandRendersFromSharedContractAndResolvesEndpoint(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, store, true, Dependencies{}).Mount(router)
	post := func(body string, owner bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/join-command", strings.NewReader(body))
		if owner {
			request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{OwnerID: "owner"}))
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	if response := post(`{"os":"unix"}`, false); response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status=%d", response.Code)
	}
	response := post(`{"os":"windows","name":"win box","profile":"presence"}`, true)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	decoded := struct {
		Version         string `json:"version"`
		OS              string `json:"os"`
		Profile         string `json:"profile"`
		ControlPlaneURL string `json:"control_plane_url"`
		Commands        struct {
			Unix    string `json:"unix"`
			Windows string `json:"windows"`
		} `json:"commands"`
	}{}
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if decoded.Version != "v1" || decoded.OS != "windows" || decoded.Profile != "minimal" || decoded.ControlPlaneURL != "http://192.168.1.173:18767" {
		t.Fatalf("decoded metadata = %+v", decoded)
	}
	for _, expected := range []string{
		`-ControlPlaneUrl 'http://192.168.1.173:18767'`,
		`-Profile 'minimal'`,
		`-NodeName 'win box'`,
		`bridge-node.sh`,
		`install/bridge-node.ps1`,
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("body %q missing %q", body, expected)
		}
	}
	if response := post(`{"os":"plan9"}`, true); response.Code != http.StatusBadRequest {
		t.Fatalf("unsupported os status=%d", response.Code)
	}
	if response := post(`{"os":"unix","profile":"staging"}`, true); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "unknown setup profile") {
		t.Fatalf("unknown profile status=%d body=%s", response.Code, response.Body.String())
	}
	if response := post(`{"os":"unix","endpoint":"http://user:secret@bridge.test"}`, true); response.Code != http.StatusBadRequest {
		t.Fatalf("credential endpoint status=%d body=%s", response.Code, response.Body.String())
	}
	t.Setenv("VROOLI_GITHUB_REPOSITORY", "Fork/Vrooli")
	response = post(`{"profile":"minimal","limit":"look-only","release_version":"v1.2.3"}`, true)
	var limited joinCommandResponse
	if err := json.Unmarshal(response.Body.Bytes(), &limited); err != nil || response.Code != http.StatusOK ||
		limited.Profile != "minimal" || limited.Limit != "look-only" || limited.ReleaseVersion != "v1.2.3" ||
		limited.InstallBaseURL != "https://raw.githubusercontent.com/Fork/Vrooli/v1.2.3/install" ||
		!strings.Contains(limited.Commands.Windows, "-Version 'v1.2.3' -Limit 'look-only'") ||
		!strings.Contains(limited.Commands.Unix, "--limit 'look-only'") {
		t.Fatalf("limited command: %s, %v", response.Body.String(), err)
	}
	for _, bad := range []string{`{"limit":"inspect"}`, `{"release_version":"edge"}`} {
		if response := post(bad, true); response.Code != http.StatusBadRequest {
			t.Errorf("accepted invalid %s: %s", bad, response.Body.String())
		}
	}
}

func TestJoinCommandCarriesAControllerServedReleaseSource(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, store, true, Dependencies{}).Mount(router)

	// The controller advertises the signed release media it serves itself, so a
	// machine can connect without a foreign GitHub release.
	t.Setenv("VROOLI_RELEASE_BASE_URL", "https://192.168.1.173:18767/releases/v1.2.3/")
	status := httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	statusResponse := httptest.NewRecorder()
	router.ServeHTTP(statusResponse, status)
	if statusResponse.Code != http.StatusOK || !strings.Contains(statusResponse.Body.String(), `"release_base_url":"https://192.168.1.173:18767/releases/v1.2.3"`) {
		t.Fatalf("readiness did not advertise the release source: %s", statusResponse.Body.String())
	}

	post := func(body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/join-command", strings.NewReader(body)).
			WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	response := post(`{"os":"windows","name":"win-box","profile":"minimal","limit":"look-only","release_version":"v1.2.3"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var decoded joinCommandResponse
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if decoded.ReleaseBaseURL != "https://192.168.1.173:18767/releases/v1.2.3" {
		t.Fatalf("release base = %q", decoded.ReleaseBaseURL)
	}
	if !strings.Contains(decoded.Commands.Windows, `-ReleaseBaseUrl 'https://192.168.1.173:18767/releases/v1.2.3'`) {
		t.Fatalf("windows command missing the controller release source: %s", decoded.Commands.Windows)
	}
	if !strings.Contains(decoded.Commands.Unix, `VROOLI_RELEASE_BASE_URL='https://192.168.1.173:18767/releases/v1.2.3'`) {
		t.Fatalf("unix command missing the controller release source: %s", decoded.Commands.Unix)
	}

	// A foreign cleartext origin is refused, never silently accepted. A
	// controller's own HTTP origin is allowed (covered by the node-join unit
	// tests and the controller-served derivation below).
	t.Setenv("VROOLI_RELEASE_BASE_URL", "http://evil.example.test/releases")
	if response := post(`{"os":"unix","profile":"minimal"}`); response.Code != http.StatusBadRequest || strings.Contains(response.Body.String(), "release_base_url") {
		t.Fatalf("accepted a foreign cleartext release source: %d %s", response.Code, response.Body.String())
	}
}

func TestJoinCommandDerivesTheControllerServedReleaseSource(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, store, true, Dependencies{}).Mount(router)

	// A controller-owned media folder with a staged release makes the control
	// plane its own release host: no VROOLI_RELEASE_BASE_URL and no GitHub.
	media := t.TempDir()
	if err := os.WriteFile(filepath.Join(media, "release-info.json"), []byte(`{"version":"v1.2.3"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_MANAGED_RELEASE_FILES", media)
	t.Setenv("VROOLI_RELEASE_BASE_URL", "")

	const releaseBase = "http://192.168.1.173:18767/public/bridge/release/v1.2.3"
	status := httptest.NewRequest(http.MethodGet, "/api/v1/readiness", nil).WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	statusResponse := httptest.NewRecorder()
	router.ServeHTTP(statusResponse, status)
	if statusResponse.Code != http.StatusOK ||
		!strings.Contains(statusResponse.Body.String(), `"release_base_url":"`+releaseBase+`"`) {
		t.Fatalf("readiness did not advertise the controller as the release host: %s", statusResponse.Body.String())
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/join-command", strings.NewReader(`{"os":"windows","name":"win-box","profile":"minimal","limit":"look-only","release_version":"v1.2.3"}`)).
		WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var decoded joinCommandResponse
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if decoded.ReleaseBaseURL != releaseBase {
		t.Fatalf("controller-served release base = %q", decoded.ReleaseBaseURL)
	}
	// The version-agnostic wrapper stays on its HTTPS default until the operator
	// opts into full self-serving; only the release media is controller-served.
	if !strings.HasSuffix(decoded.InstallBaseURL, "/v1.2.3/install") || strings.Contains(decoded.InstallBaseURL, "192.168.1.173") {
		t.Fatalf("install base = %q", decoded.InstallBaseURL)
	}
	for _, want := range []string{
		`-ReleaseBaseUrl '` + releaseBase + `'`,
		`-Version 'v1.2.3'`,
		`-Limit 'look-only'`,
	} {
		if !strings.Contains(decoded.Commands.Windows, want) {
			t.Errorf("windows command missing %q: %s", want, decoded.Commands.Windows)
		}
	}
	if !strings.Contains(decoded.Commands.Unix, `VROOLI_RELEASE_BASE_URL='`+releaseBase+`'`) {
		t.Errorf("unix command missing the controller release source: %s", decoded.Commands.Unix)
	}
}

func TestJoinCommandUsesExplicitEndpointAndInstallBaseAndKeepsCodeInEnv(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.173:18767", Mode: "lan", Source: "configured"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, store, true, Dependencies{}).Mount(router)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/join-command", strings.NewReader(`{"name":"my laptop","profile":"development","endpoint":"http://cp/o'brien:18767/","install_base":"https://raw.githubusercontent.com/Fork/Vrooli/main/install/","pairing_code":"AB12-CD34"}`))
	request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	decoded := struct {
		InstallBaseURL string `json:"install_base_url"`
		Commands       struct {
			Unix    string `json:"unix"`
			Windows string `json:"windows"`
		} `json:"commands"`
	}{}
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if decoded.InstallBaseURL != "https://raw.githubusercontent.com/Fork/Vrooli/main/install" {
		t.Fatalf("install base = %q", decoded.InstallBaseURL)
	}
	for _, expected := range []string{
		`--control-plane-url 'http://cp/o'\''brien:18767'`,
		`--profile 'development'`,
		`--node-name 'my laptop'`,
		`BRIDGE_PAIRING_CODE='AB12-CD34'`,
	} {
		if !strings.Contains(decoded.Commands.Unix, expected) {
			t.Fatalf("unix command %q missing %q", decoded.Commands.Unix, expected)
		}
	}
	for _, expected := range []string{
		`-ControlPlaneUrl 'http://cp/o''brien:18767'`,
		`-Profile 'development'`,
		`-NodeName 'my laptop'`,
		`$env:BRIDGE_PAIRING_CODE = 'AB12-CD34'`,
		`https://raw.githubusercontent.com/Fork/Vrooli/main/install/bridge-node.ps1`,
	} {
		if !strings.Contains(decoded.Commands.Windows, expected) {
			t.Fatalf("windows command %q missing %q", decoded.Commands.Windows, expected)
		}
	}
	if strings.Contains(decoded.Commands.Unix, "--code") || strings.Contains(decoded.Commands.Windows, "pair redeem") {
		t.Fatalf("pairing code leaked into join argv: %+v", decoded.Commands)
	}
}

func TestJoinCommandRequiresConfiguredEndpointWhenNoneSupplied(t *testing.T) {
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, newReadinessStore(t, internalreadiness.Endpoint{}), true, Dependencies{}).Mount(router)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/join-command", strings.NewReader(`{"os":"unix"}`)).
		WithContext(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "owner"}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "no advertised endpoint") {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestJoinCommandAdvertisesPrivateHTTPSOnlyForItsOwnWindowsAddress(t *testing.T) {
	store := newReadinessStore(t, internalreadiness.Endpoint{URL: "http://192.168.1.20:18767", Mode: "lan", Source: "configured"})
	router := mux.NewRouter()
	Module(readyPinger{}, stubOnboard{}, store, true, Dependencies{PrivateHTTPS: true, ControlPlanePublicKey: "controller"}).Mount(router)
	for body, want := range map[string]bool{
		`{"os":"windows"}`: true,
		`{"os":"unix"}`:    false,
		`{"os":"windows","endpoint":"http://192.168.1.21:18767"}`: false,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/readiness/join-command", strings.NewReader(body))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{OwnerID: "owner"})))
		var got joinCommandResponse
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &got) != nil || got.PrivateHTTPS != want || strings.Contains(got.Commands.Windows, "--lan-tls") {
			t.Fatalf("request %s: status %d, listener %t", body, response.Code, got.PrivateHTTPS)
		}
	}
}
