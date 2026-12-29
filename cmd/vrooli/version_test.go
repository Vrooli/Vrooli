package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	runtimeapp "github.com/vrooli/vrooli/internal/app/runtime"
	"github.com/vrooli/vrooli/internal/buildinfo"
)

func TestCheckSourceCanRequireTheRehearsedCLI(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "cmd", "vrooli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0600); err != nil {
		t.Fatal(err)
	}
	receipt, err := buildinfo.ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		t.Fatal(err)
	}
	oldRoot, oldFingerprint := resolveSourceRootFn, buildinfo.Fingerprint
	t.Cleanup(func() { resolveSourceRootFn, buildinfo.Fingerprint = oldRoot, oldFingerprint })
	resolveSourceRootFn = func() (string, error) { return root, nil }
	buildinfo.Fingerprint = receipt.Fingerprint()
	check := func(want int, pins ...string) {
		t.Helper()
		var output bytes.Buffer
		handled, code := writeStandaloneVersion(append([]string{"version", "--check-source"}, pins...), &output, &output)
		if code == 0 && !strings.Contains(output.String(), receipt.Fingerprint()) {
			t.Fatalf("check omitted the source pin: %s", output.String())
		}
		if !handled || code != want {
			t.Fatalf("pins %q: handled=%t, code=%d, want %d, output=%s", pins, handled, code, want, output.String())
		}
	}
	check(0)
	check(0, receipt.Fingerprint())
	check(otherSourceExitCode, strings.Repeat("0", 64))
	check(1, "")
	check(1, strings.Repeat("q", 64))
	check(1, receipt.Fingerprint(), "extra")
	if err := os.WriteFile(path, []byte("package main\n// changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(otherSourceExitCode, receipt.Fingerprint())
}

// A version query runs before anything is admitted, so it must answer from the
// compiled executable alone: no source tree, no host initialization.
func TestStandaloneVersionRetainsActualBuildWithoutAvailableSource(t *testing.T) {
	oldRoot, oldFingerprint := resolveSourceRootFn, buildinfo.Fingerprint
	t.Cleanup(func() {
		resolveSourceRootFn, buildinfo.Fingerprint = oldRoot, oldFingerprint
	})
	resolveSourceRootFn = func() (string, error) { return "", errors.New("source tree unavailable") }
	buildinfo.Fingerprint = "actual-executable-build"
	if len(runtimeapp.NativeStateFormatDigest()) != 64 {
		t.Fatal("the compiled state-format manifest was not qualified")
	}
	var out, stderr bytes.Buffer
	handled, code := writeStandaloneVersion([]string{"version", "--json"}, &out, &stderr)
	if !handled || code != 0 {
		t.Fatalf("identity query required host initialization: %t %d %s", handled, code, stderr.String())
	}
	var identity map[string]any
	if err := json.Unmarshal(out.Bytes(), &identity); err != nil {
		t.Fatal(err)
	}
	if identity["build_identity"] != "actual-executable-build" || identity["root"] != "" || identity["persistent_state_contract_sha256"] != runtimeapp.NativeStateFormatDigest() {
		t.Fatalf("identity inferred from source: %v", identity)
	}
	out.Reset()
	handled, _ = writeStandaloneVersion([]string{"scenario", "start", "web-console"}, &out, &stderr)
	if handled || out.Len() != 0 {
		t.Fatal("artifact query path intercepted a lifecycle command")
	}
}

// The removed per-owner source manifest must no longer be served: a stale
// reader that asks for it would otherwise compare two different ladders.
func TestStandaloneStateManifestIsGone(t *testing.T) {
	var out, stderr bytes.Buffer
	handled, _ := writeStandaloneVersion([]string{"version", "--state-manifest"}, &out, &stderr)
	if handled || out.Len() != 0 {
		t.Fatal("the retired state-manifest query is still served")
	}
}
