package mocks

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"data-backup-manager/internal/failures"
	"data-backup-manager/internal/runs"
)

// FakeRepository is an in-memory runs.Repository for handler tests and any
// service test that doesn't need real SQL. The catalog/last-success rollup
// (TargetStatuses) mirrors the sqlite logic so the fake stays behaviorally
// faithful.
type FakeRepository struct {
	mu     sync.Mutex
	runs   []runs.Run
	shrunk map[runs.Unit]runs.Shrunk
	seq    int

	CreateErr error
	SaveErr   error
	GetErr    error
	ListErr   error
}

func NewFakeRepository() *FakeRepository { return &FakeRepository{} }

func (f *FakeRepository) CreateRun(_ context.Context, r runs.Run) (runs.Run, error) {
	if f.CreateErr != nil {
		return runs.Run{}, f.CreateErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.ID == "" {
		f.seq++
		r.ID = "run-" + itoa(f.seq)
	}
	f.runs = append(f.runs, r)
	return r, nil
}

func (f *FakeRepository) UpdateRunStatus(_ context.Context, runID string, event runs.RunEvent) error {
	if f.SaveErr != nil {
		return f.SaveErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID == runID {
			return f.runs[i].TransitionStatus(event)
		}
	}
	return runs.ErrRunNotFound{ID: runID}
}

func (f *FakeRepository) SaveOutcome(_ context.Context, runID string, o runs.TargetOutcome) error {
	if f.SaveErr != nil {
		return f.SaveErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID != runID {
			continue
		}
		for j := range f.runs[i].Outcomes {
			ex := f.runs[i].Outcomes[j]
			if ex.TargetID == o.TargetID && ex.DestinationID == o.DestinationID {
				f.runs[i].Outcomes[j] = o
				return nil
			}
		}
		f.runs[i].Outcomes = append(f.runs[i].Outcomes, o)
		return nil
	}
	return runs.ErrRunNotFound{ID: runID}
}

func (f *FakeRepository) FinishRun(_ context.Context, runID string, event runs.RunEvent, errMsg string, finishedAt time.Time) error {
	if f.SaveErr != nil {
		return f.SaveErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID == runID {
			candidate := f.runs[i]
			if err := candidate.TransitionStatus(event); err != nil {
				return err
			}
			if !runs.IsTerminal(candidate.Status) {
				return fmt.Errorf("finish run requires a terminal state, got %q", candidate.Status)
			}
			candidate.Error = errMsg
			if err := runs.CheckInvariants(candidate); err != nil {
				return err
			}
			candidate.FinishedAt = finishedAt
			f.runs[i] = candidate
			return nil
		}
	}
	return runs.ErrRunNotFound{ID: runID}
}

func (f *FakeRepository) UpdateRunFailure(_ context.Context, runID string, code failures.Code, category failures.Category, nextAction string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID == runID {
			f.runs[i].FailureCode, f.runs[i].FailureCategory, f.runs[i].NextAction = code, category, nextAction
			return nil
		}
	}
	return runs.ErrRunNotFound{ID: runID}
}

func (f *FakeRepository) SaveNotes(_ context.Context, runID string, notes []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID == runID {
			f.runs[i].Notes = notes
			return nil
		}
	}
	return runs.ErrRunNotFound{ID: runID}
}

func (f *FakeRepository) SavePreflightIncidents(_ context.Context, runID string, incidents []failures.Cause) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID == runID {
			f.runs[i].Preflight = append([]failures.Cause(nil), incidents...)
			return nil
		}
	}
	return runs.ErrRunNotFound{ID: runID}
}

func (f *FakeRepository) IncidentsForRun(_ context.Context, runID string) ([]failures.Cause, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.runs {
		if r.ID == runID {
			return append([]failures.Cause(nil), r.Preflight...), nil
		}
	}
	return nil, runs.ErrRunNotFound{ID: runID}
}

func (f *FakeRepository) ListNonTerminalRuns(_ context.Context) ([]runs.Run, error) {
	if f.ListErr != nil {
		return nil, f.ListErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []runs.Run
	for _, r := range f.runs {
		switch r.Status {
		case runs.RunPending, runs.RunCapturing, runs.RunSnapshotting:
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *FakeRepository) GetRun(_ context.Context, id string) (runs.Run, error) {
	if f.GetErr != nil {
		return runs.Run{}, f.GetErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.runs {
		if r.ID == id {
			return r, nil
		}
	}
	return runs.Run{}, runs.ErrRunNotFound{ID: id}
}

func (f *FakeRepository) ListRuns(_ context.Context, planID string, limit int) ([]runs.Run, error) {
	if f.ListErr != nil {
		return nil, f.ListErr
	}
	if limit <= 0 {
		return nil, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]runs.Run, 0, len(f.runs))
	for _, r := range f.runs {
		if planID != "" && r.PlanID != planID {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *FakeRepository) TargetStatuses(_ context.Context, targetIDs []string) ([]runs.TargetStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	want := map[string]bool{}
	for _, id := range targetIDs {
		want[id] = true
	}
	// Latest run per target + last success.
	ordered := append([]runs.Run(nil), f.runs...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].StartedAt.After(ordered[j].StartedAt) })

	byTarget := map[string]*runs.TargetStatus{}
	order := []string{}
	for _, r := range ordered {
		for _, o := range r.Outcomes {
			if len(want) > 0 && !want[o.TargetID] {
				continue
			}
			ts, ok := byTarget[o.TargetID]
			if !ok {
				ts = &runs.TargetStatus{TargetID: o.TargetID, LastRunStatus: r.Status, LastRunAt: r.StartedAt}
				byTarget[o.TargetID] = ts
				order = append(order, o.TargetID)
			}
			if o.Status == runs.OutcomeSucceeded && o.FinishedAt.After(ts.LastSuccessAt) {
				ts.LastSuccessAt = o.FinishedAt
			}
		}
	}
	out := make([]runs.TargetStatus, 0, len(order))
	for _, id := range order {
		out = append(out, *byTarget[id])
	}
	return out, nil
}

func (f *FakeRepository) AttemptsSincePlanned(_ context.Context, planID, exceptRunID string) (runs.Attempts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := runs.Attempts{Done: map[runs.Unit]bool{}, Blocked: map[runs.Unit]int{}}
	for i := len(f.runs) - 1; i >= 0; i-- {
		run := f.runs[i]
		if run.PlanID != planID || run.ID == exceptRunID {
			continue
		}
		out.Runs++
		for _, o := range run.Outcomes {
			u := runs.Unit{TargetID: o.TargetID, DestinationID: o.DestinationID}
			out.Done[u] = out.Done[u] || o.Status == runs.OutcomeSucceeded
			if o.Status == runs.OutcomeBlocked {
				out.Blocked[u]++
			}
		}
		if run.Trigger != runs.TriggerRetry {
			break
		}
	}
	return out, nil
}

func (f *FakeRepository) TargetDestinationStatuses(_ context.Context, targetIDs []string) ([]runs.TargetDestinationStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	want := map[string]bool{}
	for _, id := range targetIDs {
		want[id] = true
	}
	latest := map[string]runs.TargetDestinationStatus{}
	for _, run := range f.runs {
		for _, outcome := range run.Outcomes {
			if outcome.Status != runs.OutcomeSucceeded || (len(want) > 0 && !want[outcome.TargetID]) {
				continue
			}
			key := outcome.TargetID + "\x00" + outcome.DestinationID
			status := latest[key]
			if outcome.FinishedAt.After(status.LastSuccessAt) {
				latest[key] = runs.TargetDestinationStatus{TargetID: outcome.TargetID, DestinationID: outcome.DestinationID, LastSuccessAt: outcome.FinishedAt}
			}
		}
	}
	out := make([]runs.TargetDestinationStatus, 0, len(latest))
	for _, status := range latest {
		out = append(out, status)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TargetID == out[j].TargetID {
			return out[i].DestinationID < out[j].DestinationID
		}
		return out[i].TargetID < out[j].TargetID
	})
	return out, nil
}

var _ runs.Repository = (*FakeRepository)(nil)

func (f *FakeRepository) LastSize(_ context.Context, unit runs.Unit) (runs.Size, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var last runs.Size
	for _, r := range f.runs {
		for _, o := range r.Outcomes {
			if o.TargetID == unit.TargetID && o.DestinationID == unit.DestinationID && o.Status == runs.OutcomeSucceeded && o.Bytes > 0 && !o.StartedAt.Before(last.At) {
				last.Bytes, last.At = o.Bytes, o.StartedAt
			}
			if o.TargetID == unit.TargetID && o.DestinationID == unit.DestinationID && o.Status == runs.OutcomeSucceeded && o.Bytes > 0 && (last.Least == 0 || o.Bytes < last.Least) {
				last.Least = o.Bytes
			}
		}
	}
	return last, nil
}

func (f *FakeRepository) ShrunkUnits(context.Context) ([]runs.Shrunk, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Collect(maps.Values(f.shrunk)), nil
}

func (f *FakeRepository) SaveShrunk(_ context.Context, unit runs.Shrunk) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shrunk == nil {
		f.shrunk = map[runs.Unit]runs.Shrunk{}
	}
	f.shrunk[unit.Unit] = unit
	return nil
}

func (f *FakeRepository) ForgetShrunk(_ context.Context, unit runs.Unit) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.shrunk, unit)
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
