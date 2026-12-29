package controlplane

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/api-core/coreset"
	"github.com/vrooli/api-core/storage"

	"github.com/vrooli/vrooli/internal/app/supervision"
	"github.com/vrooli/vrooli/internal/operatorstate"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// Move is the one step from the older settings to modes.
type Move struct {
	// MovedAt is empty until it was done.
	MovedAt string                     `json:"moved_at,omitempty"`
	Changes []operatorstate.ModeChange `json:"changes"`
	// Plan names exactly this list. MoveOver wants it back, so that it does
	// what somebody saw and nothing else.
	Plan string `json:"plan"`
	// Review lists the running apps for which no restart preference was saved.
	// KeepOn is an explicit selection from that list, never inferred from activity.
	Review   []string `json:"review,omitempty"`
	KeepOn   []string `json:"keep_on,omitempty"`
	Locked   []string `json:"required,omitempty"`
	Unset    []string `json:"unconfigured,omitempty"`
	Registry int      `json:"registry_version,omitempty"`
	Settings string   `json:"settings_version,omitempty"`
	Current  bool     `json:"already_current,omitempty"`
	source   operatorstate.ModeSource
}

// ErrOtherPlan: the list is not the one that was shown any more.
var ErrOtherPlan = errors.New("this is not the list you saw, so nothing was changed")

// PlanMove lists the mode each app would get, or got when the move was done.
// When what runs here cannot be read there is no plan.
func (d *Door) PlanMove(ctx context.Context) (Move, error) {
	before, err := d.settings().ReadBeforeModes(ctx)
	if err != nil {
		return Move{}, err
	}
	history, err := scenarioruntime.InspectModeHistory(ctx, d.home, d.dbPath)
	if err != nil {
		return Move{}, err
	}
	if done := before.Moved; done != nil {
		result := newMove(done.MovedAt, done.Changes)
		result.Settings, result.Registry = before.Version, history.Version
		return result, nil
	}
	if !before.Legacy {
		return Move{Current: true, Settings: before.Version, Registry: history.Version, Changes: []operatorstate.ModeChange{}}, nil
	}
	found, err := scenario.DiscoverReportFrom(d.root, d.home, scenario.SandboxEnv{})
	if err != nil {
		return Move{}, err
	}
	if len(found.Failures) > 0 {
		first := found.Failures[0]
		return Move{}, fmt.Errorf("cannot plan app settings with %d unreadable app definitions, including %s: %s", len(found.Failures), first.Name, first.Error)
	}
	h := house{apps: make(map[string]scenario.Scenario, len(found.Items))}
	for _, app := range found.Items {
		h.apps[app.Slug] = app
	}
	kept, err := h.keptUp(before.KeptUp)
	if err != nil {
		return Move{}, err
	}
	facts := make([]operatorstate.AppFacts, 0, len(h.apps))
	for id, app := range h.apps {
		running, ran := history.Apps[id]
		facts = append(facts, operatorstate.AppFacts{App: id, Locked: app.Locked(), KeptUp: kept[id], Running: running, EverRan: ran})
	}
	plan := newMove("", operatorstate.PlanModes(before.BeforeModes, facts))
	plan.Settings, plan.Registry, plan.source = before.Version, history.Version, before
	assigned := map[string]bool{}
	for _, c := range plan.Changes {
		assigned[c.App] = true
		if c.Mode == operatorstate.ModeWhenNeeded && history.Apps[c.App] {
			plan.Review = append(plan.Review, c.App)
		}
	}
	for _, app := range facts {
		switch {
		case app.Locked:
			plan.Locked = append(plan.Locked, app.App)
		case !assigned[app.App]:
			plan.Unset = append(plan.Unset, app.App)
		}
	}
	slices.Sort(plan.Locked)
	slices.Sort(plan.Unset)
	return plan, nil
}

func newMove(movedAt string, changes []operatorstate.ModeChange) Move {
	if changes == nil {
		changes = []operatorstate.ModeChange{}
	}
	digest := sha256.New()
	for _, change := range changes {
		_, _ = fmt.Fprintf(digest, "%s %s %s\n", change.App, change.Mode, change.Why)
	}
	return Move{MovedAt: movedAt, Changes: changes, Plan: hex.EncodeToString(digest.Sum(nil))[:12]}
}

// keptUp is the apps that stay up for the sake of the named ones.
func (h *house) keptUp(named []string) (map[string]bool, error) {
	kept := map[string]bool{}
	report := supervision.Compute(supervision.Input{Authority: coreset.Authority{Seed: named}, Load: h.load})
	if len(report.LoadErrors) > 0 {
		return nil, fmt.Errorf("cannot verify the apps to keep running: %s", strings.Join(slices.Sorted(maps.Keys(report.LoadErrors)), ", "))
	}
	for _, member := range report.Members {
		if member.Kind == coreset.MemberKindScenario {
			kept[member.Name] = true
		}
	}
	return kept, nil
}

func (h *house) load(id string) (scenario.ServiceManifest, error) {
	app, err := h.app(id)
	return app.Manifest, err
}

// shownPlan is where a list that was shown is remembered, only to say later
// what is different. Losing it costs that sentence and nothing else.
func (d *Door) shownPlan(plan string) (string, error) {
	cache, err := repocontract.RuntimeHomeEntryPath(d.home, repocontract.HomeKeyCache)
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "mode-plans", filepath.Base(plan)+".json"), nil
}

// RememberPlan notes that somebody saw this list.
func (d *Door) RememberPlan(move Move) error {
	path, err := d.shownPlan(move.Plan)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(move.Changes)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("remember the list: %w", err)
	}
	return storage.WriteFileAtomic(path, raw, storage.SecretFilePerm)
}

// otherPlan says what is different from the list somebody saw.
func (d *Door) otherPlan(shown string, now Move) error {
	path, err := d.shownPlan(shown)
	if err != nil {
		return err
	}
	var seen []operatorstate.ModeChange
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &seen) != nil {
		return fmt.Errorf("%w. Look at it again with --dry-run", ErrOtherPlan)
	}
	word := func(mode Mode) string {
		if mode == "" {
			return "no mode"
		}
		return string(mode)
	}
	was, is, apps := map[string]operatorstate.ModeChange{}, map[string]operatorstate.ModeChange{}, []string{}
	for _, change := range seen {
		was[change.App] = change
		apps = append(apps, change.App)
	}
	for _, change := range now.Changes {
		is[change.App] = change
		apps = append(apps, change.App)
	}
	slices.Sort(apps)
	var different []string
	for _, app := range slices.Compact(apps) {
		if was[app].Mode != is[app].Mode {
			different = append(different, fmt.Sprintf("%s was %s and is now %s", app, word(was[app].Mode), word(is[app].Mode)))
		} else if was[app].Why != is[app].Why {
			different = append(different, fmt.Sprintf("%s now needs a new review because %s", app, is[app].Why))
		}
	}
	return fmt.Errorf("%w. Different: %s. Look at it again with --dry-run", ErrOtherPlan, strings.Join(different, "; "))
}

// MoveOver does the move once, when the list is still the one named by plan.
// What runs keeps running, now for as long as its mode says.
func (d *Door) MoveOver(ctx context.Context, plan, keepOn string) (Move, error) {
	now, err := d.PlanMove(ctx)
	if err != nil {
		return Move{}, err
	}
	if now.Current {
		return Move{}, errors.New("these settings do not need to be moved")
	}
	if now.MovedAt != "" {
		return now, fmt.Errorf("%w on %s", operatorstate.ErrModesMoved, now.MovedAt)
	}
	now, err = now.Keeping(keepOn)
	if err != nil {
		return Move{}, err
	}
	if now.Plan != plan {
		return Move{}, d.otherPlan(plan, now)
	}
	// Opened first: a record that cannot be changed must stop the move early.
	store, err := d.writer(ctx)
	if err != nil {
		return Move{}, err
	}
	defer store.Close()
	// Resolve the running generations before committing preferences. Reading
	// their ports, health, jobs and engine state is unnecessary for this write.
	active, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{Variant: scenarioruntime.DefaultVariant, Statuses: []string{scenarioruntime.StatusRunning}})
	if err != nil {
		return Move{}, err
	}
	saved, err := d.settings().MoveToModes(ctx, now.source, now.Changes, func(next operatorstate.Document) error {
		var requests []scenarioruntime.ModeSupervision
		for _, instance := range active {
			id := instance.Scenario
			var policy string
			switch next.EffectiveMode(id, slices.Contains(now.Locked, id)) {
			case operatorstate.ModeAlwaysOn:
				policy = scenarioruntime.SupervisionPolicyManaged
			case operatorstate.ModeWhenNeeded:
				policy = scenarioruntime.SupervisionPolicyDemand
			default:
				continue
			}
			requests = append(requests, scenarioruntime.ModeSupervision{InstanceID: instance.InstanceID, Generation: instance.Generation, Policy: policy})
		}
		return store.ApplyModeSupervision(ctx, next.ModesMove.Identity(), requests)
	})
	if err != nil {
		return Move{}, err
	}
	return newMove(saved.ModesMove.MovedAt, saved.ModesMove.Changes), nil
}

// UndoMove restores the older preferences and the affected running generations.
// The full system rollback restores the old registry independently.
func (d *Door) UndoMove(ctx context.Context) (operatorstate.UndoneMove, error) {
	return d.settings().UndoModes(ctx, func(move operatorstate.ModesMove) error {
		store, err := d.writer(ctx)
		if err != nil {
			return err
		}
		defer store.Close()
		return store.RestoreModeSupervision(ctx, move.Identity())
	})
}
