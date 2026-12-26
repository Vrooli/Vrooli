package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func portfolioHandler(t *testing.T, fail error) (http.Handler, *[]string, *[]string) {
	t.Helper()
	var calls, inputs []string
	worker := func(_ context.Context, input io.Reader, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if input != nil {
			raw, _ := io.ReadAll(input)
			inputs = append(inputs, string(raw))
		}
		if fail != nil {
			return nil, fail
		}
		return []byte(`{"ok":true}`), nil
	}
	return reviewHandlerWithQuality(worker, rendererConfig{}, nil, &portfolioSupport{worker: worker}), &calls, &inputs
}

func TestPortfolioRoutesValidateAndForward(t *testing.T) {
	handler, calls, inputs := portfolioHandler(t, nil)
	item := strings.Repeat("c", 32)
	for _, tc := range []struct {
		method, path, contentType, body string
		want                            int
		call                            string
	}{
		{"GET", "/api/portfolio/config", "", "", 200, "config"},
		{"GET", "/api/concepts", "", "", 200, "concepts"},
		{"GET", "/api/concepts/the-very-best-puddle", "", "", 200, "concept the-very-best-puddle"},
		{"GET", "/api/concepts/Not_A_Key", "", "", 404, ""},
		{"PUT", "/api/concepts/puddle/preferred-cover", "application/json", `{"edition_id":"x","cover_slug":null}`, 200, "--actor local prefer-cover puddle"},
		{"PUT", "/api/concepts/puddle/preferred-cover", "text/plain", `{}`, 415, ""},
		{"POST", "/api/concepts/puddle/complete", "application/json", `[1]`, 400, ""},
		{"POST", "/api/concepts/puddle/complete", "application/json", `{"edition_id":"x"}`, 200, "--actor local complete puddle"},
		{"POST", "/api/concepts/puddle/reopen", "", "", 200, "--actor local reopen puddle"},
		{"GET", "/api/books", "", "", 200, "books"},
		{"GET", "/api/books/puddle", "", "", 200, "book puddle"},
		{"PATCH", "/api/books/puddle", "application/json", `{"lifecycle":"published"}`, 200, "--actor local update-book puddle"},
		{"POST", "/api/books/puddle/listings", "application/json", `{"channel":"kdp","url":"https://example.test"}`, 200, "--actor local add-listing puddle"},
		{"DELETE", "/api/books/puddle/listings/" + item, "", "", 200, "--actor local remove-listing puddle " + item},
		{"DELETE", "/api/books/puddle/listings/short", "", "", 404, ""},
		{"POST", "/api/books/puddle/analytics-sources", "application/json", `{"kind":"manual","label":"KDP"}`, 200, "--actor local add-source puddle"},
		{"DELETE", "/api/books/puddle/analytics-sources/" + item, "", "", 200, "--actor local remove-source puddle " + item},
		{"POST", "/api/books/puddle/events", "application/json", `{"kind":"sale"}`, 200, "--actor local record-event puddle"},
	} {
		before := len(*calls)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, qualityRequest(tc.method, tc.path, tc.contentType, tc.body))
		if rec.Code != tc.want {
			t.Fatalf("%s %s = %d, want %d: %s", tc.method, tc.path, rec.Code, tc.want, rec.Body.String())
		}
		if tc.call == "" {
			if len(*calls) != before {
				t.Fatalf("%s %s reached the worker", tc.method, tc.path)
			}
			continue
		}
		if got := (*calls)[len(*calls)-1]; got != tc.call {
			t.Fatalf("%s %s called %q, want %q", tc.method, tc.path, got, tc.call)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s is cacheable", tc.method, tc.path)
		}
	}
	if (*inputs)[0] != `{"edition_id":"x","cover_slug":null}` {
		t.Fatalf("preferred-cover body not forwarded: %q", (*inputs)[0])
	}
	if (*inputs)[2] != `{}` {
		t.Fatalf("empty reopen body should forward an empty object, got %q", (*inputs)[2])
	}
}

func TestPortfolioWorkerErrorsMapToStatus(t *testing.T) {
	for status, code := range map[int]int{2: 400, 3: 404, 4: 422} {
		handler, _, _ := portfolioHandler(t, &portfolioWorkerError{status: portfolioExitStatus[status], message: "lifecycle published requires at least one listing with a URL"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, qualityRequest("PATCH", "/api/books/puddle", "application/json", `{"lifecycle":"published"}`))
		if rec.Code != code || !strings.Contains(rec.Body.String(), "requires at least one listing") {
			t.Fatalf("exit %d = %d %q, want %d with message", status, rec.Code, rec.Body.String(), code)
		}
	}
	handler := reviewHandler(func(context.Context, io.Reader, ...string) ([]byte, error) { return nil, nil }, rendererConfig{})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, qualityRequest("GET", "/api/concepts", "", ""))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("portfolio without support = %d, want 503", rec.Code)
	}
}

// The real Python worker over empty stores: vocabulary, empty projections and exit-code mapping.
func TestPortfolioPythonWorkerRoundTrip(t *testing.T) {
	root := t.TempDir()
	worker := pythonPortfolioWorker(filepath.Join(root, "portfolio"), filepath.Join(root, "editions"),
		filepath.Join(root, "quality"), filepath.Join(root, "proofs"), rendererConfig{Python: "python3"})
	handler := reviewHandlerWithQuality(worker, rendererConfig{}, nil, &portfolioSupport{worker: worker})
	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, qualityRequest("GET", path, "", ""))
		return rec.Code, rec.Body.String()
	}
	code, body := get("/api/portfolio/config")
	var config struct {
		Lifecycle []struct{ ID string } `json:"lifecycle"`
		Channels  []struct{ ID string } `json:"channels"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &config) != nil || len(config.Lifecycle) < 4 || len(config.Channels) == 0 {
		t.Fatalf("config = %d %s", code, body)
	}
	if code, body = get("/api/concepts"); code != 200 || !strings.Contains(body, `"concepts": 0`) {
		t.Fatalf("concepts = %d %s", code, body)
	}
	if code, body = get("/api/concepts/missing-book"); code != 404 || !strings.Contains(body, "unknown concept") {
		t.Fatalf("missing concept = %d %s", code, body)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, qualityRequest("POST", "/api/books/missing-book/listings", "application/json", `{"channel":"kdp","url":"ftp://x"}`))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "http: or https:") {
		t.Fatalf("invalid listing url = %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, qualityRequest("POST", "/api/books/missing-book/listings", "application/json", `{"channel":"kdp","url":"https://example.test"}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("listing on unknown book = %d %s", rec.Code, rec.Body.String())
	}
}
