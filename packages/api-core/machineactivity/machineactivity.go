// Package machineactivity is the shared contract for "what this machine is
// doing": long-running jobs a scenario owns (agent batches, generation and
// training jobs, backups, cleanups, deploys) that a person may want to see
// beside their day but that never take their time.
//
// A publisher reports each job's current facts as a domain event on
// vrooli-events, typed "<source>.activity.v1". Consumers (Personal Planner's
// FYI lane) subscribe to "*.activity.v1" and keep the latest observation per
// job, ordered by Sequence. Publishing is best effort: a publisher never waits
// on, or fails because of, the bus or any consumer.
package machineactivity

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// SchemaVersion is the payload version this package writes and accepts.
const SchemaVersion = 1

// EventPattern matches every source's activity event type on vrooli-events.
const EventPattern = "*.activity.v1"

const eventSuffix = ".activity.v1"

// EventType is the event type source publishes activity under. Event type
// segments use underscores, so "image-tools" publishes "image_tools.activity.v1".
func EventType(source string) string {
	return strings.ReplaceAll(source, "-", "_") + eventSuffix
}

// State is a job's lifecycle as a person reads it.
type State string

const (
	StateQueued  State = "queued"
	StateRunning State = "running"
	StateDone     State = "done"
	StateFailed   State = "failed"
	StateCanceled State = "canceled"
)

// States lists every state in lifecycle order.
var States = []State{StateQueued, StateRunning, StateDone, StateFailed, StateCanceled}

// Finished reports whether s is terminal.
func (s State) Finished() bool { return s == StateDone || s == StateFailed || s == StateCanceled }

// Category groups jobs for display (lane colour, saved views). It describes
// what kind of machine work it is, not which scenario owns it.
type Category string

const (
	CategoryAgentBatch Category = "agent_batch"
	CategoryGeneration Category = "generation"
	CategoryTraining   Category = "training"
	CategoryBackup     Category = "backup"
	CategoryCleanup    Category = "cleanup"
	CategoryDeploy     Category = "deploy"
	CategoryOther      Category = "other"
)

// Categories lists every category.
var Categories = []Category{CategoryAgentBatch, CategoryGeneration, CategoryTraining, CategoryBackup, CategoryCleanup, CategoryDeploy, CategoryOther}

// Facts are the time and progress facts of one job observation. They are the
// part a consumer stores and renders; identity and ordering live in Activity.
type Facts struct {
	Category Category `json:"category"`
	State    State    `json:"state"`
	// Detail is a short owner-written status line ("6 topics", "1.4 GB").
	Detail string `json:"detail,omitempty"`
	// ProgressPercent is 0..100 while running, when the owner knows it.
	ProgressPercent *int       `json:"progressPercent,omitempty"`
	PlannedStart    *time.Time `json:"plannedStart,omitempty"`
	PlannedEnd      *time.Time `json:"plannedEnd,omitempty"`
	ActualStart     *time.Time `json:"actualStart,omitempty"`
	ActualEnd       *time.Time `json:"actualEnd,omitempty"`
}

// Activity is one observation of one job, the payload of an activity event.
type Activity struct {
	SchemaVersion int `json:"schemaVersion"`
	// JobID is the owner's stable job identity; ObjectType names the record kind
	// ("image_job", "agent_run"). Together with the source they identify a job.
	JobID      string `json:"jobId"`
	ObjectType string `json:"objectType"`
	Title      string `json:"title"`
	Facts
	// OwnerRoute is the owner UI path that opens this job ("/jobs/abc").
	OwnerRoute string `json:"ownerRoute,omitempty"`
	// Sequence orders observations of one job; a consumer keeps the highest.
	// Use SequenceAt with the owner's last-change time.
	Sequence   int64     `json:"sequence"`
	ObservedAt time.Time `json:"observedAt"`
}

// SequenceAt is the sequence for an observation of a record last changed at t:
// microseconds since the Unix epoch, exact in JSON numbers until year 2255.
func SequenceAt(t time.Time) int64 { return t.UnixMicro() }

const (
	maxTitle      = 140
	maxDetail     = 80
	maxOwnerRoute = 512
	maxSequence   = 1<<53 - 1
)

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

// ErrInvalid wraps every validation failure.
var ErrInvalid = errors.New("invalid machine activity")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Validate checks the facts a consumer relies on.
func (f Facts) Validate() error {
	if !slices.Contains(Categories, f.Category) {
		return invalid("category %q is not supported", f.Category)
	}
	if !slices.Contains(States, f.State) {
		return invalid("state %q is not supported", f.State)
	}
	if !printable(f.Detail, maxDetail) && f.Detail != "" {
		return invalid("detail must be up to %d printable characters", maxDetail)
	}
	if f.ProgressPercent != nil && (*f.ProgressPercent < 0 || *f.ProgressPercent > 100) {
		return invalid("progress must be between 0 and 100")
	}
	for _, at := range []*time.Time{f.PlannedStart, f.PlannedEnd, f.ActualStart, f.ActualEnd} {
		if at != nil && at.IsZero() {
			return invalid("times must be set when present")
		}
	}
	if f.PlannedStart == nil && f.ActualStart == nil {
		return invalid("a planned or actual start is required")
	}
	if f.PlannedEnd != nil && (f.PlannedStart == nil || !f.PlannedEnd.After(*f.PlannedStart)) {
		return invalid("a planned end needs an earlier planned start")
	}
	if f.ActualEnd != nil && f.ActualStart != nil && f.ActualEnd.Before(*f.ActualStart) {
		return invalid("an actual end cannot precede the actual start")
	}
	switch f.State {
	case StateQueued:
		if f.ActualStart != nil || f.ActualEnd != nil {
			return invalid("a queued job has not started")
		}
	case StateRunning:
		if f.ActualStart == nil || f.ActualEnd != nil {
			return invalid("a running job has an actual start and no end")
		}
	case StateDone, StateFailed, StateCanceled:
		if f.ActualEnd == nil {
			return invalid("a finished job needs its actual end")
		}
	}
	return nil
}

// Validate checks a complete observation.
func (a Activity) Validate() error {
	if a.SchemaVersion != SchemaVersion {
		return invalid("schema version %d is not supported", a.SchemaVersion)
	}
	if !identifier.MatchString(a.JobID) || !identifier.MatchString(a.ObjectType) {
		return invalid("job id and object type must be bounded identifiers")
	}
	if !printable(a.Title, maxTitle) {
		return invalid("title must contain 1 to %d printable characters", maxTitle)
	}
	if !ValidOwnerRoute(a.OwnerRoute) {
		return invalid("owner route must be an app-relative path")
	}
	if a.Sequence < 1 || a.Sequence > maxSequence {
		return invalid("sequence must be a positive JSON-safe integer")
	}
	if a.ObservedAt.IsZero() {
		return invalid("observation time is required")
	}
	return a.Facts.Validate()
}

// ValidOwnerRoute accepts "" or an app-relative path such as "/jobs/abc?tab=1".
func ValidOwnerRoute(route string) bool {
	if route == "" {
		return true
	}
	return len(route) <= maxOwnerRoute && strings.HasPrefix(route, "/") && !strings.HasPrefix(route, "//") &&
		!strings.ContainsAny(route, "\\\x00\r\n\t ")
}

func printable(value string, limit int) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) &&
		utf8.RuneCountInString(value) <= limit && !strings.ContainsAny(value, "\x00\r\n")
}

// Payload is the event payload for a.
func (a Activity) Payload() (map[string]any, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	return out, json.Unmarshal(raw, &out)
}

// Decode reads and validates an event payload.
func Decode(payload []byte) (Activity, error) {
	var out Activity
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&out); err != nil {
		return Activity{}, invalid("payload is not an activity observation")
	}
	return out, out.Validate()
}
