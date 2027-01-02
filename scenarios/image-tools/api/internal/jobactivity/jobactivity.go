// Package jobactivity mirrors long-running image-tools jobs as machine
// activity (api-core machineactivity), so a person's planner can show what the
// machine is busy with. Short jobs are not reported: only work expected or
// observed to take at least MinDuration appears.
package jobactivity

import (
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/api-core/machineactivity"

	"image-tools/internal/access"
	"image-tools/internal/jobs"
)

// Source is the publishing scenario.
const Source = "image-tools"

// ObjectType names an image-tools job in the activity contract.
const ObjectType = "image_job"

// OwnerRoute opens the image-tools activity page.
const OwnerRoute = "/activity"

// DefaultMinDuration is the shortest job worth showing beside a person's day.
const DefaultMinDuration = 2 * time.Minute

// progressStep is the smallest progress change reported while running.
const progressStep = 10

// Publisher is the machineactivity publisher surface.
type Publisher interface {
	Publish(machineactivity.Activity)
}

// Reporter turns job snapshots into activity observations. Observe is safe for
// concurrent use and never blocks on the network.
type Reporter struct {
	Publisher   Publisher
	MinDuration time.Duration
	Now         func() time.Time

	mu      sync.Mutex
	tracked map[string]reported
}

type reported struct {
	state    machineactivity.State
	progress int
	sequence int64
}

// NewReporter reports through publisher with the default threshold.
func NewReporter(publisher Publisher) *Reporter {
	return &Reporter{Publisher: publisher, MinDuration: DefaultMinDuration, Now: time.Now}
}

// Observe is a jobs.Config.OnChange hook.
func (r *Reporter) Observe(job jobs.Job) {
	// The machine-wide planner has no shared-user partition.
	if r == nil || r.Publisher == nil || job.TestMode || (job.Owner != "" && job.Owner != access.LocalOwner) {
		return
	}
	now := r.now()
	state := stateOf(job.State)
	progress := -1
	if state == machineactivity.StateRunning && job.Progress > 0 {
		progress = job.Progress / progressStep * progressStep
	}
	r.mu.Lock()
	if r.tracked == nil {
		r.tracked = map[string]reported{}
	}
	last, known := r.tracked[job.ID]
	if !known && !r.worthShowing(job, now) {
		r.mu.Unlock()
		return
	}
	if known && last.state == state && last.progress == progress {
		r.mu.Unlock()
		return
	}
	sequence := max(machineactivity.SequenceAt(now), last.sequence+1)
	if state.Finished() {
		delete(r.tracked, job.ID)
	} else {
		r.tracked[job.ID] = reported{state: state, progress: progress, sequence: sequence}
	}
	r.mu.Unlock()
	r.Publisher.Publish(Activity(job, state, progress, sequence, now))
}

// worthShowing admits a job expected, or already observed, to run at least
// MinDuration.
func (r *Reporter) worthShowing(job jobs.Job, now time.Time) bool {
	minimum := r.MinDuration
	if minimum <= 0 {
		minimum = DefaultMinDuration
	}
	if time.Duration(job.EstimatedSeconds)*time.Second >= minimum {
		return true
	}
	return job.StartedAt != nil && now.Sub(*job.StartedAt) >= minimum && !stateOf(job.State).Finished()
}

func (r *Reporter) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// Activity maps one job snapshot. progress < 0 means unknown.
func Activity(job jobs.Job, state machineactivity.State, progress int, sequence int64, observed time.Time) machineactivity.Activity {
	created := job.CreatedAt.UTC()
	facts := machineactivity.Facts{Category: machineactivity.CategoryGeneration, State: state, Detail: detail(job.Message), PlannedStart: &created}
	if job.EstimatedSeconds > 0 {
		end := created.Add(time.Duration(job.EstimatedSeconds) * time.Second)
		facts.PlannedEnd = &end
	}
	if state != machineactivity.StateQueued && job.StartedAt != nil {
		started := job.StartedAt.UTC()
		facts.ActualStart = &started
	}
	if state.Finished() {
		ended := observed
		if job.FinishedAt != nil {
			ended = job.FinishedAt.UTC()
		}
		facts.ActualEnd = &ended
	}
	if state == machineactivity.StateRunning && facts.ActualStart == nil {
		started := observed
		facts.ActualStart = &started
	}
	if progress >= 0 {
		facts.ProgressPercent = &progress
	}
	return machineactivity.Activity{SchemaVersion: machineactivity.SchemaVersion, JobID: job.ID, ObjectType: ObjectType,
		Title: title(job.Operation), Facts: facts, OwnerRoute: OwnerRoute, Sequence: sequence, ObservedAt: observed}
}

func stateOf(state jobs.State) machineactivity.State {
	switch state {
	case jobs.StateRunning, jobs.StateCanceling:
		return machineactivity.StateRunning
	case jobs.StateSucceeded:
		return machineactivity.StateDone
	case jobs.StateFailed:
		return machineactivity.StateFailed
	case jobs.StateCanceled:
		return machineactivity.StateCanceled
	default:
		return machineactivity.StateQueued
	}
}

// title is the operation as words: "edit_instruct" -> "Image Tools: edit instruct".
func title(operation string) string {
	words := strings.Join(strings.FieldsFunc(operation, func(r rune) bool { return r == '_' || r == '-' || r == '.' }), " ")
	if words == "" {
		words = "job"
	}
	return truncate("Image Tools: "+words, 140)
}

// detail keeps the first line of the status message, bounded for display.
func detail(message string) string {
	line, _, _ := strings.Cut(message, "\n")
	line = strings.TrimFunc(strings.ReplaceAll(line, "\r", ""), unicode.IsSpace)
	return truncate(line, 80)
}

func truncate(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return strings.TrimRightFunc(string(runes[:limit-1]), unicode.IsSpace) + "…"
}
