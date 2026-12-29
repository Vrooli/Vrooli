package controlplane

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/operatorstate"
	resourcemanifest "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// house is one look at this computer: what there is, how a person wants it to
// run, and what the supervisor last recorded. Everything the door answers is
// worked out from it, so two answers cannot disagree.
type house struct {
	apps     map[string]scenario.Scenario
	engines  map[string]resourcemanifest.ResourceManifest
	settings operatorstate.Document
	// seen is the last known state of each engine.
	seen map[string]scenarioruntime.EngineState
	// The rest is by app: its live copy when it starts or runs, that copy's
	// health, the address of its screen, and its recorded days.
	instances map[string]scenarioruntime.Instance
	health    map[string]scenarioruntime.HealthSnapshot
	addresses map[string]string
	use       map[string][]scenarioruntime.AppUse
	// ran is what was started here at least once.
	ran map[string]bool
}

func (d *Door) settings() *operatorstate.Service {
	if d.state != nil {
		return d.state
	}
	return operatorstate.New(operatorstate.ConfigForOperator(d.root, d.home))
}

// look reads everything with a reader of its own.
func (d *Door) look(ctx context.Context) (*house, error) {
	store, err := d.reader(ctx)
	if err != nil {
		return nil, err
	}
	if store != nil {
		defer store.Close()
	}
	return d.lookWith(ctx, store)
}

// lookWith reads everything; a nil store means nothing was recorded yet.
func (d *Door) lookWith(ctx context.Context, store *scenarioruntime.SQLiteStore) (*house, error) {
	h := &house{}
	var err error
	if h.settings, err = d.settings().Effective(ctx); err != nil {
		return nil, fmt.Errorf("read the settings: %w", err)
	}
	// An app or an engine whose own file cannot be read costs that one, and
	// `vrooli scenario validate` says what is wrong with it.
	found, err := scenario.DiscoverReportFrom(d.root, d.home, scenario.SandboxEnv{})
	if err != nil {
		return nil, fmt.Errorf("list the apps: %w", err)
	}
	h.apps = make(map[string]scenario.Scenario, len(found.Items))
	for _, app := range found.Items {
		h.apps[app.Slug] = app
	}
	if h.engines, err = loadEngines(d.root); err != nil {
		return nil, err
	}
	if store == nil {
		return h, nil
	}
	return h, h.recall(ctx, store)
}

func loadEngines(root string) (map[string]resourcemanifest.ResourceManifest, error) {
	files, err := filepath.Glob(resourcemanifest.DefaultPath(root, "*"))
	if err != nil {
		return nil, fmt.Errorf("list the engines: %w", err)
	}
	engines := make(map[string]resourcemanifest.ResourceManifest, len(files))
	for _, file := range files {
		manifest, err := resourcemanifest.Load(file)
		if err == nil && manifest.Job != "" {
			engines[manifest.Name] = manifest
		}
	}
	return engines, nil
}

// recall reads what the supervisor recorded.
func (h *house) recall(ctx context.Context, store *scenarioruntime.SQLiteStore) error {
	states, err := store.ListEngineStates(ctx)
	if err != nil {
		return err
	}
	h.seen = make(map[string]scenarioruntime.EngineState, len(states))
	for _, state := range states {
		h.seen[state.Engine] = state
	}

	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{Variant: scenarioruntime.DefaultVariant, Statuses: scenarioruntime.ActiveInstanceStatuses()})
	if err != nil {
		return err
	}
	h.instances = make(map[string]scenarioruntime.Instance, len(instances))
	ids := make([]string, 0, len(instances))
	for _, instance := range instances { // the newest generation comes first
		if _, known := h.instances[instance.Scenario]; !known {
			h.instances[instance.Scenario] = instance
			ids = append(ids, instance.InstanceID)
		}
	}

	if h.ran, err = store.EverRan(ctx); err != nil {
		return err
	}
	health, err := store.GetHealthSnapshots(ctx, ids)
	if err != nil {
		return err
	}
	claims, err := store.ListPortClaims(ctx, scenarioruntime.PortClaimFilter{Statuses: []string{scenarioruntime.ClaimStatusBound}})
	if err != nil {
		return err
	}
	h.health = make(map[string]scenarioruntime.HealthSnapshot, len(health))
	h.addresses = make(map[string]string, len(instances))
	for app, instance := range h.instances {
		if snapshot, ok := health[instance.InstanceID]; ok {
			h.health[app] = snapshot
		}
	}
	for _, claim := range claims {
		if claim.EnvVar == screenPortVariable && h.instances[claim.Scenario].InstanceID == claim.InstanceID {
			h.addresses[claim.Scenario] = claimAddress(claim)
		}
	}

	days, err := store.ListAppUse(ctx)
	if err != nil {
		return err
	}
	h.use = map[string][]scenarioruntime.AppUse{}
	for _, day := range days {
		h.use[day.Scenario] = append(h.use[day.Scenario], day)
	}
	return nil
}

// screenPortVariable is the port of the part of an app a person looks at.
const screenPortVariable = "UI_PORT"

func claimAddress(claim scenarioruntime.PortClaim) string {
	if claim.URL != "" {
		return claim.URL
	}
	return (&url.URL{Scheme: "http", Host: "localhost:" + strconv.Itoa(claim.Port)}).String()
}

// reader opens the record for reading. Nil without an error means that there is
// none yet, so nothing ever ran here. The installed control plane brings an older
// record up to date first. To any other program that is an error: what runs is
// then unknown, and must not pass for nothing.
func (d *Door) reader(ctx context.Context) (*scenarioruntime.SQLiteStore, error) {
	store, err := d.openReader(ctx)
	if errors.Is(err, scenarioruntime.ErrRegistryOutdated) {
		upgraded, upgradeErr := d.writer(ctx)
		if upgradeErr != nil {
			return nil, upgradeErr
		}
		if err := upgraded.Close(); err != nil {
			return nil, fmt.Errorf("bring the record of what runs here up to date: %w", err)
		}
		store, err = d.openReader(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("read what runs here: %w", err)
	}
	return store, nil
}

// openReader never creates or upgrades the registry.
func (d *Door) openReader(ctx context.Context) (*scenarioruntime.SQLiteStore, error) {
	path := d.dbPath
	if path == "" {
		var err error
		if path, err = scenarioruntime.DefaultDBPath(d.home); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	read := scenarioruntime.Config{HomeDir: d.home, DBPath: path, ReadOnly: true}
	return scenarioruntime.NewSQLiteStore(ctx, read)
}

type clockFunc func() time.Time

func (now clockFunc) Now() time.Time { return now() }

// writer opens the record for a change.
func (d *Door) writer(ctx context.Context) (*scenarioruntime.SQLiteStore, error) {
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: d.home, DBPath: d.dbPath, Clock: clockFunc(d.now)})
	if err != nil {
		return nil, fmt.Errorf("open the record of what runs here: %w", err)
	}
	return store, nil
}

// app finds one app, or says that there is none.
func (h *house) app(id string) (scenario.Scenario, error) {
	app, ok := h.apps[id]
	if !ok {
		return scenario.Scenario{}, fmt.Errorf("%s: %w", id, ErrNotFound)
	}
	return app, nil
}

func (h *house) mode(app scenario.Scenario) Mode {
	return h.settings.EffectiveMode(app.Slug, app.Locked())
}

func (h *house) turnedOff(engine string) bool {
	enabled := h.settings.Resources[engine].Enabled
	return enabled != nil && !*enabled
}

// enginesOf lists the engines an app cannot or would rather not work without,
// and what those engines need in turn. The value says whether it must have it.
func (h *house) enginesOf(app scenario.Scenario) map[string]bool {
	out := map[string]bool{}
	var add func(engine string, required bool)
	add = func(engine string, required bool) {
		manifest, known := h.engines[engine]
		if had, seen := out[engine]; !known || (seen && (had || !required)) {
			return
		}
		out[engine] = required
		for _, needed := range manifest.Dependencies {
			add(needed, required)
		}
	}
	for engine, dependency := range app.Manifest.Dependencies.Resources {
		if policy := dependency.NormalizedStartupPolicy(); policy != scenario.DependencyStartupPolicyIgnore {
			add(engine, policy == scenario.DependencyStartupPolicyMustStart)
		}
	}
	return out
}

// needs turns enginesOf around: who needs each engine.
func (h *house) needs() map[string][]Need {
	out := map[string][]Need{}
	for _, app := range h.apps {
		for engine, required := range h.enginesOf(app) {
			out[engine] = append(out[engine], Need{App: app.Slug, Required: required})
		}
	}
	for _, needs := range out {
		slices.SortFunc(needs, func(a, b Need) int { return strings.Compare(a.App, b.App) })
	}
	return out
}
