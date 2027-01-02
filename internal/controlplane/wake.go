package controlplane

import (
	"context"
	"fmt"

	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// Wake opens an app: it starts it when it sleeps, waits until it answers and
// returns where it is. ErrPutAway when a person put it away.
//
// When ctx ends first the app goes on starting, and the answer is
// StateStarting without an error: ask again to go on waiting.
func (d *Door) Wake(ctx context.Context, id string) (Woken, error) {
	began := d.now()
	h, err := d.look(ctx)
	if err != nil {
		return Woken{}, err
	}
	app, err := h.app(id)
	if err != nil {
		return Woken{}, err
	}
	if h.mode(app) == operatorstate.ModePutAway {
		return Woken{}, operatorstate.RefusePutAway(id)
	}
	answer := func(state App, wasAsleep bool) Woken {
		return Woken{App: id, State: state.State, URL: state.URL, WasAsleep: wasAsleep, TookMS: d.now().Sub(began).Milliseconds()}
	}

	if now := h.describe(app, began); now.State == StateRunning || now.State == StateTrouble {
		d.keepAwake(ctx, h.instances[id])
		return answer(now, false), nil
	}

	started := make(chan error, 1)
	go func() {
		// A start that is under way is finished: half an app helps nobody.
		_, err := d.vrooli(context.WithoutCancel(ctx), "scenario", "start", id)
		started <- err
	}()
	select {
	case <-ctx.Done():
		return answer(App{State: StateStarting}, true), nil
	case err := <-started:
		if err != nil {
			return Woken{}, fmt.Errorf("%s did not start: %w", id, err)
		}
	}
	now, err := d.App(ctx, id)
	if err != nil {
		return Woken{}, err
	}
	if now.State != StateRunning && now.State != StateTrouble && now.State != StateStarting {
		return Woken{}, fmt.Errorf("%s started and stopped again; `vrooli scenario logs %s` shows what it said", id, id)
	}
	return answer(now, true), nil
}

// keepAwake gives a running app a new quiet spell, so that it cannot fall
// asleep between this answer and the moment somebody connects. It is only a
// margin: without it the last spell still counts, so a failure is not reported.
func (d *Door) keepAwake(ctx context.Context, instance scenarioruntime.Instance) {
	if instance.SupervisionPolicy != scenarioruntime.SupervisionPolicyDemand {
		return
	}
	store, err := d.writer(ctx)
	if err != nil {
		return
	}
	defer store.Close()
	_ = store.ExtendDemandIdle(ctx, []scenarioruntime.Instance{instance}, d.now().Add(scenarioruntime.DemandIdleGrace))
}
