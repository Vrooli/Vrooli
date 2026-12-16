package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/authn"
)

func proofReviewHandler(t *testing.T) (http.Handler, *[]string) {
	t.Helper()
	config := authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken("fixture", "book-studio:read"),
	}}
	var calls []string
	worker := func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		if len(args) == 1 && args[0] == "list" {
			return []byte(`{"count":1,"proofs":[{"proof_id":"` + strings.Repeat("a", 64) + `"}]}`), nil
		}
		if len(args) == 2 && args[0] == "show" {
			return []byte(`{"proof_id":"` + args[1] + `","title":"Proof"}`), nil
		}
		t.Fatalf("unexpected worker args %q", args)
		return nil, nil
	}
	handler := reviewHandler(config, worker, rendererConfig{}, proofSupport{worker: worker, dir: t.TempDir()})
	return handler, &calls
}

func TestProofLibraryEndpointsRequireReviewAndReturnWorkerData(t *testing.T) {
	handler, calls := proofReviewHandler(t)
	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{"/api/proofs", "", http.StatusUnauthorized},
		{"/api/proofs", "fixture", http.StatusOK},
		{"/api/proofs/" + strings.Repeat("a", 64), "fixture", http.StatusOK},
		{"/api/proofs/not-an-id", "fixture", http.StatusNotFound},
	} {
		req := httptest.NewRequest("GET", "http://localhost"+tc.path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		if tc.token != "" {
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.want && !(strings.Contains(tc.path, "..") && (res.Code == http.StatusNotFound || res.Code == http.StatusMovedPermanently || res.Code == http.StatusTemporaryRedirect)) {
			t.Fatalf("%s status=%d want=%d body=%s", tc.path, res.Code, tc.want, res.Body)
		}
	}
	if len(*calls) != 2 || (*calls)[0] != "list" || !strings.HasPrefix((*calls)[1], "show ") {
		t.Fatalf("unexpected worker calls %q", *calls)
	}
}

func TestProofAssetServesOnlyContainedFiles(t *testing.T) {
	config := authn.Config{Providers: []authn.Provider{
		authn.NewPersonalLocalProviderWithSessionToken("fixture", "book-studio:read"),
	}}
	workerCalled := false
	handler := reviewHandler(config, func(context.Context, io.Reader, ...string) ([]byte, error) {
		workerCalled = true
		return []byte(`{}`), nil
	}, rendererConfig{})
	_ = handler
	dir := t.TempDir()
	id := strings.Repeat("b", 64)
	target := filepath.Join(dir, id, "assets", "covers", "cover-front.png")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler = reviewHandler(config, func(context.Context, io.Reader, ...string) ([]byte, error) {
		workerCalled = true
		return []byte(`{}`), nil
	}, rendererConfig{}, proofSupport{worker: nil, dir: dir})
	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{"/api/proofs/" + id + "/asset/covers/cover-front.png", "", http.StatusUnauthorized},
		{"/api/proofs/" + id + "/asset/covers/cover-front.png", "fixture", http.StatusOK},
		{"/api/proofs/" + id + "/asset/../proof.json", "fixture", http.StatusNotFound},
		{"/api/proofs/" + id + "/asset/%2e%2e/proof.json", "fixture", http.StatusNotFound},
		{"/api/proofs/" + id + "/asset/missing.png", "fixture", http.StatusNotFound},
	} {
		req := httptest.NewRequest("GET", "http://localhost"+tc.path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		if tc.token != "" {
			req.Header.Set("X-Vrooli-Local-Session", tc.token)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.want && !(strings.Contains(tc.path, "..") && (res.Code == http.StatusNotFound || res.Code == http.StatusMovedPermanently || res.Code == http.StatusTemporaryRedirect)) {
			t.Fatalf("%s status=%d want=%d body=%s", tc.path, res.Code, tc.want, res.Body)
		}
		if tc.want == http.StatusOK && (res.Body.String() != "png-bytes" || res.Header().Get("Content-Type") != "image/png") {
			t.Fatalf("unexpected asset response: body=%q headers=%v", res.Body, res.Header())
		}
	}
	if workerCalled {
		t.Fatal("asset endpoint must not invoke the proof worker")
	}
}
