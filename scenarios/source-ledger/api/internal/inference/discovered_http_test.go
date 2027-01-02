package inference

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
)

func TestDiscoveredHTTPHandlesGatewayOutageAndAddressChange(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/gateway/connect.Service/Method" || r.URL.Query().Get("mode") != "test" {
			t.Errorf("unexpected gateway target %s", r.URL)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	providerOffline := errors.New("gateway unavailable")
	address := ""
	client := DiscoveredHTTP{
		Client: server.Client(),
		Resolve: func(context.Context) (string, error) {
			if address == "" {
				return "", providerOffline
			}
			return address, nil
		},
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, GatewayPlaceholder+"/connect.Service/Method?mode=test", nil)
	require.NoError(t, err)
	_, err = client.Do(req)
	require.ErrorIs(t, err, providerOffline)

	address = server.URL + "/gateway"
	response, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusNoContent, response.StatusCode)
	require.Equal(t, GatewayPlaceholder+"/connect.Service/Method?mode=test", req.URL.String())
}

func TestDiscoveredHTTPUsesAbsoluteConnectRequestPathWithoutGatewayPrefix(t *testing.T) {
	requestTarget := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestTarget <- r.RequestURI
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client := DiscoveredHTTP{Client: server.Client(), Resolve: func(context.Context) (string, error) { return server.URL, nil }}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, GatewayPlaceholder+"/connect.Service/Method?mode=test", nil)
	require.NoError(t, err)
	response, err := client.Do(req)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, "/connect.Service/Method?mode=test", <-requestTarget)
}

func TestDiscoveredHTTPLeavesInferenceOfflineForLeasedRequests(t *testing.T) {
	client := DiscoveredHTTP{
		Resolve: func(context.Context) (string, error) {
			t.Error("leased request reached gateway discovery")
			return "", nil
		},
	}
	req, err := http.NewRequestWithContext(database.WithTestMode(t.Context()), http.MethodPost, GatewayPlaceholder+"/connect.Service/Method", nil)
	require.NoError(t, err)
	_, err = client.Do(req)
	require.ErrorContains(t, err, "unavailable in a leased ledger")
}
