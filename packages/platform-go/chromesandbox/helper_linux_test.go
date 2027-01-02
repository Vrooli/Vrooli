package chromesandbox

import (
	"os"
	"testing"
)

func TestSandboxHelperOwnership(t *testing.T) {
	const file = os.ModeSetuid | 0o755
	if !safe(file, 0, true) || !safe(os.ModeDir|0o755, 0, false) {
		t.Fatal("regular system helper or its directory rejected")
	}
	for _, mode := range []os.FileMode{0o755, os.ModeSetuid | 0o750, file | 0o020, file | 0o002, file | os.ModeSymlink, file | os.ModeDir, file | os.ModeSetgid} {
		if safe(mode, 0, true) {
			t.Errorf("accepted helper mode %s", mode)
		}
	}
	if safe(file, 1000, true) || safe(os.ModeDir|0o777, 0, false) || safe(os.ModeSymlink, 0, false) {
		t.Fatal("accepted a replaceable helper or directory")
	}
	t.Setenv("CHROME_DEVEL_SANDBOX", "/tmp/untrusted")
	if Helper() == os.Getenv("CHROME_DEVEL_SANDBOX") {
		t.Fatal("accepted an environment override")
	}
}
