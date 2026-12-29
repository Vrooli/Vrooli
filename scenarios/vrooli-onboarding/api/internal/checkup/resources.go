package checkup

import (
	"context"
	"time"

	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
)

const resourceKind = "resource"

// The supervisor probes each resource and records a new observation after
// changes. Read those results together. Asking every driver on each visit
// could take seconds and would include resources outside this selection.
func resourceChecks(ctx context.Context, root string, apps []installation.App, members []installation.Member, settings installation.Settings) []readiness.Host {
	if len(members) == 0 {
		return nil
	}
	seen, err := doors.ResourceHealth(ctx)
	if err != nil {
		seen = nil
	}
	var sleeping map[string]time.Time
	rows := make([]readiness.Host, 0, len(members))
	for _, member := range members {
		observation := seen[member.Name]
		if observation.State == controlplane.StateStopped && sleeping == nil {
			sleeping = sleepingEngines(ctx, root, apps)
		}
		enabled := settings.Resources[member.Name].Enabled
		asleep := !observation.ObservedAt.IsZero() && observation.ObservedAt.Equal(sleeping[member.Name])
		rows = append(rows, resourceCheck(member, observation, enabled != nil && !*enabled, asleep))
	}
	return rows
}

// A stopped engine can rest only when no running app needs it and nothing
// set to always run needs it, including through another app. Only the control
// plane can distinguish sleep from an outage. Match its exact observation.
func sleepingEngines(ctx context.Context, root string, apps []installation.App) map[string]time.Time {
	asleep := map[string]time.Time{}
	var always []installation.App
	for _, app := range apps {
		if app.Mode == operatorstate.ModeAlwaysOn {
			always = append(always, app)
		}
	}
	if len(always) == len(apps) {
		return asleep
	}
	awake, err := installation.ClosureOfChosen(root, always)
	if err != nil {
		return asleep
	}
	engines, err := doors.Engine().Engines(ctx)
	if err != nil {
		return asleep
	}
	for _, engine := range engines {
		if engine.State == controlplane.StateAsleep {
			asleep[engine.ID] = engine.ObservedAt
		}
	}
	for _, member := range awake.Resources {
		delete(asleep, member.Name)
	}
	return asleep
}

func resourceCheck(member installation.Member, seen controlplane.ResourceHealth, off, asleep bool) readiness.Host {
	// Driver messages and raw errors may include addresses, paths or keys.
	// Return only the selected name and the outcome needed to take action.
	row := readiness.Host{
		Kind: resourceKind, Required: member.Required,
		Item: readiness.Item{Name: member.Name, Category: resourceKind, Required: member.Required,
			Status: hostcheck.NotKnown, Detail: "No recent check confirms that this resource answers.",
			Remediation: "Check the runtime supervisor on this computer and retry after its next health check."},
	}
	switch {
	case member.MissingManifest:
		row.Detail = "The catalog has no file for this required resource."
		row.Remediation = "Repair the installation on this computer and check again."
	case off:
		row.Status, row.Detail = "missing", "This resource is turned off."
		row.Remediation = "Turn it on in Shared parts or put away the app that needs it."
	case seen.State == controlplane.StateTrouble:
		row.Status, row.Detail = "missing", "This resource failed its health check."
		row.Remediation = "Check its status on this computer, fix the reported problem and retry."
	case seen.State == controlplane.StateNotInstalled:
		row.Status, row.Detail = "missing", "This resource is not installed."
		row.Remediation = "Install it on this computer and retry."
	case seen.State == controlplane.StateStopped && asleep:
		row.Status, row.Detail = "deferred", "This part is asleep until an app needs it."
		row.Remediation = "Open the app and check again."
	case seen.State == controlplane.StateStopped:
		row.Status, row.Detail = "missing", "This resource is stopped."
		row.Remediation = "Start it on this computer and retry."
	case seen.State == controlplane.StateRunning && seen.Degraded:
		row.Status, row.Detail = "degraded", "This resource answers, but its health check reports a problem."
		row.Remediation = "Check its running mode and health on this computer."
	case seen.State == controlplane.StateRunning:
		row.Status, row.Detail, row.Remediation = "ready", "This resource answered its latest health check.", ""
	}
	return row
}
