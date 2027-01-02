package baseline

import (
	"strings"
	"testing"
)

func TestSnapshotIntentStorageRejectsTerminalReopen(t *testing.T) {
	store := newTestStorage(t)
	intent := SnapshotIntent{Status: "pending", RepoID: 1, Scenario: "foo", Branch: "main", Name: "before", Run: RunHandle{RunID: "run-1"}}
	if err := store.SaveSnapshotIntent(1, intent); err != nil {
		t.Fatalf("save pending snapshot intent: %v", err)
	}
	intent.Status = "ready"
	if err := store.SaveSnapshotIntent(1, intent); err != nil {
		t.Fatalf("settle snapshot intent: %v", err)
	}
	intent.Status = "pending"
	if err := store.SaveSnapshotIntent(1, intent); err == nil || !strings.Contains(err.Error(), "transition snapshot intent") {
		t.Fatalf("ready snapshot intent reopened: %v", err)
	}
}

func TestDiffIntentStorageRejectsConflictingTerminalReplay(t *testing.T) {
	store := newTestStorage(t)
	intent := DiffIntent{Status: "pending", RepoID: 1, Scenario: "foo", Branch: "main", Name: "before", CurRunID: "run-1"}
	if err := store.SaveDiffIntent(1, intent); err != nil {
		t.Fatalf("save pending diff intent: %v", err)
	}
	intent.Status = "failed"
	if err := store.SaveDiffIntent(1, intent); err != nil {
		t.Fatalf("settle diff intent: %v", err)
	}
	intent.Status = "ready"
	if err := store.SaveDiffIntent(1, intent); err == nil || !strings.Contains(err.Error(), "transition diff intent") {
		t.Fatalf("failed diff intent accepted conflicting result: %v", err)
	}
}

func TestCollectionMemberStorageRejectsTerminalRewrite(t *testing.T) {
	store := newTestStorage(t)
	collection := sampleCollection()
	if err := store.SaveCollection(1, collection, CreateOnly); err != nil {
		t.Fatalf("save collection: %v", err)
	}
	updated, err := store.UpdateCollectionMember(1, collection.Branch, collection.Name, "git-control-tower", func(member *CollectionMember) error {
		member.Status = CollectionMemberFailed
		member.Error = "synthetic terminal failure"
		return nil
	})
	if err != nil {
		t.Fatalf("settle collection member: %v", err)
	}
	memberIndex := -1
	for i := range updated.Members {
		if updated.Members[i].Scenario == "git-control-tower" {
			memberIndex = i
			break
		}
	}
	if memberIndex < 0 || updated.Members[memberIndex].Status != CollectionMemberFailed {
		t.Fatalf("settled member status = %+v, want git-control-tower failed", updated.Members)
	}
	if _, err := store.UpdateCollectionMember(1, collection.Branch, collection.Name, "git-control-tower", func(member *CollectionMember) error {
		member.Status = CollectionMemberReady
		member.RunID = "late-run"
		return nil
	}); err == nil || !strings.Contains(err.Error(), "transition collection member") {
		t.Fatalf("late child rewrote failed collection member: %v", err)
	}
	updated.Members = append([]CollectionMember(nil), updated.Members...)
	updated.Members[memberIndex].Status, updated.Members[memberIndex].RunID = CollectionMemberReady, "late-run"
	if err := store.SaveCollection(1, updated, Overwrite); err == nil || !strings.Contains(err.Error(), "transition collection member") {
		t.Fatalf("collection overwrite bypassed member transition owner: %v", err)
	}
}
