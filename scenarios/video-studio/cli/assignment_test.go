package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestQualityPromptCopiesAssignment(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/quality/prompt" || r.URL.Query().Get("production") != "film-one" || r.URL.Query().Get("research") != "local" {
			t.Errorf("unexpected prompt request %s", r.URL)
		}
		io.WriteString(w, `{"prompt":"Film one\nvideo-studio productions show film-one --json\n"}`)
	}))
	defer srv.Close()
	out, err := os.CreateTemp(t.TempDir(), "assignment")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	stdout, base := os.Stdout, apiOverride
	defer func() { os.Stdout, apiOverride = stdout, base }()
	os.Stdout = out
	if err := cmdQuality([]string{"prompt", "--production", "film-one", "--research", "local", "--api-url", srv.URL}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out.Name())
	if err != nil || string(b) != "Film one\nvideo-studio productions show film-one --json\n" {
		t.Fatalf("assignment %q, error %v", b, err)
	}
}
