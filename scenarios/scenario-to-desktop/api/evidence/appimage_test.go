package evidence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/smoketest"
)

func TestStudioAppImageShortcut(t *testing.T) {
	const entry = `[Desktop Entry]
Name=Device Control
Exec=AppRun %U
Type=Application
Terminal=false
Icon=device-control-desktop
StartupWMClass=device-control-desktop
`
	if err := validateStudioShortcut(entry); err != nil {
		t.Fatal(err)
	}
	for _, altered := range []string{
		strings.Replace(entry, "AppRun %U", "AppRun --no-sandbox %U", 1),
		strings.Replace(entry, "StartupWMClass=device-control-desktop", "StartupWMClass=Device Control", 1),
		strings.Replace(entry, "Exec=AppRun %U\n", "", 1),
		entry + "Exec=AppRun %U\n", entry + "TryExec=other\n", entry + "DBusActivatable=true\n",
		entry + "[Desktop Action Other]\nExec=other\n",
	} {
		if err := validateStudioShortcut(altered); err == nil {
			t.Errorf("unexpected shortcut accepted: %q", altered)
		}
	}
}

func TestStudioAppImageRequiresFinalArtifact(t *testing.T) {
	now := time.Now()
	input := smoketest.EvidenceManifestInput{ScenarioName: "device-control", ArtifactPath: filepath.Join(t.TempDir(), "Studio.AppImage"), ProtocolPassed: true}
	gate := protocolGate(t.Context(), input, "sha256:fixture", now, now)
	if !gate.Required || gate.Disposition != deliveryramp.GateFailed || !strings.Contains(gate.Reason, "AppImage launcher") {
		t.Fatalf("missing AppImage passed protocol: %+v", gate)
	}
	input.ScenarioName = "other"
	if other := protocolGate(t.Context(), input, "", now, now); other.Disposition != deliveryramp.GatePassed {
		t.Fatalf("unrelated desktop affected: %+v", other)
	}
}

// This probe only reads the pinned image. It does not launch or mount it.
func TestStudioAppImageInstalledLauncher(t *testing.T) {
	path := os.Getenv("DEVICE_CONTROL_APPIMAGE")
	if path == "" {
		t.Skip("provide a local Device Control AppImage and SHA-256")
	}
	digest := os.Getenv("DEVICE_CONTROL_APPIMAGE_SHA256")
	if !filepath.IsAbs(path) || filepath.Ext(path) != ".AppImage" || len(digest) != 64 {
		t.Fatal("expected an absolute Device Control AppImage path and SHA-256")
	}
	input := smoketest.EvidenceManifestInput{ScenarioName: "device-control", ArtifactPath: path, ProtocolPassed: true}
	now := time.Now()
	gate := protocolGate(t.Context(), input, "sha256:"+digest, now, now)
	if !gate.Required || gate.Disposition != deliveryramp.GatePassed {
		t.Fatal(gate.Reason)
	}
	t.Log(gate.Reason)
}
