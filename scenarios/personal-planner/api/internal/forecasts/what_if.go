package forecasts

import (
	"context"
	"database/sql"
	"time"

	"personal-planner/internal/calendar"
)

func (s *service) Preview(ctx context.Context, localDate, timezone string, days int, change WhatIf) (Comparison, error) {
	start, length, err := horizon(localDate, timezone, days)
	if err != nil {
		return Comparison{}, err
	}
	if err := change.validate(); err != nil {
		return Comparison{}, err
	}
	tx, err := s.begin(ctx, true)
	if err != nil {
		return Comparison{}, err
	}
	defer tx.Rollback()
	baseline, err := s.readSnapshot(ctx, tx, start, length)
	if err != nil {
		return Comparison{}, err
	}
	scenario, err := s.withDraft(ctx, tx, baseline, change)
	if err != nil {
		return Comparison{}, err
	}
	now := s.clock.Now()
	before, err := Build(baseline, now)
	if err != nil {
		return Comparison{}, err
	}
	after, err := Build(scenario, now)
	if err != nil {
		return Comparison{}, err
	}
	return Comparison{Baseline: before, Scenario: after, WorkImpacts: compareWork(before.workOutlooks, after.workOutlooks)}, tx.Commit()
}

func (w WhatIf) validate() error {
	count := 0
	if w.AddWorkMinutes != nil {
		count++
		if *w.AddWorkMinutes <= 0 {
			return ErrInvalidInput{"hypothetical work requires a positive estimate"}
		}
	}
	if w.RemainingEffort != nil {
		count++
		if w.RemainingEffort.WorkItemID == "" || w.RemainingEffort.RemainingMinutes < 0 {
			return ErrInvalidInput{"remaining effort requires an open work item and nonnegative minutes"}
		}
	}
	if w.Target != nil {
		count++
		if _, err := time.Parse("2006-01-02", w.Target.Boundary); err != nil || w.Target.CommitmentID == "" {
			return ErrInvalidInput{"a scenario target requires a commitment and a YYYY-MM-DD date"}
		}
	}
	if a := w.Availability; a != nil {
		count++
		if _, err := time.Parse("2006-01-02", a.Date); err != nil {
			return ErrInvalidInput{"availability requires a YYYY-MM-DD date"}
		}
		if !a.Protected && (a.StartMinute < 0 || a.EndMinute > 1440 || a.StartMinute >= a.EndMinute) {
			return ErrInvalidInput{"provide an ordered availability window within the day"}
		}
	}
	if w.PrioritizeInitiative != nil {
		count++
		if *w.PrioritizeInitiative == "" {
			return ErrInvalidInput{"choose an initiative with linked work"}
		}
	}
	if count != 1 {
		return ErrInvalidInput{"choose one hypothetical change"}
	}
	return nil
}

func (s *service) withDraft(ctx context.Context, tx *sql.Tx, baseline Snapshot, w WhatIf) (Snapshot, error) {
	draft := baseline
	switch {
	case w.AddWorkMinutes != nil:
		draft.Work = append(append([]WorkDemand(nil), baseline.Work...), WorkDemand{Title: "Hypothetical work", Remaining: *w.AddWorkMinutes, Known: true})
		return draft, nil
	case w.RemainingEffort != nil:
		draft.Work = append([]WorkDemand(nil), baseline.Work...)
		for i := range draft.Work {
			item := &draft.Work[i]
			if item.ID == w.RemainingEffort.WorkItemID {
				if item.SourceManaged {
					return Snapshot{}, ErrInvalidInput{"remaining effort is controlled by the work's source"}
				}
				item.Remaining, item.Known = w.RemainingEffort.RemainingMinutes, true
				return draft, nil
			}
		}
		return Snapshot{}, ErrInvalidInput{"the selected work item is unavailable in this workspace"}
	case w.Target != nil:
		draft.Commitments = append([]CommitmentInput(nil), baseline.Commitments...)
		for i := range draft.Commitments {
			if draft.Commitments[i].ID == w.Target.CommitmentID {
				draft.Commitments[i].ScenarioBoundary = w.Target.Boundary
				return draft, nil
			}
		}
		return Snapshot{}, ErrInvalidInput{"the selected commitment is unavailable in this workspace"}
	case w.PrioritizeInitiative != nil:
		ordered, err := prioritizeInitiative(baseline.Work, baseline.InitiativeLinks, *w.PrioritizeInitiative)
		if err != nil {
			return Snapshot{}, err
		}
		draft.Work = ordered
		return draft, nil
	case w.Availability != nil:
		draft.Days = append([]calendar.ForecastDay(nil), baseline.Days...)
		for i, day := range draft.Days {
			if day.Date == w.Availability.Date {
				changed, err := calendar.ReadForecastDay(ctx, tx, s.clock, day.Date, &calendar.AvailabilityDraft{
					StartMinute: w.Availability.StartMinute,
					EndMinute:   w.Availability.EndMinute,
					Protected:   w.Availability.Protected,
				})
				if err != nil {
					return Snapshot{}, err
				}
				draft.Days[i] = changed
				return draft, nil
			}
		}
		return Snapshot{}, ErrInvalidInput{"the selected day is outside this forecast horizon"}
	}
	return Snapshot{}, ErrInvalidInput{"choose one hypothetical change"}
}

func compareWork(before, after []WorkOutlook) []WorkImpact {
	byID := make(map[string]WorkOutlook, len(before))
	for _, item := range before {
		byID[item.WorkItemID] = item
	}
	var changes []WorkImpact
	for _, item := range after {
		previous, existed := byID[item.WorkItemID]
		if !existed || previous != item {
			changes = append(changes, WorkImpact{Baseline: previous, Scenario: item})
		}
	}
	return changes
}
