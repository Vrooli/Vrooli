package surfaces

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"portal/internal/appreports"
)

type swarmFixTestVerifier struct{}

func validFixBody(t *testing.T, service *appreports.SwarmFixService) string {
	t.Helper()
	input := appreports.FixSubmission{ReportID: "123e4567-e89b-12d3-a456-426614174000", Scenario: "ai-gateway", OwnerURL: "https://owner.example/", Variant: "live", Severity: "high", Title: "Provider list fails", Description: "The provider list remains empty after loading."}
	digest, err := service.Prepare(context.Background(), "actor-token", input)
	if err != nil {
		t.Fatal(err)
	}
	input.IntentDigest = digest
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (swarmFixTestVerifier) Verify(_ context.Context, token string) (identity.Principal, error) {
	if token != "actor-token" {
		return identity.Principal{}, errors.New("unknown actor")
	}
	return identity.Principal{Verified: true, Kind: identity.ActorHuman, Subject: "actor-1", ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func TestSwarmFixHandlerRequiresVerifiedActorAndForwardsOwnerDecision(t *testing.T) {
	ownerCalls := 0
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ownerCalls++
		if r.Header.Get("Authorization") != "Bearer actor-token" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "private 5xx owner policy detail should not escape")
	}))
	defer owner.Close()
	service := &appreports.SwarmFixService{
		ResolveSwarmURL: func(context.Context) (string, error) { return owner.URL, nil },
		ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://owner.example/", nil },
	}
	handler := &swarmFixHandler{service: service, verifier: swarmFixTestVerifier{}}
	body := validFixBody(t, service)
	unauthenticated := httptest.NewRecorder()
	handler.Submit(unauthenticated, httptest.NewRequest(http.MethodPost, "/api/v1/application-fixes", strings.NewReader(body)))
	if unauthenticated.Code != http.StatusUnauthorized || ownerCalls != 0 {
		t.Fatalf("unauthenticated status=%d owner calls=%d", unauthenticated.Code, ownerCalls)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/application-fixes", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer actor-token")
	response := httptest.NewRecorder()
	handler.Submit(response, request)
	if response.Code != http.StatusServiceUnavailable || ownerCalls != 1 {
		t.Fatalf("status=%d owner calls=%d body=%s", response.Code, ownerCalls, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "private 5xx owner policy detail") {
		t.Fatal("owner detail leaked through Portal")
	}
}

func TestSwarmFixHandlerReturnsReceiptWithoutPersistingOrCallingNotificationHub(t *testing.T) {
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/backlog" {
			t.Errorf("owner request %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
		}
		var item struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(r.FormValue("item")), &item); err != nil {
			t.Errorf("item: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"item":{"kind":"`+item.Kind+`","name":"`+item.Name+`"}}`)
	}))
	defer owner.Close()
	service := &appreports.SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return owner.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://owner.example/", nil }}
	handler := &swarmFixHandler{service: service, verifier: swarmFixTestVerifier{}}
	body := validFixBody(t, service)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/application-fixes", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer actor-token")
	response := httptest.NewRecorder()
	handler.Submit(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var receipt appreports.FixReceipt
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "created" || receipt.Kind != "fix" || receipt.URL != "/apps/swarm-manager/proxy/backlog/fix/"+receipt.Name {
		t.Fatalf("receipt=%+v", receipt)
	}
}

func TestSwarmFixHandlerRejectsUnknownPayloadAndOversizedBody(t *testing.T) {
	service := &appreports.SwarmFixService{}
	handler := &swarmFixHandler{service: service, verifier: swarmFixTestVerifier{}}
	for _, body := range []string{`{"unexpected":true}`, strings.Repeat("x", (1<<20)+1)} {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/application-fixes", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer actor-token")
		response := httptest.NewRecorder()
		handler.Submit(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("body len %d status=%d", len(body), response.Code)
		}
	}
}

// This mounts the same ApplicationReportsModule constructor used by main.go;
// it exercises the registered REST routes rather than calling the handler directly.
// [REQ:OT-P0-007] Exercise the routes registered by the production module mount.
func TestMountedApplicationReportsModuleFixRoutesPrepareAndRejectUnsafeBodies(t *testing.T) {
	ownerCalls := 0
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ownerCalls++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "private 5xx owner detail")
	}))
	defer owner.Close()
	fixes := &appreports.SwarmFixService{ResolveSwarmURL: func(context.Context) (string, error) { return owner.URL, nil }, ResolveOwnerURL: func(context.Context, string, string) (string, error) { return "https://owner.example/", nil }}
	module := applicationReportsModule(nil, fixes, swarmFixTestVerifier{}, &swarmFixHandler{})
	router := mux.NewRouter()
	module.Mount(router)
	call := func(path, body string, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if auth {
			req.Header.Set("Authorization", "Bearer actor-token")
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	body := `{"report_id":"123e4567-e89b-12d3-a456-426614174000","scenario":"ai-gateway","owner_url":"https://owner.example/","instance_variant":"live","severity":"high","title":"Provider list fails","description":"The provider list remains empty after loading."}`
	if got := call("/api/v1/application-fixes/prepare", body, false); got.Code != http.StatusUnauthorized || ownerCalls != 0 {
		t.Fatalf("anonymous prepare status=%d owner calls=%d", got.Code, ownerCalls)
	}
	prepared := call("/api/v1/application-fixes/prepare", body, true)
	if prepared.Code != http.StatusOK || ownerCalls != 0 || !strings.Contains(prepared.Body.String(), "sha256:") {
		t.Fatalf("prepare status=%d owner calls=%d body=%s", prepared.Code, ownerCalls, prepared.Body.String())
	}
	for _, bad := range []string{`{"unexpected":true}`, body + ` {}`, strings.Repeat("x", (1<<20)+1)} {
		if got := call("/api/v1/application-fixes", bad, true); got.Code != http.StatusBadRequest || ownerCalls != 0 {
			t.Errorf("bad body len=%d status=%d owner calls=%d", len(bad), got.Code, ownerCalls)
		}
	}
	var prep struct {
		IntentDigest string `json:"intent_digest"`
	}
	if err := json.Unmarshal(prepared.Body.Bytes(), &prep); err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	_ = json.Unmarshal([]byte(body), &payload)
	payload["intent_digest"] = prep.IntentDigest
	encoded, _ := json.Marshal(payload)
	denied := call("/api/v1/application-fixes", string(encoded), true)
	if denied.Code != http.StatusServiceUnavailable || ownerCalls != 1 || strings.Contains(denied.Body.String(), "private 5xx owner detail") {
		t.Fatalf("mounted submit status=%d owner calls=%d body=%s", denied.Code, ownerCalls, denied.Body.String())
	}
}

var _ authn.TokenVerifier = swarmFixTestVerifier{}
