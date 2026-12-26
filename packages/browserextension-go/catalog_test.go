package browserextension

import (
	"context"
	"errors"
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
	for _, required := range []string{"nativeMessaging", "storage", "activeTab", "scripting", "tabs", "https://*/*", "http://*/*"} {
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
		if extension.Name == "" || extension.Version == "" || extension.Description == "" || extension.Scenario == "" || extension.Icon == "" || extension.Interface == nil {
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
	if !secrets.Connected || secrets.InterfaceURL != "http://localhost:24834/base/vault" || secrets.InterfaceLabel == "" {
		t.Fatalf("secrets catalog entry = %#v", secrets)
	}
	if !strings.HasPrefix(secrets.Icon, "data:image/svg+xml;base64,") || secrets.Description == "" || secrets.Version != "1.0.5" {
		t.Fatalf("secrets presentation = %#v", secrets)
	}
	if device.Connected || device.InterfaceURL != "" {
		t.Fatalf("disconnected device entry resolved unexpectedly: %#v", device)
	}
	if !strings.HasPrefix(device.Icon, "data:image/svg+xml;base64,") {
		t.Fatalf("device icon missing: %#v", device)
	}
}
