package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// SetMode stores how an app runs, then makes it so: always_on starts it,
// put_away stops it, when_needed lets it fall asleep. ErrLocked for an app
// Vrooli cannot run without. The mode stays stored when the second half fails:
// it is what the person wants, and the error says what did not happen.
func (d *Door) SetMode(ctx context.Context, id string, mode Mode) error {
	mode, err := operatorstate.ParseMode(string(mode))
	if err != nil {
		return err
	}
	h, err := d.look(ctx)
	if err != nil {
		return err
	}
	app, err := h.app(id)
	if err != nil {
		return err
	}
	if app.Locked() {
		if mode != operatorstate.ModeAlwaysOn {
			return fmt.Errorf("%s: %w", id, ErrLocked)
		}
	} else if h.settings.AppMode(id) != mode {
		patch, err := json.Marshal(map[string]any{"apps": map[string]any{id: map[string]any{"mode": mode}}})
		if err != nil {
			return err
		}
		if _, err := d.settings().Apply(ctx, patch); err != nil {
			return fmt.Errorf("save how %s runs: %w", id, err)
		}
	}

	instance, active := h.instances[id]
	switch mode {
	case operatorstate.ModeAlwaysOn:
		// Also for a running app: the start keeps it up from now on.
		if _, err := d.vrooli(ctx, "scenario", "start", id); err != nil {
			return fmt.Errorf("%s stays on from now, but it did not start: %w", id, err)
		}
	case operatorstate.ModePutAway:
		if !active {
			return nil
		}
		if _, err := d.vrooli(ctx, "scenario", "stop", id); err != nil {
			return fmt.Errorf("%s will not start again, but it did not stop: %w", id, err)
		}
	case operatorstate.ModeWhenNeeded:
		if !active {
			return nil
		}
		store, err := d.writer(ctx)
		if err != nil {
			return err
		}
		defer store.Close()
		return allowSleep(ctx, store, instance)
	}
	return nil
}

// ClearMode takes the mode of an app away and stops it, as if the app was never
// set up here. An app that somebody uses goes on for them and falls asleep when
// nobody does. It also works for an app whose files are gone.
func (d *Door) ClearMode(ctx context.Context, id string) error {
	h, err := d.look(ctx)
	if err != nil {
		return err
	}
	if app, known := h.apps[id]; known && app.Locked() {
		return fmt.Errorf("%s: %w", id, ErrLocked)
	}
	instance, active := h.instances[id]
	if h.settings.AppMode(id) == "" {
		if _, err := h.app(id); err != nil || !active {
			return err
		}
	} else {
		patch, err := json.Marshal(map[string]any{"apps": map[string]any{id: nil}})
		if err != nil {
			return err
		}
		if _, err := d.settings().Apply(ctx, patch); err != nil {
			return fmt.Errorf("forget how %s runs: %w", id, err)
		}
	}
	if !active {
		return nil
	}
	store, err := d.writer(ctx)
	if err != nil {
		return err
	}
	defer store.Close()
	held, err := store.HasActiveDemand(ctx, id, scenarioruntime.DefaultVariant)
	if err != nil {
		return fmt.Errorf("see who uses %s: %w", id, err)
	}
	if held {
		return allowSleep(ctx, store, instance)
	}
	if h.neededByRunning(id) {
		return nil // whoever needs it has no lease, so nothing would keep it awake
	}
	if _, err := d.vrooli(ctx, "scenario", "stop", id); err != nil {
		return fmt.Errorf("%s has no setting any more, but it did not stop: %w", id, err)
	}
	return nil
}

// neededByRunning reports whether a running app cannot work without this one.
func (h *house) neededByRunning(id string) bool {
	for other := range h.instances {
		if need := h.apps[other].Manifest.Dependencies.Scenarios[id]; need.Enabled && need.Required && other != id {
			return true
		}
	}
	return false
}

func allowSleep(ctx context.Context, store *scenarioruntime.SQLiteStore, instance scenarioruntime.Instance) error {
	_, err := store.AllowSleep(ctx, instance.InstanceID, instance.Generation)
	if errors.Is(err, scenarioruntime.ErrNotFound) || errors.Is(err, scenarioruntime.ErrStaleGeneration) {
		return nil // it stopped or restarted meanwhile, and the start obeys the mode
	}
	if err != nil {
		return fmt.Errorf("let %s sleep: %w", instance.Scenario, err)
	}
	return nil
}
