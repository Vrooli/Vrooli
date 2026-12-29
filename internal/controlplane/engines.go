package controlplane

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/operatorstate"
	resourcemanifest "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
)

// Engines lists every engine in the catalog with its last known state.
func (d *Door) Engines(ctx context.Context) ([]Engine, error) {
	h, err := d.look(ctx)
	if err != nil {
		return nil, err
	}
	needs := h.needs()
	engines := make([]Engine, 0, len(h.engines))
	for id, manifest := range h.engines {
		engines = append(engines, h.engine(id, manifest, needs[id]))
	}
	slices.SortFunc(engines, func(a, b Engine) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return engines, nil
}

func (h *house) engine(id string, manifest resourcemanifest.ResourceManifest, needs []Need) Engine {
	out := Engine{
		ID: id, Name: manifest.PlainName, Product: cmp.Or(manifest.DisplayName, id), Job: string(manifest.Job),
		NeededBy: needs, HeldBy: []string{},
	}
	if out.NeededBy == nil {
		out.NeededBy = []Need{}
	}
	mustRun := false
	for _, need := range needs {
		if _, active := h.instances[need.App]; active {
			out.HeldBy = append(out.HeldBy, need.App)
			mustRun = mustRun || need.Required
		}
	}

	seen, looked := h.seen[id]
	out.ObservedAt = seen.ObservedAt
	switch {
	case !seen.Running && h.turnedOff(id):
		// A fresh observation of an absent engine must not undo an
		// explicit opt-out. A running process is still reported below.
		out.State = StateOff
	case !looked:
		out.State = StateUnknown
	case !seen.Installed:
		out.State = StateNotInstalled
	case seen.Running && seen.Healthy != nil && !*seen.Healthy:
		out.State, out.Trouble = StateTrouble, cmp.Or(seen.Message, "It runs, but it does not answer as it should.")
	case seen.Running:
		out.State = StateRunning
	case mustRun:
		out.State, out.Trouble = StateStopped, "It is off, and a running app needs it."
	default:
		out.State = StateAsleep
	}
	if seen.Running && seen.ModeDrift {
		out.Slow, out.SlowReason = true, seen.ModeReason
	}
	return out
}

// SetEngine turns an engine off for good, or on again. Off also stops it. On
// means it answers when this returns: it is installed when it is not, and
// started when it does not run. One that runs without answering is started again,
// also when apps hold it: it is no use to them as it is. An engine nothing holds falls asleep again after
// its quiet spell, and comes back by itself.
func (d *Door) SetEngine(ctx context.Context, engine string, on bool) error {
	h, err := d.look(ctx)
	if err != nil {
		return err
	}
	manifest, ok := h.engines[engine]
	if !ok {
		return fmt.Errorf("%s: %w", engine, ErrNotFound)
	}
	needs := h.needs()[engine]
	if !on {
		for _, need := range needs {
			if need.Required && h.apps[need.App].Locked() {
				return fmt.Errorf("%s needs %s: %w", need.App, manifest.PlainName, ErrLocked)
			}
		}
		_, err := d.vrooli(ctx, "resource", "disable", engine)
		return err
	}
	if _, err := d.vrooli(ctx, "resource", "enable", engine); err != nil {
		return err
	}
	seen := h.seen[engine]
	if seen.Running {
		answers, err := d.answers(ctx, engine)
		if err != nil || answers {
			return err
		}
		if _, err := d.vrooli(ctx, "resource", "restart", engine); err != nil {
			return fmt.Errorf("%s ran without answering, and starting it again failed: %w", manifest.PlainName, err)
		}
		return d.mustAnswer(ctx, engine, manifest.PlainName)
	}
	if !seen.Installed { // also when nobody has looked: installing twice changes nothing
		if _, err := d.vrooli(ctx, "resource", "install", engine); err != nil {
			return fmt.Errorf("%s could not be added: %w", manifest.PlainName, err)
		}
	}
	if _, err := d.vrooli(ctx, "resource", "start", engine); err != nil {
		return fmt.Errorf("%s did not start: %w", manifest.PlainName, err)
	}
	return d.mustAnswer(ctx, engine, manifest.PlainName)
}

func (d *Door) mustAnswer(ctx context.Context, engine, name string) error {
	answers, err := d.answers(ctx, engine)
	if err == nil && !answers {
		return fmt.Errorf("%s: %w", name, ErrSilent)
	}
	return err
}

// answers asks an engine now, not the record. One that serves more slowly than
// it could does answer, and so does one that has no way to be asked.
func (d *Door) answers(ctx context.Context, engine string) (bool, error) {
	var now struct {
		Running bool  `json:"running"`
		Healthy *bool `json:"healthy"`
		Serving *bool `json:"serving"`
	}
	if err := d.ask(ctx, &now, "resource", "status", engine); err != nil {
		return false, fmt.Errorf("ask %s how it is: %w", engine, err)
	}
	return now.Running && (now.Healthy == nil || *now.Healthy || (now.Serving != nil && *now.Serving)), nil
}

// RemoveEngine takes an engine off this computer. What it stored stays, so it
// is all there when the engine is added again. It is refused while an app that
// is set up here cannot work without it.
func (d *Door) RemoveEngine(ctx context.Context, engine string) error {
	h, err := d.look(ctx)
	if err != nil {
		return err
	}
	manifest, ok := h.engines[engine]
	if !ok {
		return fmt.Errorf("%s: %w", engine, ErrNotFound)
	}
	var users []string
	for _, need := range h.needs()[engine] {
		app := h.apps[need.App]
		if !need.Required || !h.uses(app) {
			continue
		}
		if app.Locked() {
			return fmt.Errorf("%s needs %s: %w", need.App, manifest.PlainName, ErrLocked)
		}
		users = append(users, need.App)
	}
	if len(users) > 0 {
		return fmt.Errorf("%s stays: %w: %s", manifest.PlainName, ErrInUse, strings.Join(users, ", "))
	}
	if _, err := d.vrooli(ctx, "resource", "uninstall", engine); err != nil {
		return fmt.Errorf("%s could not be removed: %w", manifest.PlainName, err)
	}
	return nil
}

// uses reports whether an app is in use here: it has a mode, it runs, or it ran
// before modes and nobody put it away.
func (h *house) uses(app scenario.Scenario) bool {
	if _, active := h.instances[app.Slug]; active {
		return true
	}
	mode := h.mode(app)
	return mode != operatorstate.ModePutAway && (mode != "" || h.ran[app.Slug])
}
