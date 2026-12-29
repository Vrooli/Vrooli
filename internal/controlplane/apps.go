package controlplane

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// Apps lists every app in the catalog with its mode, state and use.
func (d *Door) Apps(ctx context.Context) ([]App, error) {
	h, err := d.look(ctx)
	if err != nil {
		return nil, err
	}
	apps := make([]App, 0, len(h.apps))
	for _, app := range h.apps {
		apps = append(apps, h.describe(app, d.now()))
	}
	slices.SortFunc(apps, func(a, b App) int { return strings.Compare(a.ID, b.ID) })
	return apps, nil
}

// App is one entry of Apps.
func (d *Door) App(ctx context.Context, id string) (App, error) {
	h, err := d.look(ctx)
	if err != nil {
		return App{}, err
	}
	app, err := h.app(id)
	if err != nil {
		return App{}, err
	}
	return h.describe(app, d.now()), nil
}

func (h *house) describe(app scenario.Scenario, now time.Time) App {
	out := App{ID: app.Slug, Mode: h.mode(app), Locked: app.Locked(), EverRan: h.ran[app.Slug]}
	instance, active := h.instances[app.Slug]
	switch {
	case active && instance.Status == scenarioruntime.StatusStarting:
		out.State = StateStarting
	case active && h.health[app.Slug].Status == scenarioruntime.HealthStatusUnhealthy:
		out.State, out.Trouble = StateTrouble, "It runs, but it does not answer as it should."
	case active:
		out.State = StateRunning
	case out.Mode == operatorstate.ModePutAway:
		out.State = StateOff
	case out.Mode == operatorstate.ModeWhenNeeded:
		out.State = StateAsleep
	case out.Mode == operatorstate.ModeAlwaysOn:
		out.State, out.Trouble = StateStopped, "It should be on, and it is not."
	default:
		out.State = StateNotInstalled
	}
	if active {
		out.URL = h.addresses[app.Slug]
	}
	out.Use = summariseUse(h.use[app.Slug], now)
	if out.Mode == operatorstate.ModeAlwaysOn && !out.Locked {
		out.Use.Suggested, out.Use.SuggestedReason = suggestMode(out.Use)
	}
	return out
}

const (
	useDays = 7
	// watchedEnough is how long an app must have been watched on a day for that
	// day to say something about it.
	watchedEnough = time.Hour
	useDayLayout  = "2006-01-02"
)

// summariseUse adds up the last seven local days, today included. LastOpenedAt
// looks back as far as days are kept.
func summariseUse(days []scenarioruntime.AppUse, now time.Time) Use {
	var use Use
	var open, held, alone int64
	first := now.AddDate(0, 0, 1-useDays).Format(useDayLayout)
	for _, day := range days {
		if day.LastOpenedAt != nil && day.LastOpenedAt.After(use.LastOpenedAt) {
			use.LastOpenedAt = *day.LastOpenedAt
		}
		if day.Day < first {
			continue
		}
		open, held, alone = open+day.Open, held+day.Held, alone+day.BusyAlone
		// Time in which nobody could tell what the app did is not evidence.
		if time.Duration(day.Watched-day.Unseen)*time.Second >= watchedEnough {
			use.DaysWatched++
		}
	}
	use.OpenMinutes, use.HeldMinutes, use.BusyAloneMinutes = minutes(open), minutes(held), minutes(alone)
	return use
}

// minutes rounds up, so that a little is never shown as nothing.
func minutes(seconds int64) int { return int((seconds + 59) / 60) }

func suggestMode(use Use) (Mode, string) {
	if use.DaysWatched < useDays || use.BusyAloneMinutes > 0 {
		return "", ""
	}
	if use.OpenMinutes == 0 {
		return operatorstate.ModeWhenNeeded, "Nobody opened it for a week, and it did nothing by itself."
	}
	return operatorstate.ModeWhenNeeded, "For a week it did nothing while nobody used it."
}
