package benchmarks

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalVLMPathsStayInTheRuntimeHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("DEVICE_CONTROL_LOCAL_VLM_STATE_DIR", "")
	t.Setenv("DEVICE_CONTROL_LOCAL_VLM_LIB_DIR", "")
	manager := NewLocalVLMManager()
	if want := filepath.Join(home, ".vrooli", "state", "device-control"); manager.StateDir != want {
		t.Fatalf("state dir = %q, want %q", manager.StateDir, want)
	}
	// Nothing is installed here, so the failure names the folder searched.
	_, err := manager.discoverLibDir()
	want := filepath.Join(home, ".vrooli", "artifacts", "ollama", "*", "ollama_linux_amd64", "lib")
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("lib dir search = %v, want it under %q", err, want)
	}
}
