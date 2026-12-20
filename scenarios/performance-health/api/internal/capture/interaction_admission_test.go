package capture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"performance-health/internal/readiness"
)

func TestUnsafeInteractionNeverRestartsTargetOrStartsBrowser(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "demo", "bas", "flows")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"mutating":    `{"metadata":{"execution_mode":"mutating"},"nodes":[{"id":"move","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":10}}}]}`,
		"interaction": `{"metadata":{"execution_mode":"observer"},"nodes":[{"id":"submit","action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#submit"}}}]}`,
		"isolation":   `{"metadata":{"labels":{"routed_isolation":"true"}},"nodes":[{"id":"wait","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":20}}}]}`,
		"other":       `{"nodes":[{"id":"open","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"scenario":"other"}}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			build := &fakeBuild{uiURL: "http://127.0.0.1:1"}
			browser := &recordingBrowser{}
			svc := NewService(browser, build).WithFlowResolver(&FileFlowResolver{RepoRoot: root})
			result, err := svc.Orchestrate(t.Context(), "demo", name, readiness.Tier1)
			if err != nil || result.Outcome != OutcomeFailed || result.Reason == "" || build.startCalls+build.restoreCalls+build.resolveHits != 0 || browser.lastTarget != "" {
				t.Fatalf("unsafe capture reached side effects: %+v err=%v build=%+v", result, err, build)
			}
		})
	}
}

func TestProfileLifecycleWaitsOnceForEachRestart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	path := filepath.Join(dir, "calls")
	t.Setenv("TEST_CALLS", path)
	script := []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TEST_CALLS\"\nif [ \"$2\" = wait ]; then exit \"${WAIT_RC:-0}\"; fi\n")
	if err := os.WriteFile(filepath.Join(dir, "vrooli"), script, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WAIT_RC", "0")
	if err := defaultRestart(t.Context(), "demo", true); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WAIT_RC", "1")
	if err := defaultRestart(t.Context(), "demo", false); err == nil {
		t.Fatal("wait failure ignored")
	}
	contents, err := os.ReadFile(path)
	want := strings.Repeat("scenario restart demo\nscenario wait demo\n", 2)
	if err != nil || string(contents) != want {
		t.Fatalf("lifecycle calls %q, error %v", contents, err)
	}
}
