package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The process can exist before SQLite or the control socket is ready.
func TestStandaloneWaitsForHealthyAPI(t *testing.T) {
	var checks atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			t.Error(r.URL)
		}
		if checks.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "workspace-sandbox"), 0700); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("standalone-launch.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"launch":                    string(script),
		"workspace-sandbox/api.pid": strconv.Itoa(os.Getpid()),
		"workspace-sandbox-cli": `#!/bin/sh
printf '%s %s' "$WORKSPACE_SANDBOX_API_BASE" "$*"
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", filepath.Join(dir, "launch"), "sandbox", "create")
	cmd.Env = append(os.Environ(), "XDG_STATE_HOME="+dir, "WORKSPACE_SANDBOX_STANDALONE_PORT="+strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != server.URL+" sandbox create" || checks.Load() != 3 {
		t.Fatalf("checks=%d, output=%q, error=%v", checks.Load(), out, err)
	}
}
