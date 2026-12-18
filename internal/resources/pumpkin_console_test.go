package resources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPumpkinLocalPluginTrust(t *testing.T) {
	dir := t.TempDir()
	base := "[plugins]\nallow_unsigned = false\n"
	got, err := appendPumpkinPluginTrust(dir, base)
	if err != nil || got != base {
		t.Fatalf("missing trust file changed default config: %q, %v", got, err)
	}
	path := filepath.Join(dir, pumpkinLocalPluginTrustFile)
	if err := os.WriteFile(path, []byte("# locally built\nproduction-canary\nproduction-canary\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = appendPumpkinPluginTrust(dir, base)
	if err != nil || !strings.HasPrefix(got, base) || strings.Count(got, `[plugins.overrides."production-canary"]`) != 1 {
		t.Fatalf("did not render one scoped trust entry: %q, %v", got, err)
	}
	if err := os.WriteFile(path, []byte("canary]\n[telemetry]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := appendPumpkinPluginTrust(dir, base); err == nil {
		t.Fatal("accepted an invalid plugin name")
	}
}
