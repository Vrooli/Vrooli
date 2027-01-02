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
)

func proofReviewHandler(t *testing.T) (http.Handler, *[]string) {
	t.Helper()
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
	handler := reviewHandler(worker, rendererConfig{}, proofSupport{worker: worker, dir: t.TempDir()})
	return handler, &calls
}

func TestProofLibraryEndpointsReturnWorkerData(t *testing.T) {
	handler, calls := proofReviewHandler(t)
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/proofs", http.StatusOK},
		{"/api/proofs/" + strings.Repeat("a", 64), http.StatusOK},
		{"/api/proofs/not-an-id", http.StatusNotFound},
	} {
		req := httptest.NewRequest("GET", "http://localhost"+tc.path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Fatalf("%s status=%d want=%d body=%s", tc.path, res.Code, tc.want, res.Body)
		}
	}
	if len(*calls) != 2 || (*calls)[0] != "list" || !strings.HasPrefix((*calls)[1], "show ") {
		t.Fatalf("unexpected worker calls %q", *calls)
	}
}

func TestProofAssetServesOnlyContainedFiles(t *testing.T) {
	workerCalled := false
	dir := t.TempDir()
	id := strings.Repeat("b", 64)
	target := filepath.Join(dir, id, "assets", "covers", "cover-front.png")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := reviewHandler(func(context.Context, io.Reader, ...string) ([]byte, error) {
		workerCalled = true
		return []byte(`{}`), nil
	}, rendererConfig{}, proofSupport{worker: nil, dir: dir})
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/proofs/" + id + "/asset/covers/cover-front.png", http.StatusOK},
		{"/api/proofs/" + id + "/asset/../proof.json", http.StatusNotFound},
		{"/api/proofs/" + id + "/asset/%2e%2e/proof.json", http.StatusNotFound},
		{"/api/proofs/" + id + "/asset/missing.png", http.StatusNotFound},
	} {
		req := httptest.NewRequest("GET", "http://localhost"+tc.path, nil)
		req.RemoteAddr = "127.0.0.1:12345"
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
