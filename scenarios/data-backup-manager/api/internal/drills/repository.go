package drills

import (
	"context"
	"time"

	"github.com/vrooli/api-core/eventbus"
)

type Repository interface {
	Create(ctx context.Context, d Drill) (Drill, error)
	Start(ctx context.Context, id string, startedAt time.Time) error
	AttachRestore(ctx context.Context, id, restoreID string) error
	// Finish records a result. A failure, and a restore that was cut off, wait
	// for their notification afterwards; a drill that was skipped does not.
	Finish(ctx context.Context, id string, event Event, errMsg, nextAction string, finishedAt time.Time) error
	Get(ctx context.Context, id string) (Drill, error)
	List(ctx context.Context, planID, targetID string, limit int) ([]Drill, error)
	ListPage(ctx context.Context, planID, targetID string, limit int, pageToken string) (DrillPage, error)
	FindByIdempotency(ctx context.Context, key string) (Drill, bool, error)
	LatestForUnit(ctx context.Context, planID, targetID, destinationID string) (Drill, bool, error)
	ListPendingNotifications(ctx context.Context, limit int) ([]Drill, error)
	MarkNotificationSent(ctx context.Context, id string, sentAt time.Time) error
	MarkNotificationsSent(ctx context.Context, ids []string, sentAt time.Time) error
	Retire(ctx context.Context, id, reason string, retiredAt time.Time) (Drill, error)
}

type NotificationPublisher interface {
	Enabled() bool
	PublishDomainEvent(context.Context, eventbus.DomainEvent) error
}

type PlanLookup interface {
	PlanForDrill(ctx context.Context, planID string) (Plan, error)
	SchedulableDrillPlans(ctx context.Context) ([]Plan, error)
}

type SnapshotLookup interface {
	LatestSuccessfulSnapshot(ctx context.Context, planID, targetID, destinationID string) (Snapshot, bool, error)
}

type RestoreRunner interface {
	// VerifyTarget returns ErrNotTestable for a copy it does not start on.
	VerifyTarget(ctx context.Context, targetID, destinationID, snapshotID string) (Restore, error)
	GetRestore(ctx context.Context, restoreID string) (Restore, error)
	// LongestVerify is the longest any verified restore may run once its turn
	// came. Restore.Limit is how long that one may.
	LongestVerify() time.Duration
	// CancelVerify ends a verified restore and returns it once its processes
	// and its scratch folder are gone.
	CancelVerify(ctx context.Context, restoreID, reason string) (Restore, error)
}

// DestinationTraffic knows what else uses a destination. A scheduled drill
// waits for all of it: proving a copy never delays making one.
type DestinationTraffic interface {
	// InUse names what uses the destination now or is due there. Empty means
	// a drill may read from it.
	InUse(ctx context.Context, destinationID string) (string, error)
}

type Clock = TimeSource

type TimeSource interface{ Now() time.Time }
