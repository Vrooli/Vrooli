package drills_test

import (
	"testing"
	"time"

	"data-backup-manager/internal/drills"

	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
)

// What the build before StatusNotTested knew. It refused a whole list for one
// status that is not among these words, and going back to it must stay possible.
const (
	olderColumns = `id,plan_id,target_id,destination_id,snapshot_id,restore_id,status,scheduled,idempotency_key,error,next_action,requested_at,started_at,finished_at,notification_state,notification_sent_at,retired_at,retirement_reason`
	olderInsert  = `INSERT INTO recovery_drills
 (id,plan_id,target_id,destination_id,snapshot_id,restore_id,status,scheduled,idempotency_key,error,next_action,requested_at,started_at,finished_at,notification_state,notification_sent_at)
 VALUES ('older','p','t','d','','','failed',0,'','content mismatch','','2026-12-01T00:00:00Z','','2026-12-01T01:00:00Z','sent','')`
)

var olderWords = map[string]bool{"requested": true, "running": true, "verified": true, "failed": true}

func TestAnOlderBuildCanReadAndWriteTheDrills(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(drills.Schema)); err != nil {
		t.Fatal(err)
	}
	repo := drills.NewSQLiteRepository(db)
	now := time.Now().UTC()
	want := map[string]drills.Status{"older": drills.StatusFailed}
	for event, status := range map[drills.Event]drills.Status{
		drills.EventSkip: drills.StatusNotTested, drills.EventCutOff: drills.StatusNotTested,
		drills.EventFail: drills.StatusFailed, drills.EventVerify: drills.StatusVerified,
	} {
		d, err := repo.Create(ctx, drills.Drill{PlanID: "p", TargetID: "t", DestinationID: "d", Status: drills.StatusRequested, RequestedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Start(ctx, d.ID, now); err != nil {
			t.Fatal(err)
		}
		if err := repo.Finish(ctx, d.ID, event, "why", "then", now); err != nil {
			t.Fatal(err)
		}
		want[d.ID] = status
	}

	rows, err := db.QueryContext(ctx, `SELECT `+olderColumns+` FROM recovery_drills`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var c [18]any
		into := make([]any, len(c))
		for i := range c {
			into[i] = &c[i]
		}
		if err := rows.Scan(into...); err != nil {
			t.Fatal(err)
		}
		if status, _ := c[6].(string); !olderWords[status] {
			t.Fatalf("an older build can't read status %q", status)
		}
		seen++
	}
	if err := rows.Err(); err != nil || seen != 4 {
		t.Fatalf("an older build lists %d drills, %v; want 4", seen, err)
	}
	const olderStart = `UPDATE recovery_drills SET notification_state='not_replayed' WHERE status='failed' AND notification_state=''`
	if _, err := db.ExecContext(ctx, olderStart); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, olderInsert); err != nil {
		t.Fatalf("an older build can't write: %v", err)
	}

	// Back on this build, after its start has looked at the table once more.
	if err := drills.EnsureColumns(ctx, db); err != nil {
		t.Fatal(err)
	}
	list, err := repo.List(ctx, "", "", 10)
	if err != nil || len(list) != len(want) {
		t.Fatalf("list = %+v, %v", list, err)
	}
	for _, d := range list {
		if d.Status != want[d.ID] {
			t.Errorf("drill %s = %s, want %s", d.ID, d.Status, want[d.ID])
		}
		if d.NotificationState == drills.NotificationUntracked {
			t.Errorf("drill %s (%s) is taken for a failure from before notices existed", d.ID, d.Status)
		}
	}
}
