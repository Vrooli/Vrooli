package cleanup

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/modelretention"

	"storage-manager/internal/providers"
)

func TestAutomaticQualificationMatchesCompletedLocalReplay(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "qualifications.json")
	receipts := filepath.Join(dir, "owner.jsonl")
	now := time.Date(2026, 11, 27, 1, 0, 0, 0, time.UTC)
	evictedAt := now.Add(-25 * time.Hour)
	restoredAt := evictedAt.Add(time.Minute)
	servedAt := restoredAt.Add(time.Minute)
	model := providers.ModelCandidate{
		Resource: "ollaya", ModelRoot: dir, Name: "example:local", Digest: "sha256:" + strings.Repeat("a", 64),
		Bytes: 100, LastActivity: servedAt, InstalledAt: restoredAt,
	}
	qualification := modelQualification{
		Resource: model.Resource, ModelRoot: model.ModelRoot, Model: model.Name, Digest: model.Digest, Bytes: model.Bytes,
		EvictionOperation: "operation-123", Evidence: "owner rehearsal receipt 123",
		RestoredAt: restoredAt, VerifiedUseAt: servedAt, ExpiresAt: now.Add(time.Hour),
	}
	writeQualifications := func(entries ...modelQualification) {
		t.Helper()
		data, err := json.Marshal(modelQualifications{Schema: modelQualificationSchema, Qualifications: entries})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	verify := func(candidate providers.ModelCandidate) error {
		return verifyModelQualification(path, receipts, candidate, now)
	}
	writeQualifications(qualification)
	if err := verify(model); err == nil {
		t.Fatal("unrecognized owner operation qualified")
	}
	owner := modelretention.Receipt{
		OperationID: qualification.EvictionOperation, Status: modelretention.ReceiptEvicted,
		Resource: model.Resource, ModelRoot: model.ModelRoot, Model: model.Name, Digest: model.Digest, Bytes: model.Bytes,
		ReacquireExact: true, At: evictedAt,
	}
	if err := modelretention.AppendReceipt(context.Background(), receipts, owner); err != nil {
		t.Fatal(err)
	}
	if err := verify(model); err != nil {
		t.Fatalf("live replay evidence was rejected: %v", err)
	}
	changed := model
	changed.Digest = "sha256:" + strings.Repeat("b", 64)
	if err := verify(changed); err == nil {
		t.Fatal("changed model digest qualified")
	}
	changed = model
	changed.ModelRoot = filepath.Join(dir, "other-store")
	if err := verify(changed); err == nil {
		t.Fatal("qualification crossed model stores")
	}
	changed = model
	changed.LastActivity = evictedAt
	if err := verify(changed); err == nil {
		t.Fatal("missing post-restore usage qualified")
	}
	writeQualifications(qualification, qualification)
	if err := verify(model); err == nil {
		t.Fatal("duplicate qualification accepted")
	}
	qualification.ExpiresAt = now
	writeQualifications(qualification)
	if err := verify(model); err == nil {
		t.Fatal("expired qualification accepted")
	}
}
