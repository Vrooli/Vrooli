package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
)

// world is a small computer: its files, what runs, and what the site offers.
type world struct {
	t       *testing.T
	root    string
	apps    []controlplane.App
	engines []controlplane.Engine
	offers  appinstall.Library
	broken  error
	woken   controlplane.Woken
	reading *Reading
	clock   time.Time
	rooms   *house.Store
	library *Library
}

func (w *world) Apps(context.Context) ([]controlplane.App, error)       { return w.apps, nil }
func (w *world) Engines(context.Context) ([]controlplane.Engine, error) { return w.engines, nil }
func (w *world) Wake(_ context.Context, id string) (controlplane.Woken, error) {
	if w.woken.App != id {
		return controlplane.Woken{}, controlplane.ErrPutAway
	}
	return w.woken, nil
}
func (w *world) Library(context.Context) (appinstall.Library, error) { return w.offers, w.broken }

func (w *world) Latest() (Reading, bool) {
	if w.reading == nil {
		return Reading{}, false
	}
	return *w.reading, true
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, root: t.TempDir(), clock: time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)}
	state := t.TempDir()
	now := func() time.Time { return w.clock }
	w.rooms = &house.Store{Dir: func(context.Context) (string, error) { return state, nil }, Now: now}
	w.library = New(Config{
		Files: &Files{Root: w.root, Home: t.TempDir()}, Control: w, House: w.rooms, Meter: w, Offers: w, Now: now,
		Installation: InstallationRoots{StateRoot: state, Source: "test"},
		Computer:     func() Computer { return Computer{Name: "desk", System: "linux"} },
	})
	if err := os.MkdirAll(filepath.Join(w.root, "scenarios"), 0o755); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) file(path, content string) {
	w.t.Helper()
	path = filepath.Join(w.root, path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

type asks struct {
	Required bool `json:"required"`
}

const (
	must  = true
	extra = false
)

// app puts an app on the disk. Its name is its id with a capital.
func (w *world) app(id string, locked bool, engines, apps map[string]bool) {
	w.t.Helper()
	convert := func(from map[string]bool) map[string]asks {
		to := map[string]asks{}
		for name, required := range from {
			to[name] = asks{required}
		}
		return to
	}
	data, err := json.Marshal(map[string]any{
		"service":      map[string]any{"name": id, "displayName": capital(id), "description": "Does " + id + " things. And more.", "version": "1.0.0", "system_required": locked},
		"components":   map[string]any{"ui": map[string]any{}},
		"dependencies": map[string]any{"resources": convert(engines), "scenarios": convert(apps)},
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.file("scenarios/"+id+"/.vrooli/service.json", string(data))
}

// added puts a release that was downloaded in front of whatever is there.
func (w *world) added(id, release string) {
	w.t.Helper()
	contract, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", ".vrooli", "repo-contract.json"))
	if err != nil {
		w.t.Fatal(err)
	}
	w.file(".vrooli/repo-contract.json", string(contract))
	known, err := repocontract.LoadDefault(w.root)
	if err != nil {
		w.t.Fatal(err)
	}
	apps, err := known.AppsRoot(w.library.Files.Home)
	if err != nil {
		w.t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join(w.root, "scenarios", id, ".vrooli", "service.json"))
	if err != nil {
		w.t.Fatal(err)
	}
	pointer, err := json.Marshal(repocontract.NewAppPointer(id, release, ""))
	if err != nil {
		w.t.Fatal(err)
	}
	folder := filepath.Join(apps, id)
	if err := os.MkdirAll(filepath.Join(folder, release, ".vrooli"), 0o755); err != nil {
		w.t.Fatal(err)
	}
	for path, content := range map[string][]byte{filepath.Join(release, ".vrooli", "service.json"): manifest, repocontract.AppPointerFile: pointer} {
		if err := os.WriteFile(filepath.Join(folder, path), content, 0o644); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) runs(id string, mode operatorstate.Mode, state controlplane.State) {
	w.apps = append(slices.DeleteFunc(w.apps, func(app controlplane.App) bool { return app.ID == id }), controlplane.App{ID: id, Mode: mode, State: state})
}

func (w *world) engine(id, name string, state controlplane.State) {
	w.file("resources/"+id+"/resource.json", `{"driver":"managed-service","display_name":"`+capital(id)+`","requirements":{"ram_mb":2048}}`)
	w.engines = append(slices.DeleteFunc(w.engines, func(engine controlplane.Engine) bool { return engine.ID == id }),
		controlplane.Engine{ID: id, Name: name, Job: "store", State: state, ObservedAt: w.clock})
}

func (w *world) look() *look {
	w.t.Helper()
	w.library.Forget()
	now, err := w.library.look(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return now
}

func (w *world) one(id string) *libraryv1.App {
	w.t.Helper()
	app := w.look().byID[id]
	if app == nil {
		w.t.Fatalf("%s is not in the library", id)
	}
	return app
}

func (w *world) offer(id, publisher string, origin repocontract.AppOrigin, update appinstall.UpdateState, bytes uint64) {
	app := appinstall.App{ID: id, Name: "Site " + id, Tagline: "The site says " + id, Publisher: publisher, Origin: origin, Update: update}
	if bytes > 0 {
		app.Offered = &appinstall.Release{ID: "2-abc", Version: "2.0.0", Publisher: publisher, DownloadBytes: bytes}
	}
	w.offers.Apps = append(w.offers.Apps, app)
}

func TestBundleKeepsSettingsAndOffersWithoutClaimingRunningProcesses(t *testing.T) {
	w := newWorld(t)
	w.library.Files.Bundled = true
	w.library.Control = nil
	w.library.Settings = func(context.Context) (operatorstate.Document, error) {
		return operatorstate.Document{Scenarios: map[string]operatorstate.ScenarioChoice{
			"writer": {Mode: operatorstate.ModeWhenNeeded},
		}}, nil
	}
	w.app("writer", false, map[string]bool{"records": true}, nil)
	w.app("base", true, nil, nil)
	w.engine("records", "Records", controlplane.StateRunning)
	w.offer("speller", "Vrooli", repocontract.AppBundled, appinstall.UpdateAvailable, 40)

	now := w.look()
	if app := now.byID["writer"]; app.GetMode() != libraryv1.Mode_MODE_WHEN_NEEDED || app.GetState() != libraryv1.AppState_APP_STATE_UNSPECIFIED {
		t.Errorf("saved app = %v", app)
	}
	if app := now.byID["base"]; app.GetShelf() != libraryv1.Shelf_SHELF_CORE || app.GetMode() != libraryv1.Mode_MODE_ALWAYS_ON {
		t.Errorf("required app = %v", app)
	}
	if app := now.byID["speller"]; app.GetShelf() != libraryv1.Shelf_SHELF_AVAILABLE {
		t.Errorf("kept offer = %v", app)
	}
	if part := now.part("records"); part == nil || part.GetState() != libraryv1.PartState_PART_STATE_UNSPECIFIED {
		t.Errorf("unobserved part = %v", part)
	}
	if _, err := w.library.Open(t.Context(), "writer"); !errors.Is(err, ErrNoControl) {
		t.Errorf("open without a supervisor = %v", err)
	}
}

// Every row of the merge table in HOW-IT-WORKS.md section 3.
func TestOneListFromTwoPlaces(t *testing.T) {
	const vrooli = "Vrooli"
	bundled := repocontract.AppBundled
	for name, tc := range map[string]struct {
		here   bool
		mode   operatorstate.Mode
		offer  func(*world)
		shelf  libraryv1.Shelf
		origin libraryv1.Origin
		update libraryv1.UpdateState
		line   string
		size   uint64
	}{
		"set up, on the site": {
			here: true, mode: operatorstate.ModeAlwaysOn, offer: func(w *world) { w.offer("demo", vrooli, bundled, appinstall.UpdateAvailable, 40) },
			shelf: libraryv1.Shelf_SHELF_YOURS, origin: libraryv1.Origin_ORIGIN_BUNDLED, update: libraryv1.UpdateState_UPDATE_STATE_AVAILABLE, line: "The site says demo", size: 40,
		},
		"files here, never set up, on the site": {
			here: true, offer: func(w *world) { w.offer("demo", vrooli, bundled, appinstall.UpdateCurrent, 40) },
			shelf: libraryv1.Shelf_SHELF_AVAILABLE, origin: libraryv1.Origin_ORIGIN_BUNDLED, update: libraryv1.UpdateState_UPDATE_STATE_CURRENT, line: "The site says demo", size: 40,
		},
		"only on the site": {
			offer: func(w *world) { w.offer("demo", vrooli, "", "", 40) },
			shelf: libraryv1.Shelf_SHELF_AVAILABLE, origin: libraryv1.Origin_ORIGIN_SITE, line: "The site says demo", size: 40,
		},
		"files here, came with Vrooli, not on the site": {
			here: true, offer: func(*world) {},
			shelf: libraryv1.Shelf_SHELF_UNFINISHED, origin: libraryv1.Origin_ORIGIN_BUNDLED, line: "Does demo things",
		},
		"set up, changed here, a newer one": {
			here: true, mode: operatorstate.ModeAlwaysOn, offer: func(w *world) { w.offer("demo", vrooli, bundled, appinstall.UpdateChangedHere, 40) },
			shelf: libraryv1.Shelf_SHELF_YOURS, origin: libraryv1.Origin_ORIGIN_BUNDLED, update: libraryv1.UpdateState_UPDATE_STATE_CHANGED_HERE, line: "The site says demo", size: 40,
		},
		"set up, withdrawn": {
			here: true, mode: operatorstate.ModeWhenNeeded, offer: func(w *world) {
				w.offers.Apps = []appinstall.App{{ID: "demo", Origin: bundled, Update: appinstall.UpdateWithdrawn, WithdrawnReason: "it moved"}}
			},
			shelf: libraryv1.Shelf_SHELF_YOURS, origin: libraryv1.Origin_ORIGIN_BUNDLED, update: libraryv1.UpdateState_UPDATE_STATE_WITHDRAWN, line: "Does demo things",
		},
		"same id, another publisher": {
			here: true, mode: operatorstate.ModeAlwaysOn, offer: func(w *world) { w.offer("demo", "Somebody", bundled, appinstall.UpdateOtherPublisher, 40) },
			shelf: libraryv1.Shelf_SHELF_YOURS, origin: libraryv1.Origin_ORIGIN_BUNDLED, update: libraryv1.UpdateState_UPDATE_STATE_OTHER_PUBLISHER, line: "Does demo things",
		},
		"put away": {
			here: true, mode: operatorstate.ModePutAway, offer: func(*world) {},
			shelf: libraryv1.Shelf_SHELF_PUT_AWAY, origin: libraryv1.Origin_ORIGIN_BUNDLED, line: "Does demo things",
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			if tc.here {
				w.app("demo", false, nil, nil)
				w.runs("demo", tc.mode, controlplane.StateNotInstalled)
			}
			tc.offer(w)
			app := w.one("demo")
			if app.Shelf != tc.shelf || app.Origin != tc.origin || app.Update != tc.update || app.Line != tc.line || app.GetDownloadBytes() != tc.size {
				t.Errorf("got %v", app)
			}
		})
	}
}

func TestBothPublishersAreNamed(t *testing.T) {
	w := newWorld(t)
	w.app("demo", false, nil, nil)
	w.runs("demo", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.offer("demo", "Somebody", repocontract.AppBundled, appinstall.UpdateOtherPublisher, 40)
	answer, err := w.library.App(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if said := strings.Join(answer.Detail.Warnings, " "); !strings.Contains(said, "Somebody") || !strings.Contains(said, "Vrooli") {
		t.Errorf("warnings = %q", said)
	}
}

func TestADamagedFileCostsOneRow(t *testing.T) {
	w := newWorld(t)
	w.app("good", false, nil, nil)
	w.runs("good", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.file("scenarios/bad/.vrooli/service.json", `{"service":`)
	answer, err := w.library.Apps(context.Background(), &libraryv1.ListAppsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.Apps) != 1 || len(answer.Unreadable) != 1 || answer.Unreadable[0].Id != "bad" || answer.Unreadable[0].Reason == "" {
		t.Errorf("apps = %v, unreadable = %v", answer.Apps, answer.Unreadable)
	}
}

func TestTheListWorksWithoutTheSite(t *testing.T) {
	w := newWorld(t)
	w.app("demo", false, nil, nil)
	w.runs("demo", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.broken = errors.New("disk")
	answer, err := w.library.Apps(context.Background(), &libraryv1.ListAppsRequest{})
	if err != nil || len(answer.Apps) != 1 || answer.Site.Reachable || answer.Site.RefusedReason == "" {
		t.Errorf("answer = %v, %v", answer, err)
	}
}

// A helper is only here for another app. Asking for it makes it yours.
func TestHelpersBecomeYoursWhenAskedFor(t *testing.T) {
	w := newWorld(t)
	w.app("writer", false, nil, map[string]bool{"speller": must})
	w.app("speller", false, nil, nil)
	w.runs("writer", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.runs("speller", operatorstate.ModeWhenNeeded, controlplane.StateAsleep)
	if shelf := w.one("speller").Shelf; shelf != libraryv1.Shelf_SHELF_HELPER {
		t.Fatalf("shelf = %v, want helper", shelf)
	}
	if err := w.rooms.Give(context.Background(), "speller"); err != nil {
		t.Fatal(err)
	}
	if shelf := w.one("speller").Shelf; shelf != libraryv1.Shelf_SHELF_YOURS {
		t.Errorf("shelf = %v, want yours", shelf)
	}
}

func TestLockedAppsAreCoreAndSayWhy(t *testing.T) {
	w := newWorld(t)
	w.app("base", true, nil, nil)
	w.runs("base", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	if app := w.one("base"); app.Shelf != libraryv1.Shelf_SHELF_CORE || app.Lock.GetReason() == "" || app.Room.Column != nil {
		t.Errorf("app = %v", app)
	}
}

// An engine that is down with 28 apps waiting is one thing to fix.
func TestOneCauseGivesOneMessage(t *testing.T) {
	w := newWorld(t)
	w.engine("postgres", "Records", controlplane.StateTrouble)
	for index := range 28 {
		id := fmt.Sprintf("app%02d", index)
		w.app(id, false, map[string]bool{"postgres": must}, nil)
		w.runs(id, operatorstate.ModeAlwaysOn, controlplane.StateTrouble)
	}
	// This one waits for an app that waits for the engine.
	w.app("follower", false, nil, map[string]bool{"app00": must})
	w.runs("follower", operatorstate.ModeAlwaysOn, controlplane.StateStopped)
	now := w.look()
	if len(now.attention) != 1 {
		t.Fatalf("messages = %v, want one", now.attention)
	}
	item := now.attention[0]
	if item.PartId != "postgres" || len(item.AppIds) != 29 || !strings.Contains(item.Title, "Records") {
		t.Errorf("message = %v", item)
	}
	if len(item.Actions) != 1 || !item.Actions[0].Recommended || !item.Actions[0].GetWish().GetSetPart().GetOn() {
		t.Errorf("actions = %v", item.Actions)
	}
	if now.byID["app07"].CausePart != "postgres" {
		t.Errorf("app07 does not say what it waits for: %v", now.byID["app07"])
	}
}

func TestPartAttentionDescribesTheCheckAndCountsDependencies(t *testing.T) {
	for _, tc := range []struct {
		state controlplane.State
		title string
	}{
		{controlplane.StateTrouble, "Search by meaning failed its health check"},
		{controlplane.StateStopped, "Search by meaning stopped"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			w := newWorld(t)
			w.engine("qdrant", "Search by meaning", tc.state)
			w.engines[len(w.engines)-1].Trouble = "http check failed for http://localhost:6333/collections"
			w.app("notes", false, map[string]bool{"qdrant": must}, nil)
			w.runs("notes", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
			now := w.look()
			if len(now.attention) != 1 {
				t.Fatalf("messages = %v, want one", now.attention)
			}
			item := now.attention[0]
			if item.Title != tc.title || item.Detail != "1 app depends on it." {
				t.Fatalf("alert = %q %q", item.Title, item.Detail)
			}
			if got := now.part("qdrant").Trouble; !strings.Contains(got, "/collections") {
				t.Fatalf("missing diagnostic on the part: %q", got)
			}
		})
	}
}

func TestAnAppThatIsNotSetUpNeedsNobody(t *testing.T) {
	w := newWorld(t)
	w.app("idle", false, nil, nil)
	w.runs("idle", "", controlplane.StateStopped)
	w.app("away", false, nil, nil)
	w.runs("away", operatorstate.ModePutAway, controlplane.StateOff)
	if now := w.look(); len(now.attention) != 0 {
		t.Errorf("messages = %v", now.attention)
	}
}

func TestTroubleSaysSinceWhenOnlyIfWeSawItBegin(t *testing.T) {
	w := newWorld(t)
	for _, id := range []string{"early", "late"} {
		w.app(id, false, nil, nil)
	}
	w.runs("early", operatorstate.ModeAlwaysOn, controlplane.StateStopped)
	w.runs("late", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.look()
	w.clock = w.clock.Add(time.Hour)
	w.runs("late", operatorstate.ModeAlwaysOn, controlplane.StateStopped)
	since := map[string]bool{}
	for _, item := range w.look().attention {
		since[item.Id] = item.Since != nil
	}
	if since["app:early"] || !since["app:late"] {
		t.Errorf("since = %v", since)
	}
}

// Memory is measured or absent. The file's own figure is only ever a limit.
func TestFirstPlanChecksHostMemoryWithoutProcessAccounting(t *testing.T) {
	w := office(t)
	meter := &SharedMeter{
		Now: w.library.Now,
		Measure: func(context.Context) (Reading, error) {
			return Reading{At: w.clock, TotalBytes: 1 << 30, FreeBytes: 1 << 29}, nil
		},
		Units: func(context.Context) ([]Unit, error) {
			return nil, errors.New("process accounting is unavailable")
		},
	}
	w.library.Meter = meter
	plan := w.plan(planner(w), addApp("writer"))
	if !strings.Contains(strings.Join(plan.Blockers, ""), "This computer has 1 GB.") {
		t.Fatalf("first plan missed the 2 GB engine on a 1 GB computer: %v", plan.Blockers)
	}
	now := w.look()
	if now.memory.GetTotalBytes() != 1<<30 || now.memory.GetFreeBytes() != 1<<29 || now.memory.GetYoursBytes() != 0 {
		t.Fatalf("only total and free memory were measured: %v", now.memory)
	}
	if now.byID["writer"].MemoryBytes != nil || now.part("postgres").MemoryBytes != nil {
		t.Fatal("memory was assigned to a process without measurements")
	}
}

func TestSharedMeterKeepsHostCountersWhenProcessAccountingFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		free := uint64(100)
		meter := &SharedMeter{
			Now: time.Now,
			Measure: func(context.Context) (Reading, error) {
				return Reading{At: time.Now(), TotalBytes: 500, FreeBytes: free}, nil
			},
			Units: func(ctx context.Context) ([]Unit, error) {
				if free == 100 {
					return []Unit{{Name: "demo", Bytes: 20}}, nil
				}
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}
		if first, ok := meter.Latest(); !ok || first.FreeBytes != 100 || first.Units != nil {
			t.Fatalf("cold sample = %+v, ok = %v", first, ok)
		}
		synctest.Wait()
		if full, ok := meter.Latest(); !ok || len(full.Units) != 1 {
			t.Fatalf("complete sample = %+v, ok = %v", full, ok)
		}
		free = 150
		time.Sleep(measureEvery + time.Second)
		meter.Latest()
		synctest.Wait()
		time.Sleep(measureTimeout)
		synctest.Wait()
		if partial, ok := meter.Latest(); !ok || partial.FreeBytes != free || partial.Units != nil {
			t.Fatalf("sample after process timeout = %+v, ok = %v", partial, ok)
		}
	})
}

func TestMemoryIsMeasuredOrAbsent(t *testing.T) {
	w := newWorld(t)
	w.engine("postgres", "Records", controlplane.StateRunning)
	for _, id := range []string{"demo", "demo-two", "quiet"} {
		w.app(id, false, map[string]bool{"postgres": must}, nil)
		w.runs(id, operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	}
	if now := w.look(); now.memory != nil || now.byID["demo"].MemoryBytes != nil || now.part("postgres").MemoryBytes != nil {
		t.Fatal("something was said about memory before it was measured")
	}
	w.reading = &Reading{At: w.clock, TotalBytes: 1000, FreeBytes: 400, Units: []Unit{
		{Name: "demo-start-api", Bytes: 10}, {Name: "demo-start-ui", Bytes: 5}, {Name: "demo-two-start-api", Bytes: 7},
		{Name: "demo-test-copy-start-api", Bytes: 100}, {Engine: true, Name: "postgres-service", Bytes: 50},
	}}
	now := w.look()
	if now.byID["demo"].GetMemoryBytes() != 15 || now.byID["demo-two"].GetMemoryBytes() != 7 || now.byID["quiet"].MemoryBytes != nil {
		t.Errorf("demo = %v, demo-two = %v, quiet = %v", now.byID["demo"], now.byID["demo-two"], now.byID["quiet"])
	}
	if part := now.part("postgres"); part.GetMemoryBytes() != 50 || part.GetMemoryLimitBytes() != 2048<<20 {
		t.Errorf("part = %v", part)
	}
	if now.memory.AppsBytes != 122 || now.memory.PartsBytes != 50 || now.memory.YoursBytes != 1000-400-172 {
		t.Errorf("memory = %v", now.memory)
	}
}

func TestPagesNeitherRepeatNorSkip(t *testing.T) {
	w := newWorld(t)
	for index := range 25 {
		id := fmt.Sprintf("app%02d", index)
		w.app(id, false, nil, nil)
		w.runs(id, operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	}
	var seen []string
	request := &libraryv1.ListAppsRequest{PageSize: 10}
	for page := range 3 {
		answer, err := w.library.Apps(context.Background(), request)
		if err != nil {
			t.Fatal(err)
		}
		if answer.Total != 25 {
			t.Errorf("page %d says %d in all", page, answer.Total)
		}
		for _, app := range answer.Apps {
			seen = append(seen, app.Id)
		}
		request.PageToken = answer.NextPageToken
		// Somebody adds one at the front between two pages.
		if page == 0 {
			w.app("aaa", false, nil, nil)
		}
	}
	if request.PageToken != "" || len(seen) != 25 || len(slices.Compact(slices.Clone(seen))) != 25 {
		t.Errorf("saw %d: %v", len(seen), seen)
	}
	if _, err := w.library.Apps(context.Background(), &libraryv1.ListAppsRequest{PageToken: "nonsense"}); !errors.Is(err, ErrPage) {
		t.Errorf("a made-up page token gave %v", err)
	}
}

func TestTheRevisionChangesWithTheNewsAndNotWithTheNoise(t *testing.T) {
	w := newWorld(t)
	w.app("demo", false, nil, nil)
	w.runs("demo", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	first := w.look().revision
	w.reading = &Reading{At: w.clock, TotalBytes: 10, FreeBytes: 1}
	if again := w.look().revision; again != first {
		t.Error("a new memory figure is not news")
	}
	w.runs("demo", operatorstate.ModeAlwaysOn, controlplane.StateStopped)
	if again := w.look().revision; again == first {
		t.Error("an app that stopped is news")
	}
}

func TestAwaitReturnsWhenSomethingChangesOrTheWaitEnds(t *testing.T) {
	w := newWorld(t)
	w.library.Now = time.Now
	w.app("demo", false, nil, nil)
	w.runs("demo", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	revision := w.look().revision
	quiet, err := w.library.Await(context.Background(), revision, 50*time.Millisecond)
	if err != nil || quiet.Changed || quiet.Revision != revision {
		t.Fatalf("nothing changed, and Await said %v, %v", quiet, err)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		w.app("second", false, nil, nil)
		w.library.Forget()
	}()
	started := time.Now()
	news, err := w.library.Await(context.Background(), revision, 20*time.Second)
	if err != nil || !news.Changed || time.Since(started) > 10*time.Second {
		t.Errorf("Await = %v, %v after %s", news, err, time.Since(started))
	}
}

func TestOpenAnswersWithTheAddressOrTheReason(t *testing.T) {
	w := newWorld(t)
	w.app("demo", false, nil, nil)
	w.woken = controlplane.Woken{App: "demo", State: controlplane.StateRunning, URL: "http://127.0.0.1:1"}
	if answer, err := w.library.Open(context.Background(), "demo"); err != nil || answer.Url == "" || answer.State != libraryv1.AppState_APP_STATE_ON {
		t.Errorf("Open = %v, %v", answer, err)
	}
	if _, err := w.library.Open(context.Background(), "other"); !errors.Is(err, controlplane.ErrPutAway) {
		t.Errorf("Open of an app that is put away gave %v", err)
	}
}

// Many screens and agents ask at once. They share one look.
func TestCallersShareOneLook(t *testing.T) {
	w := newWorld(t)
	w.app("demo", false, nil, nil)
	first, err := w.library.look(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := w.library.look(context.Background()); again != first {
		t.Error("a fresh look was thrown away")
	}
	w.library.Forget()
	if again, _ := w.library.look(context.Background()); again == first {
		t.Error("an old look was used after a change")
	}
}

// The site is asked only while somebody looks at what it offers, and not often.
func TestTheSiteIsAskedWhenSomebodyLooks(t *testing.T) {
	w := newWorld(t)
	asked := make(chan struct{}, 10)
	w.library.AskSite = func(context.Context) error { asked <- struct{}{}; return nil }
	list := func(shelves ...libraryv1.Shelf) {
		if _, err := w.library.Apps(context.Background(), &libraryv1.ListAppsRequest{Shelves: shelves}); err != nil {
			t.Fatal(err)
		}
	}
	list(libraryv1.Shelf_SHELF_YOURS)
	list(libraryv1.Shelf_SHELF_AVAILABLE)
	list(libraryv1.Shelf_SHELF_AVAILABLE)
	<-asked
	w.clock = w.clock.Add(askEvery)
	list()
	<-asked
	select {
	case <-asked:
		t.Error("the site was asked too often")
	case <-time.After(20 * time.Millisecond):
	}
}

// The rule reads an app's own words. A name counts most, then tags, then text.
func TestTheKindComesFromTheAppsOwnWords(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		tags       []string
		want       string
	}{
		{name: "Mail Room", text: "Something for later", want: "post"},
		{name: "Thing", tags: []string{"photos"}, text: "Keeps them safe", want: "paint"},
		{name: "Thing", text: "Monitor the uptime of a website and get an alert", want: "watch"},
		{name: "Thing", text: "It is what it is", want: plainKind},
	} {
		found := kinds.classify(tc.name, tc.tags, tc.text)
		if found[0] != tc.want {
			t.Errorf("%q, %v, %q is %v, want %s", tc.name, tc.tags, tc.text, found, tc.want)
		}
	}
}

// 500 apps and every engine, from nothing, within a second.
func TestFiveHundredAppsWithinASecond(t *testing.T) {
	w := newWorld(t)
	w.engine("postgres", "Records", controlplane.StateRunning)
	for index := range 500 {
		id := fmt.Sprintf("app%03d", index)
		w.app(id, false, map[string]bool{"postgres": must}, map[string]bool{fmt.Sprintf("app%03d", (index+1)%500): extra})
		w.runs(id, operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	}
	started := time.Now()
	answer, err := w.library.Apps(context.Background(), &libraryv1.ListAppsRequest{PageSize: 500})
	first := time.Since(started)
	if err != nil || len(answer.Apps) != 500 {
		t.Fatalf("%d apps, %v", len(answer.GetApps()), err)
	}
	started = time.Now()
	if _, err := w.library.Overview(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Logf("first look %s, next answer %s", first, time.Since(started))
	if first > time.Second {
		t.Errorf("the first look took %s", first)
	}
}

func TestTheToolboxSaysWhatIsHereAndWhoAsksForIt(t *testing.T) {
	w := newWorld(t)
	w.library.Here = func(command string) bool { return command == "chromium" || command == "k6" }
	w.file("internal/tools/browser/tool.json", `{"name":"browser","description":"Draws pages. And more.","commands":["chrome","chromium"]}`)
	w.file("internal/tools/k6/tool.json", `{"name":"k6","description":"Load tests","commands":["k6"]}`)
	w.file("internal/tools/elsewhere/tool.json", `{"name":"elsewhere","commands":["x"],"platforms":["plan9"]}`)
	w.file("internal/tools/library/tool.json", `{"name":"library","commands":[]}`)
	w.file("internal/tools/broken/tool.json", `{`)
	w.file("resources/k6/resource.json", `{"driver":"external-cli","display_name":"Grafana k6","binary":"k6"}`)
	w.file("resources/account/resource.json", `{"driver":"cloud-api","display_name":"Account"}`)
	w.engine("speech", "Speech", controlplane.StateRunning)
	w.file("resources/speech/resource.json", `{"driver":"managed-service","hostTools":[{"name":"browser","required":true}]}`)
	w.file("scenarios/direct/.vrooli/service.json", `{"service":{"displayName":"Direct"},"hostTools":[{"name":"browser","required":true}],"dependencies":{"resources":{"k6":{"required":false}}}}`)
	w.app("through", false, map[string]bool{"speech": extra}, nil)
	w.app("stranger", false, map[string]bool{"k6": must}, nil)
	w.runs("direct", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.runs("through", operatorstate.ModeAlwaysOn, controlplane.StateRunning)

	parts, err := w.library.Parts(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	said := make([]string, 0, len(parts.Toolbox))
	for _, tool := range parts.Toolbox {
		line := fmt.Sprintf("%s %s %t:", tool.Id, tool.Name, tool.Installed)
		for _, link := range tool.NeededBy {
			line += fmt.Sprintf(" %s=%t", link.Id, link.Required)
		}
		said = append(said, line)
	}
	want := []string{"browser browser true: direct=true through=false", "k6 Grafana k6 true: direct=false"}
	if !slices.Equal(said, want) || parts.ToolboxCount != 2 {
		t.Errorf("toolbox = %q, %d, want %q", said, parts.ToolboxCount, want)
	}
	if lost := w.look().files.unreadable; len(lost) != 1 || lost[0].id != "broken" {
		t.Errorf("unreadable = %v", lost)
	}
}

func TestAHelperSaysForWhomItCame(t *testing.T) {
	w := newWorld(t)
	w.app("speller", false, nil, nil)
	w.runs("speller", operatorstate.ModeWhenNeeded, controlplane.StateAsleep)
	for _, id := range []string{"diary", "letters", "poems", "writer"} {
		w.app(id, false, nil, map[string]bool{"speller": must})
		w.runs(id, operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	}
	w.app("reader", false, nil, map[string]bool{"speller": extra})
	w.runs("reader", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	if got := w.one("speller"); got.Shelf != libraryv1.Shelf_SHELF_HELPER || !slices.Equal(got.CameWith, []string{"Diary", "Letters", "Poems"}) {
		t.Errorf("speller = %v", got)
	}
	if got := w.one("writer").CameWith; got != nil {
		t.Errorf("writer came with %v", got)
	}
}

func TestAnAppChangedHereNamesItsFilesAndTheNewerVersion(t *testing.T) {
	w := newWorld(t)
	w.app("demo", false, nil, nil)
	w.runs("demo", operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	w.offer("demo", "Vrooli", repocontract.AppAdded, appinstall.UpdateChangedHere, 40)
	w.offers.Apps[0].ChangedFiles, w.offers.Apps[0].ChangedFileCount = []string{"ui/a.txt"}, 70
	w.offers.Apps[0].Installed = &appinstall.Release{ID: "1-abc", Version: "1.0.0", Publisher: "Vrooli"}
	detail := func() *libraryv1.AppDetail {
		w.library.Forget()
		answer, err := w.library.App(t.Context(), "demo")
		if err != nil {
			t.Fatal(err)
		}
		return answer.Detail
	}
	if got := detail(); !slices.Equal(got.ChangedFiles, []string{"ui/a.txt"}) || got.ChangedFileCount != 70 || got.Version != "1.0.0" || got.NewVersion != "2.0.0" {
		t.Errorf("detail = %v", got)
	}
	w.offers.Apps[0].Update = appinstall.UpdateCurrent
	if got := detail().NewVersion; got != "" {
		t.Errorf("the same version is offered as newer: %q", got)
	}
}

func TestEveryKeyIsListedOnceWithWhoWantsIt(t *testing.T) {
	w := newWorld(t)
	w.file("resources/voices/resource.json", `{"driver":"cloud-api","credentials":{"descriptors":[{"logical_id":"vrooli/voices","field":"api-key","label":"Voices key","description":"Speaks. And more.","obtain_url":"https://voices.test/keys","required":true}]}}`)
	app := func(id, more string) {
		w.file("scenarios/"+id+"/.vrooli/service.json", `{"service":{"name":"`+id+`","displayName":"`+capital(id)+`"},`+more+`}`)
	}
	app("reader", `"dependencies":{"resources":{"voices":{"required":true}}}`)
	app("garden", `"dependencies":{"resources":{"voices":{"required":false}}}`)
	app("poet", `"credentials":{"consumers":[{"logical_id":"vrooli/voices","field":"api-key","required":false},{"address_pattern":"vrooli/family/{one}:value"}],
		"descriptors":[{"logical_id":"vrooli/poet","field":"signing","provisioning":"generated","required":true},{"logical_id":"vrooli/poet"}]}`)
	app("sleeper", `"dependencies":{"resources":{"voices":{"required":true}}}`)
	for _, id := range []string{"reader", "garden", "poet"} {
		w.runs(id, operatorstate.ModeAlwaysOn, controlplane.StateRunning)
	}
	w.runs("sleeper", operatorstate.ModePutAway, controlplane.StateOff)
	uses, err := w.library.Keys(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, use := range uses {
		line := fmt.Sprintf("%s:%s %q own=%v", use.LogicalID, use.Field, use.Name, use.Own)
		for _, link := range use.WantedBy {
			line += fmt.Sprintf(" %s=%v", link.Name, link.Required)
		}
		said = append(said, line)
	}
	want := []string{
		`vrooli/poet:signing "Poet signing" own=true Poet=true`,
		`vrooli/poet:value "Poet" own=false Poet=false`,
		`vrooli/voices:api-key "Voices key" own=false Garden=false Poet=false Reader=true`,
	}
	if !slices.Equal(said, want) {
		t.Errorf("keys =\n%s", strings.Join(said, "\n"))
	}
	if voices := uses[2]; voices.Line != "Speaks" || voices.ObtainURL != "https://voices.test/keys" {
		t.Errorf("voices = %+v", voices)
	}
}

// Somebody removed it and kept what they made. That stays findable by name.
func TestWhatARemovedAppLeftIsStillFound(t *testing.T) {
	w := newWorld(t)
	w.app("writer", false, nil, nil)
	w.offer("painter", "Vrooli", "", "", 40)
	first := w.look().revision
	at := time.Unix(1_800_000_000, 0)
	w.offers.KeptData = map[string][]appinstall.DataCopy{
		"writer": {{ID: "w1", KeptAt: at, Bytes: 5}}, "painter": {{ID: "p1", KeptAt: at, Bytes: 7}},
		"old-maps": {{ID: "m2", Release: "2", KeptAt: at.Add(time.Hour), Bytes: 30}, {ID: "m1", KeptAt: at, Bytes: 12}},
	}
	w.library.Forget()
	list, err := w.library.Apps(t.Context(), &libraryv1.ListAppsRequest{})
	if err != nil || list.Revision == first {
		t.Fatalf("list = %v, %v", list, err)
	}
	var left []string
	for _, app := range list.KeptApps {
		left = append(left, fmt.Sprintf("%s %q %d %d", app.Id, app.Name, app.Copies, app.Bytes))
	}
	if got := strings.Join(left, ", "); got != `old-maps "Old maps" 2 42, painter "Site painter" 1 7` {
		t.Errorf("left = %s", got)
	}
	for id, want := range map[string]string{"writer": "w1", "old-maps": "m2 m1"} {
		page, err := w.library.App(t.Context(), id)
		if err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		var copies []string
		for _, kept := range page.Detail.KeptData {
			copies = append(copies, kept.Id)
		}
		if got := strings.Join(copies, " "); got != want {
			t.Errorf("%s keeps %s, want %s", id, got, want)
		}
	}
	if _, err := w.library.App(t.Context(), "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an app that never was = %v", err)
	}
}

// Which app shows logs is written in its own file. An app that was added later
// cannot put itself there, and one that does not run shows nothing.
func TestTheLogsAreWhereAnAppSaysItShowsThem(t *testing.T) {
	w := newWorld(t)
	w.app("demo", false, nil, nil)
	logs := func() string {
		w.library.Forget()
		shower, address, page, err := w.library.LogsOf(t.Context(), "demo")
		if err != nil {
			t.Fatal(err)
		}
		return shower + " " + address + page
	}
	mode := operatorstate.ModeAlwaysOn
	opens := func(id, address string) {
		w.runs(id, mode, controlplane.StateRunning)
		w.apps[len(w.apps)-1].URL = address
	}
	w.file("scenarios/reader/.vrooli/service.json", `{"service":{"name":"reader","pages":{"app_logs":"/logs/{app}"}}}`)
	w.file("scenarios/broken/.vrooli/service.json", `{"service":{"name":"broken","pages":{"app_logs":"@elsewhere.example/{app}"}}}`)
	opens("broken", "http://localhost:1")
	if got := logs(); got != " " {
		t.Errorf("while the reader rests: %q", got)
	}
	opens("reader", "http://localhost:2")
	if got := logs(); got != "reader http://localhost:2/logs/demo" {
		t.Errorf("logs = %q", got)
	}
	w.file("scenarios/early/.vrooli/service.json", `{"service":{"name":"early","pages":{"app_logs":"/of/{app}"}}}`)
	mode = operatorstate.ModeWhenNeeded
	opens("early", "http://localhost:3")
	if got := logs(); got != "reader http://localhost:2/logs/demo" {
		t.Errorf("not from the one that always runs: %q", got)
	}
	opens("reader", "http://localhost:2")
	if got := logs(); got != "early http://localhost:3/of/demo" {
		t.Errorf("not the first by name: %q", got)
	}
	w.runs("early", mode, controlplane.StateAsleep)
	w.added("reader", "2.0.0")
	if got := logs(); got != " " {
		t.Errorf("from an app that was added: %q", got)
	}
}

// A relay gives up on an answer that takes longer, and the news would be lost.
func TestNobodyWaitsLongerThanARelayDoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		now := w.look()
		began := time.Now()
		if _, err := w.library.Await(t.Context(), now.revision, time.Hour); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(began); waited > longestWait {
			t.Errorf("waited %s", waited)
		}
	})
}

// The page of an app says why each copy was kept, and where it lies.
func TestAKeptCopySaysWhyAndWhere(t *testing.T) {
	w := newWorld(t)
	w.app("writer", false, nil, nil)
	want := []libraryv1.KeptWhy{libraryv1.KeptWhy_KEPT_WHY_TRIED, libraryv1.KeptWhy_KEPT_WHY_CUT_OFF, libraryv1.KeptWhy_KEPT_WHY_MADE_MEANWHILE, libraryv1.KeptWhy_KEPT_WHY_REPLACED, libraryv1.KeptWhy_KEPT_WHY_BEFORE_ARRIVAL, libraryv1.KeptWhy_KEPT_WHY_UNSPECIFIED}
	w.offers.KeptData = map[string][]appinstall.DataCopy{"writer": {
		{ID: "1", Why: appinstall.KeptTried, Folder: "/kept/1"}, {ID: "2", Why: appinstall.KeptCutOff, Folder: "/kept/2"}, {ID: "3", Why: appinstall.KeptMeanwhile, Folder: "/kept/3"},
		{ID: "4", Why: appinstall.KeptReplaced, Folder: "/kept/4"}, {ID: "5", Why: appinstall.KeptArrived, Folder: "/kept/5"}, {ID: "6", Why: "a new one", Folder: "/kept/6"},
	}}
	found, err := w.library.App(t.Context(), "writer")
	if err != nil || len(found.Detail.KeptData) != len(want) {
		t.Fatalf("writer = %v, %v", found, err)
	}
	for index, kept := range found.Detail.KeptData {
		if kept.Why != want[index] || kept.Folder != "/kept/"+kept.Id {
			t.Errorf("copy = %v, want %v", kept, want[index])
		}
	}
}
