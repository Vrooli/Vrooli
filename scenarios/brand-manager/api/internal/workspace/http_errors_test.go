package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brand-manager/internal/assets"
	"brand-manager/internal/generation"
	"github.com/stretchr/testify/require"
)

func assertFailure(t *testing.T, w *httptest.ResponseRecorder, status int, code, guidance string) {
	t.Helper()
	require.Equal(t, status, w.Code, w.Body.String())
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	require.Empty(t, w.Header().Get("ETag"))
	var body map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Equal(t, code, body["code"])
	require.Contains(t, body["message"], guidance)
	require.Equal(t, body["message"], body["error"])
}

func TestWorkspaceRecoveryActions(t *testing.T) {
	_, mux := fixture(t)
	const path = "/brands/river"
	const proposal = `{"id":"river","name":"River","ver":1}`
	assertFailure(t, conditional(mux, "GET", path, "", "", ""), 404, "not_found", "Refresh")
	assertFailure(t, conditional(mux, "GET", "/brands/bad%2Fid", "", "", ""), 400, "invalid_identifier", "identifier")
	assertFailure(t, conditional(mux, "PUT", path, proposal, "X-Vrooli-Test-Mode", "1"), 403, "permission_denied", "Routed tests")
	assertFailure(t, conditional(mux, "PUT", path, proposal, "If-Match", "*"), 412, "revision_conflict", "copy")
	assertFailure(t, conditional(mux, "PUT", path, `{"id":"river","name":"River","ver":3}`, "", ""), 409, "version_conflict", "approval")
	request(t, mux, "PUT", "/settings", `{"second":true}`, 200)
	assertFailure(t, conditional(mux, "PUT", path, proposal, "", ""), 409, "review_required", "second review")
	assertFailure(t, conditional(mux, "POST", path+"/review", proposal+" {}", "", ""), 400, "invalid_document", "one JSON object")
	large := strings.Replace(proposal, "River", strings.Repeat("x", 24001), 1)
	assertFailure(t, conditional(mux, "POST", path+"/review", large, "", ""), 413, "payload_too_large", "24,000")
	req := httptest.NewRequest("PUT", "/api/v1/workspace"+path, strings.NewReader(proposal))
	req.ContentLength = 65 << 20
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	assertFailure(t, w, 413, "payload_too_large", "64 MiB")
	request(t, mux, "GET", path, "", 404)
}

func TestStorageFailuresDoNotMasqueradeAsMissingRecords(t *testing.T) {
	s, mux := fixture(t)
	path := filepath.Join(s.root, "brands")
	require.NoError(t, os.Rename(path, path+"-offline"))
	w := conditional(mux, "GET", "", "", "", "")
	assertFailure(t, w, 500, "workspace_error", "storage")
	require.NotContains(t, w.Body.String(), s.root)
	require.NoError(t, os.Rename(path+"-offline", path))
	require.NoError(t, os.WriteFile(filepath.Join(s.root, "settings.json"), []byte("null"), 0600))
	assertFailure(t, conditional(mux, "GET", "", "", "", ""), 500, "workspace_error", "storage")
}

func TestWorkspaceAssetLookup(t *testing.T) {
	s, mux := fixture(t)
	root := t.TempDir()
	t.Setenv("ASSETS_PATH", root)
	_, err := s.db.Exec(assets.Schema())
	require.NoError(t, err)
	const path = "/assets/mark"
	assertFailure(t, conditional(mux, "GET", path, "", "", ""), 404, "not_found", "Refresh")
	_, err = s.db.Exec(`INSERT INTO assets(id,brand_id,filename,mime_type,file_path,created_at) VALUES('mark','river','mark.svg','image/svg+xml','mark.svg','2026-12-31')`)
	require.NoError(t, err)
	assertFailure(t, conditional(mux, "GET", path, "", "", ""), 404, "not_found", "Refresh")
	require.NoError(t, os.Mkdir(filepath.Join(root, "river"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "river", "mark.svg"), []byte("<svg/>"), 0600))
	w := conditional(mux, "GET", path, "", "Range", "bytes=1-3")
	require.Equal(t, 206, w.Code)
	require.Equal(t, "svg", w.Body.String())
	require.Contains(t, w.Header().Get("Content-Security-Policy"), "sandbox")
}

type failedReviewer struct{ err error }

func (r failedReviewer) GenerateText(context.Context, generation.TextRequest) (generation.TextResponse, error) {
	return generation.TextResponse{}, r.err
}

func TestFailedReviewsNeverUnlockApproval(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		status     int
		code, hint string
	}{
		{"timeout", context.DeadlineExceeded, 504, "review_timeout", "timed out"},
		{"offline", errors.New("private provider diagnostics"), 503, "review_unavailable", "Ollama"},
		{"empty response", nil, 503, "review_unavailable", "Ollama"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, mux := fixtureWithReviewer(t, failedReviewer{tc.err})
			const proposal = `{"id":"river","name":"River","ver":1}`
			request(t, mux, "PUT", "/settings", `{"second":true}`, 200)
			w := conditional(mux, "POST", "/brands/river/review", proposal, "", "")
			assertFailure(t, w, tc.status, tc.code, tc.hint)
			require.NotContains(t, w.Body.String(), "private")
			assertFailure(t, conditional(mux, "PUT", "/brands/river", proposal, "", ""), 409, "review_required", "second review")
		})
	}
}

func TestInvalidBrandCollectionsDoNotOverwriteTheDraft(t *testing.T) {
	_, mux := fixture(t)
	const path = "/brands/river"
	request(t, mux, "PUT", path, `{"id":"river","name":"River","ver":0}`, 200)
	before := request(t, mux, "GET", path, "", 200)
	for _, tc := range []struct{ field, hint string }{
		{`"voice":{"words":[{}]}`, "voice.words"},
		{`"apps":["bad/id"]`, "apps"},
		{`"m":{"layers":[null]}`, "m.layers"},
		{`"pub":"broken"`, "pub"},
		{`"places":[null]`, "places"},
	} {
		body := `{"id":"river","name":"Changed","ver":0,` + tc.field + `}`
		assertFailure(t, conditional(mux, "PUT", path, body, "", ""), 400, "invalid_document", tc.hint)
	}
	require.JSONEq(t, before, request(t, mux, "GET", path, "", 200))
}

// Simulate an index failure after publishing brand.json. The client must see
// uncertainty and retain its copy. Recovery replays the index without approving
// a second version or overwriting newer data.
func TestUnconfirmedSaveRecoversBeforeCheckingTheNextRevision(t *testing.T) {
	s, mux := fixture(t)
	const path = "/brands/river"
	const draft = `{"id":"river","name":"Original","ver":0}`
	first := conditional(mux, "PUT", path, draft, "If-None-Match", "*")
	require.Equal(t, 200, first.Code)
	tag := first.Header().Get("ETag")
	_, err := s.db.Exec(`CREATE TRIGGER fail_update BEFORE UPDATE ON brands BEGIN SELECT RAISE(ABORT,'private database details'); END`)
	require.NoError(t, err)
	w := conditional(mux, "PUT", path, `{"id":"river","name":"Approved","ver":1}`, "If-Match", tag)
	assertFailure(t, w, 500, "save_unconfirmed", "check the saved version")
	require.NotContains(t, w.Body.String(), "private database details")
	require.Contains(t, request(t, mux, "GET", path+"/versions/1", "", 200), "Approved")
	_, err = s.db.Exec("DROP TRIGGER fail_update")
	require.NoError(t, err)
	assertFailure(t, conditional(mux, "PUT", path, draft, "If-Match", tag), 412, "revision_conflict", "copy")
	var name string
	require.NoError(t, s.db.QueryRow("SELECT name FROM brands WHERE id='river'").Scan(&name))
	require.Equal(t, "Approved", name)
	request(t, mux, "GET", path+"/versions/2", "", 404)
}

func TestConflictingApprovalDoesNotStrandTheDraft(t *testing.T) {
	s, mux := fixture(t)
	const path = "/brands/river"
	request(t, mux, "PUT", path, `{"id":"river","name":"First","ver":0}`, 200)
	dir := filepath.Join(s.root, "brands", "river")
	require.NoError(t, save(versionFile(dir, 1), doc{"id": "river", "name": "Existing", "ver": 1}, true))
	assertFailure(t, conditional(mux, "PUT", path, `{"id":"river","name":"Replacement","ver":1}`, "", ""), 409, "version_conflict", "approval")
	require.NoError(t, s.migrate())
	request(t, mux, "PUT", path, `{"id":"river","name":"Draft","ver":0}`, 200)
	require.Contains(t, request(t, mux, "GET", path+"/versions/1", "", 200), "Existing")
}

func TestInvalidLockCannotBreakLaterReviews(t *testing.T) {
	_, mux := fixture(t)
	const route = "/brands/river"
	request(t, mux, "PUT", route, `{"id":"river","ver":0,"name":"River","lock":{"line":true}}`, 200)
	before := conditional(mux, "GET", route, "", "", "")
	for _, invalid := range []string{`"yes"`, `null`, `{"line":"false"}`, `{"voice":1}`} {
		body := `{"id":"river","ver":0,"name":"Changed","lock":` + invalid + "}"
		assertFailure(t, conditional(mux, "PUT", route, body, "", ""), 400, "invalid_document", "lock")
		after := conditional(mux, "GET", route, "", "", "")
		require.JSONEq(t, before.Body.String(), after.Body.String())
		require.Equal(t, before.Header().Get("ETag"), after.Header().Get("ETag"))
	}
}
