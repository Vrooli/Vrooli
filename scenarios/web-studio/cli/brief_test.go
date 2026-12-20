package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestComposePinsEntry(t *testing.T) {
	old := apiOverride
	defer func() { apiOverride = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/works/demo/brief" || r.URL.Query().Get("label") != "" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, `{"label":"overview"}`)
	}))
	defer srv.Close()
	if err := cmdBrief([]string{"demo", "--api-url", srv.URL}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "brief.txt")
	if err := os.WriteFile(file, []byte("Try a new layout"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := composeInputs([]string{dir, "new", "--brief", file, "--from", "demo", "--api-url", srv.URL}); err != nil {
		t.Fatal(err)
	}
	trace, err := readInputs(dir, "new")
	if err != nil || trace["derivedFrom"] != "demo--overview" {
		t.Fatal(trace, err)
	}
}
