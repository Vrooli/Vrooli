package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestLegacyConnectionStateMigratesOnReadAndPersistsVersionOnWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	legacy := `{"connections":{},"requests":{}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if store.data.SchemaVersion != currentStoreSchemaVersion || store.data.Connections == nil || store.data.Requests == nil {
		t.Fatalf("legacy state was not normalized: %+v", store.data)
	}
	store.mu.Lock()
	err = store.saveLocked(context.Background())
	store.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var written durableState
	contents, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(contents, &written) != nil || written.SchemaVersion != currentStoreSchemaVersion {
		t.Fatalf("versioned state was not persisted: %s, err=%v", contents, err)
	}
}

func TestLegacyConnectionStateQuarantinesUnverifiedOwners(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	legacy := durableState{
		Connections: map[string]ConnectionRecord{
			"legacy": {ID: "legacy", Owner: "unverified-owner", ConnectorID: "firecrawl", CredentialAuthorityRef: "legacy/global-key"},
		},
		Requests: map[string]string{"unverified-owner:create-1": "legacy"},
	}
	contents, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.data.Connections) != 1 || len(store.data.Requests) != 0 {
		t.Fatalf("legacy connection or idempotency state was not quarantined: %+v", store.data)
	}
	record := store.data.Connections[connectionStoreKey("", "legacy")]
	if record.Owner != "" || record.Status != commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED || record.ReasonCode != "legacy_unverified_owner" {
		t.Fatalf("legacy owner was trusted after migration: %+v", record)
	}
}

func TestConnectionStateRejectsUnknownFutureSchemaWithoutRewriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "connections.json")
	future := `{"schema_version":999,"connections":{},"requests":{}}`
	if err := os.WriteFile(path, []byte(future), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path); err == nil || !strings.Contains(err.Error(), "newer than supported") {
		t.Fatalf("future schema was not rejected: %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != future {
		t.Fatalf("unsupported data was changed: %s, err=%v", contents, err)
	}
}
