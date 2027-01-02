package vroolicli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"

	"github.com/vrooli/vrooli/internal/shell/shelltest"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestAgentRunnerBinaryAllowlist(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{input: "claude", want: "claude"},
		{input: "claude-code", want: "claude"},
		{input: "codex", want: "codex"},
		{input: "opencode", want: "opencode"},
		{input: "grok", want: "grok"},
		{input: "agy", want: "agy"},
		{input: "antigravity", want: "agy"},
	} {
		got, err := agentRunnerBinary(test.input)
		if err != nil || got != test.want {
			t.Fatalf("agentRunnerBinary(%q) = %q, %v; want %q", test.input, got, err, test.want)
		}
	}
	if _, err := agentRunnerBinary("sh -c whoami"); err == nil {
		t.Fatal("agentRunnerBinary accepted a non-allowlisted executable")
	}
}

func TestRunAgentCommandUsesTypedRunnerArguments(t *testing.T) {
	testenv.SetIdentityEnv(t, map[string]string{"HOME": t.TempDir()})
	dir := t.TempDir()
	t.Setenv("PATH", dir)

	for _, test := range []struct {
		runner string
		binary string
		want   string
	}{
		{runner: "claude", binary: "claude", want: "--dangerously-skip-permissions\n-p\nhello\n"},
		{runner: "codex", binary: "codex", want: "exec\n--dangerously-skip-permissions\nhello\n"},
		{runner: "opencode", binary: "opencode", want: "--standalone\nrun\n--dangerously-skip-permissions\nhello\n"},
		{runner: "grok", binary: "grok", want: "--dangerously-skip-permissions\n-p\nhello\n"},
		{runner: "antigravity", binary: "agy", want: "--dangerously-skip-permissions\n-p\nhello\n"},
	} {
		t.Run(test.runner, func(t *testing.T) {
			argsPath := filepath.Join(dir, test.runner+"-args")
			script := filepath.Join(dir, test.binary)
			contents := shelltest.POSIXShebang() + "printf '%s\\n' \"$@\" > \"" + argsPath + "\"\n"
			if err := os.WriteFile(script, []byte(contents), 0o700); err != nil {
				t.Fatal(err)
			}
			ctx := &AppContext{
				Stdin:  strings.NewReader("operator input\n"),
				Stdout: &strings.Builder{},
				Stderr: &strings.Builder{},
			}
			if err := (&App{}).runAgentCommand(ctx, []string{"launch", "--runner", test.runner, "--arg=--dangerously-skip-permissions", "--prompt", "hello"}); err != nil {
				t.Fatalf("runAgentCommand: %v", err)
			}
			data, err := os.ReadFile(argsPath)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(data); got != test.want {
				if test.runner != "claude" {
					t.Fatalf("runner argv = %q, want %q", got, test.want)
				}
				if !strings.HasPrefix(got, test.want) || !strings.Contains(got, "--mcp-config\n") || !strings.Contains(got, "--strict-mcp-config\n") {
					t.Fatalf("Claude default selection must be empty and strict; argv = %q", got)
				}
			}
		})
	}
}

func TestRunAgentCommandKeepsCodexMCPSelectionWithAgentManager(t *testing.T) {
	testenv.SetIdentityEnv(t, map[string]string{"HOME": t.TempDir()})
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	script := filepath.Join(dir, "codex")
	if err := os.WriteFile(script, []byte(shelltest.POSIXShebang()+"exit 99\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := &AppContext{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}
	err := (&App{}).runAgentCommand(ctx, []string{"launch", "--runner", "codex", "--mcp", "firecrawl", "--prompt", "hello"})
	if err == nil || !strings.Contains(err.Error(), "Codex MCP selection requires Agent Manager's run-scoped CODEX_HOME") {
		t.Fatalf("explicit Codex MCP selection error = %v; want run-scoped CODEX_HOME requirement", err)
	}
}

func TestRunAgentCommandSelectsCatalogMCPForClaudeRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	config := filepath.Join(home, ".config", "vrooli", "mcp", "servers.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
		t.Fatal(err)
	}
	// Keep the built-in GSC entry enabled without copying private credentials.
	if err := os.WriteFile(config, []byte(`{"schema_version":1,"servers":[{"id":"gsc","description":"Google Search Console reporting for approved SEO properties","transport":"stdio","command":"uvx","args":["--from","open-gsc-mcp==1.4.0","open-gsc-mcp"],"env":{"GSC_ENABLE_WRITES":"0"},"enabled":true,"version":"1.4.0","package":"open-gsc-mcp","package_url":"https://pypi.org/pypi/open-gsc-mcp/json","read_only":true,"auth":{"required":true,"method":"Google OAuth with read-only Search Console scope","status":"operator_sign_in_required","next_step":"Authenticate with a private OAuth client file"},"adapters":["claude"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	argsPath := filepath.Join(dir, "claude-args")
	toolPath := filepath.Join(dir, "claude")
	contents := shelltest.POSIXShebang() + "printf '%s\\n' \"$@\" > \"" + argsPath + "\"\n"
	if err := os.WriteFile(toolPath, []byte(contents), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := &AppContext{Stdin: strings.NewReader(""), Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}
	if err := (&App{}).runAgentCommand(ctx, []string{"launch", "--runner", "claude", "--mcp", "gsc", "--arg", "-p"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "--mcp-config\n") || !strings.Contains(string(got), "--strict-mcp-config\n") {
		t.Fatalf("Claude run did not receive strict MCP selection flags: %q", got)
	}
}

func TestRunAgentExecProtectedCommandAndTypedArguments(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	namespace, err := os.MkdirTemp("", "cmd-fixture-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(namespace)
	t.Setenv("TMPDIR", namespace)
	t.Setenv(cliutil.EnvIdentityToken, "")
	t.Setenv(cliutil.AgentSessionEnv, "")
	attach, detach := 0, 0
	claims, err := json.Marshal(struct {
		RunID     string            `json:"run_id"`
		IssuedAt  int64             `json:"iat"`
		ExpiresAt int64             `json:"exp"`
		Meta      map[string]string `json:"meta"`
	}{RunID: "synthetic-owned-command", IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix(), Meta: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	identityToken := base64.RawURLEncoding.EncodeToString(claims) + "." + base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/attach") {
			var body struct {
				HarnessKind string `json:"harness_kind"`
				Session     string `json:"harness_session_id"`
				PID         int    `json:"process_id"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.HarnessKind != "command-session" || body.Session == "" || body.PID != os.Getpid() {
				t.Error("dishonest command session binding")
			}
			attach++
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(map[string]any{"run": map[string]string{"id": "synthetic-owned-command"}, "identity_token": identityToken})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/detach") {
			detach++
			w.WriteHeader(200)
			return
		}
		t.Error("unexpected route")
	}))
	defer server.Close()
	t.Setenv(cliutil.AgentManagerLauncherBaseEnv, server.URL)
	var out strings.Builder
	ctx := &AppContext{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &strings.Builder{}}
	if err := (&App{}).runAgentCommand(ctx, []string{"exec", "--", "/bin/echo", "literal $(no-shell)", "a b"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "literal $(no-shell) a b\n" || attach != 1 || detach != 1 {
		t.Fatal("argv/cleanup", out.String(), attach, detach)
	}
	for _, args := range [][]string{{"exec"}, {"exec", "--task", "invalid", "--", "/bin/echo"}, {"exec", "--task", "00000000-0000-0000-0000-000000000000", "--", "/bin/echo"}} {
		if err := (&App{}).runAgentCommand(ctx, args); err == nil {
			t.Fatal("invalid command accepted")
		}
	}
	if attach != 1 || detach != 1 {
		t.Fatal("invalid arguments caused effects")
	}
}

func TestAgentHelpListsEverySubcommand(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}} {
		var stdout bytes.Buffer
		app := &App{}
		if err := app.runAgentCommand(&AppContext{Stdout: &stdout, app: app}, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		for _, sub := range agentSubcommands {
			if !strings.Contains(stdout.String(), "  "+sub[0]+" ") {
				t.Errorf("%v: help lacks %s:\n%s", args, sub[0], stdout.String())
			}
		}
	}
}
