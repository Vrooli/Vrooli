package calendar

import (
	"context"
	"database/sql"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

type sourceIntentTransaction struct{}

// SourceScheduleWrite serializes a source revision and its optional local
// allocation with the same canonical schedule writer as native commands.
func SourceScheduleWrite(ctx context.Context, db database.SQLExecutor) (*sql.Tx, error) {
	return beginScheduleWrite(ctx, db)
}

type SourceSlot struct {
	Digest   string
	Timezone string
}

// PreviewSourceSlot evaluates current global availability without exposing
// other events. A source filter is a projection, never a new capacity model.
func PreviewSourceSlot(ctx context.Context, tx *sql.Tx, clock schedule.Clock, a Allocation) (SourceSlot, error) {
	r := &sqliteRepository{db: tx, clock: clock, id: uuid.NewString}
	day, err := r.daySchedule(ctx, tx, a.LocalDate, "")
	if err != nil {
		return SourceSlot{}, err
	}
	return SourceSlot{Digest: proposalDayDigest(day), Timezone: day.location.String()}, day.validatePlacement(a, ownerPlacement)
}

func AcceptSourceSlot(ctx context.Context, tx *sql.Tx, clock schedule.Clock, a Allocation) (Allocation, error) {
	r := &sqliteRepository{db: tx, clock: clock, id: uuid.NewString}
	day, err := r.daySchedule(ctx, tx, a.LocalDate, "")
	if err != nil {
		return Allocation{}, err
	}
	a, err = r.acceptPlacement(context.WithValue(ctx, sourceIntentTransaction{}, true), tx, &day, a, "")
	if err != nil {
		return Allocation{}, err
	}
	return a, bumpScheduleRevision(ctx, tx)
}

func ReleaseSourceSlot(ctx context.Context, tx *sql.Tx, id string, expected int64) (Allocation, error) {
	a, err := loadAllocation(ctx, tx, id)
	if err != nil {
		return Allocation{}, err
	}
	if a.Revision != expected || a.State != "accepted" {
		return Allocation{}, ErrAllocationRevisionConflict{id}
	}
	a.State = "canceled"
	if err := updateAllocation(ctx, tx, &a); err != nil {
		return Allocation{}, err
	}
	return a, bumpScheduleRevision(ctx, tx)
}

const SourceManagedWorkStatus = "source_managed"
const SourceReleasedWorkStatus = "source_released"

func mayScheduleSource(ctx context.Context) bool {
	allowed, _ := ctx.Value(sourceIntentTransaction{}).(bool)
	return allowed
}
