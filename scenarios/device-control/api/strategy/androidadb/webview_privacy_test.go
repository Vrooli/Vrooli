package androidadb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDiscoverWebViewRendererRedactsPathQueryFragmentAndUserInfo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":"page-1","type":"page","url":"https://alice:secret@example.test/private/album?token=private#photo"}]`))
	}))
	defer server.Close()

	rendererID, rendererURL, err := discoverWebViewRenderer(context.Background(), server.URL)
	require.NoError(t, err)
	require.Equal(t, "page-1", rendererID)
	require.Equal(t, "https://example.test", rendererURL)
	require.NotContains(t, rendererURL, "alice")
	require.NotContains(t, rendererURL, "private")
	require.NotContains(t, rendererURL, "secret")
}

func TestAttachWebViewRedactsInjectedRendererTargetURL(t *testing.T) {
	runner := &webViewLifecycleRunner{pids: "4321\n", sockets: "Num RefCount Protocol Flags Type St Inode Path\n" +
		"0001 2 0 10000 1 01 7 @webview_devtools_remote_4321\n"}
	adapter := NewWithRunner(runner, "serial-1")
	adapter.rendererTarget = func(context.Context, string) (string, string, error) {
		return "page-1", "https://example.test/private?account=secret#photo", nil
	}
	endpoint, err := adapter.AttachWebView(context.Background(), "com.example.safe")
	require.NoError(t, err)
	require.Equal(t, "https://example.test", endpoint.RendererURL)
}

func TestWebViewRendererURLRedactionHandlesOpaqueAndInvalidValues(t *testing.T) {
	require.Equal(t, "about:", sanitizeWebViewRendererURL("about:blank"))
	require.Equal(t, "file://", sanitizeWebViewRendererURL("file:///android_asset/index.html"))
	require.Empty(t, sanitizeWebViewRendererURL("://invalid"))
	require.Equal(t, "data:", sanitizeWebViewRendererURL("data:text/html,private"))
}

func TestDiscoverWebViewRendererBoundsSyntheticTargetList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxWebViewTargetListBytes+1)))
	}))
	defer server.Close()

	_, _, err := discoverWebViewRenderer(context.Background(), server.URL)
	require.ErrorContains(t, err, "exceeds 1048576 bytes")
	require.NotContains(t, err.Error(), "xxxxxxxx")
}

func TestDiscoverWebViewRendererBoundsSyntheticTargetCount(t *testing.T) {
	entry := `{"id":"target","type":"service_worker","url":"https://example.test"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[" + strings.TrimSuffix(strings.Repeat(entry+",", maxWebViewTargetCount+1), ",") + "]"))
	}))
	defer server.Close()

	_, _, err := discoverWebViewRenderer(context.Background(), server.URL)
	require.ErrorContains(t, err, "exceeds 128 targets")
	require.NotContains(t, err.Error(), "example.test")
}
