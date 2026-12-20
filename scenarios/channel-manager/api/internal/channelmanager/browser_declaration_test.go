package channelmanager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserConsumerDeclarationIsScenarioOwnedAndNonSecret(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	path := filepath.Join(root, ".vrooli", "device-control", "consumer-declaration.json")
	profiles, err := LoadBrowserProfileDeclarations(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || profiles["operator-account"].Key != "operator-account" {
		t.Fatal("operator profile missing")
	}
	if _, err := os.Stat(filepath.Join(root, profiles["operator-account"].WorkflowRef)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range [][2]string{
		{"operator-gated", "automatic"},
		{"ACTION_ID", "SESSION_TOKEN"},
		{"bas/cases", "bas/../data"},
		{`"preferences": {`, `"preferences":{"storage_state":"not-public",`},
		{`"key":`, `"key":"duplicate","key":`},
	} {
		bad := strings.Replace(string(raw), edit[0], edit[1], 1)
		fixture := filepath.Join(t.TempDir(), "invalid.json")
		if err := os.WriteFile(fixture, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadBrowserProfileDeclarations(fixture); err == nil {
			t.Errorf("admitted invalid change to %s", edit[0])
		}
	}
}
