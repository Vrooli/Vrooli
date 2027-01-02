package worker

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ErrNoWorkerCapacity means every matching worker has filled its declared
// slots. It is retryable: the caller should wait for a running job to release
// its assignment rather than dispatch to a worker with no capacity.
var ErrNoWorkerCapacity = errors.New("no matching worker has a free slot")

// Requirements selects a worker for one job. Every field is a hard filter; an
// empty field does not constrain. Capability matching is deliberately simple
// and inspectable rather than a scoring model.
type Requirements struct {
	WorkerID string   `json:"worker_id,omitempty"`
	Labels   []string `json:"labels,omitempty"`
	MinGPU   int      `json:"min_gpu,omitempty"`
	Platform string   `json:"platform,omitempty"`
	// Runtime requires the worker to have materialized this bundle digest (or
	// to advertise the equivalent runtime:<digest> label).
	Runtime string `json:"runtime,omitempty"`
}

// Matches reports whether a worker satisfies every requirement.
func (r Requirements) Matches(worker Worker, now time.Time) bool {
	if !worker.Active(now) {
		return false
	}
	if id := strings.TrimSpace(r.WorkerID); id != "" && worker.ID != id {
		return false
	}
	if worker.GPUCount < r.MinGPU {
		return false
	}
	if platform := strings.TrimSpace(r.Platform); platform != "" {
		if !strings.HasPrefix(worker.Platform, platform) {
			return false
		}
	}
	if !RuntimeBundleMatches(worker, r.Runtime) {
		return false
	}
	have := map[string]bool{}
	for _, label := range worker.Labels {
		have[label] = true
	}
	for _, label := range r.Labels {
		if trimmed := strings.TrimSpace(label); trimmed != "" && !have[trimmed] {
			return false
		}
	}
	return true
}

// Choose returns the best matching worker for one job. It prefers the least
// loaded worker, then the larger GPU, then the stable id order. Load counts
// assignments that are currently assigned or claimed.
func Choose(root string, requirements Requirements, now time.Time) (Worker, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	workers, err := List(root, now, false)
	if err != nil {
		return Worker{}, err
	}
	assignments, err := ListAssignments(root, now)
	if err != nil {
		return Worker{}, err
	}
	load := map[string]int{}
	for _, assignment := range assignments {
		if assignment.State == "assigned" || assignment.State == "claimed" {
			load[assignment.WorkerID]++
		}
	}
	candidates := make([]Worker, 0, len(workers))
	for _, candidate := range workers {
		if !requirements.Matches(candidate, now) {
			continue
		}
		if load[candidate.ID] >= candidate.SlotsOrDefault() {
			continue
		}
		candidates = append(candidates, candidate)
	}
	if len(candidates) == 0 {
		for _, candidate := range workers {
			if requirements.Matches(candidate, now) {
				return Worker{}, fmt.Errorf("%w: every matching worker is at capacity", ErrNoWorkerCapacity)
			}
		}
		return Worker{}, errors.New("no ready worker matches the requested capabilities")
	}
	sort.Slice(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if load[left.ID] != load[right.ID] {
			return load[left.ID] < load[right.ID]
		}
		if left.GPUCount != right.GPUCount {
			return left.GPUCount > right.GPUCount
		}
		return left.ID < right.ID
	})
	return candidates[0], nil
}

// Schedule chooses a worker and records the assignment in one step.
func Schedule(root string, assignment Assignment, requirements Requirements, ttl time.Duration, now time.Time) (Assignment, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	worker, err := Choose(root, requirements, now)
	if err != nil {
		return Assignment{}, err
	}
	assignment.WorkerID = worker.ID
	scheduled, err := Dispatch(root, assignment, ttl, false, now)
	if err != nil {
		return Assignment{}, fmt.Errorf("schedule %s on %s: %w", assignment.JobID, worker.ID, err)
	}
	return scheduled, nil
}
