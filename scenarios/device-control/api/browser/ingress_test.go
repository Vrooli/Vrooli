package browser

import (
	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture/captureconnect"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestArchiveDelegationDoesNotInheritAccount(t *testing.T) {
	requests := 0
	router := admitBrowserRPC(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("Authorization") != "Bearer service" {
			t.Error("lost service credential")
		}
		w.WriteHeader(http.StatusNoContent)
	}), chi.Chain(func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("service entered local account middleware") })
	}), nil)
	for _, tc := range []struct {
		method, path, bearer string
		want                 int
	}{
		{"POST", captureconnect.CaptureServiceCaptureProcedure, "Bearer service", 204},
		{"GET", captureconnect.CaptureServiceCaptureProcedure, "Bearer service", 403},
		{"POST", captureconnect.CaptureServiceCaptureProcedure, "", 403},
		{"POST", captureconnect.CaptureServiceGetCaptureByRequestTokenProcedure, "Bearer service", 403},
		{"POST", apiconnect.ExecutionsServiceListExecutionsProcedure, "Bearer service", 403},
		{"POST", apiconnect.WorkflowsServiceListWorkflowsProcedure, "", 403},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.RemoteAddr = "127.0.0.1:4021"
		req.Header.Set("Authorization", tc.bearer)
		req.Header.Set("X-Vrooli-Local-HTTP-Role", "owner")
		req.Header.Set("X-User-Identity", "operator@example.test")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != tc.want {
			t.Fatalf("%s %s = %d, want %d", tc.method, tc.path, res.Code, tc.want)
		}
	}
	if requests != 1 {
		t.Fatalf("dispatched %d requests", requests)
	}
}

func TestNoTCPArchiveAccess(t *testing.T) {
	handler := privateOwner(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("archive accessed") }))
	for _, path := range []string{"/api/v1/browser/projects/p/files/report", "/ws", "/measures", "/api/v1/browser/recordings/live/start"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.RemoteAddr = "127.0.0.1:8080"
		req.Header.Set("X-Vrooli-Local-HTTP-Role", "personal-browser")
		req.Header.Set("Origin", "http://127.0.0.1")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusForbidden {
			t.Fatalf("%s = %d", path, res.Code)
		}
	}
}
