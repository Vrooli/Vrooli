package review

import (
	"context"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/estimates"
	"personal-planner/internal/goals"
)

// Estimates serves "how long things really take" in the workspace calendar.
type Estimates struct {
	db       database.SQLTxExecutor
	clock    schedule.Clock
	calendar goals.Calendar
}

func NewEstimates(db database.SQLTxExecutor, clock schedule.Clock, calendar goals.Calendar) Estimates {
	return Estimates{db: db, clock: clock, calendar: calendar}
}

// Ratios returns finished tasks over whole weeks with the strongest padding
// offer history supports.
func (e Estimates) Ratios(ctx context.Context, weeks int) (estimates.Report, *estimates.PaddingKind, error) {
	zone, weekStart, err := e.calendar(ctx)
	if err != nil {
		return estimates.Report{}, nil, err
	}
	today := e.clock.Now().In(zone)
	from, until, err := estimates.Window(today, weekStart, weeks)
	if err != nil {
		return estimates.Report{}, nil, ErrLearningInput{err.Error()}
	}
	ratios, err := estimates.ReadRatios(ctx, e.db, zone, from, until)
	if err != nil {
		return estimates.Report{}, nil, err
	}
	padding, err := estimates.ReadPadding(ctx, e.db, e.clock, zone)
	if err != nil {
		return estimates.Report{}, nil, err
	}
	return estimates.Build(ratios, from, until, weekStart), padding.Offer(), nil
}

func (e Estimates) Padding(ctx context.Context) (estimates.Padding, error) {
	zone, _, err := e.calendar(ctx)
	if err != nil {
		return estimates.Padding{}, err
	}
	return estimates.ReadPadding(ctx, e.db, e.clock, zone)
}

func (e Estimates) SetPadding(ctx context.Context, choices []estimates.PaddingChoice, expectedRevision int64) (estimates.Padding, error) {
	zone, _, err := e.calendar(ctx)
	if err != nil {
		return estimates.Padding{}, err
	}
	if err := estimates.SavePadding(ctx, e.db, e.clock, zone, choices, expectedRevision); err != nil {
		return estimates.Padding{}, err
	}
	return e.Padding(ctx)
}
