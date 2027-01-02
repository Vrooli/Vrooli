package lifecycle

import (
	"context"
	"fmt"

	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// storedAppMode reads how a person wants this app to run.
func (r *Runner) storedAppMode(ctx context.Context, item scenario.Scenario) (operatorstate.Mode, error) {
	document, err := operatorstate.New(operatorstate.ConfigForOperator(r.Root, r.Home)).Effective(ctx)
	if err != nil {
		return "", err
	}
	return document.EffectiveMode(item.Slug, item.Locked()), nil
}

// admitMode makes a start obey the app's mode. A mode is about the app people
// use, so a shadow copy made for a test is not bound by it.
func (r *Runner) admitMode(ctx context.Context, item scenario.Scenario, opts *StartOptions) (operatorstate.Mode, error) {
	if (scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}).Normalize().Variant != scenarioruntime.DefaultVariant {
		return "", nil
	}
	mode, err := r.runtimeDeps().appMode(ctx, item)
	if err != nil {
		// A settings file that cannot be read must not keep every app off,
		// among them the ones needed to repair it.
		r.logWarn("Starting without knowing how this app should run", logx.AttrScenario, item.Slug, "reason", err.Error())
		return "", nil
	}
	switch mode {
	case operatorstate.ModePutAway:
		return mode, operatorstate.RefusePutAway(item.Slug)
	case operatorstate.ModeAlwaysOn:
		opts.DemandManaged = false
	case operatorstate.ModeWhenNeeded:
		opts.DemandManaged = true
	}
	return mode, nil
}

// keepAwake gives a when-needed app its first quiet spell, so whoever asked for
// it has time to connect.
func (r *Runner) keepAwake(ctx context.Context, item scenario.Scenario) error {
	deps := r.runtimeDeps()
	store, err := deps.runtimeRegistry(ctx, r.Home)
	if err != nil {
		return fmt.Errorf("keep %s awake: %w", item.Slug, err)
	}
	defer store.Close()
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	return store.ExtendDemandIdle(ctx, []scenarioruntime.Instance{{Scenario: key.Scenario, Variant: key.Variant}}, deps.now().Add(scenarioruntime.DemandIdleGrace))
}
