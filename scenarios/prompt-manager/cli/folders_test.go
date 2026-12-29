package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentFolderHelpOffline(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	output := captureStdout(t, func() {
		if err := app.Run([]string{"agent-folder", "--help"}); err != nil {
			t.Fatal(err)
		}
	})
	for _, verb := range []string{"list", "preview", "link", "unlink"} {
		if !strings.Contains(output, verb) {
			t.Fatalf("missing %q in %s", verb, output)
		}
	}
}

func TestAgentFolderHTTP(t *testing.T) {
	for _, verb := range []string{"list", "preview", "link", "unlink"} {
		t.Run(verb, func(t *testing.T) {
			path := "/api/v1/agent-folders"
			method := "GET"
			args := []string{"agent-folder", verb, "--json"}
			reply := `{"enabled":true,"roots":[{"id":"r1","name":"Docs","linked":false}],"adapter":"folder/v1","readOnly":true}`
			if verb != "list" {
				method = "POST"
				path += "/" + verb
				args = append(args, "r1")
				reply = `{"root":{"id":"r1","name":"Docs","linked":false},"status":"partial","matches":[{"id":"m1","name":"Planner","path":"dir/AGENT.md"}],"duplicates":1,"readOnly":true}`
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" || r.URL.Path == "/api/v1/health" {
					fmt.Fprint(w, `{"status":"healthy"}`)
					return
				}
				if r.Method != method || r.URL.RequestURI() != path {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				if method == "POST" {
					if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
						t.Errorf("unexpected content type %q", r.Header.Get("Content-Type"))
					}
					var body map[string]string
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 1 || body["id"] != "r1" {
						t.Errorf("payload %v error %v", body, err)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, reply)
			}))
			defer server.Close()
			app, err := NewApp()
			if err != nil {
				t.Fatal(err)
			}
			out := captureStdout(t, func() {
				if err := app.Run(append([]string{"--api-base", server.URL}, args...)); err != nil {
					t.Fatal(err)
				}
			})
			if strings.TrimSpace(out) != reply {
				t.Fatalf("got %q, want %q", out, reply)
			}
		})
	}
}
