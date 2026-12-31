package agentpolicy

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brand-manager/internal/workspace"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	candidates "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/candidates"
	"google.golang.org/protobuf/proto"
)

func fixture(t *testing.T, settings string) (string, http.Handler) {
	t.Helper()
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root, err := workspace.Root()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(root, "brands", "sample", "versions", "1"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "settings.json"), []byte(settings), 0600))
	return root, Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
}

func call(h http.Handler, run, method, url, body string) *httptest.ResponseRecorder {
	return response(h, request(run, method, url, body))
}

func request(run, method, url, body string) *http.Request {
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if run != "" {
		p := provenance.Provenance{Actor: provenance.ActorAgent, RunID: run, VerificationStatus: provenance.VerificationVerified}
		req = req.WithContext(provenance.NewContext(req.Context(), p))
	}
	return req
}

func response(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestReviewBindsExactWriteAndRun(t *testing.T) {
	_, h := fixture(t, `{"a_app":"ask"}`)
	const route = "/api/v1/delivery"
	const data = `{"scenario":"sample","brand":"river","version":1}`
	require.Equal(t, 204, call(h, "run", "POST", route, `{"preview":true}`).Code)
	require.Equal(t, 428, call(h, "run", "POST", route, data).Code)
	require.Equal(t, 428, call(h, "run", "POST", route, data).Code)
	var pending []review
	require.NoError(t, json.Unmarshal(call(h, "", "GET", requests, "").Body.Bytes(), &pending))
	require.Len(t, pending, 1)
	allow := requests + "/" + pending[0].ID + "/allow"
	require.Equal(t, 403, call(h, "run", "POST", allow, "{}").Code)
	require.Equal(t, 200, call(h, "", "POST", allow, "{}").Code)
	require.Equal(t, 428, call(h, "other", "POST", route, data).Code)
	require.Equal(t, 428, call(h, "run", "POST", route, strings.Replace(data, "1", "2", 1)).Code)
	require.Equal(t, 204, call(h, "run", "POST", route, data).Code)
	require.Equal(t, 428, call(h, "run", "POST", route, data).Code)
}

func TestExplicitDenialAndDraftLocks(t *testing.T) {
	root, h := fixture(t, `{"a_app":"no","a_ok":"no"}`)
	const route = "/api/v1/workspace/brands/sample"
	const data = `{"ver":0,"lock":{"colours":true},"cols":[{"h":"#121212"}]}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "brands", "sample", "brand.json"), []byte(data), 0600))
	require.Equal(t, 204, call(h, "run", "PUT", route, data).Code)
	require.Equal(t, 428, call(h, "run", "PUT", route, strings.Replace(data, "121212", "AAAAAA", 1)).Code)
	require.Equal(t, 428, call(h, "run", "PUT", route, strings.Replace(data, "true", "false", 1)).Code)
	require.Equal(t, 403, call(h, "run", "PUT", route, strings.Replace(data, "0", "1", 1)).Code)
	require.Equal(t, 403, call(h, "run", "PUT", "/api/v1/workspace/brands/review", `{"ver":1}`).Code)
	require.Equal(t, 204, call(h, "run", "POST", route+"/review", `{"ver":1}`).Code)
	require.Equal(t, 403, call(h, "run", "PUT", "/api/v1/workspace/settings", "{}").Code)
	require.Equal(t, 403, call(h, "run", "POST", "/api/v1/catalog/sample/fix", `{"apply":true}`).Code)
	require.Equal(t, 403, call(h, "run", "POST", "/vrooli.scenario_validation.v1.ScenarioValidationService/ApplyFix", "{}").Code)
	require.Equal(t, 204, call(h, "", "POST", "/api/v1/delivery", "{}").Code)
}

func TestDrawingClassifiesConnectWireFormats(t *testing.T) {
	_, h := fixture(t, `{"a_draw":"yes","a_pay":"no"}`)
	const url = "/vrooli.brand_manager.v1.candidates.CandidatesService/ExploreCandidates"
	require.Equal(t, 204, call(h, "run", "POST", url, `{"brandId":"sample"}`).Code)
	require.Equal(t, 403, call(h, "run", "POST", url, `{"allowByok":true}`).Code)
	require.Equal(t, 204, call(h, "run", "POST", url, `{"allow_byok":true,"fallback_policy":"local_only"}`).Code)
	body, err := proto.Marshal(&candidates.ExploreCandidatesRequest{AllowByok: true})
	require.NoError(t, err)
	req := httptest.NewRequest("POST", url, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/proto")
	req.Header.Set("X-Vrooli-Caller", "vrooli-agent")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, 403, w.Code)
}

func TestGuideOptInOnlySharesApprovedFields(t *testing.T) {
	root, h := fixture(t, `{}`)
	const route = "/api/v1/agent-guide/sample"
	require.Equal(t, 403, call(h, "", "GET", route, "").Code)
	require.NoError(t, os.WriteFile(filepath.Join(root, "settings.json"), []byte(`{"mcp":true}`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "brands", "sample", "brand.json"), []byte(`{"ver":1,"name":"Draft"}`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "brands", "sample", "versions", "1", "brand.json"), []byte(`{"ver":1,"name":"Published","att":["secret"]}`), 0600))
	got := call(h, "run", "GET", route, "")
	require.Equal(t, 200, got.Code)
	require.Contains(t, got.Body.String(), "Published")
	require.NotContains(t, got.Body.String(), "secret")
	require.NotContains(t, got.Body.String(), "Draft")
}

func TestDeclineAndExpiry(t *testing.T) {
	fixture(t, `{"a_read":"ask"}`)
	i := newInbox()
	now := time.Now()
	i.now = func() time.Time { return now }
	h := i.wrap(http.NotFoundHandler())
	check := func() *httptest.ResponseRecorder { return call(h, "run", "GET", "/api/v1/workspace", "") }
	first := check()
	require.Equal(t, 428, first.Code)
	id := first.Header().Get("X-Brand-Review-ID")
	require.NotEmpty(t, id)
	require.Equal(t, 200, call(h, "", "POST", requests+"/"+id+"/deny", "").Code)
	require.Equal(t, 403, check().Code)
	now = now.Add(10 * time.Minute)
	again := check()
	require.Equal(t, 428, again.Code)
	require.NotEqual(t, id, again.Header().Get("X-Brand-Review-ID"))
}

func TestCallerClaimsNeverOverridePolicy(t *testing.T) {
	_, h := fixture(t, `{"a_read":"no"}`)
	req := httptest.NewRequest("GET", "/api/v1/workspace", nil)
	req.Header.Set("X-Vrooli-Caller", "human")
	req.Header.Set("X-Agent-Identity-Token", "unverified")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, 403, w.Code)
	req.Header.Del("X-Agent-Identity-Token")
	req = req.WithContext(provenance.NewContext(req.Context(), provenance.Provenance{Actor: provenance.ActorAgent, RunID: "test", VerificationStatus: provenance.VerificationVerified}))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, 403, w.Code)
	require.Equal(t, 403, call(h, "run", "POST", "/api/v1/intake/storage", "{}").Code)
	require.Equal(t, 204, call(h, "", "GET", "/api/v1/workspace", "").Code)
	require.Equal(t, 204, call(h, "run", "GET", "/health", "").Code)
}

func TestConnectProjectionRequiresVersionPermission(t *testing.T) {
	_, trusted := fixture(t, `{}`)
	const route = "/vrooli.brand_manager.v1.brands.BrandsService/UpdateBrand"
	require.Equal(t, 204, call(trusted, "run", "POST", route, "{}").Code)
	_, restricted := fixture(t, `{"a_ok":"no"}`)
	require.Equal(t, 403, call(restricted, "run", "POST", route, "{}").Code)
}
