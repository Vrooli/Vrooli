//go:build unix

package policycommand

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecRunnerKeepsNoticesOutOfSuccessfulJSON(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "resource-cli")
	writeExecutable(t, bin, "#!/bin/sh\necho 'notice: rebuilt resource CLI' >&2\necho '{\"model\":\"m:latest\"}'\n")
	got, err := Resolve[testResult](context.Background(), nil, bin, "unused", "--role", "chat.default", func(v testResult) string { return v.Model })
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got.Model != "m:latest" {
		t.Fatalf("model=%q, want m:latest", got.Model)
	}
}

func TestExecRunnerIncludesStderrOnCommandFailure(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "resource-cli")
	writeExecutable(t, bin, "#!/bin/sh\necho 'unknown model role' >&2\nexit 2\n")
	_, err := Resolve[testResult](context.Background(), nil, bin, "unused", "--role", "missing", func(v testResult) string { return v.Model })
	if err == nil || !strings.Contains(err.Error(), "unknown model role") {
		t.Fatalf("error=%v, want stderr text", err)
	}
}

func writeExecutable(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}
