//go:build lpbs_qualification || lpbs_rehearsal

package serviceorders

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
)

func TestWebsiteVerificationRehearsalPagesStayDirectAndBounded(t *testing.T) {
	router := mux.NewRouter()
	h := newTestHandler(t, &runtimeStub{})
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("local trial"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other.txt"), []byte("private"), 0600))
	require.NoError(t, h.RegisterVerificationPages(router, dir))
	h.RegisterRoutes(router)
	router.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	const path = "/services/website-verification/"
	const local = "127.0.0.1:8080"
	const remote = "192.0.2.4:12000"
	rec := request(t, router, http.MethodGet, path, "", local)
	require.Equal(t, 200, rec.Code)
	require.Equal(t, "local trial", rec.Body.String())
	require.Equal(t, "noindex, nofollow", rec.Header().Get("X-Robots-Tag"))
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.Equal(t, 403, request(t, router, http.MethodGet, path, "", remote).Code)
	require.Equal(t, 404, request(t, router, http.MethodGet, path+"other.txt", "", local).Code)
	require.Equal(t, 204, request(t, router, http.MethodGet, "/health", "", remote).Code)
	require.Equal(t, 200, request(t, router, http.MethodGet, "/api/v1/service-orders/offer?offer_id=company-market-scan&offer_version=1", "", local).Code)
}
