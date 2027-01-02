package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	coverageH "data-backup-manager/handlers/coverage"
	coverageint "data-backup-manager/internal/coverage"
	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/discovery"
	discoverymocks "data-backup-manager/internal/discovery/mocks"
	"data-backup-manager/internal/livedata"
	"data-backup-manager/internal/plans"
	planmocks "data-backup-manager/internal/plans/mocks"
	restoresmocks "data-backup-manager/internal/restores/mocks"
	runsint "data-backup-manager/internal/runs"
	runsmocks "data-backup-manager/internal/runs/mocks"
	"data-backup-manager/internal/sources"
	"data-backup-manager/internal/targets"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
	"github.com/vrooli/api-core/storage"
)

const appDatabaseEnv = "DBM_TEST_RUN_AS_APP_WITH_DATABASE"

// TestMain lets this program also be the running app of the tests below: it
// writes to a database, says so and keeps it open until its input ends.
func TestMain(m *testing.M) {
	path := os.Getenv(appDatabaseEnv)
	if path == "" {
		os.Exit(m.Run())
	}
	db, err := sql.Open("sqlite", path)
	if err == nil {
		_, err = db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE entries (day TEXT); INSERT INTO entries VALUES ('today')`)
	}
	if err != nil {
		log.Fatal(err)
	}
	os.Stdout.WriteString("open\n")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

func startApp(t *testing.T, database string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(database), 0o755))
	app := exec.Command(os.Args[0])
	app.Env = append(os.Environ(), appDatabaseEnv+"="+database)
	app.Stderr = os.Stderr
	in, err := app.StdinPipe()
	require.NoError(t, err)
	out, err := app.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, app.Start())
	t.Cleanup(func() { in.Close(); _ = app.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "open\n", line)
}

// liveDataBench has the apps of a folder and the real target and plan stores.
type liveDataBench struct {
	repo    string
	owners  []storage.OwnerManifest
	keeper  *livedata.Keeper
	server  *livedata.Postgres
	targets targets.Service
	plans   plans.Service
	runs    *runsmocks.FakeService
}

func newLiveDataBench(t *testing.T) *liveDataBench {
	t.Helper()
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	t.Setenv("SCENARIO_NAME", "data-backup-manager")
	t.Setenv("VROOLI_SCENARIO", "data-backup-manager")
	t.Setenv("SCENARIO_DATA_DIR", "")
	db := databasetest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(targets.Schema)))
	b := &liveDataBench{repo: t.TempDir(), runs: &runsmocks.FakeService{}}
	b.targets = targets.NewService(targets.NewSQLiteRepository(db, scheduletest.New(time.Now())))
	b.plans = plans.WithTargetCatalog(plans.NewService(planmocks.NewFakeRepository(), nil), plansTargetCatalog{svc: b.targets, safety: func(context.Context) (string, error) { return "disk", nil }})
	b.keeper = &livedata.Keeper{
		Finder: livedata.Finder{
			RepoRoot: b.repo,
			Inventory: func(storage.InventoryOptions) (storage.OwnerInventory, error) {
				return storage.OwnerInventory{Owners: b.owners}, nil
			},
			OpenFiles: livedata.OpenFiles,
		},
		Catalog: liveDataCatalog{svc: b.targets},
		Logger:  log.New(t.Output(), "", 0),
	}
	b.server = &livedata.Postgres{
		Databases: func(context.Context) ([]string, error) { return nil, errors.New("there is no Postgres") },
		Apps:      func() ([]string, error) { return scenarioNames(b.repo) },
		Catalog:   b.keeper.Catalog,
		Excluded:  func(context.Context, string, string) (bool, error) { return false, nil },
		Logger:    b.keeper.Logger,
	}
	return b
}

// addApp gives an app the folder of its storage class and the one it is started
// with.
func (b *liveDataBench) addApp(t *testing.T, id string, entries ...storage.StorageEntry) (class, started string) {
	t.Helper()
	owner := storage.OwnerManifest{Kind: storage.OwnerScenario, ID: id, StorageEntries: entries,
		ManifestPath: filepath.Join(b.repo, "scenarios", id, ".vrooli", "service.json")}
	b.owners = append(b.owners, owner)
	folders, err := storage.ResolveOwnerStorageLocations(b.repo, owner, storage.StorageEntry{Name: "data", Kind: "dir", Class: storage.ClassData}, storage.NormalizePlatform(runtime.GOOS), storage.PlatformSeams{})
	require.NoError(t, err)
	require.Len(t, folders, 2)
	return folders[0], folders[1]
}

func (b *liveDataBench) unsaved(t *testing.T) string {
	t.Helper()
	degraded, detail, err := liveDatabases{keeper: b.keeper, postgres: b.server, plans: b.plans, runs: b.runs, targets: b.targets, now: time.Now}.OverdueOrFailed(t.Context())
	require.NoError(t, err)
	require.Equal(t, detail != "", degraded)
	return detail
}

func (b *liveDataBench) lookup() targetLookup {
	return targetLookup{svc: b.targets, live: liveFiles{keeper: b.keeper, targets: b.targets}}
}

func (b *liveDataBench) register(t *testing.T, app, name, folder string) targets.Target {
	t.Helper()
	target, err := b.targets.Register(t.Context(), targets.RegisterInput{Owner: app, Name: name, SourceKind: sources.KindFilesystem, Locator: folder})
	require.NoError(t, err)
	return target
}

// parts is what the keeper registered for an app, by name.
func (b *liveDataBench) parts(t *testing.T, app string) map[string]targets.Target {
	t.Helper()
	list, err := b.targets.List(t.Context(), app, 100)
	require.NoError(t, err)
	out := map[string]targets.Target{}
	for _, target := range list {
		if target.PartOf != "" {
			out[target.Name] = target
		}
	}
	return out
}

func putFile(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("content"), 0o600))
}

var declaredData = storage.StorageEntry{Name: "data", Kind: "dir", Class: storage.ClassData}

func TestTheDatabaseARunningAppWorksWithIsBackedUpWhereItsOldFolderIs(t *testing.T) {
	b := newLiveDataBench(t)
	class, started := b.addApp(t, "ledger", declaredData)
	putFile(t, filepath.Join(class, "deployment", "report.json"))
	putFile(t, filepath.Join(started, "attachments", "bill.pdf"))
	putFile(t, filepath.Join(started, "attachments", "ledger.db-wal")) // No database beside it.
	startApp(t, filepath.Join(started, "ledger.db"))

	old, err := b.targets.Register(t.Context(), targets.RegisterInput{Owner: "ledger", Name: "data", SourceKind: sources.KindFilesystem, Locator: class})
	require.NoError(t, err)
	explicit, err := b.plans.Create(t.Context(), plans.CreateInput{Name: "explicit", TargetIDs: []string{old.ID}, DestinationIDs: []string{"disk"}, Schedule: "24h", Enabled: true})
	require.NoError(t, err)
	require.Empty(t, b.unsaved(t), "nothing is known before the first look")
	require.NoError(t, b.keeper.Round(t.Context()))
	require.NoError(t, b.keeper.Round(t.Context()), "a second look finds everything in place")

	list, err := b.targets.List(t.Context(), "ledger", 10)
	require.NoError(t, err)
	require.Len(t, list, 3)
	byName := map[string]targets.Target{}
	for _, target := range list {
		byName[target.Name] = target
	}
	require.Equal(t, class, byName["data"].Locator, "the old folder stays")
	database, files := byName["live-ledger.db"], byName["live-files"]
	require.Equal(t, filepath.Join(started, "ledger.db"), database.Locator)
	require.Equal(t, sources.KindSQLite, database.SourceKind)
	require.Equal(t, started, files.Locator)
	require.Equal(t, []string{old.ID, old.ID}, []string{database.PartOf, files.PartOf})

	plan, err := b.plans.Get(t.Context(), explicit.ID)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{old.ID, database.ID, files.ID}, plan.TargetIDs)
	_, err = b.targets.Register(t.Context(), targets.RegisterInput{Owner: "notes", Name: "data", SourceKind: sources.KindFilesystem, Locator: "/notes"})
	require.NoError(t, err)
	without, err := b.plans.Create(t.Context(), plans.CreateInput{Name: "all but ledger", TargetSelector: plans.SelectRegistered, ExcludedTargetIDs: []string{old.ID}, DestinationIDs: []string{"cloud"}, Enabled: true})
	require.NoError(t, err)
	require.Len(t, without.TargetIDs, 1, "what is kept out of a plan stays out with its live database")

	require.Contains(t, b.unsaved(t), "1 app is not backed up: the database in use has never been saved")
	b.runs.StatusOut = []runsint.TargetStatus{{TargetID: old.ID, LastSuccessAt: time.Now()}}
	require.Contains(t, b.unsaved(t), "ledger", "a backup of the old folder does not count")
	b.runs.StatusOut = append(b.runs.StatusOut, runsint.TargetStatus{TargetID: database.ID, LastSuccessAt: time.Now()})
	require.Empty(t, b.unsaved(t))

	artifact := capture(t, b.lookup(), files.ID)
	require.FileExists(t, filepath.Join(artifact, "attachments", "bill.pdf"))
	require.FileExists(t, filepath.Join(artifact, "attachments", "ledger.db-wal"))
	require.NoFileExists(t, filepath.Join(artifact, "ledger.db"), "the database is a target of its own")
	require.NoFileExists(t, filepath.Join(artifact, "ledger.db-wal"))

	gone, err := b.targets.Deregister(t.Context(), "ledger", "data")
	require.NoError(t, err)
	require.True(t, gone)
	list, err = b.targets.List(t.Context(), "ledger", 10)
	require.NoError(t, err)
	require.Empty(t, list, "parts go with what they belong to")
}

func capture(t *testing.T, lookup targetLookup, id string) string {
	t.Helper()
	target, err := lookup.TargetForRun(t.Context(), id)
	require.NoError(t, err)
	capturer, err := sources.NewProductionRegistry(sources.ExecRunner{}).Capturer(target.Kind)
	require.NoError(t, err)
	artifact, err := capturer.Capture(t.Context(), sources.CaptureSpec{Locator: target.Locator, StageDir: t.TempDir(), LeavesOut: target.LeavesOut})
	require.NoError(t, err)
	return artifact.Path
}

// An app nobody agreed to back up is not sent anywhere. It is named as not
// backed up, and proposed for a person to decide.
func TestAnAppWithoutRegisteredDataIsNamedAndProposedAsSensitive(t *testing.T) {
	b := newLiveDataBench(t)
	_, started := b.addApp(t, "stranger")
	startApp(t, filepath.Join(started, "stranger.db"))
	require.NoError(t, b.keeper.Round(t.Context()))

	list, err := b.targets.List(t.Context(), "", 10)
	require.NoError(t, err)
	require.Empty(t, list)
	require.Equal(t, "1 app is not backed up: the database in use is not registered for backups yet (stranger)", b.unsaved(t))

	proposed, err := liveDataScanner{keeper: b.keeper, targets: b.targets}.Scan(context.Background())
	require.NoError(t, err)
	require.Len(t, proposed, 1)
	require.True(t, proposed[0].Sensitive)
	require.Equal(t, started, proposed[0].Locator)
}

// What waits for a person's decision doesn't slip in with other data of its app.
func TestLiveDataOfAnEntryNobodyAgreedToStaysOut(t *testing.T) {
	b := newLiveDataBench(t)
	class, started := b.addApp(t, "wallet",
		storage.StorageEntry{Name: "keys", Kind: "file", Class: storage.ClassData, Subpath: "keys.db", Sensitive: true},
		storage.StorageEntry{Name: "exports", Kind: "dir", Class: storage.ClassData, Subpath: "exports"})
	startApp(t, filepath.Join(started, "keys.db"))
	putFile(t, filepath.Join(started, "seed.txt")) // No entry says what it is.
	_, err := b.targets.Register(t.Context(), targets.RegisterInput{Owner: "wallet", Name: "exports", SourceKind: sources.KindFilesystem, Locator: filepath.Join(class, "exports")})
	require.NoError(t, err)
	require.NoError(t, b.keeper.Round(t.Context()))

	list, err := b.targets.List(t.Context(), "wallet", 10)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Contains(t, b.unsaved(t), "the database in use is not registered for backups yet (wallet)")
	proposed, err := liveDataScanner{keeper: b.keeper, targets: b.targets}.Scan(t.Context())
	require.NoError(t, err)
	require.Len(t, proposed, 1)
	require.True(t, proposed[0].Sensitive)
}

func TestLiveDataFollowsTheDeclaredEntries(t *testing.T) {
	b := newLiveDataBench(t)
	file := func(name, path string, again bool) storage.StorageEntry {
		return storage.StorageEntry{Name: name, Kind: "file", Class: storage.ClassData, Subpath: path, Regenerable: again}
	}
	class, started := b.addApp(t, "studio", file("library", "library.db", false), file("index", "index.db", true), declaredData)
	startApp(t, filepath.Join(started, "library.db"))
	startApp(t, filepath.Join(started, "index.db"))
	startApp(t, filepath.Join(class, "drafts.db")) // Works in the other folder.
	putFile(t, filepath.Join(class, "library.db"))
	for _, name := range []string{"data", "library"} {
		path := class
		if name == "library" {
			path = filepath.Join(class, "library.db")
		}
		_, err := b.targets.Register(t.Context(), targets.RegisterInput{Owner: "studio", Name: name, SourceKind: sources.KindFilesystem, Locator: path})
		require.NoError(t, err)
	}
	require.NoError(t, b.keeper.Round(t.Context()))

	list, err := b.targets.List(t.Context(), "studio", 10)
	require.NoError(t, err)
	names := map[string]string{}
	for _, target := range list {
		names[target.ID] = target.Name
	}
	var parts []string
	for _, target := range list {
		if target.PartOf != "" {
			parts = append(parts, target.Name+" of "+names[target.PartOf])
		}
	}
	slices.Sort(parts)
	require.Equal(t, []string{"live-class-drafts.db of data", "live-library.db of library"}, parts, "the index can be made again")
}

// An entry that nobody agreed to back up, or that the app can make again, is not
// copied with the folder around it.
func TestFilesOfOtherEntriesStayOutOfALiveFolder(t *testing.T) {
	b := newLiveDataBench(t)
	dir := func(name string, sensitive, again bool) storage.StorageEntry {
		return storage.StorageEntry{Name: name, Kind: "dir", Class: storage.ClassData, Subpath: "in/" + name, Sensitive: sensitive, Regenerable: again}
	}
	class, started := b.addApp(t, "mail", declaredData, dir("keys", true, false), dir("cache", false, true), dir("letters", false, false))
	for _, name := range []string{"in/keys/id", "in/cache/page", "in/letters/one", "in/rest", "note"} {
		putFile(t, filepath.Join(started, name))
	}
	b.register(t, "mail", "data", class)
	letters := b.register(t, "mail", "letters", filepath.Join(class, "in", "letters"))
	require.NoError(t, b.keeper.Round(t.Context()))

	parts := b.parts(t, "mail")
	require.Len(t, parts, 2)
	all := capture(t, b.lookup(), parts["live-files"].ID)
	require.FileExists(t, filepath.Join(all, "note"))
	require.FileExists(t, filepath.Join(all, "in", "rest"))
	for _, name := range []string{"keys", "cache", "letters"} {
		require.NoDirExists(t, filepath.Join(all, "in", name))
	}
	require.Equal(t, letters.ID, parts["live-files-letters"].PartOf)
	require.FileExists(t, filepath.Join(capture(t, b.lookup(), parts["live-files-letters"].ID), "one"))
}

func TestWhatSomebodyTookOutStaysOut(t *testing.T) {
	b := newLiveDataBench(t)
	class, started := b.addApp(t, "diary", declaredData)
	startApp(t, filepath.Join(started, "diary.db"))
	b.register(t, "diary", "data", class)
	require.NoError(t, b.keeper.Round(t.Context()))
	require.Contains(t, b.parts(t, "diary"), "live-diary.db")

	_, err := b.targets.Deregister(t.Context(), "diary", "live-diary.db")
	require.NoError(t, err)
	require.NoError(t, b.keeper.Round(t.Context()))
	require.Empty(t, b.parts(t, "diary"))
	require.Equal(t, "1 app is not backed up: somebody took the database in use out of the backups (diary)", b.unsaved(t))

	// Whoever registers it by hand wants it again.
	_, err = b.targets.Register(t.Context(), targets.RegisterInput{Owner: "diary", Name: "mine", SourceKind: sources.KindSQLite, Locator: filepath.Join(started, "diary.db")})
	require.NoError(t, err)
	_, err = b.targets.Deregister(t.Context(), "diary", "mine")
	require.NoError(t, err)
	require.NoError(t, b.keeper.Round(t.Context()))
	require.Contains(t, b.parts(t, "diary"), "live-diary.db", "registering it by hand ended the refusal")
}

func TestOneUnreadableFolderHidesNoOtherApp(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	b := newLiveDataBench(t)
	class, started := b.addApp(t, "open", declaredData)
	_, locked := b.addApp(t, "locked", declaredData)
	locked = filepath.Join(locked, "inside")
	require.NoError(t, os.MkdirAll(locked, 0o755))
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	startApp(t, filepath.Join(started, "a-b.db"))
	startApp(t, filepath.Join(started, "a", "b.db")) // Gets the same short name.
	b.register(t, "open", "data", class)
	require.NoError(t, b.keeper.Round(t.Context()))
	require.Len(t, b.parts(t, "open"), 2)
	require.Contains(t, b.unsaved(t), "1 place with app data could not be read")
	require.Contains(t, b.unsaved(t), locked)
}

func TestHealthSaysWhenItNeverManagedToLook(t *testing.T) {
	b := newLiveDataBench(t)
	b.keeper.Finder.OpenFiles = func() ([]string, error) { return nil, errors.New("no permission") }
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); b.keeper.Run(ctx) }()
	require.Eventually(t, func() bool { return b.keeper.Last().Problem != nil }, 5*time.Second, time.Millisecond)
	stop()
	<-ended
	require.Empty(t, b.unsaved(t), "it has just been started")
	health := liveDatabases{keeper: b.keeper, postgres: b.server, plans: b.plans, runs: b.runs, targets: b.targets, now: func() time.Time { return time.Now().Add(time.Hour) }}
	degraded, detail, err := health.OverdueOrFailed(t.Context())
	require.NoError(t, err)
	require.True(t, degraded)
	require.Contains(t, detail, "no permission")
}

type plannedNothing struct{}

func (plannedNothing) PlannedTargetIDs(context.Context) (map[string]struct{}, error) { return nil, nil }

// A new app needs nobody to add it: with the consent that is on record, one look
// and one sweep put its data into the plan that takes everything registered.
func TestANewAppIsInAPlanTheSameDay(t *testing.T) {
	require.LessOrEqual(t, sensitiveSweepInterval, 12*time.Hour)
	for name, entries := range map[string][]storage.StorageEntry{
		"declares its database": {{Name: "database", Kind: "file", Class: storage.ClassData, Subpath: "fresh.db", Sensitive: true}},
		"declares its folder":   {declaredData},
		"declares nothing":      nil,
	} {
		t.Run(name, func(t *testing.T) {
			b := newLiveDataBench(t)
			plan, err := b.plans.Create(t.Context(), plans.CreateInput{Name: "nightly", TargetSelector: plans.SelectRegistered, DestinationIDs: []string{"disk"}, Schedule: "24h", Enabled: true})
			require.NoError(t, err)
			_, started := b.addApp(t, "fresh", entries...)
			startApp(t, filepath.Join(started, "fresh.db"))

			found := discovery.NewService(discovery.Deps{
				Sources: discovery.NewCompositeScanner(
					discovery.NewResourceDataScannerWithRoot(b.repo, storage.NormalizePlatform(runtime.GOOS)).WithInventoryLoader(b.keeper.Finder.Inventory),
					liveDataScanner{keeper: b.keeper, targets: b.targets}),
				Targets: discoveryTargetCatalog{svc: b.targets}, Dismissals: &discoverymocks.FakeDismissalStore{},
			})
			coverage := coverageint.NewService(coverageint.Deps{
				Suggestions: coverageSuggestions{svc: found}, Targets: coverageTargetCatalog{svc: b.targets},
				Plans: plannedNothing{}, Runs: coverageRunStatus{svc: b.runs}, Restores: coverageVerified{svc: &restoresmocks.FakeService{}},
			})
			state, granted := t.TempDir(), time.Now()
			_, err = (&coverageH.PolicyStore{Path: filepath.Join(state, "sensitive-coverage-policy", "policy.json")}).Update(func(p *coverageH.StandingPolicy) error {
				p.Active, p.GrantAskID, p.GrantBasis, p.GrantedAt = true, "ask", "option", &granted
				p.GrantedBy, p.GrantedByKind, p.GrantedBySource = "somebody", "verified_human", "test"
				return nil
			})
			require.NoError(t, err)
			flow := coverageH.NewSensitiveDecisionFlow(coverage, &destinationreadiness.FileDecisionStore{Root: filepath.Join(state, "decisions")}, nil, false, b.keeper.Logger)

			require.NoError(t, b.keeper.Round(t.Context()))
			_, err = flow.Sweep(t.Context())
			require.NoError(t, err)
			require.NoError(t, b.keeper.Round(t.Context()))

			database := slices.IndexFunc(b.keeper.Last().Open, func(p livedata.Piece) bool { return p.App == "fresh" })
			require.GreaterOrEqual(t, database, 0)
			list, err := b.targets.List(t.Context(), "fresh", 10)
			require.NoError(t, err)
			saved, has := livedata.Saved(b.keeper.Last().Open[database], func() (out []livedata.Target) {
				for _, x := range list {
					out = append(out, livedata.Target{ID: x.ID, App: x.Owner, Name: x.Name, Kind: x.SourceKind, Path: x.Locator, PartOf: x.PartOf})
				}
				return out
			}())
			require.True(t, has, "registered: %+v", list)
			plan, err = b.plans.Get(t.Context(), plan.ID)
			require.NoError(t, err)
			require.Contains(t, plan.TargetIDs, saved.ID)
			require.Contains(t, b.unsaved(t), "the next backup is the first (fresh)")
		})
	}
}
