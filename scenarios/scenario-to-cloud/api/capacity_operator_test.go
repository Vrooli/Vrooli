//go:build s2c_qualification

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
)

// Exercise the compiled CLI and production web assets over the same
// authenticated test boundary. Only the synthetic loopback actor is accepted.
func qualifyCapacityOperator(t *testing.T, secured http.Handler, token string, original workloads.CapacityReview) {
	t.Helper()
	if token != "capacity-pilot-test-session" {
		t.Fatal("isolated operator fixture required")
	}
	buildDir, runtime := os.Getenv("VROOLI_CAPACITY_UI_BUILD"), os.Getenv("VROOLI_CAPACITY_BROWSER_RUNTIME")
	if !filepath.IsAbs(buildDir) || !filepath.IsAbs(runtime) {
		t.Fatal("supply absolute UI build and dedicated browser runtime paths")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	// The authenticated CLI read is a new observation. Capture its own
	// response and verify it renews the same binding and original lease.
	observed := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/preflight/capacity" || r.Header.Get("Authorization") != "Bearer "+token {
			secured.ServeHTTP(w, r)
			return
		}
		got := httptest.NewRecorder()
		secured.ServeHTTP(got, r)
		select {
		case observed <- got.Body.Bytes():
		default:
			t.Error("unexpected repeated authenticated CLI read")
		}
		for k, values := range got.Header() {
			w.Header()[k] = values
		}
		w.WriteHeader(got.Code)
		_, _ = w.Write(got.Body.Bytes())
	}))
	defer server.Close()
	tmp := t.TempDir()
	cli := filepath.Join(tmp, "scenario-to-cloud")
	build := exec.CommandContext(ctx, "go", "build", "-p", "1", "-o", cli, ".")
	build.Dir = "../cli"
	build.Env = append(os.Environ(), "GOWORK=off", "GOSUMDB=off", "GOPROXY=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, out)
	}
	run := func(session string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, cli, "preflight", "capacity", "website-verification", "42", "--json")
		cmd.Env = []string{"HOME=" + tmp, "SCENARIO_TO_CLOUD_API_BASE=" + server.URL, "SCENARIO_TO_CLOUD_API_TOKEN=" + session}
		return cmd.Output()
	}
	if _, err := run("unverified-fixture"); err == nil {
		t.Fatal("CLI accepted invalid owner")
	}
	out, err := run(token)
	var review []byte
	select {
	case review = <-observed:
	default:
		t.Fatal("missing authenticated CLI request")
	}
	var current workloads.CapacityReview
	if json.Unmarshal(review, &current) != nil || !current.ReviewedAt.After(original.ReviewedAt) || original.LiveUntil(current, time.Now()).IsZero() {
		t.Fatal("operator refresh lost the original lease or enrollment")
	}
	var expected, actual bytes.Buffer
	if err != nil || json.Compact(&expected, review) != nil || json.Compact(&actual, out) != nil || !bytes.Equal(expected.Bytes(), actual.Bytes()) {
		t.Fatalf("CLI failed to preserve the reviewed worker policy: %v (valid JSON %t, actual %d bytes, expected %d)", err, json.Valid(out), len(out), len(review))
	}
	payload, _ := json.Marshal(map[string]string{"origin": server.URL, "build": buildDir, "runtime": runtime, "token": token})
	cmd := exec.CommandContext(ctx, "node", "../ui/scripts/qualify-verification-host.mjs")
	cmd.Env = []string{"HOME=" + tmp, "TMPDIR=" + tmp, "NODE_ENV=test", "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = bytes.NewReader(payload)
	if out, err := cmd.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("two authorized dashboard reads")) {
		t.Fatalf("dashboard operator verification: %v\n%s", err, out)
	}
	t.Log("Verified CLI JSON and two dashboard reads through the UI proxy and authenticated API with a synthetic desktop preload. Redirect refused")
}
