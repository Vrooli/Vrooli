package engine

import (
	"context"
	"strings"
	"testing"
)

// [REQ:DBM-TEST-ISOLATION] A real adapter refuses before even resolving a binary.
func TestProductionEngineCannotExecuteInTests(t *testing.T) {
	_, err := (ExecRunner{Binary: "must-never-be-executed"}).Run(context.Background(), "snapshot", "restore")
	if err == nil || !strings.Contains(err.Error(), "disabled in tests") {
		t.Fatalf("isolation failed: %v", err)
	}
}

func TestProductionEnginePassesRequiredVolumeToResourceKopia(t *testing.T) {
	t.Setenv("DBM_ENGINE_FIXTURE", "inherited")
	t.Setenv("KOPIA_REQUIRE_FILESYSTEM_UUID", "stale-uuid")
	runner := NewKopiaCLI("required-uuid").Runner.(ExecRunner)
	got := make(map[string]string)
	for _, entry := range runner.command(context.Background(), "snapshot", "list").Environ() {
		key, value, _ := strings.Cut(entry, "=")
		got[key] = value
	}
	if got["KOPIA_REQUIRE_FILESYSTEM_UUID"] != "required-uuid" || got["DBM_ENGINE_FIXTURE"] != "inherited" {
		t.Fatalf("child policy = %q, ordinary environment = %q", got["KOPIA_REQUIRE_FILESYSTEM_UUID"], got["DBM_ENGINE_FIXTURE"])
	}
}
