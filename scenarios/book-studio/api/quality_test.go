package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/api-core/authn"
)

func qualityReviewHandler(t *testing.T, scopes ...string) (http.Handler, *[]string, *[]string) {
	t.Helper()
	if len(scopes) == 0 {
		scopes = []string{"book-studio:read", "book-studio:write"}
	}
	config := authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken("fixture", scopes...),
	}}
	var calls []string
	var inputs []string
	worker := func(_ context.Context, input io.Reader, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if input != nil {
			raw, _ := io.ReadAll(input)
			inputs = append(inputs, string(raw))
		}
		switch args[0] {
		case "findings":
			return []byte(`{"schema_version":1,"count":0,"findings":[]}`), nil
		case "snapshots":
			return []byte(`{"schema_version":1,"count":0,"snapshots":[]}`), nil
		case "snapshot":
			return []byte(`{"edition_id":"` + args[1] + `"}`), nil
		case "check":
			return []byte(`{"edition_id":"` + args[1] + `","status":"pass"}`), nil
		case "causes":
			return []byte(`{"schema_version":1,"count":0,"causes":[]}`), nil
		case "verify":
			return []byte(`{"finding_id":"` + args[1] + `","status":"ready_for_review"}`), nil
		case "compare":
			return []byte(`{"from":"` + args[1] + `","to":"` + args[2] + `"}`), nil
		case "finding", "create", "update":
			return []byte(`{"id":"` + strings.Repeat("b", 32) + `"}`), nil
		case "propagation":
			return []byte(`{"finding_id":"` + args[1] + `","candidates":[]}`), nil
		case "config":
			return []byte(`{"schema_version":1,"facets":[]}`), nil
		case "trust":
			return []byte(`{"schema_version":1,"totals":{"editions":0}}`), nil
		case "sync":
			return []byte(`{"schema_version":1,"count":0,"updated":0}`), nil
		case "import-verdicts":
			return []byte(`{"schema_version":1,"created_count":0,"existing_count":0}`), nil
		}
		t.Fatalf("unexpected quality worker args %q", args)
		return nil, nil
	}
	handler := reviewHandlerWithQuality(config, worker, rendererConfig{},
		&qualitySupport{worker: worker})
	return handler, &calls, &inputs
}

func qualityRequest(method, path, token, contentType, body string) *http.Request {
	req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	if token != "" {
		req.Header.Set("X-Vrooli-Local-Session", token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req
}

func TestQualityReadRoutesRequireReviewAndForwardFilters(t *testing.T) {
	handler, calls, _ := qualityReviewHandler(t)
	edition := strings.Repeat("a", 64)
	finding := strings.Repeat("b", 32)
	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{"/api/quality/config", "", http.StatusUnauthorized},
		{"/api/quality/config", "fixture", http.StatusOK},
		{"/api/quality/snapshots", "fixture", http.StatusOK},
		{"/api/quality/snapshots/not-an-id", "fixture", http.StatusNotFound},
		{"/api/quality/snapshots/" + edition, "fixture", http.StatusOK},
		{"/api/quality/check/not-an-id", "fixture", http.StatusNotFound},
		{"/api/quality/check/" + edition, "fixture", http.StatusOK},
		{"/api/quality/causes", "fixture", http.StatusOK},
		{"/api/quality/verify/not-an-id", "fixture", http.StatusNotFound},
		{"/api/quality/verify/" + finding, "fixture", http.StatusOK},
		{"/api/quality/compare/bad/" + edition, "fixture", http.StatusNotFound},
		{"/api/quality/compare/" + edition + "/" + strings.Repeat("c", 64), "fixture", http.StatusOK},
		{"/api/quality/findings?edition=bad", "fixture", http.StatusBadRequest},
		{"/api/quality/findings?facet=cover&status=open&severity=high&kind=defect", "fixture", http.StatusOK},
		{"/api/quality/findings?edition=" + edition + "&facet=illustration", "fixture", http.StatusOK},
		{"/api/quality/findings/not-an-id", "fixture", http.StatusNotFound},
		{"/api/quality/findings/" + finding, "fixture", http.StatusOK},
		{"/api/quality/findings/" + finding + "/propagation", "fixture", http.StatusOK},
		{"/api/quality/trust", "fixture", http.StatusOK},
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, qualityRequest("GET", tc.path, tc.token, "", ""))
		if res.Code != tc.want {
			t.Fatalf("%s status=%d want=%d body=%s", tc.path, res.Code, tc.want, res.Body)
		}
	}
	joined := strings.Join(*calls, "\n")
	for _, expected := range []string{
		"findings --facet cover --status open --severity high --kind defect",
		"findings --edition " + edition + " --facet illustration",
		"snapshot " + edition,
		"check " + edition,
		"causes",
		"verify " + finding,
		"compare " + edition + " " + strings.Repeat("c", 64),
		"finding " + finding,
		"propagation " + finding,
		"trust",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("worker calls missing %q:\n%s", expected, joined)
		}
	}
}

func TestQualityWriteRoutesRequireWriteAndOperation(t *testing.T) {
	handler, calls, inputs := qualityReviewHandler(t)
	readerHandler, readerCalls, readerInputs := qualityReviewHandler(t, "book-studio:read")
	edition := strings.Repeat("a", 64)
	finding := strings.Repeat("b", 32)
	body := `{"edition_id":"` + edition + `","facet":"cover","statement":"Title needs more contrast."}`

	for _, tc := range []struct {
		name, method, path, token, contentType, body string
		want                                         int
	}{
		{"create anonymous", "POST", "/api/quality/findings", "", "application/json", body, http.StatusUnauthorized},
		{"create wrong media", "POST", "/api/quality/findings", "fixture", "text/plain", body, http.StatusUnsupportedMediaType},
		{"create invalid json", "POST", "/api/quality/findings", "fixture", "application/json", `{`, http.StatusBadRequest},
		{"create missing edition", "POST", "/api/quality/findings", "fixture", "application/json", `{"facet":"cover","statement":"Title"}`, http.StatusBadRequest},
		{"create valid", "POST", "/api/quality/findings", "fixture", "application/json", body, http.StatusCreated},
		{"update anonymous", "PATCH", "/api/quality/findings/" + finding, "", "application/json", `{"status":"fixed"}`, http.StatusUnauthorized},
		{"update invalid id", "PATCH", "/api/quality/findings/nope", "fixture", "application/json", `{"status":"fixed"}`, http.StatusNotFound},
		{"update invalid json", "PATCH", "/api/quality/findings/" + finding, "fixture", "application/json", `[`, http.StatusBadRequest},
		{"update valid", "PATCH", "/api/quality/findings/" + finding, "fixture", "application/json", `{"status":"fixed"}`, http.StatusOK},
		{"sync anonymous", "POST", "/api/quality/sync", "", "", "", http.StatusUnauthorized},
		{"sync with options", "POST", "/api/quality/sync?store=/tmp", "fixture", "", "", http.StatusBadRequest},
		{"sync valid", "POST", "/api/quality/sync", "fixture", "", "", http.StatusOK},
		{"import verdicts anonymous", "POST", "/api/quality/import-verdicts", "", "", "", http.StatusUnauthorized},
		{"import verdicts with options", "POST", "/api/quality/import-verdicts?actor=x", "fixture", "", "", http.StatusBadRequest},
		{"import verdicts valid", "POST", "/api/quality/import-verdicts", "fixture", "", "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, qualityRequest(tc.method, tc.path, tc.token, tc.contentType, tc.body))
			if res.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", res.Code, tc.want, res.Body)
			}
		})
	}
	for _, tc := range []struct {
		name, method, path, contentType, body string
	}{
		{"create read-only", "POST", "/api/quality/findings", "application/json", body},
		{"update read-only", "PATCH", "/api/quality/findings/" + finding, "application/json", `{"status":"fixed"}`},
		{"sync read-only", "POST", "/api/quality/sync", "", ""},
		{"import verdicts read-only", "POST", "/api/quality/import-verdicts", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			readerHandler.ServeHTTP(res, qualityRequest(tc.method, tc.path, "fixture", tc.contentType, tc.body))
			if res.Code != http.StatusForbidden {
				t.Fatalf("status=%d want=%d body=%s", res.Code, http.StatusForbidden, res.Body)
			}
		})
	}
	if len(*readerCalls) != 0 || len(*readerInputs) != 0 {
		t.Fatalf("read-only handler reached the worker: %v", *readerCalls)
	}
	joined := strings.Join(*calls, "\n")
	for _, expected := range []string{"create --actor ", "update " + finding + " --actor ", "sync"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("worker calls missing %q: %s", expected, joined)
		}
	}
	if !strings.Contains(joined, "sync") {
		t.Fatalf("sync was not invoked: %s", joined)
	}
	foundBody := false
	for _, input := range *inputs {
		var decoded map[string]any
		if json.Unmarshal([]byte(input), &decoded) == nil && decoded["facet"] == "cover" && decoded["statement"] == "Title needs more contrast." {
			foundBody = true
		}
	}
	if !foundBody {
		t.Fatalf("create body was not forwarded to worker: %v", *inputs)
	}
}

func TestQualityRoutesFailClosedWithoutSupport(t *testing.T) {
	config := authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken("fixture", "book-studio:read", "book-studio:write"),
	}}
	handler := reviewHandler(config, func(context.Context, io.Reader, ...string) ([]byte, error) {
		return []byte(`{}`), nil
	}, rendererConfig{})
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, qualityRequest("GET", "/api/quality/config", "fixture", "", ""))
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d want=%d body=%s", res.Code, http.StatusServiceUnavailable, res.Body)
	}
}
