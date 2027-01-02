package settings

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
	if err != nil || policy.AllowOwnerAgentsRead || policy.AllowOwnerAgentsDraft || policy.ReadExpiresAtUnix != 0 || policy.DraftExpiresAtUnix != 0 {
		t.Fatalf("defaults: %+v %v", policy, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"settings":{"allow_owner_agents_read":true,"allow_owner_agents_draft":true,"agent_read_expires_at_unix":2000000000,"agent_draft_expires_at_unix":1893456000}}`), 0600); err != nil {
		t.Fatal(err)
	}
	policy, err = Load(root)
	if err != nil || !policy.AllowOwnerAgentsRead || !policy.AllowOwnerAgentsDraft || policy.ReadExpiresAtUnix != 2000000000 || policy.DraftExpiresAtUnix != 1893456000 {
		t.Fatalf("configured: %+v %v", policy, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"settings":{"allow_owner_agents_read":true,"agent_read_expires_at_unix":-1}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(root); err == nil {
		t.Fatal("negative deadline accepted")
	}
	if err = os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"settings":{"allow_owner_agents_read":"yes"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(root); err == nil {
		t.Fatal("invalid setting accepted")
	}
}

func TestPolicyHonorsDeadlines(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	past := now.Add(-time.Hour).Unix()
	future := now.Add(time.Hour).Unix()
	if (Policy{AllowOwnerAgentsRead: true, ReadExpiresAtUnix: past}).ReadAllowed(now) {
		t.Fatal("expired read grant accepted")
	}
	if !(Policy{AllowOwnerAgentsRead: true, ReadExpiresAtUnix: future}).ReadAllowed(now) {
		t.Fatal("live read grant rejected")
	}
	if !(Policy{AllowOwnerAgentsRead: true}).ReadAllowed(now) {
		t.Fatal("unbounded read grant rejected")
	}
	if (Policy{AllowOwnerAgentsDraft: true, DraftExpiresAtUnix: past}).DraftAllowed(now) {
		t.Fatal("expired draft grant accepted")
	}
}
