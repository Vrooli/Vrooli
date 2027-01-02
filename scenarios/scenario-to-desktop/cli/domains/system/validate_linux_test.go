package system

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAppImageUsesIsolatedSmokeProtocol(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.AppImage")
	for _, marker := range []string{"", "SMOKE_TEST_RESULT=passed"} {
		script := `#!/bin/sh
test "$1" = --smoke-test || exit 2
case "$2" in --user-data-dir=*) test -d "${2#*=}" || exit 3;; *) exit 4;; esac
echo ` + marker + "\n"
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		result := launchArtifact(path, time.Now)
		if result.ExitCode != 0 || (result.Err == nil) != (marker != "") {
			t.Fatalf("invalid protocol result: %+v", result)
		}
	}
}
