package resources

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
)

func TestAStartAsksTheCLIToSettleOnlyACutOffChange(t *testing.T) {
	controller, manifest, _ := postgresOnAPrivateComputer(t)
	asked := filepath.Join(t.TempDir(), "asked")
	writeExecutableOnPath(t, "resource-postgres", "#!/usr/bin/env sh\necho \"$@\" >> "+asked+"\nexit ${SETTLE_EXIT:-0}\n")
	var said bytes.Buffer

	settleCutOffPasswordChange(t.Context(), controller, manifest, &said)
	if _, err := os.Stat(asked); err == nil {
		t.Fatal("the CLI ran with nothing to settle")
	}
	if err := resourceenv.SetPendingServicePassword(manifest, "on-its-way"); err != nil {
		t.Fatal(err)
	}
	settleCutOffPasswordChange(t.Context(), controller, manifest, &said)
	if raw, err := os.ReadFile(asked); err != nil || string(raw) != "content settle-password\n" || said.Len() != 0 {
		t.Fatalf("asked %q, said %q, %v", raw, said.String(), err)
	}
	t.Setenv("SETTLE_EXIT", "1")
	settleCutOffPasswordChange(t.Context(), controller, manifest, &said)
	if !strings.Contains(said.String(), "not settled yet") {
		t.Fatalf("said %q", said.String())
	}
}
