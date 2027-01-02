package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
)

func TestStoreRunArtifactRouteRequiresVerifiedAgentSelfProvenance(t *testing.T) {
	runID := uuid.New()
	called := false
	verifier := provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		if token != "active-run-token" {
			return &cliutil.VerifyResult{Valid: false}, nil
		}
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: runID.String()}}, nil
	})
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})
	handler := provenance.Middleware(verifier)(authn.Middleware(authn.Config{})(AgentOperationMiddleware(next)))
	for _, tc := range []struct {
		name       string
		token      string
		wantStatus int
	}{
		{name: "verified self run", token: "active-run-token", wantStatus: http.StatusNoContent},
		{name: "anonymous", wantStatus: http.StatusForbidden},
		{name: "invalid identity", token: "invalid", wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			req := httptest.NewRequest(http.MethodPost, "http://localhost"+apiconnect.AgentManagerServiceStoreRunArtifactProcedure, nil)
			if tc.token != "" {
				req.Header.Set(cliutil.HeaderAgentIdentityToken, tc.token)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.wantStatus || called != (tc.wantStatus == http.StatusNoContent) {
				t.Fatalf("status=%d called=%t body=%s", w.Code, called, w.Body.String())
			}
		})
	}
}
