package restores_test

import (
	"testing"
	"time"

	"data-backup-manager/internal/restores"

	"github.com/vrooli/api-core/scheduletest"
)

// Going back to the build before started_at, bytes, limit_seconds and cut_off,
// and forward again, must stay possible. These are its statements.
func TestAnOlderBuildCanReadAndWriteTheRestores(t *testing.T) {
	ctx := t.Context()
	db := newRestoresDB(t)
	clock := scheduletest.New(time.Time{})
	repo := restores.NewSQLiteRepository(db, clock)
	cut, err := repo.CreateRestore(ctx, restores.Restore{TargetID: "t1", DestinationID: "usb", SnapshotID: "s", Mode: restores.ModeVerify, Bytes: 5 * gigabyte, Limit: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateRestoreStatus(ctx, cut.ID, restores.EventStartVerify); err != nil {
		t.Fatal(err)
	}
	if err := repo.RecordCutOff(ctx, cut.ID, restores.CutOffTimeLimit); err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishRestore(ctx, cut.ID, restores.EventFail, "", time.Time{}, clock.Now(), "stopped"); err != nil {
		t.Fatal(err)
	}

	const columns = `id, target_id, destination_id, snapshot_id, mode, status, location, checksum,
		last_verified_at, requested_at, finished_at, error, updated_at, cancel_requested_at, cancel_reason`
	var c [15]string
	into := make([]any, len(c))
	for i := range c {
		into[i] = &c[i]
	}
	if err := db.QueryRowContext(ctx, `SELECT `+columns+` FROM restores WHERE id = ?`, cut.ID).Scan(into...); err != nil || c[5] != "failed" {
		t.Fatalf("an older build reads status %q, %v", c[5], err)
	}

	for _, statement := range []string{
		`INSERT INTO restores (` + columns + `) VALUES ('older', 't1', 'usb', 's', 'verify', 'requested', '', '', '', '2026-12-01T00:00:00Z', '', '', '', '', '')`,
		`UPDATE restores SET status = 'verifying', updated_at = '2026-12-01T00:00:00Z' WHERE id = 'older' AND status = 'requested'`,
		`UPDATE restores SET status = 'verified', checksum = 'sum', last_verified_at = '2026-12-01T01:00:00Z', finished_at = '2026-12-01T01:00:00Z', error = '', updated_at = '2026-12-01T01:00:00Z' WHERE id = 'older' AND status = 'verifying'`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("an older build can't write: %v", err)
		}
	}
	got, err := repo.GetRestore(ctx, "older")
	if err != nil || got.Status != restores.RestoreVerified || got.CutOff != "" || !got.StartedAt.IsZero() {
		t.Fatalf("its row = %+v, %v", got, err)
	}
	if measured, err := repo.LastMeasured(ctx, "usb", 0, 3); err != nil || len(measured) != 0 {
		t.Fatalf("a row without a start measures a speed: %+v, %v", measured, err)
	}
}
