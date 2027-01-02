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

func TestDesignBriefCommands(t *testing.T) {
	old := apiOverride
	defer func() { apiOverride = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /api/v1/briefs", "GET /api/v1/briefs/example":
			fmt.Fprint(w, `{"id":"example","workId":"alpha","prompt":"Build"}`)
		case "GET /api/v1/briefs?workId=alpha":
			fmt.Fprint(w, `{"briefs":[]}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "brief.json")
	if err := os.WriteFile(file, []byte(`{"title":"example"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"create", file}, {"get", "example"}, {"list", "--work", "alpha"}} {
		if err := cmdDesignBriefs(append(args, "--api-url", srv.URL, "--json")); err != nil {
			t.Fatal(err)
		}
	}
}
