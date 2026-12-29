package browserextension

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestInHouseCatalogIncludesSecretsManagerWithExactPermissions(t *testing.T) {
	if !slices.Contains(InHouseExtensionIDs(), SecretsManagerExtensionID) {
		t.Fatalf("first-party extension IDs missing Secrets Manager %s", SecretsManagerExtensionID)
	}
	permissions := InHouseExtensionPermissions()[SecretsManagerExtensionID]
	for _, required := range []string{"nativeMessaging", "storage", "activeTab", "scripting", "tabs", "sidePanel", "clipboardWrite", "alarms", "https://*/*", "http://*/*"} {
		if !slices.Contains(permissions, required) {
			t.Fatalf("Secrets Manager first-party permission set missing %q: %v", required, permissions)
		}
	}
}

func TestGeneratedCatalogMatchesExtensionSources(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := BuildInHouseCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expected, InHouseExtensions) {
		t.Fatalf("generated catalog drifted from extension sources; run `go run ./cmd/cataloggen`\nwant: %#v\n got: %#v", expected, InHouseExtensions)
	}
	for _, extension := range InHouseExtensions {
		if extension.Name == "" || extension.Version == "" || extension.Scenario == "" {
			t.Fatalf("catalog extension is incomplete: %#v", extension)
		}
	}
}

func TestOwnerCatalogResolvesInterfaceAndIcon(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	resolvedScenario := ""
	entries := OwnerCatalog(context.Background(), root, func(_ context.Context, scenario string) (string, error) {
		resolvedScenario = scenario
		if scenario == "secrets-manager" {
			return "http://localhost:24834/base/", nil
		}
		return "", errors.New("not running")
	})
	var secrets, device OwnerCatalogEntry
	for _, entry := range entries {
		switch entry.ID {
		case SecretsManagerExtensionID:
			secrets = entry
		case DeviceControlExtensionID:
			device = entry
		}
	}
	if resolvedScenario != "device-control" && resolvedScenario != "secrets-manager" {
		t.Fatalf("resolver was not called, got %q", resolvedScenario)
	}
	if !secrets.Connected || secrets.InterfaceURL != "http://localhost:24834/base/" || secrets.InterfaceLabel == "" {
		t.Fatalf("secrets catalog entry = %#v", secrets)
	}
	if !strings.HasPrefix(secrets.Icon, "data:image/svg+xml;base64,") || secrets.Description == "" || secrets.Name != "Pherkad" || secrets.Version == "" || !secrets.Popup {
		t.Fatalf("secrets presentation = %#v", secrets)
	}
	if !device.Popup || device.Connected || device.InterfaceURL != "" {
		t.Fatalf("disconnected device entry resolved unexpectedly: %#v", device)
	}
	if !strings.HasPrefix(device.Icon, "data:image/svg+xml;base64,") {
		t.Fatalf("device icon missing: %#v", device)
	}
}

// A popup-only extension needs neither a running scenario nor a web route.
func TestPopupFromManifestWithoutOwnerInterface(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "reading-list", "extension")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("vrooli-extension.json", `{"schema_version":1,"channel":"dev","protocol_versions":["1"]}`)
	manifest, _ := testManifest(t)
	for _, popup := range []string{"panel.html", ""} {
		write("manifest.json", `{"manifest_version":3,"key":"`+manifest.Key+`","name":"Reading list","version":"1.0","action":{"default_popup":"`+popup+`"}}`)
		entries, err := BuildInHouseCatalog(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Popup != (popup != "") || entries[0].Interface != nil {
			t.Fatalf("popup %q: %+v", popup, entries)
		}
	}
}

func TestArtifactCannotSilentlyLoseManagedProvisioning(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "sample", "extension")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for filename, body := range map[string]string{
		MetadataFileName: `{"schema_version":1,"channel":"dev","protocol_versions":["1"],"capabilities":[]}`,
		"manifest.json":  `{"manifest_version":3,"name":"Sample","version":"1.0.0"}`,
		"release.json":   `{"artifact_sha256":"abcd"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, filename), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := BuildInHouseCatalog(root); err == nil || !strings.Contains(err.Error(), "build_id") {
		t.Fatalf("missing provisioning pin: %v", err)
	}
}
