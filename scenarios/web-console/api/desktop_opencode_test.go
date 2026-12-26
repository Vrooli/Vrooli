//go:build !windows

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	sessionsH "web-console/handlers/sessions"
)

func TestDesktopOpenCode(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"$FIXTURE_VERSION\"; elif [ \"$FIXTURE_VERSION\" = \"v2.3.2\" ]; then printf '%s' '[{\"info\":{\"default_agent\":\"local\"}}]'; else echo \"$FIXTURE_VERSION\"; fi\n"
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("FIXTURE_VERSION", "v2.3.2")
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"provider":{"token":"private"}}`)
	ctx := context.Background()
	const command = "opencode -m fixture/local"
	first, err := prepareDesktopOpenCode(ctx, command, 0)
	if err != nil || first.Executable != filepath.Join(dir, "opencode") || first.Version != "2.3.2" || first.SessionID == "" || first.Command != "opencode --session "+first.SessionID+" --standalone" || first.Environment == nil {
		t.Fatal("missing private interactive launch")
	}
	if first.Environment("")["OPENCODE_CONFIG_CONTENT"] != `{"agent":{"local":{"model":"fixture/local"}},"model":"fixture/local","provider":{"token":"private"}}` {
		t.Error("provider or model missing")
	}
	for _, option := range []string{"-m fixture/local", "--model=fixture/local"} {
		resumed, err := prepareDesktopOpenCode(ctx, "opencode --session "+first.SessionID+" "+option, 2)
		if err != nil || resumed.Command != first.Command {
			t.Fatalf("resume changed native identity with %s", option)
		}
		if resumed.Environment == nil || resumed.Environment("")["OPENCODE_CONFIG_CONTENT"] != first.Environment("")["OPENCODE_CONFIG_CONTENT"] {
			t.Errorf("resume changed provider or model with %s", option)
		}
	}
	t.Setenv("OPENCODE_CONFIG_CONTENT", "private")
	if _, err := prepareDesktopOpenCode(ctx, command, 0); !errors.Is(err, sessionsH.ErrFailedPrecondition) || strings.Contains(err.Error(), "private") {
		t.Fatal("expected redacted precondition")
	}
	t.Setenv("FIXTURE_VERSION", "1.19.5")
	if _, err := prepareDesktopOpenCode(ctx, command, 2); !errors.Is(err, sessionsH.ErrFailedPrecondition) {
		t.Fatal("accepted mismatched major")
	}
	legacy, err := prepareDesktopOpenCode(ctx, command, 1)
	if err != nil || legacy.Command != command || legacy.Environment != nil || legacy.Version != "1.19.5" {
		t.Fatal("changed v1 launch")
	}
	t.Setenv("FIXTURE_VERSION", "unknown")
	for _, custom := range []string{"opencode run", "opencode -m model && other", "vrooli agent launch --runner opencode"} {
		plan, err := prepareDesktopOpenCode(ctx, custom, 0)
		if err != nil || plan.Command != custom || plan.Version != "" {
			t.Error("custom command was adapted")
		}
	}
}

func TestDesktopOpenCodeManagedResume(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_DATA_HOME", "OPENCODE_DATA_DIR", "PATH"} {
		t.Setenv(key, home)
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	const command = "opencode --session ses_original -m fixture/local"
	ctx := context.Background()
	path := filepath.Join(home, "cli", "2.3.2-"+runtime.GOOS+"-"+runtime.GOARCH, "node_modules", "fixture", "bin", "opencode")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(file, version string) {
		t.Helper()
		if err := os.WriteFile(file, []byte("#!/bin/sh\necho "+version+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "2.3.2")
	for _, active := range []string{"", "1.19.5"} {
		if active != "" {
			write(filepath.Join(home, "opencode"), active)
		}
		plan, err := prepareDesktopOpenCode(ctx, command, 2)
		if err != nil || plan.Executable != path || plan.Version != "2.3.2" || plan.Command != "opencode --session ses_original --standalone" || plan.Environment == nil {
			t.Fatalf("resume with default %q: %+v %v", active, plan, err)
		}
	}
	write(path, "1.19.5")
	if _, err := prepareDesktopOpenCode(ctx, command, 2); !errors.Is(err, sessionsH.ErrFailedPrecondition) {
		t.Fatal("trusted directory name over executable")
	}
}

func TestDesktopOpenCodeOutsidePath(t *testing.T) {
	home := filepath.Join(t.TempDir(), "Dev $tools")
	dir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"opencode": "#!/usr/bin/env wc-open-code-runtime\n", "wc-open-code-runtime": "#!/bin/sh\necho 2.3.2\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", home)
	t.Setenv("OPENCODE_DATA_DIR", home)
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	ctx := context.Background()
	path := filepath.Join(dir, "opencode")
	first, err := prepareDesktopOpenCode(ctx, "opencode", 0)
	if err != nil || first.Executable != path || first.SessionID == "" {
		t.Fatalf("launch %q: %v", first.Executable, err)
	}
	next, err := prepareDesktopOpenCode(ctx, "opencode --session "+first.SessionID, 2)
	if err != nil || next.Executable != path || next.SessionID != first.SessionID {
		t.Fatalf("resume %q: %v", next.Executable, err)
	}
	targets, err := discoverOpenCodeCaptureTargets(ctx)
	if err != nil || len(targets) != 1 || targets[0].Path != path || targets[0].Major != 2 {
		t.Fatalf("capture %v: %v", targets, err)
	}
	version, err := probeOpenCodeVersion(ctx, path, "", terminalParentEnvironment(map[string]string{"WC_OPENCODE_BINARY": path}))
	if err != nil || version != "2.3.2" {
		t.Fatalf("terminal runtime %q: %v", version, err)
	}
}

func TestRecoveryCommandAvailableUsesTerminalPathExceptDesktopOpenCode(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	for _, binary := range []string{"codex", "grok", "claude", "opencode"} {
		if recoveryCommandAvailable(binary) {
			t.Fatalf("accepted missing %s", binary)
		}
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	if !recoveryCommandAvailable("opencode") || recoveryCommandAvailable("codex") {
		t.Fatal("only desktop OpenCode may defer to its version-aware resolver")
	}
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if !recoveryCommandAvailable("codex") {
		t.Fatal("new installation was not detected")
	}
}

func TestRecoveryRequiresAnAgentBehindTheLauncher(t *testing.T) {
	root := t.TempDir()
	shims := filepath.Join(root, ".vrooli", "shims")
	if err := os.MkdirAll(shims, 0700); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(root, "vrooli-agent-launcher")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	t.Setenv("PATH", shims+string(os.PathListSeparator)+root)
	for _, name := range []string{"claude", "codex", "grok", "opencode"} {
		if err := os.Symlink(launcher, filepath.Join(shims, name)); err != nil {
			t.Fatal(err)
		}
		if recoveryCommandAvailable(name) {
			t.Errorf("offered recovery with only the %s shim installed", name)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
			t.Fatal(err)
		}
		if !recoveryCommandAvailable(name) {
			t.Errorf("missed %s installed behind the launcher", name)
		}
	}
}
