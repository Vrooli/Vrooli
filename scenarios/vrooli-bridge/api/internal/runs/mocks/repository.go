// Package mocks holds the runs domain's co-located test fakes. Deleting
// internal/runs/ takes these with it.
package mocks

import (
	"context"
	"sort"
	"sync"
	"time"

	"vrooli-bridge/internal/runs"

	"github.com/google/uuid"
)

// FakeRepository is an in-memory runs.Repository with per-method error knobs.
// Used by service tests to drive the service against a controllable persistence
// layer without sqlite.
type FakeRepository struct {
	mu           sync.Mutex
	runs         map[string]runs.Run
	events       map[string][]runs.RunEvent
	deliveryAcks []runs.DeliveryAck

	CreateErr            error
	GetErr               error
	ListErr              error
	UpdateErr            error
	AppendEventErr       error
	ListEventsErr        error
	RecordDeliveryAckErr error

	// Now is the timestamp Create stamps; tests may set it for determinism.
	Now time.Time
}

// NewFakeRepository constructs an empty fake.
func NewFakeRepository() *FakeRepository {
	return &FakeRepository{
		runs:   make(map[string]runs.Run),
		events: make(map[string][]runs.RunEvent),
	}
}

var _ runs.Repository = (*FakeRepository)(nil)

func (f *FakeRepository) now() time.Time {
	if !f.Now.IsZero() {
		return f.Now
	}
	return time.Unix(0, 0).UTC()
}

func (f *FakeRepository) Create(_ context.Context, r runs.Run) (runs.Run, error) {
	if f.CreateErr != nil {
		return runs.Run{}, f.CreateErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = f.now()
	}
	if r.Status == runs.StatusUnspecified {
		r.Status = runs.StatusQueued
	}
	if r.Status != runs.StatusQueued {
		return runs.Run{}, runs.ErrInvalidRun{Field: "status", Reason: "new runs must start queued"}
	}
	f.runs[r.ID] = r
	return r, nil
}

func (f *FakeRepository) Get(_ context.Context, id string) (runs.Run, error) {
	if f.GetErr != nil {
		return runs.Run{}, f.GetErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.runs[id]
	if !ok {
		return runs.Run{}, runs.ErrRunNotFound{ID: id}
	}
	return r, nil
}

func (f *FakeRepository) RecordDeliveryAck(_ context.Context, ack runs.DeliveryAck) error {
	if f.RecordDeliveryAckErr != nil {
		return f.RecordDeliveryAckErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, prior := range f.deliveryAcks {
		if prior.FrameID == ack.FrameID {
			return nil
		}
	}
	f.deliveryAcks = append(f.deliveryAcks, ack)
	return nil
}

func (f *FakeRepository) List(_ context.Context, filter runs.ListFilter) ([]runs.Run, error) {
	if f.ListErr != nil {
		return nil, f.ListErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]runs.Run, 0, len(f.runs))
	for _, r := range f.runs {
		if filter.NodeID != "" && r.NodeID != filter.NodeID {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if filter.Limit > 0 && len(out) > filter.Limit {
		out = out[:filter.Limit]
	}
	return out, nil
}

func (f *FakeRepository) Update(_ context.Context, r runs.Run) (runs.Run, error) {
	if f.UpdateErr != nil {
		return runs.Run{}, f.UpdateErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	existing, ok := f.runs[r.ID]
	if !ok {
		return runs.Run{}, runs.ErrRunNotFound{ID: r.ID}
	}
	if err := runs.ValidateStatusTransition(existing.Status, r.Status); err != nil {
		return runs.Run{}, err
	}
	existing.Status = r.Status
	existing.ExitCode = r.ExitCode
	existing.StartedAt = r.StartedAt
	existing.FinishedAt = r.FinishedAt
	existing.ArtifactRefs = r.ArtifactRefs
	existing.QueuedSince = r.QueuedSince
	existing.PushedAt = r.PushedAt
	existing.AckedAt = r.AckedAt
	existing.DeliveryAttempts = r.DeliveryAttempts
	existing.LastDeliveryError = r.LastDeliveryError
	existing.DeliveryLeaseExpiresAt = r.DeliveryLeaseExpiresAt
	existing.CancelRequestedAt = r.CancelRequestedAt
	existing.CancellationConfirmed = r.CancellationConfirmed
	existing.StatusReason = r.StatusReason
	f.runs[r.ID] = existing
	return existing, nil
}

func (f *FakeRepository) AppendEvent(ctx context.Context, ev runs.RunEvent) error {
	_, err := f.ApplyEvent(ctx, ev, runs.StatusUnspecified, nil)
	return err
}

func (f *FakeRepository) Recorded(_ context.Context, ev runs.RunEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, old := range f.events[ev.RunID] {
		if old.Sequence == ev.Sequence {
			return old.EmittedAt.Equal(ev.EmittedAt) && ev.CheckDuplicate(old) == nil, nil
		}
	}
	return false, nil
}

func (f *FakeRepository) ApplyEvent(_ context.Context, ev runs.RunEvent, expected runs.RunStatus, next *runs.Run) (bool, error) {
	if f.AppendEventErr != nil {
		return false, f.AppendEventErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.events[ev.RunID] {
		if existing.Sequence == ev.Sequence {
			return false, ev.CheckDuplicate(existing)
		}
	}
	if expected != runs.StatusUnspecified && f.runs[ev.RunID].Status != expected {
		return false, runs.ErrEventStateChanged
	}
	if next != nil {
		if f.UpdateErr != nil {
			return false, f.UpdateErr
		}
		if err := runs.ValidateStatusTransition(expected, next.Status); err != nil {
			return false, err
		}
		f.runs[ev.RunID] = *next
	}
	f.events[ev.RunID] = append(f.events[ev.RunID], ev)
	return true, nil
}

func (f *FakeRepository) ListEvents(_ context.Context, runID string) ([]runs.RunEvent, error) {
	if f.ListEventsErr != nil {
		return nil, f.ListEventsErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	evs := append([]runs.RunEvent(nil), f.events[runID]...)
	sort.Slice(evs, func(i, j int) bool { return evs[i].Sequence < evs[j].Sequence })
	return evs, nil
}

// Seed inserts a run directly for test setup, bypassing Create's stamping.
func (f *FakeRepository) Seed(r runs.Run) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[r.ID] = r
}
