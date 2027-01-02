package agentpolicy

import (
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	brands "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands"
)

const (
	libraryRoute  = "/api/v1/workspace"
	deliveryRoute = "/api/v1/delivery"
	deliveryBody  = `{"scenario":"sample","brand":"river","version":1}`
)

func assertProblem(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	require.Equal(t, status, w.Code, w.Body.String())
	require.Equal(t, "application/json", w.Header().Get("Content-Type"))
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	var got map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Equal(t, code, got["code"])
	require.NotEmpty(t, got["message"])
	require.Equal(t, got["message"], got["error"])
}

func TestMissingPreferencesUseDefaultsButUnreadablePreferencesStopDispatch(t *testing.T) {
	root, h := fixture(t, `{}`)
	file := filepath.Join(root, "settings.json")
	require.NoError(t, os.Remove(file))
	require.Equal(t, 204, call(h, "run", "GET", libraryRoute, "").Code)
	const paid = "/vrooli.brand_manager.v1.candidates.CandidatesService/ExploreCandidates"
	assertProblem(t, call(h, "run", "POST", paid, `{"allowByok":true}`), 428, "failed_precondition")
	for _, raw := range []string{"null", "[1]", "{"} {
		require.NoError(t, os.WriteFile(file, []byte(raw), 0600))
		assertProblem(t, call(h, "run", "GET", libraryRoute, ""), 503, "invalid_preferences")
	}
	// A missing permission and an unknown saved value have different semantics.
	require.NoError(t, os.WriteFile(file, []byte(`{"a_read":"unknown"}`), 0600))
	assertProblem(t, call(h, "run", "GET", libraryRoute, ""), 403, "permission_denied")
	require.NoError(t, os.Remove(file))
	require.NoError(t, os.Mkdir(file, 0700))
	w := call(h, "run", "GET", libraryRoute, "")
	assertProblem(t, w, 503, "preferences_unavailable")
	require.NotContains(t, w.Body.String(), root)
	// Recovery remains available to the operator.
	require.Equal(t, 204, call(h, "", "PUT", libraryRoute+"/settings", "{}").Code)
}

func TestRequestFailureIsNotAReviewOrDenial(t *testing.T) {
	_, h := fixture(t, `{"a_app":"ask"}`)
	for _, body := range []string{"", "null", deliveryBody + " {}"} {
		assertProblem(t, call(h, "run", "POST", deliveryRoute, body), 400, "invalid_request")
	}
	req := request("run", "POST", deliveryRoute, deliveryBody)
	req.Body = io.NopCloser(io.MultiReader(strings.NewReader(deliveryBody), iotest.ErrReader(errors.New("private transport details"))))
	w := response(h, req)
	assertProblem(t, w, 400, "request_interrupted")
	require.NotContains(t, w.Body.String(), "private transport")
	req = request("run", "POST", deliveryRoute, deliveryBody)
	req.ContentLength = 65 << 20
	assertProblem(t, response(h, req), 413, "payload_too_large")
	req = request("", "POST", deliveryRoute, deliveryBody)
	req.Header.Set("X-Vrooli-Caller", "agent")
	assertProblem(t, response(h, req), 428, "verified_run_required")
	require.JSONEq(t, `[]`, call(h, "", "GET", requests, "").Body.String())
}

func TestSavedRecordFailuresAreNotBadInput(t *testing.T) {
	root, h := fixture(t, `{"mcp":true}`)
	dir := filepath.Join(root, "brands", "sample")
	const guideRoute = "/api/v1/agent-guide/sample"
	const brandRoute = libraryRoute + "/brands/sample"
	assertProblem(t, call(h, "run", "GET", guideRoute, ""), 404, "not_found")
	assertProblem(t, call(h, "run", "POST", guideRoute, "{}"), 405, "method_not_allowed")
	for _, raw := range []string{"null", `{"ver":"bad"}`, `{"ver":1,"lock":"unreadable"}`, `{"ver":1,"lock":{"line":"yes"}}`} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "brand.json"), []byte(raw), 0600))
		assertProblem(t, call(h, "run", "PUT", brandRoute, `{"ver":1}`), 503, "workspace_unavailable")
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "brand.json"), []byte(`{"ver":1}`), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "versions", "1", "brand.json"), []byte("null"), 0600))
	assertProblem(t, call(h, "run", "GET", guideRoute, ""), 503, "guide_unavailable")
	assertProblem(t, call(h, "run", "PUT", brandRoute, `{"ver":1,"lock":{"voice":"true"}}`), 400, "invalid_request")
	assertProblem(t, call(h, "run", "PUT", brandRoute, `{"ver":1.5}`), 400, "invalid_request")
}

func TestIdentityOutageAndRefusalAreDistinct(t *testing.T) {
	_, h := fixture(t, `{}`)
	for _, tc := range []struct {
		state  string
		status int
		code   string
	}{
		{provenance.VerificationUnavailable, 503, "identity_unavailable"},
		{provenance.VerificationInvalid, 403, "permission_denied"},
	} {
		r := request("", "GET", libraryRoute, "")
		p := provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: tc.state}
		assertProblem(t, response(h, r.WithContext(provenance.NewContext(r.Context(), p))), tc.status, tc.code)
	}
}

// A real Connect client must preserve the error category and guidance even
// for noncanonical HTTP statuses such as 428.
func TestLiveConnectClientUnderstandsPolicyRefusals(t *testing.T) {
	root, h := fixture(t, `{}`)
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	client := connect.NewClient[brands.ListBrandsRequest, brands.ListBrandsResponse](server.Client(), server.URL+"/vrooli.brand_manager.v1.brands.BrandsService/ListBrands")
	for _, tc := range []struct {
		settings string
		code     connect.Code
		hint     string
	}{
		{`{"a_read":"ask"}`, connect.CodeFailedPrecondition, "verified Agent Manager run"},
		{`{"a_read":"no"}`, connect.CodePermissionDenied, "disabled"},
		{`null`, connect.CodeUnavailable, "preferences"},
	} {
		require.NoError(t, os.WriteFile(filepath.Join(root, "settings.json"), []byte(tc.settings), 0600))
		req := connect.NewRequest(&brands.ListBrandsRequest{})
		req.Header().Set("X-Vrooli-Caller", "agent")
		_, err := client.CallUnary(t.Context(), req)
		require.Equal(t, tc.code, connect.CodeOf(err))
		require.ErrorContains(t, err, tc.hint)
	}
}

func TestConnectBodyProblemsUseProtocolCodes(t *testing.T) {
	_, h := fixture(t, `{}`)
	const route = "/vrooli.brand_manager.v1.candidates.CandidatesService/ExploreCandidates"
	assertProblem(t, call(h, "run", "POST", route, "{"), 400, "invalid_argument")
	req := request("run", "POST", route, "{}")
	req.ContentLength = 65 << 20
	assertProblem(t, response(h, req), 413, "resource_exhausted")
}
