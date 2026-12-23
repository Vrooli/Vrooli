package control

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/components"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

var (
	ErrComponentUnknown       = errors.New("host component is not declared")
	ErrComponentActionInvalid = errors.New("action is not declared for this component")
)

// ComponentReadiness resolves every declared host component against this host
// and the adapters that require it. When verify is true each resolved
// component's declared health probe is run with a bounded timeout.
// ClosePrivateADBServer stops any app-owned ADB daemon when the application
// exits. Shared operator daemons and isolated guests are left untouched.
func (s *Service) ClosePrivateADBServer(ctx context.Context) error {
	if s == nil || s.registry == nil {
		return nil
	}
	var errs []error
	for _, adapter := range s.registry.Strategies() {
		closer, ok := adapter.(interface{ ShutdownADBServer(context.Context) error })
		if !ok {
			continue
		}
		if err := closer.ShutdownADBServer(ctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", adapter.ID(), err))
		}
	}
	return errors.Join(errs...)
}

func (s *Service) ComponentReadiness(ctx context.Context, verify bool) []components.Readiness {
	if verify {
		// An explicit verification must observe the tool currently on disk, not
		// a path cached before a repair or package-manager update.
		hosttools.Invalidate()
	}
	profiles := map[string]strategy.Profile{}
	if s != nil && s.registry != nil {
		for _, item := range s.registry.Profiles() {
			profiles[item.StrategyID] = item.Profile
		}
	}
	readiness := components.ReadinessFor(profiles, s.localHostOS(), runtime.GOARCH, nil)
	if !verify {
		return readiness
	}
	for i := range readiness {
		if !readiness[i].Available {
			continue
		}
		health, _ := components.Verify(ctx, readiness[i].Name)
		readiness[i].Health = &health
	}
	return readiness
}

// RunComponentAction executes one declared component lifecycle action. Verify
// runs the bounded health probe; install/update/repair deliver a pinned
// artifact into the app-managed root or return a guided outcome when no
// reviewed pin exists. A request never claims an action that is not declared
// on the component.
func (s *Service) RunComponentAction(ctx context.Context, name, actionID string) (components.ActionOutcome, error) {
	component, ok := strategy.ComponentByName(name)
	if !ok {
		return components.ActionOutcome{}, ErrComponentUnknown
	}
	actionID = strings.TrimSpace(actionID)
	if actionID == "" {
		return components.ActionOutcome{}, ErrComponentActionInvalid
	}
	spec, ok := strategy.Action(actionID)
	if !ok {
		return components.ActionOutcome{}, ErrComponentActionInvalid
	}
	allowed := actionID == component.Actions.Verify ||
		actionID == component.Actions.Install ||
		actionID == component.Actions.Update ||
		actionID == component.Actions.Repair
	if !allowed {
		return components.ActionOutcome{}, ErrComponentActionInvalid
	}
	if actionID == component.Actions.Verify {
		hosttools.Invalidate()
		health, _ := components.Verify(ctx, component.Name)
		readiness := readinessByName(s.ComponentReadiness(ctx, false), component.Name)
		status := health.Status
		if health.Status == components.HealthReady {
			status = "verified"
		}
		return components.ActionOutcome{
			Component: component.Name, ActionID: actionID, Status: status,
			Message: health.Detail, Health: &health, Readiness: readiness,
		}, nil
	}
	manager := components.NewManager(s.localHostOS(), runtime.GOARCH)
	result, err := manager.Install(ctx, component, actionID)
	if err != nil {
		return components.ActionOutcome{}, err
	}
	if result.Status == "guided" {
		return components.ActionOutcome{
			Component: component.Name, ActionID: actionID, Status: "guided",
			Message: result.Reason, NextAction: spec.Instructions,
			Readiness: readinessByName(s.ComponentReadiness(ctx, false), component.Name),
		}, nil
	}
	hosttools.Invalidate()
	health, _ := components.Verify(ctx, component.Name)
	readiness := readinessByName(s.ComponentReadiness(ctx, false), component.Name)
	return components.ActionOutcome{
		Component: component.Name, ActionID: actionID, Status: "installed",
		Message: result.Reason, Health: &health, Readiness: readiness,
	}, nil
}

func readinessByName(all []components.Readiness, name string) *components.Readiness {
	for i := range all {
		if all[i].Name == name {
			copyOf := all[i]
			return &copyOf
		}
	}
	return nil
}
