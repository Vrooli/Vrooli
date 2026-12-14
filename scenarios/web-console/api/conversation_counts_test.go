package main

import (
	"context"
	"testing"
)

func TestArchiveCountsAcrossBatches(t *testing.T) {
	repo := NewSQLConversationRepository(setupTestDB(t))
	ids := make([]string, 1001)
	ids[0], ids[1000] = "first", "last"
	appendCopyTestEvent(t, repo, "first", "1", "hello", ConversationRoleUser)
	appendCopyTestEvent(t, repo, "last", "2", "hello", ConversationRoleUser)
	appendCopyTestEvent(t, repo, "last", "3", "reply", ConversationRoleAssistant)
	appendCopyTestEvent(t, repo, "other", "4", "live", ConversationRoleAssistant)
	counts, err := repo.SessionEventCounts(context.Background(), ids)
	if err != nil || len(counts) != 2 || counts["first"] != 1 || counts["last"] != 2 {
		t.Fatalf("counts=%v err=%v", counts, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := repo.SessionEventCounts(ctx, ids); err == nil {
		t.Fatal("canceled count must not look like an empty archive")
	}
}
