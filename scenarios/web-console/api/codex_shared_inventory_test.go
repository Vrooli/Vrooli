package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
)

func TestSharedCodexInventoryFollowsIdentityAcrossRefreshes(t *testing.T) {
	ctx := context.Background()
	srv := newRecoveryTestServer(t)
	adapter := sessionsH.Adapter{Store: srv.sessionStore, AgentHistoryPresent: archivedAgentHistoryPresent, InterruptedCodexHistory: interruptedCodexHistory, PlanAgentRecovery: srv.planAgentRecovery}
	root := filepath.Join(sharedCodexHomePath(), "sessions")
	saveOrphan(t, srv, "shared-source", sessionstore.AgentCodex, "original")
	pinned := filepath.Join(root, "2026", "rollout-test-original.jsonl")
	if err := srv.sessionStore.UpdateAgentInfo(ctx, "shared-source", sessionstore.AgentInfo{LastRolloutPath: pinned}); err != nil {
		t.Fatal(err)
	}
	check := func(want bool) {
		t.Helper()
		rows, err := adapter.ListArchived(ctx)
		if err != nil || len(rows) != 1 || (rows[0].RestoreState == sessionsH.RestoreStateReopenable) != want {
			t.Errorf("archive want reopenable=%v, got %+v err=%v", want, rows, err)
		}
		pending, err := adapter.ListRecoverable(ctx)
		if err != nil || len(pending) != 1 || pending[0].Recoverable != want {
			t.Errorf("interrupted want recoverable=%v err=%v", want, err)
		}
		row, err := srv.sessionStore.Get(ctx, "shared-source")
		if err != nil {
			t.Fatal(err)
		}
		if planned := srv.planAgentRecovery(row).ThreadID; (planned == "original") != want {
			t.Errorf("plan %q want available=%v", planned, want)
		}
	}
	write := func(path, id string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"id":"`+id+`"}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check(false)
	write(pinned, "another")
	check(false)
	moved := filepath.Join(root, "2025", "rollout-test-original.jsonl")
	write(moved, "original")
	check(true)
	if err := os.Remove(moved); err != nil {
		t.Fatal(err)
	}
	check(false)
	write(pinned, "original")
	check(true)
	checkOwner := func(path string) {
		t.Helper()
		if err := srv.sessionStore.Save(ctx, sessionstore.Metadata{ID: "owner", Status: sessionstore.StatusLive, AgentType: sessionstore.AgentCodex, NativeThreadID: "original", LastRolloutPath: path}); err != nil {
			t.Fatal(err)
		}
		rows, err := adapter.ListArchived(ctx)
		if err != nil || len(rows) != 1 || rows[0].LiveSessionID != "owner" || rows[0].RestoreState != sessionsH.RestoreStateReadOnly {
			t.Fatalf("duplicate resume offered in archive: %+v %v", rows, err)
		}
		pending, err := adapter.ListRecoverable(ctx)
		if err != nil || len(pending) != 1 || pending[0].LiveSessionID != "owner" || pending[0].Recoverable {
			t.Fatalf("duplicate resume offered for interruption: %+v %v", pending, err)
		}
	}
	checkOwner(pinned)
	if err := os.Rename(pinned, moved); err != nil {
		t.Fatal(err)
	}
	checkOwner(moved)
	row, err := srv.sessionStore.Get(ctx, "shared-source")
	if err != nil || row.LastRolloutPath != pinned {
		t.Fatal("inventory must not rewrite the saved rollout binding")
	}
}
