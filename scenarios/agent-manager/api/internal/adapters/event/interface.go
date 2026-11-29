// Package event provides the event streaming and storage interface.
//
// This package defines the SEAM for event handling. Events are the
// append-only record of everything that happens during agent execution.
// The interface allows for different storage backends and streaming
// mechanisms without changing the orchestration code.
package event

import (
	"context"
	"database/sql"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/stepback"

	"github.com/google/uuid"
)

// -----------------------------------------------------------------------------
// Store Interface - The primary seam for event persistence
// -----------------------------------------------------------------------------

// Store provides persistence for run events.
type Store interface {
	// Append adds events to a run's event stream.
	// Events are assigned sequence numbers automatically.
	Append(ctx context.Context, runID uuid.UUID, events ...*domain.RunEvent) error

	// Get retrieves events for a run with optional filtering.
	Get(ctx context.Context, runID uuid.UUID, opts GetOptions) ([]*domain.RunEvent, error)

	// Summarize returns metadata-only statistics for the selected retained rows.
	// A positive limit summarizes the first limit rows and reports whether an
	// additional matching row exists; event payloads are never loaded.
	Summarize(ctx context.Context, runID uuid.UUID, opts GetOptions) (*Summary, error)

	// Stream returns a channel that receives events in real-time.
	// The channel is closed when the context is cancelled or the run ends.
	Stream(ctx context.Context, runID uuid.UUID, opts StreamOptions) (<-chan *domain.RunEvent, error)

	// Count returns the number of events for a run.
	Count(ctx context.Context, runID uuid.UUID) (int64, error)

	// Delete removes all events for a run (for cleanup).
	Delete(ctx context.Context, runID uuid.UUID) error
}

// BatchReader reads the same complete filtered event projection as Get for a
// bounded set of runs, grouped by run identity. Accounting uses it to preserve
// exact per-run semantics without serial event-store round trips.
type BatchReader interface {
	GetMany(context.Context, []uuid.UUID, GetOptions) (map[uuid.UUID][]*domain.RunEvent, map[uuid.UUID]error, error)
}

// MetadataReader returns an allowlisted projection of retained event metadata.
// Implementations must select scalar JSON paths directly and must never load
// the event payload column into application memory.
type MetadataReader interface {
	ListMetadata(context.Context, uuid.UUID, GetOptions) ([]Metadata, bool, error)
}

// CodeTaskSourceMetadataReader reads only the allowlisted scalar metadata for
// one exact message and its deletion state. Implementations must not load the
// message payload column into application memory.
type CodeTaskSourceMetadataReader interface {
	GetCodeTaskSourceMetadata(context.Context, uuid.UUID, uuid.UUID) (Metadata, bool, error)
}

// Metadata is the prompt-free identity and routing projection used for caller
// corpus discovery. Empty routing fields mean the source event did not record
// that fact; consumers must join authoritative route records by EventID.
type Metadata struct {
	EventID                    uuid.UUID `json:"event_id"`
	RunID                      uuid.UUID `json:"run_id"`
	Sequence                   int64     `json:"sequence"`
	EventType                  string    `json:"event_type"`
	Timestamp                  time.Time `json:"timestamp"`
	Role                       string    `json:"role,omitempty"`
	Source                     string    `json:"source,omitempty"`
	RequestID                  string    `json:"request_id,omitempty"`
	Consumer                   string    `json:"consumer,omitempty"`
	PolicyRole                 string    `json:"policy_role,omitempty"`
	Model                      string    `json:"model,omitempty"`
	CapacityEvidence           string    `json:"capacity_evidence,omitempty"`
	ConversationID             string    `json:"-"`
	Sender                     string    `json:"-"`
	EvidenceOnly               bool      `json:"-"`
	SenderSubjectSHA256        string    `json:"-"`
	SenderSubjectDigestVersion string    `json:"-"`
	MessageSHA256              string    `json:"-"`
}

// TranscriptFactsReader reads, for a bounded set of runs, the turn,
// compaction and spawn facts the transcript step-back triggers use.
type TranscriptFactsReader interface {
	TranscriptFacts(context.Context, []uuid.UUID) (map[uuid.UUID]stepback.Transcript, error)
}

// EmptyStreamAppender inserts a rebuilt stream only if the canonical stream
// is still empty when the owner transaction begins.
type EmptyStreamAppender interface {
	AppendIfEmpty(ctx context.Context, runID uuid.UUID, events ...*domain.RunEvent) error
}

// StreamReplacer coordinates an event-stream replacement with another owner
// transaction. The token detects changes between staging and promotion.
type StreamReplacer interface {
	StreamToken(context.Context, uuid.UUID) (string, error)
	LockReplacement() StreamReplacementGuard
}

type StreamReplacementGuard interface {
	ReplaceInTx(context.Context, *sql.Tx, uuid.UUID, string, []*domain.RunEvent) error
	AppendEmptyInTx(context.Context, *sql.Tx, uuid.UUID, string, []*domain.RunEvent) error
	FinishAppend(uuid.UUID, bool, []*domain.RunEvent)
	Finish(uuid.UUID, bool)
}

// Summary describes the currently retained rows selected by a run-event query.
// LatestSequence is nil when the selection is empty; Counts uses raw stored
// event type strings so newer event categories remain visible to older clients.
type Summary struct {
	Counts         map[string]int64
	LatestSequence *int64
	HasMore        bool
}

// RetentionStore removes historical events in bounded batches. It is kept
// separate from Store because normal execution only appends and reads events;
// destructive retention is a reconciler capability with its own cadence.
type RetentionStore interface {
	DeleteBefore(ctx context.Context, cutoff time.Time, limit int) (int, error)
}

// PayloadCompactor bounds bulky historical payloads in place without deleting
// events. Imported transcripts are the conversation-recall corpus and their
// source files may no longer exist, so they are compacted, never age-deleted.
type PayloadCompactor interface {
	CompactImportedToolPayloads(ctx context.Context, cutoff time.Time, minBytes, limit int) (int, error)
}

// GetOptions specifies criteria for retrieving events.
type GetOptions struct {
	// AfterSequence returns events with sequence > this value.
	AfterSequence int64

	// EventTypes filters to specific event types.
	EventTypes []domain.RunEventType

	// Limit caps the number of events returned.
	Limit int

	// Offset skips this many events.
	Offset int

	// Since returns events after this timestamp.
	Since *time.Time
}

// StreamOptions configures real-time event streaming.
type StreamOptions struct {
	// FromSequence starts streaming from this sequence number.
	// Use 0 to start from the beginning.
	FromSequence int64

	// EventTypes limits replayed and live events to these types. An empty filter
	// includes every event.
	EventTypes []domain.RunEventType

	// BufferSize is the channel buffer size.
	BufferSize int
}

// -----------------------------------------------------------------------------
// Publisher Interface - For broadcasting events
// -----------------------------------------------------------------------------

// Publisher broadcasts events to multiple subscribers.
type Publisher interface {
	// Publish sends an event to all subscribers for a run.
	Publish(ctx context.Context, runID uuid.UUID, event *domain.RunEvent) error

	// Subscribe creates a subscription for a run's events.
	Subscribe(ctx context.Context, runID uuid.UUID) (Subscription, error)

	// Unsubscribe removes a subscription.
	Unsubscribe(subID uuid.UUID) error
}

// Subscription represents an active event subscription.
type Subscription interface {
	// ID returns the subscription identifier.
	ID() uuid.UUID

	// Events returns the channel receiving events.
	Events() <-chan *domain.RunEvent

	// Close terminates the subscription.
	Close() error
}

// -----------------------------------------------------------------------------
// Collector Interface - For capturing events from runners
// -----------------------------------------------------------------------------

// Collector aggregates events from an agent execution.
// This is passed to runners to capture events during execution.
type Collector interface {
	// Log emits a log event.
	Log(level, message string)

	// Message emits a message event (agent conversation).
	Message(role, content string)

	// ToolCall emits a tool invocation event.
	ToolCall(toolName string, input map[string]interface{})

	// ToolResult emits a tool completion event.
	ToolResult(toolName string, output string, err error)

	// StatusChange emits a status transition event.
	StatusChange(oldStatus, newStatus string)

	// Metric emits a metric event.
	Metric(name string, value float64)

	// Artifact emits an artifact reference event.
	Artifact(artifactType, path string)

	// Error emits an error event.
	Error(code, message string)

	// Flush ensures all buffered events are persisted.
	Flush(ctx context.Context) error
}

// -----------------------------------------------------------------------------
// Factory Functions
// -----------------------------------------------------------------------------

// CollectorFactory creates event collectors for runs.
type CollectorFactory interface {
	// Create creates a new collector for a run.
	Create(runID uuid.UUID, store Store) Collector
}
