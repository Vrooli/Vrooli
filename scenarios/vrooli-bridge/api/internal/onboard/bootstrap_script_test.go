package onboard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The POSIX bootstrap script is an acquisition shim over the shared
// `vrooli node join` engine. Orchestration behavior (setup sentinel, prune,
// git base, pairing, service install) is covered by internal/nodebootstrap Go
// tests; here we prove the script hands the release CLI the original argv and
// preserves the VBOOTSTRAP marker stream and environment secret.
func TestBootstrapScriptDelegatesToReleaseCLI(t *testing.T) {
	script, err := filepath.Abs(filepath.Join("..", "..", "..", "bootstrap", "bootstrap.sh"))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	bin := filepath.Join(home, ".vrooli", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "vrooli.log")
	cli := filepath.Join(bin, "vrooli")
	content := "#!/usr/bin/env bash\n" +
		"printf 'argv=%s\\n' \"$*\" >> \"$FAKE_LOG\"\n" +
		"printf 'code=%s\\n' \"${BRIDGE_PAIRING_CODE:-}\" >> \"$FAKE_LOG\"\n" +
		"printf 'VBOOTSTRAP v=1 event=run-start detail=\"vrooli-bridge node bootstrap\"\\n'\n" +
		"printf 'VBOOTSTRAP v=1 event=run-ok detail=\"node test paired and online\"\\n'\n"
	if err := os.WriteFile(cli, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", script,
		"--control-plane-url", "http://cp:18767",
		"--setup-profile", "minimal",
		"--node-name", "node-01",
	)
	cmd.Env = append(os.Environ(),
		"HOME="+home,
		"FAKE_LOG="+logPath,
		"BRIDGE_PAIRING_CODE=env-code",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bootstrap.sh failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "VBOOTSTRAP v=1 event=run-ok") {
		t.Fatalf("marker stream not passed through: %s", out)
	}
	recorded, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"argv=node join --control-plane-url http://cp:18767 --setup-profile minimal --node-name node-01",
		"code=env-code",
	} {
		if !strings.Contains(string(recorded), want) {
			t.Fatalf("release CLI invocation missing %q:\n%s", want, recorded)
		}
	}
	for _, line := range strings.Split(string(recorded), "\n") {
		if strings.HasPrefix(line, "argv=") && strings.Contains(line, "env-code") {
			t.Fatalf("pairing code leaked into argv: %s", line)
		}
	}
}
