package sessionstore

import (
	"context"
	"testing"
	"time"
)

func TestLiveConversations(t *testing.T) {
	ctx := context.Background()
	for _, store := range []Store{newSQLStore(t), NewInMemory()} {
		for _, m := range []Metadata{
			{ID: "one", AgentType: AgentClaude, AgentSessionID: "shared"},
			{ID: "two", AgentType: AgentOpenCode, AgentSessionID: "shared", Detached: true},
			{ID: "empty", AgentType: AgentClaude},
			{ID: "private", AgentType: AgentGrok, AgentSessionID: "other"},
			{ID: "archive", AgentType: AgentOpenCode, AgentSessionID: "archived", ArchivedAt: time.Now()},
			{ID: "crash", AgentType: AgentClaude, AgentSessionID: "crashed", Status: StatusAwaitingRecovery},
		} {
			if err := store.Save(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		got, err := store.LiveConversations(ctx)
		if err != nil || len(got) != 2 || got[SharedConversation{Agent: AgentClaude, NativeID: "shared"}] != "one" || got[SharedConversation{Agent: AgentOpenCode, NativeID: "shared"}] != "two" {
			t.Fatalf("%T: %v %v", store, got, err)
		}
		duplicate := Metadata{ID: "another", AgentType: AgentClaude, AgentSessionID: "shared"}
		if err := store.Save(ctx, duplicate); err != nil {
			t.Fatal(err)
		}
		got, err = store.LiveConversations(ctx)
		if id, busy := got.Owner(duplicate); err != nil || !busy || id != "" {
			t.Fatalf("%T ambiguous target: %q %v %v", store, id, busy, err)
		}

	}
}

func TestLiveCodexRequiresThreadAndRollout(t *testing.T) {
	ctx := context.Background()
	for _, store := range []Store{newSQLStore(t), NewInMemory()} {
		current := Metadata{ID: "owner", AgentType: AgentCodex, AgentSessionID: "obsolete", NativeThreadID: "thread", LastRolloutPath: "shared.jsonl"}
		if err := store.Save(ctx, current); err != nil {
			t.Fatal(err)
		}
		live, err := store.LiveConversations(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			thread, path string
			match        bool
		}{
			{"thread", "shared.jsonl", true}, {"obsolete", "shared.jsonl", false}, {"thread", "private.jsonl", false}, {"thread", "", false}, {"", "shared.jsonl", false},
		} {
			owner, ok := live.Owner(Metadata{AgentType: AgentCodex, AgentSessionID: tc.thread, LastRolloutPath: tc.path})
			if ok != tc.match || (ok && owner != "owner") {
				t.Errorf("%T thread=%q path=%q got %q %v", store, tc.thread, tc.path, owner, ok)
			}
		}
		current.ID = "another"
		if err := store.Save(ctx, current); err != nil {
			t.Fatal(err)
		}
		live, err = store.LiveConversations(ctx)
		if owner, ok := live.Owner(current); err != nil || !ok || owner != "" {
			t.Fatalf("%T ambiguous target: %q %v %v", store, owner, ok, err)
		}
	}
}
