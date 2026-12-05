package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/vrooli/api-core/authn"
)

func TestEditionCatalogRequiresAuthenticatedReviewCapability(t *testing.T) {
	for _, tc := range []struct {
		name, token string
		scopes      []string
		want        int
	}{
		{name: "anonymous", scopes: []string{"book-studio:read"}, want: http.StatusUnauthorized},
		{name: "invalid credential", token: "wrong", scopes: []string{"book-studio:read"}, want: http.StatusUnauthorized},
		{name: "different scope", token: "fixture", scopes: []string{"prose-studio:read"}, want: http.StatusForbidden},
		{name: "reviewer", token: "fixture", scopes: []string{"book-studio:read"}, want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			const data = `[{"edition_id":"retained-fixture"}]`
			config := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", tc.scopes...),
			}}
			handler := reviewHandler(config, func(context.Context, io.Reader, ...string) ([]byte, error) {
				called = true
				return []byte(data), nil
			})
			req := httptest.NewRequest("GET", "http://localhost/api/editions", nil)
			req.RemoteAddr = "127.0.0.1:12345"
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != tc.want || called != (tc.want == http.StatusOK) {
				t.Fatalf("status=%d want=%d catalogCalled=%t body=%s", res.Code, tc.want, called, res.Body)
			}
			if called && (res.Body.String() != data || res.Header().Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected catalog response: %s", res.Result().Status)
			}
		})
	}
}

func TestProofDownloadRequiresScopeAndPublishesOnlyCompleteWorkerOutput(t *testing.T) {
	id := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, token, format string
		corrupt             bool
		want                int
	}{
		{name: "anonymous", format: "pdf", want: http.StatusUnauthorized},
		{name: "unknown format", token: "fixture", format: "html", want: http.StatusNotFound},
		{name: "worker rejects altered proof", token: "fixture", format: "epub", corrupt: true, want: http.StatusNotFound},
		{name: "verified proof", token: "fixture", format: "pdf", want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			cfg := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", "book-studio:read"),
			}}
			handler := reviewHandler(cfg, func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
				called = true
				if len(args) != 4 || args[0] != "download" || args[1] != id || args[2] != tc.format {
					t.Fatalf("unexpected worker args %q", args)
				}
				if tc.corrupt {
					return nil, errors.New("fixture rejected")
				}
				return nil, os.WriteFile(args[3], []byte("fixture proof"), 0600)
			})
			req := httptest.NewRequest("GET", "http://localhost/api/editions/"+id+"/proof/"+tc.format, nil)
			req.RemoteAddr = "127.0.0.1:12345"
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != tc.want || called != (tc.want == http.StatusOK || tc.corrupt) {
				t.Fatalf("status=%d want=%d workerCalled=%t body=%s", res.Code, tc.want, called, res.Body)
			}
			if tc.want == http.StatusOK && (res.Body.String() != "fixture proof" || res.Header().Get("Content-Type") != "application/pdf" || res.Header().Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected proof %s or headers %v", res.Body, res.Header())
			}
		})
	}
}

func TestReviewNoteWriteChecksOperationAndPassesTextAsInput(t *testing.T) {
	id := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, scope, media, body string
		want                     int
	}{
		{"read scope", "book-studio:read", "application/json", `{"page":22,"text":"Check color."}`, 403},
		{"wrong media type", "book-studio:write", "text/plain", `{"page":22,"text":"Check color."}`, 415},
		{"unknown fields", "book-studio:write", "application/json", `{"page":22,"text":"Check color.","actor":"other"}`, 400},
		{"second payload", "book-studio:write", "application/json", `{"page":22,"text":"Check color."}{}`, 400},
		{"valid note", "book-studio:write", "application/json", `{"page":22,"text":"Check color."}`, 201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			config := authn.Config{Providers: []authn.Provider{
				authn.NewPersonalLocalProviderWithSessionToken("fixture", tc.scope),
			}}
			handler := reviewHandler(config, func(_ context.Context, input io.Reader, args ...string) ([]byte, error) {
				called = true
				body, err := io.ReadAll(input)
				if err != nil || string(body) != "Check color." || strings.Join(args, " ") != "add "+id+" --page 22 --stdin" {
					t.Fatalf("worker args=%q input=%q error=%v", args, body, err)
				}
				return []byte(`{"id":"saved","page":22}`), nil
			})
			req := httptest.NewRequest("POST", "http://localhost/api/editions/"+id+"/notes", strings.NewReader(tc.body))
			req.RemoteAddr = "127.0.0.1:12345"
			req.Header.Set("X-Vrooli-Local-Session", "fixture")
			req.Header.Set("Content-Type", tc.media)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.want || called != (tc.want == 201) {
				t.Fatalf("status=%d want=%d workerCalled=%t body=%s", response.Code, tc.want, called, response.Body)
			}
		})
	}
}
