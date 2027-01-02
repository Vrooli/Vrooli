package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
)

func TestRequestActorIsTheOperatorOnlyWithoutAnAgentCredentialOrHarness(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{"the interface", nil, localActor},
		{"a CLI call from a coding harness", map[string]string{
			cliutil.HeaderHarnessSessionID: "session-1", cliutil.HeaderHarnessKind: "claude-code"}, "agent:claude-code"},
		{"a harness session with no kind", map[string]string{cliutil.HeaderHarnessSessionID: "session-1"}, "agent"},
		{"an agent token that could not be verified", map[string]string{
			cliutil.HeaderAgentIdentityToken: "opaque"}, "agent"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			handler := provenance.Middleware(nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = requestActor(r)
			}))
			request := httptest.NewRequest(http.MethodPost, "/api/quality/findings", nil)
			for key, value := range tc.headers {
				request.Header.Set(key, value)
			}
			handler.ServeHTTP(httptest.NewRecorder(), request)
			if got != tc.want {
				t.Fatalf("requestActor = %q, want %q", got, tc.want)
			}
		})
	}
	if got := requestActor(httptest.NewRequest(http.MethodPost, "/", nil)); got != localActor {
		t.Fatalf("a request with no provenance is the operator's, got %q", got)
	}
}
