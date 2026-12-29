package main

import (
	"testing"
	"time"

	"web-console/internal/sessionstore"
)

func TestManagedGoalRecovery(t *testing.T) {
	for _, tc := range []string{"live", "backfill", "thread changed", "owner changed", "stale binding", "destination occupied", "native", "rollback"} {
		t.Run(tc, func(t *testing.T) {
			ctx := t.Context()
			db := setupTestDB(t)
			store := sessionstore.NewSQL(db)
			goals := &conversationGoals{db: db}
			old := sessionstore.Metadata{ID: "old", Created: time.Unix(100, 0), AgentType: sessionstore.AgentOpenCode, AgentSessionID: "conversation", LaunchMode: sessionstore.LaunchModeTerminalPTY, Status: sessionstore.StatusAwaitingRecovery}
			next := old
			next.ID = "new"
			next.Created = time.Unix(200, 0)
			next.Status = sessionstore.StatusLive
			if tc == "thread changed" {
				next.AgentSessionID = "different"
			}
			if tc == "owner changed" {
				next.Owner = "different"
			}
			for _, m := range []sessionstore.Metadata{old, next, {ID: "child"}} {
				if err := store.Save(ctx, m); err != nil {
					t.Fatal(err)
				}
			}
			r := goalRecord{Binding: goalBinding(old, "", old.AgentSessionID), Goal: &conversationGoal{Mode: "managed", Status: "stalled", Objective: "original", Turns: 4, Links: []goalLink{{SessionID: "child"}}}, Pending: &goalReceipt{Digest: "unsure"}}
			if tc == "stale binding" {
				r.Binding = "stale"
			}
			if tc == "native" {
				r.Goal.Mode = "builtin"
			}
			if err := goals.save(ctx, old.ID, &r); err != nil {
				t.Fatal(err)
			}
			if err := goals.save(ctx, "child", &goalRecord{Goal: &conversationGoal{ParentID: "old", Status: "paused"}}); err != nil {
				t.Fatal(err)
			}
			if tc == "destination occupied" {
				if err := goals.save(ctx, next.ID, &goalRecord{Goal: &conversationGoal{Objective: "newer", Status: "paused"}}); err != nil {
					t.Fatal(err)
				}
			}
			if tc == "rollback" {
				if _, err := db.Exec("CREATE TRIGGER fail_move BEFORE UPDATE ON conversation_goals BEGIN SELECT RAISE(ABORT,'failed'); END"); err != nil {
					t.Fatal(err)
				}
			}
			if tc != "backfill" {
				store.OnRecovery = moveRecoveredGoal
			}
			err := store.MarkDismissed(ctx, "old", "new")
			if tc == "rollback" {
				m, getErr := store.Get(ctx, "old")
				if err == nil || getErr != nil || m.RecoveredInto != "" || m.Status != old.Status {
					t.Fatalf("transition did not roll back: %v %v", err, getErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc == "backfill" {
				last := next
				last.ID = "last"
				if err := store.Save(ctx, last); err != nil {
					t.Fatal(err)
				}
				if err := store.MarkDismissed(ctx, next.ID, last.ID); err != nil {
					t.Fatal(err)
				}
				next = last
				for range 2 {
					if err := repairRecoveredGoals(ctx, db); err != nil {
						t.Fatal(err)
					}
				}
			}
			get := func(id string) goalRecord {
				t.Helper()
				g, err := goals.load(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				return g
			}
			src, dst, child := get(old.ID), get(next.ID), get("child")
			if tc != "live" && tc != "backfill" {
				if src.Goal == nil || child.Goal.ParentID != "old" || (dst.Goal != nil && dst.Goal.Objective != "newer") {
					t.Fatal("moved unverifiable goal")
				}
				return
			}
			if src.Goal != nil || dst.Goal == nil || dst.Binding != goalBinding(next, "", next.AgentSessionID) || dst.Goal.Status != "stalled" || dst.Goal.Turns != 4 || dst.Pending == nil || dst.Pending.Digest != "unsure" || child.Goal.ParentID != next.ID || dst.Revision != child.Revision || dst.Revision < 2 {
				t.Fatalf("lost goal state: %+v", dst)
			}
		})
	}
}
