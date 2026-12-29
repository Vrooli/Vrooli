package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func qualityReviewHandler(t *testing.T) (http.Handler, *[]string, *[]string) {
	t.Helper()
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
		case "finding", "create", "update", "credits":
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
	handler := reviewHandlerWithQuality(worker, rendererConfig{}, &qualitySupport{worker: worker}, nil)
	return handler, &calls, &inputs
}

func qualityRequest(method, path, contentType, body string) *http.Request {
	req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req
}

func TestQualityReadRoutesForwardFilters(t *testing.T) {
	handler, calls, _ := qualityReviewHandler(t)
	edition := strings.Repeat("a", 64)
	finding := strings.Repeat("b", 32)
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/quality/config", http.StatusOK},
		{"/api/quality/snapshots", http.StatusOK},
		{"/api/quality/snapshots/not-an-id", http.StatusNotFound},
		{"/api/quality/snapshots/" + edition, http.StatusOK},
		{"/api/quality/check/not-an-id", http.StatusNotFound},
		{"/api/quality/check/" + edition, http.StatusOK},
		{"/api/quality/causes", http.StatusOK},
		{"/api/quality/verify/not-an-id", http.StatusNotFound},
		{"/api/quality/verify/" + finding, http.StatusOK},
		{"/api/quality/compare/bad/" + edition, http.StatusNotFound},
		{"/api/quality/compare/" + edition + "/" + strings.Repeat("c", 64), http.StatusOK},
		{"/api/quality/findings?edition=bad", http.StatusBadRequest},
		{"/api/quality/findings?facet=cover&status=open&severity=high&kind=defect", http.StatusOK},
		{"/api/quality/findings?edition=" + edition + "&facet=illustration", http.StatusOK},
		{"/api/quality/findings/not-an-id", http.StatusNotFound},
		{"/api/quality/findings/" + finding, http.StatusOK},
		{"/api/quality/findings/" + finding + "/propagation", http.StatusOK},
		{"/api/quality/trust", http.StatusOK},
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, qualityRequest("GET", tc.path, "", ""))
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

func TestQualityWriteRoutesValidateAndForward(t *testing.T) {
	handler, calls, inputs := qualityReviewHandler(t)
	edition := strings.Repeat("a", 64)
	finding := strings.Repeat("b", 32)
	body := `{"edition_id":"` + edition + `","facet":"cover","statement":"Title needs more contrast."}`

	for _, tc := range []struct {
		name, method, path, contentType, body string
		want                                  int
	}{
		{"create wrong media", "POST", "/api/quality/findings", "text/plain", body, http.StatusUnsupportedMediaType},
		{"create invalid json", "POST", "/api/quality/findings", "application/json", `{`, http.StatusBadRequest},
		{"create missing edition", "POST", "/api/quality/findings", "application/json", `{"facet":"cover","statement":"Title"}`, http.StatusBadRequest},
		{"create valid", "POST", "/api/quality/findings", "application/json", body, http.StatusCreated},
		{"update invalid id", "PATCH", "/api/quality/findings/nope", "application/json", `{"status":"fixed"}`, http.StatusNotFound},
		{"update invalid json", "PATCH", "/api/quality/findings/" + finding, "application/json", `[`, http.StatusBadRequest},
		{"update valid", "PATCH", "/api/quality/findings/" + finding, "application/json", `{"status":"fixed"}`, http.StatusOK},
		{"sync with options", "POST", "/api/quality/sync?store=/tmp", "", "", http.StatusBadRequest},
		{"sync valid", "POST", "/api/quality/sync", "", "", http.StatusOK},
		{"import verdicts with options", "POST", "/api/quality/import-verdicts?actor=x", "", "", http.StatusBadRequest},
		{"import verdicts valid", "POST", "/api/quality/import-verdicts", "", "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, qualityRequest(tc.method, tc.path, tc.contentType, tc.body))
			if res.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", res.Code, tc.want, res.Body)
			}
		})
	}
	joined := strings.Join(*calls, "\n")
	for _, expected := range []string{"create --actor " + localActor, "update " + finding + " --actor " + localActor, "sync"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("worker calls missing %q: %s", expected, joined)
		}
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
	handler := reviewHandler(func(context.Context, io.Reader, ...string) ([]byte, error) {
		return []byte(`{}`), nil
	}, rendererConfig{})
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, qualityRequest("GET", "/api/quality/config", "", ""))
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d want=%d body=%s", res.Code, http.StatusServiceUnavailable, res.Body)
	}
}

func TestPDFCreditsRoute(t *testing.T) {
	handler, calls, inputs := qualityReviewHandler(t)
	edition := strings.Repeat("a", 64)
	body := `{"source":"run","tasks":[]}`
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, qualityRequest(http.MethodPut, "/api/quality/credits/"+edition, "application/json", body))
	if response.Code != http.StatusOK || len(*calls) != 1 || !strings.HasPrefix((*calls)[0], "credits "+edition+" --actor ") || (*inputs)[0] != body {
		t.Fatal(response.Code, *calls, *inputs)
	}
}
