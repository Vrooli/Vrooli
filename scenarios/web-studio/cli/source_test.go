package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestVersionsSourceReadsPublishedEntryThroughAPI(t *testing.T) {
	old := apiOverride
	defer func() { apiOverride = old }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/works/planner":
			fmt.Fprint(w, `{"versions":[{"label":"v2","entry":"index.html"}]}`)
		case "/preview/planner--v2/index.html":
			fmt.Fprint(w, "<main>published source</main>")
		default:
			t.Errorf("unexpected request %s", r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	pipeR, pipeW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = pipeW
	callErr := cmdVersions([]string{"source", "planner", "v2", "--api-url", server.URL})
	os.Stdout = stdout
	_ = pipeW.Close()
	if callErr != nil {
		t.Fatal(callErr)
	}
	raw, err := io.ReadAll(pipeR)
	_ = pipeR.Close()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(raw); !strings.Contains(got, "published source") {
		t.Fatalf("source output = %q", got)
	}
}

func TestVersionsSourceRejectsTraversal(t *testing.T) {
	if err := cmdVersions([]string{"source", "planner", "v2", "../work.json"}); err == nil {
		t.Fatal("accepted traversal path")
	}
}
