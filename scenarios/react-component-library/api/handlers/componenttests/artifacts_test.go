package componenttests

import (
	"database/sql"
	"encoding/json"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/browsercapture"
	_ "modernc.org/sqlite"
	"net/http"
	"net/http/httptest"
	domain "react-component-library/internal/componenttests"
	"testing"
)

func TestReportFilesAreBoundToTheirReport(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec("CREATE TABLE component_test_reports(id TEXT PRIMARY KEY, results_json TEXT)")
	require.NoError(t, err)
	const bundle = "44444444-4444-4444-8444-444444444444/artifacts/"
	const prefix = domain.ReportArtifactPrefix + "ctr_1/" + bundle
	data, err := json.Marshal(map[string][]domain.Artifact{"artifacts": {{Reference: prefix + "pixels/region.png"}, {Reference: prefix + "page/frozen.html"}}})
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO component_test_reports VALUES (?,?)", "ctr_1", string(data))
	require.NoError(t, err)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Error("leaked caller secrets")
		}
		switch req.URL.Path {
		case browsercapture.Path + "bundles/" + bundle + "pixels/region.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("\x89PNG\r\n\x1a\npixels"))
		case browsercapture.Path + "bundles/" + bundle + "page/frozen.html":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<script>not active</script>"))
		default:
			t.Errorf("unscoped request %s", req.URL.Path)
			http.NotFound(w, req)
		}
	}))
	defer origin.Close()
	r := mux.NewRouter()
	mountReportArtifacts(r, db, browsercapture.Client{BaseURL: origin.URL, HTTP: origin.Client()})
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "x")
		req.Header.Set("Cookie", "x=y")
		r.ServeHTTP(w, req)
		return w
	}
	image := get(prefix + "pixels/region.png")
	require.Equal(t, 200, image.Code)
	require.Equal(t, "image/png", image.Header().Get("Content-Type"))
	html := get(prefix + "page/frozen.html")
	require.Equal(t, "attachment", html.Header().Get("Content-Disposition"))
	require.Equal(t, "nosniff", html.Header().Get("X-Content-Type-Options"))
	for _, path := range []string{domain.ReportArtifactPrefix + "ctr_2/" + bundle + "pixels/region.png", prefix + "pixels/private.png", prefix + "pixels/region.png?extra", prefix + "%70ixels/region.png"} {
		require.Equal(t, 404, get(path).Code, path)
	}
}
