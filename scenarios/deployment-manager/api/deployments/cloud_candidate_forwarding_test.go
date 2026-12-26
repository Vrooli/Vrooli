package deployments

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
)

func TestCandidateBuildForwardsOnlyVerifiedAgentCaller(t *testing.T) {
	var verified context.Context
	endpoint := provenance.Middleware(provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		if token != "agent-proof" {
			t.Fatalf("verifier token = %q", token)
		}
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run-1", Subject: "operator-1"}}, nil
	}))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { verified = r.Context() }))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/cloud/candidates/build", nil)
	req.Header.Set(cliutil.HeaderAgentIdentityToken, "agent-proof")
	endpoint.ServeHTTP(httptest.NewRecorder(), req)

	if provenance.ForwardedIdentityToken(verified) != "agent-proof" {
		t.Fatal("middleware did not retain the verified agent proof")
	}

	var received string
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get(cliutil.HeaderAgentIdentityToken)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer destination.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get(cliutil.HeaderAgentIdentityToken); got != "" {
			t.Errorf("identity proof escaped exact S2C origin: %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer other.Close()
	forwardedClient := candidateBuildHTTPClient(verified, destination.URL, &http.Client{Timeout: time.Second})
	if _, err := forwardedClient.Get(destination.URL); err != nil || received != "agent-proof" {
		t.Fatalf("exact-origin identity forwarding received=%q err=%v", received, err)
	}
	if _, err := forwardedClient.Get(other.URL); err != nil {
		t.Fatalf("non-destination call: %v", err)
	}
}
