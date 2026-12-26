package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDispatchCandidate(t *testing.T) {
	now := time.Now()
	queued := dispatchJob{ID: "one", Status: "queued"}
	claimed := dispatchJob{ID: "two", Status: "claimed", UpdatedAt: now}
	if s, _ := dispatchCandidate(nil, now); s != "idle" {
		t.Fatal(s)
	}
	if s, _ := dispatchCandidate([]dispatchJob{queued, claimed}, now); s != "busy" {
		t.Fatal(s)
	}
	if s, id := dispatchCandidate([]dispatchJob{claimed}, now.Add(24*time.Hour)); s != "ready" || id != "two" {
		t.Fatal(s, id)
	}
}

func TestDispatchDryRun(t *testing.T) {
	old := apiOverride
	defer func() { apiOverride = old }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/lab" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		fmt.Fprint(w, `{"jobs":[{"id":"one","status":"queued"}]}`)
	}))
	defer server.Close()
	t.Setenv("PATH", t.TempDir())
	if err := cmdLabDispatch([]string{"--dry-run", "--api-url", server.URL}); err != nil {
		t.Fatal(err)
	}
	if cmdLabDispatch([]string{"--run", "--dry-run"}) == nil {
		t.Fatal("ambiguous mode accepted")
	}
}

// Exercise launch arguments offline. The fake is the only executable on PATH.
func TestDispatchOfflineLaunch(t *testing.T) {
	old := apiOverride
	defer func() { apiOverride = old }()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"jobs":[{"id":"one","status":"queued"}]}`)
	}))
	defer server.Close()
	dir := t.TempDir()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("PATH", dir)
	fake := `#!/bin/sh
set -eu
case "$1 $2" in
 "task create") echo '{"id":"test-task"}' ;;
 "run create")
  test "$3 $4" = "--task-id test-task"
  case "$*" in
   *"--workload-kind scheduled"*"--idempotency-key lab-"*"--run-mode sandboxed"*"Worker protocol"*) echo ok > "$PATH/receipt";;
   *) exit 1;;
  esac ;;
 *) exit 1;;
esac
`
	if err = os.WriteFile(filepath.Join(dir, "agent-manager"), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	if err = cmdLabDispatch([]string{"--run", "--api-url", server.URL}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(dir, "receipt")); err != nil {
		t.Fatal(err)
	}
}
