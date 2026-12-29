package evidence

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQualifyWindowsRefusesNonNativeHostBeforeTouchingPack(t *testing.T) {
	for _, tc := range []struct {
		name, hostOS, hostArch string
	}{
		{name: "linux", hostOS: "linux", hostArch: "amd64"},
		{name: "darwin", hostOS: "darwin", hostArch: "arm64"},
		{name: "windows arm64", hostOS: "windows", hostArch: "arm64"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			output := filepath.Join(dir, "qualification.tar.gz")
			outcome, err := runQualifyWindows(context.Background(), qualifyWindowsRuntime{
				hostOS:   tc.hostOS,
				hostArch: tc.hostArch,
			}, qualifyWindowsRequest{
				pack:       filepath.Join(dir, "absent-pack.zip"),
				packDigest: "sha256:" + strings.Repeat("a", 64),
				scenario:   "hello-desktop",
				runID:      "win-hello-desktop-20261229-120000",
				output:     output,
			})
			if err == nil || !strings.Contains(err.Error(), "requires a native windows/amd64 host") {
				t.Fatalf("err = %v, want native host refusal", err)
			}
			if outcome.OutputPath != "" {
				t.Fatalf("output path = %q, want empty", outcome.OutputPath)
			}
			if _, statErr := os.Lstat(output); !os.IsNotExist(statErr) {
				t.Fatalf("output stat err = %v, want not exist", statErr)
			}
		})
	}
}
