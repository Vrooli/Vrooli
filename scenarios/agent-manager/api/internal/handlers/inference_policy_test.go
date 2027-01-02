package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agent-manager/internal/domain"
	"agent-manager/internal/identity"
	"agent-manager/internal/inferencecapability"
	"agent-manager/internal/orchestration"
	"github.com/google/uuid"
	coreidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

func withInferencePolicyService(req *http.Request) *http.Request {
	principal := coreidentity.Principal{Kind: coreidentity.ActorService, Subject: inferencePolicyResolverSubject, Verified: true, Scopes: []string{inferencePolicyResolverScope}}
	return req.WithContext(coreidentity.WithPrincipal(req.Context(), principal))
}

type inferencePolicyPairFake struct {
	orchestration.IdentityPairService
	result *orchestration.IdentityPairVerifyResult
}

func (f inferencePolicyPairFake) VerifyIdentityPair(context.Context, string, string) (*orchestration.IdentityPairVerifyResult, error) {
	return f.result, nil
}

func approvedInferencePair(t *testing.T, runID uuid.UUID, policy *inferencecapability.Request) *orchestration.IdentityPairVerifyResult {
	t.Helper()
	encoded, err := json.Marshal(policy.Canonicalize())
	if err != nil {
		t.Fatal(err)
	}
	return &orchestration.IdentityPairVerifyResult{Valid: true, Operation: &orchestration.IdentityVerifyResult{Valid: true, Claims: &identity.Claims{
		RunID: runID, Subject: "human-owner", Meta: map[string]string{"inference_capability": string(encoded), "authorization_id": "approved-test-authorization"},
	}}}
}

func TestResolveInferencePolicyReturnsOnlyActiveRunPolicyForExactRole(t *testing.T) {
	runID := uuid.New()
	policy := &inferencecapability.Request{
		Source: inferencecapability.SourceOwnKey, ProviderAccountRef: "provider-account:openrouter-main",
		Roles:          []string{"browser.plan", "device.observe"},
		PrivacyClasses: []inferencecapability.PrivacyClass{inferencecapability.PrivacyPublic},
		ConsentRef:     "privacy-consent:computer-use", MaxSpendMicros: 150000,
	}
	run := &domain.Run{ID: runID, Status: domain.RunStatusRunning, OwnerSubject: "human-owner", ResolvedConfig: &domain.RunConfig{
		Features:  domain.FeatureFlags{InferenceCapability: policy},
		Admission: &domain.RunAdmission{CreateCaller: &domain.CreateRunCaller{Kind: "human", Subject: "human-owner"}},
	}}
	h := &Handler{svc: orchestration.HandlerServices{
		IdentityService:     browserIdentityFake{result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &identity.Claims{RunID: runID}, RunStatus: domain.RunStatusRunning}},
		IdentityPairService: inferencePolicyPairFake{result: approvedInferencePair(t, runID, policy)},
		RunService:          browserRunFake{run: run},
	}}
	call := func(body string) *httptest.ResponseRecorder {
		req := withInferencePolicyService(httptest.NewRequest(http.MethodPost, "/api/v1/inference/resolve-policy", strings.NewReader(body)))
		req.Header.Set(cliutil.HeaderAgentIdentityToken, "signed-run-token")
		if strings.Contains(body, `"source":"own-key"`) || strings.Contains(body, `"remote_requested":true`) {
			req.Header.Set(cliutil.HeaderAgentOperationToken, "approved-operation-token")
		}
		res := httptest.NewRecorder()
		h.ResolveInferencePolicy(res, req)
		return res
	}
	response := call(`{"role":"browser.plan","source":"own-key"}`)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"authority":"human-reviewed-operation-grant"`) || !strings.Contains(response.Body.String(), `"run_id":"`+runID.String()+`"`) || !strings.Contains(response.Body.String(), `"owner_subject":"human-owner"`) || !strings.Contains(response.Body.String(), `"authorization_id":"approved-test-authorization"`) {
		t.Fatalf("authorized policy resolution = %d %s", response.Code, response.Body.String())
	}
	unauthorized := httptest.NewRequest(http.MethodPost, "/api/v1/inference/resolve-policy", strings.NewReader(`{"role":"browser.plan"}`))
	unauthorized.Header.Set(cliutil.HeaderAgentIdentityToken, "signed-run-token")
	unauthorizedResponse := httptest.NewRecorder()
	h.ResolveInferencePolicy(unauthorizedResponse, unauthorized)
	if unauthorizedResponse.Code != http.StatusForbidden {
		t.Fatalf("run token without the Gateway service identity resolved policy: %d %s", unauthorizedResponse.Code, unauthorizedResponse.Body.String())
	}
	if strings.Index(response.Body.String(), `"browser.plan"`) > strings.Index(response.Body.String(), `"device.observe"`) {
		t.Fatalf("policy roles were not canonicalized: %s", response.Body.String())
	}
	if got := call(`{"role":"browser.plan.extra","source":"own-key"}`); got.Code != http.StatusForbidden {
		t.Fatalf("prefix role match accepted: %d %s", got.Code, got.Body.String())
	}
	if got := call(`{"role":"browser.plan","source":"local"}`); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"authority":"local-only"`) {
		t.Fatalf("local request was not constrained to local-only: %d %s", got.Code, got.Body.String())
	}
	if got := call(`{"role":"browser.plan","remote_requested":true}`); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"authority":"human-reviewed-operation-grant"`) || !strings.Contains(got.Body.String(), `"source":"own-key"`) {
		t.Fatalf("explicit remote-only profile did not resolve the frozen source: %d %s", got.Code, got.Body.String())
	}
	if got := call(`{"role":"browser.plan","run_id":"` + uuid.NewString() + `"}`); got.Code != http.StatusBadRequest {
		t.Fatalf("caller supplied run identity accepted: %d %s", got.Code, got.Body.String())
	}
}

func TestResolveInferencePolicyRequiresActiveValidIdentityAndPolicy(t *testing.T) {
	runID := uuid.New()
	h := &Handler{svc: orchestration.HandlerServices{
		IdentityService:     browserIdentityFake{result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &identity.Claims{RunID: runID}, RunStatus: domain.RunStatusParked}},
		IdentityPairService: inferencePolicyPairFake{result: approvedInferencePair(t, runID, &inferencecapability.Request{Source: inferencecapability.SourceOwnKey})},
		RunService: browserRunFake{run: &domain.Run{ID: runID, Status: domain.RunStatusRunning, ResolvedConfig: &domain.RunConfig{Features: domain.FeatureFlags{
			InferenceCapability: &inferencecapability.Request{Source: inferencecapability.SourceOwnKey},
		}}}},
	}}
	req := withInferencePolicyService(httptest.NewRequest(http.MethodPost, "/api/v1/inference/resolve-policy", strings.NewReader(`{"role":"browser.plan"}`)))
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "signed-run-token")
	res := httptest.NewRecorder()
	h.ResolveInferencePolicy(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("parked run policy returned: %d %s", res.Code, res.Body.String())
	}

	h.svc.IdentityService = browserIdentityFake{result: &orchestration.IdentityVerifyResult{Valid: true, Claims: &identity.Claims{RunID: runID}, RunStatus: domain.RunStatusRunning}}
	h.svc.IdentityPairService = inferencePolicyPairFake{result: approvedInferencePair(t, runID, &inferencecapability.Request{Source: inferencecapability.SourceOwnKey})}
	req = withInferencePolicyService(httptest.NewRequest(http.MethodPost, "/api/v1/inference/resolve-policy", strings.NewReader(`{"role":"browser.plan"}`)))
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "signed-run-token")
	res = httptest.NewRecorder()
	h.ResolveInferencePolicy(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("invalid stored policy returned: %d %s", res.Code, res.Body.String())
	}
}
