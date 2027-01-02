package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// [REQ:MS-CLI-001]
func TestRunCommandsAgainstAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"healthy","service":"model-studio"}`))
		case "/api/actions":
			_, _ = w.Write([]byte(`{"actions":[{"name":"experiments/compare","description":"compare","required":["id"]}]}`))
		case "/api/report":
			_, _ = w.Write([]byte(`{"schema":"model-variant-studio-report/v1","root":"/tmp/data"}`))
		case "/api/actions/experiments/compare":
			if r.Method != http.MethodPost {
				http.Error(w, "method", http.StatusMethodNotAllowed)
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"action":"experiments/compare"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("MODEL_STUDIO_API_URL", server.URL)

	for _, args := range [][]string{
		{"url"},
		{"help"},
		{"health"},
		{"actions"},
		{"report"},
		{"report", "--json"},
		{"action", "experiments/compare", "--data", `{"id":"exp-1"}`},
	} {
		if err := run(args); err != nil {
			t.Fatalf("run(%v): %v", args, err)
		}
	}
}

func TestRunRejectsBadInput(t *testing.T) {
	for _, args := range [][]string{
		{"unknown"},
		{"action"},
		{"action", "experiments/compare", "--data", "not-json"},
		{"action", "experiments/compare", "extra"},
		{"report", "extra"},
	} {
		if err := run(args); err == nil {
			t.Fatalf("run(%v) unexpectedly succeeded", args)
		}
	}
}

func TestRunSurfacesServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"gate no longer passes"}`, http.StatusBadGateway)
	}))
	defer server.Close()
	t.Setenv("MODEL_STUDIO_API_URL", server.URL)
	err := run([]string{"action", "experiments/compare", "--data", `{"id":"exp-1"}`})
	if err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("error = %v", err)
	}
}
