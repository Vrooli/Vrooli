package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAgentAccessSettings(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".vrooli")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	schema, err := os.ReadFile("../../../.vrooli/config.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "config.schema.json"), schema, 0600); err != nil {
		t.Fatal(err)
	}
	policy, err := Load(root)
	if err != nil || policy.AllowOwnerAgentsRead || policy.AllowOwnerAgentsDraft {
		t.Fatalf("defaults: %+v %v", policy, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"settings":{"allow_owner_agents_read":true,"allow_owner_agents_draft":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	policy, err = Load(root)
	if err != nil || !policy.AllowOwnerAgentsRead || !policy.AllowOwnerAgentsDraft {
		t.Fatalf("configured: %+v %v", policy, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"settings":{"allow_owner_agents_read":"yes"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(root); err == nil {
		t.Fatal("invalid setting accepted")
	}
}
