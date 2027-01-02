// DOC: docs/concepts/ARCHITECTURE.md#event-store-sqlite-wal
// DOC: docs/internal/INVARIANTS.md
package store

import (
	"context"
	"errors"
	"time"
)

// ErrDuplicateEvent is returned when an Insert is attempted with an event_id
// that already exists in the store.
var ErrDuplicateEvent = errors.New("duplicate event_id")

// ErrEventCursorNotFound indicates that a keyset query referenced an event
// that is no longer present (for example, because retention pruned it).
var ErrEventCursorNotFound = errors.New("event cursor not found")

// Event is the internal representation of an event in the store.
type Event struct {
	ID             int64
	EventID        string
	SourceScenario string
	TargetScenario string
	EventType      string
	CorrelationID  string
	Payload        []byte
	Metadata       map[string]string
	CreatedAt      time.Time
	// ExpiresAt is an optional receipt-specific retention deadline. Generic
	// events continue to use the service-wide MaxAge policy.
	ExpiresAt *time.Time
	// PublisherVerified is true when ingest proved SourceScenario with the
	// publisher's own "<source>-event-publisher" principal. It is not stored:
	// it travels into the webhook deliveries enqueued in the same admission
	// (WebhookPayload.PublisherVerified). An event read back from the store is
	// never verified.
	PublisherVerified bool
}

// QueryFilters defines filters for querying events.
type QueryFilters struct {
	EventID       string // exact event identity
	EventType     string // glob pattern
	Source        string // exact match
	Target        string // exact match
	CorrelationID string // exact match
	Since         int64  // return events with ID > Since
	BeforeEventID string // with NewestFirst, return events older than this event
	NewestFirst   bool   // order by durable store ID descending; default is ascending
	Limit         int    // max results (default 100)
	WorkKind      string // exact generic work-reference kind
	WorkID        string // exact generic work-reference ID
	Visibility    string // public or private; empty means any
}

// PruneResult reports what the pruning operation removed.
type PruneResult struct {
	TimeDeletedCount int64
	SizeDeletedCount int64
}

// Stats holds event store statistics.
type Stats struct {
	TotalEvents       int64
	TotalPayloadBytes int64
	OldestEvent       *time.Time
	NewestEvent       *time.Time
}

// Store defines the event storage interface.
type Store interface {
	Insert(ctx context.Context, e Event) (int64, error)
	Query(ctx context.Context, f QueryFilters) ([]Event, error)
	GetSince(ctx context.Context, lastID int64, limit int) ([]Event, error)
	Prune(ctx context.Context) (PruneResult, error)
	Stats(ctx context.Context) (Stats, error)
	Close() error
}
