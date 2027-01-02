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

// writeTestFile writes one file of a test source tree.
func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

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
		handled, code := writeStandaloneVersion(append([]string{"version", "--check-source"}, pins...), strings.NewReader(""), &output, &output)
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

// A computer that was given a source tree keeps work of its own beside it: a
// generated file its setup made, a stale artifact of an older version. Judging
// the program against everything the folder holds would call a faithful
// delivery wrong. The sender names the files it sent and only those count.
func TestCheckSourceJudgesOnlyTheFilesTheSenderNamed(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/logx/logx.go", "package logx\n")
	sent := []string{"cmd/vrooli/main.go", "internal/logx/logx.go", "go.mod"}

	oldRoot, oldFingerprint := resolveSourceRootFn, buildinfo.Fingerprint
	t.Cleanup(func() { resolveSourceRootFn, buildinfo.Fingerprint = oldRoot, oldFingerprint })
	resolveSourceRootFn = func() (string, error) { return root, nil }
	receipt, err := buildinfo.ComputeExecutableFingerprintReceipt(root, "vrooli")
	if err != nil {
		t.Fatal(err)
	}
	buildinfo.Fingerprint = receipt.Fingerprint()

	// Work the receiving computer made itself, which the sender never sent.
	writeTestFile(t, root, "packages/proto/gen/go/agent-inbox/v1/domain/manifest.pb.go", "package domain\n")

	// The whole folder no longer matches: that is the defect this check fixes.
	var whole bytes.Buffer
	handled, code := writeStandaloneVersion([]string{"version", "--check-source"}, strings.NewReader(""), &whole, &whole)
	if !handled || code != otherSourceExitCode {
		t.Fatalf("whole-folder check = %d, want %d: %s", code, otherSourceExitCode, whole.String())
	}

	check := func(want int, files []string) string {
		t.Helper()
		var out bytes.Buffer
		handled, code := writeStandaloneVersion(
			[]string{"version", "--check-source", sourceFilesFlag},
			strings.NewReader(strings.Join(files, "\x00")+"\x00"), &out, &out)
		if !handled {
			t.Fatalf("the sent-file check was not handled")
		}
		if code != want {
			t.Fatalf("sent-file check = %d, want %d: %s", code, want, out.String())
		}
		return out.String()
	}
	if output := check(0, sent); !strings.Contains(output, receipt.Fingerprint()) {
		t.Fatalf("verified output omitted the source identity: %s", output)
	}
	// A sent file that changed over there is a real mismatch, and it is named.
	if err := os.WriteFile(filepath.Join(root, "internal", "logx", "logx.go"), []byte("package logx\n// changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	check(otherSourceExitCode, sent)
	// A sent file that is gone over there is named, so the mismatch can be read.
	if err := os.Remove(filepath.Join(root, "internal", "logx", "logx.go")); err != nil {
		t.Fatal(err)
	}
	if output := check(otherSourceExitCode, sent); !strings.Contains(output, "internal/logx/logx.go") {
		t.Fatalf("a missing sent file was not named: %s", output)
	}
	// An empty list must never fall back to judging the whole folder.
	var out bytes.Buffer
	handled, code = writeStandaloneVersion(
		[]string{"version", "--check-source", sourceFilesFlag}, strings.NewReader(""), &out, &out)
	if !handled || code == 0 {
		t.Fatalf("an empty sent list was accepted: %d %s", code, out.String())
	}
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
	handled, code := writeStandaloneVersion([]string{"version", "--json"}, strings.NewReader(""), &out, &stderr)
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
	handled, _ = writeStandaloneVersion([]string{"scenario", "start", "web-console"}, strings.NewReader(""), &out, &stderr)
	if handled || out.Len() != 0 {
		t.Fatal("artifact query path intercepted a lifecycle command")
	}
}

// The removed per-owner source manifest must no longer be served: a stale
// reader that asks for it would otherwise compare two different ladders.
func TestStandaloneStateManifestIsGone(t *testing.T) {
	var out, stderr bytes.Buffer
	handled, _ := writeStandaloneVersion([]string{"version", "--state-manifest"}, strings.NewReader(""), &out, &stderr)
	if handled || out.Len() != 0 {
		t.Fatal("the retired state-manifest query is still served")
	}
}
