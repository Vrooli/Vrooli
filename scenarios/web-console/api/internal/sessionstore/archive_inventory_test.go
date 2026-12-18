package sessionstore

import (
	"context"
	"testing"
	"time"
)

func TestSQLArchiveInventoryPreservesEligibilityAndOmitsLaunchPayload(t *testing.T) {
	s := newSQLStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 13, 12, 30, 0, 0, time.UTC)
	source := Metadata{ID: "old", Status: StatusDismissed, RecoveredInto: "new", AgentType: AgentCodex, AgentSessionID: "native",
		NativeThreadID: "verified", ProviderVersion: "2.1.0", BusinessAccountID: "account", Shell: "pwsh", CWD: "project", LastRolloutPath: "path",
		DisplayLabel: "label", ArchiveNote: "note", Created: at, LastActivityAt: at.Add(time.Hour), OrphanedAt: at.Add(2 * time.Hour), ArchivedAt: at.Add(3 * time.Hour),
		LaunchDescriptorJSON: `{"unused":true}`, LaunchCommand: "codex", Owner: "owner"}
	for _, m := range []Metadata{source, {ID: "new", Status: StatusLive, AgentType: AgentClaude, AgentSessionID: "active"}} {
		if err := s.Save(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.ListArchiveInventory(ctx, false)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	counts, err := s.ListArchiveInventory(ctx, true)
	if err != nil || len(counts) != 2 || counts["old"] == nil || counts["new"] == nil {
		t.Fatalf("count projection %v: %v", counts, err)
	}
	if *counts["old"] != (Metadata{ID: "old", Status: StatusDismissed, RecoveredInto: "new", ArchivedAt: source.ArchivedAt}) || counts["new"].Status != StatusLive {
		t.Fatalf("unexpected count fields %+v %+v", counts["old"], counts["new"])
	}
	source.LaunchDescriptorJSON = ""
	source.LaunchCommand = ""
	source.Owner = ""
	for _, row := range rows {
		if row.ID == "old" {
			if *row != source {
				t.Fatalf("archive row=%+v want %+v", row, source)
			}
		} else if row.ID != "new" || row.Status != StatusLive || row.AgentSessionID != "active" || !row.ArchivedAt.IsZero() || row.BusinessAccountID != "" {
			t.Fatalf("live row=%+v", row)
		}
	}
}
