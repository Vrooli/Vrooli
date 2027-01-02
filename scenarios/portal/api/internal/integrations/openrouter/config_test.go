package openrouter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveConfigRequiresAPIKey(t *testing.T) {
	t.Setenv(apiKeyEnv, "")

	got, err := ResolveConfig()

	require.ErrorIs(t, err, ErrAPIKeyMissing)
	require.Empty(t, got.APIKey)
}

func TestResolveConfigTrimsAPIKey(t *testing.T) {
	t.Setenv(apiKeyEnv, " test-key ")

	got, err := ResolveConfig()

	require.NoError(t, err)
	require.Equal(t, "test-key", got.APIKey)
}

func TestCheckConfigReportsMissingKeyWithoutPanic(t *testing.T) {
	t.Setenv(apiKeyEnv, "")

	got := CheckConfig()

	require.False(t, got.Configured)
	require.Equal(t, ErrAPIKeyMissing.Error(), got.Error)
}

func TestKeyGoesOnlyOverHTTPSOrToThisComputer(t *testing.T) {
	t.Setenv(apiKeyEnv, "test-only-key")
	for address, allowed := range map[string]bool{
		"":                                           true,
		"https://models.example.test/openai/v1":      true,
		"http://localhost:11434/v1":                  true,
		"http://127.0.0.1:11434/v1":                  true,
		"http://[::1]:11434/v1":                      true,
		"http://192.168.1.10:11434/v1":               false,
		"http://models.example.test/v1":              false,
		"http://localhost.example.test/v1":           false,
		"https://user:secret@models.example.test/v1": false,
		"http://user@localhost:11434/v1":             false,
		"ftp://localhost/v1":                         false,
		"models.example.test/v1":                     false,
		"https://":                                   false,
	} {
		t.Setenv(baseURLEnv, address)
		_, resolveErr := ResolveConfig()
		_, clientErr := NewClient(Config{APIKey: "test-only-key", BaseURL: address})
		if allowed {
			require.NoError(t, resolveErr, address)
			require.NoError(t, clientErr, address)
			continue
		}
		require.ErrorContains(t, resolveErr, baseURLEnv, address)
		require.ErrorContains(t, clientErr, baseURLEnv, address)
		require.NotContains(t, resolveErr.Error(), "secret")
	}
}

func TestRedirectNeverTakesTheKeyFromHTTPSToHTTP(t *testing.T) {
	var plain atomic.Int32
	insecure := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { plain.Add(1) }))
	defer insecure.Close()
	for _, target := range []string{insecure.URL + "/chat/completions", "http://192.168.1.10/chat/completions"} {
		secure := httptest.NewTLSServer(http.RedirectHandler(target, http.StatusTemporaryRedirect))
		client, err := NewClient(Config{APIKey: "test-only-key", BaseURL: secure.URL})
		require.NoError(t, err)
		client.httpClient.Transport = secure.Client().Transport
		err = client.StreamCompletion(context.Background(), CompletionRequest{Model: "m"}, func(StreamEvent) error { return nil })
		require.ErrorIs(t, err, errUnsafeRedirect, target)
		secure.Close()
	}
	require.Zero(t, plain.Load())
}
