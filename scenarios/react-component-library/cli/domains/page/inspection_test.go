package page

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/browsercapture"
	pagev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/page"
)

func TestInspectScreenshotIsPrivateAndBound(t *testing.T) {
	const id = "44444444-4444-4444-8444-444444444444"
	data := []byte("\x89PNG\r\n\x1a\nfixture")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(data)
	}))
	defer server.Close()
	archive := browsercapture.Client{BaseURL: server.URL, HTTP: server.Client()}
	result := &pagev1.InspectResponse{ExecutionId: "another", ScreenshotUrl: server.URL + browsercapture.Path + "bundles/" + id + "/artifacts/pixels/desktop.png"}
	root := t.TempDir()
	require.Error(t, materializeInspection(t.Context(), archive, root, result))
	result.ExecutionId = id
	require.NoError(t, materializeInspection(t.Context(), archive, root, result))
	require.Empty(t, result.ScreenshotUrl)
	got, err := os.ReadFile(result.ScreenshotPath)
	require.NoError(t, err)
	require.Equal(t, data, got)
	meta, err := os.Stat(result.ScreenshotPath)
	require.NoError(t, err)
	require.Zero(t, meta.Mode().Perm()&0077)
}
