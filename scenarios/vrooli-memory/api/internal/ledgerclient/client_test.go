package ledgerclient

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	sourcerecall "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall"
	memoryrecall "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/recall"
	memoryrules "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/rules"
)

func TestLedgerHopUsesOnlyAttestedLocalIngress(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("owner socket is unavailable on this target")
	}
	ownerEndpoint := func(scenario string, handler http.Handler) {
		t.Helper()
		listener, err := localhttp.Listen(localhttp.ScenarioNamespace(scenario))
		require.NoError(t, err)
		server := &http.Server{Handler: handler}
		done := make(chan error, 1)
		go func() { done <- localhttp.Serve(server, listener) }()
		t.Cleanup(func() {
			_ = server.Close()
			_ = listener.Close()
			<-done
		})
	}
	ownerLedger := "memory-ledger-fixture-" + rand.Text()
	ownerEndpoint(ownerLedger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			http.Error(w, "owner RPC received caller credentials", http.StatusInternalServerError)
			return
		}
		switch {
		case localhttp.IsOwner(r.Context()):
			_, _ = io.WriteString(w, "owner")
		case localhttp.IsPersonalBrowser(r.Context()):
			_, _ = io.WriteString(w, "browser")
		default:
			http.Error(w, "invalid fixture ingress", http.StatusForbidden)
		}
	}))
	sharedLedger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer verified-by-ledger" || r.Header.Get("X-Vrooli-Local-HTTP-Role") != "" {
			http.Error(w, "unexpected shared credentials", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, "shared")
	}))
	t.Cleanup(sharedLedger.Close)
	shared, err := url.Parse(sharedLedger.URL)
	require.NoError(t, err)
	backend := &ingressClient{
		private: directHTTPClient(localhttp.NewScenarioTransport(ownerLedger, false)),
		browser: directHTTPClient(localhttp.NewScenarioBrowserTransport(ownerLedger)),
		network: directHTTPClient(nil), resolveShared: func(context.Context) (*url.URL, error) { return shared, nil },
	}
	front := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied, err := http.NewRequestWithContext(r.Context(), http.MethodPost, localhttp.BaseURL+"/fixture", nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		ForwardHeaders(r.Header, proxied.Header)
		resp, err := backend.Do(proxied)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
	ownerMemory := "memory-front-fixture-" + rand.Text()
	ownerEndpoint(ownerMemory, front)
	sharedMemory := httptest.NewServer(front)
	t.Cleanup(sharedMemory.Close)
	for _, route := range []struct {
		endpoint  string
		transport http.RoundTripper
		want      string
	}{
		{sharedMemory.URL, http.DefaultTransport, "shared"},
		{localhttp.BaseURL, localhttp.NewScenarioTransport(ownerMemory, false), "owner"},
		{localhttp.BaseURL, localhttp.NewScenarioBrowserTransport(ownerMemory), "browser"},
	} {
		t.Run(route.want, func(t *testing.T) {
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, route.endpoint+"/fixture", nil)
			require.NoError(t, err)
			request.Header.Set("Authorization", "Bearer verified-by-ledger")
			request.Header.Set("X-Vrooli-Local-HTTP-Role", "personal-browser")
			response, err := directHTTPClient(route.transport).Do(request)
			require.NoError(t, err)
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, response.StatusCode, "%s", body)
			require.Equal(t, route.want, string(body))
		})
	}
}

func TestTranslatePreservesWireCompatibleRecallContract(t *testing.T) {
	out := &sourcerecall.RecallRequest{}
	require.NoError(t, TranslateWithScope(&memoryrecall.RecallRequest{Query: "durable", Limit: 4}, out, ""))
	require.Equal(t, "durable", out.GetQuery())
	require.Equal(t, int32(4), out.GetLimit())
	require.Equal(t, DefaultScope, out.GetScope())
}

func TestNormalizeScopeDefaultsOnlyBlankValues(t *testing.T) {
	require.Equal(t, DefaultScope, NormalizeScope(""))
	require.Equal(t, "custom", NormalizeScope(" custom "))
}

func TestScopeOfPreservesExplicitRequestScope(t *testing.T) {
	require.Equal(t, "team-a", ScopeOf(&memoryrules.ListRulesRequest{Scope: "team-a"}))
	require.Equal(t, DefaultScope, ScopeOf(&memoryrules.ListRulesRequest{}))
}
