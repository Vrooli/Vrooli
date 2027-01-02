package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/packages/credential-authority-go/eventpublishing"
	"github.com/vrooli/vrooli/packages/credential-authority-go/hubidentity"
	credentialauthoritysigning "github.com/vrooli/vrooli/packages/credential-authority-go/receiptsigning"

	"data-backup-manager/internal/effectguard"

	"data-backup-manager/internal/capacity"
	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/engine"
	"data-backup-manager/internal/livedata"
	"data-backup-manager/internal/makeway"
	"data-backup-manager/internal/modulecatalog"
	"data-backup-manager/internal/repohealth"
	repomigration "data-backup-manager/internal/repositorymigration"
	"data-backup-manager/internal/server"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/preflight"
	apireceiptsigning "github.com/vrooli/api-core/receiptsigning"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	repocontract "github.com/vrooli/repo-contract-go"
	destinationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations/destinations_v1connect"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs/runs_v1connect"
	_ "modernc.org/sqlite"

	auditsH "data-backup-manager/handlers/audits"
	coverageH "data-backup-manager/handlers/coverage"
	destinationsH "data-backup-manager/handlers/destinations"
	discoveryH "data-backup-manager/handlers/discovery"
	drillsH "data-backup-manager/handlers/drills"
	healthH "data-backup-manager/handlers/health"
	heldcopyH "data-backup-manager/handlers/heldcopy"
	keptH "data-backup-manager/handlers/kept"
	plansH "data-backup-manager/handlers/plans"
	restoresH "data-backup-manager/handlers/restores"
	runsH "data-backup-manager/handlers/runs"
	safetyH "data-backup-manager/handlers/safety"
	targetsH "data-backup-manager/handlers/targets"

	auditsint "data-backup-manager/internal/audits"
	coverageint "data-backup-manager/internal/coverage"
	destint "data-backup-manager/internal/destinations"
	discoveryint "data-backup-manager/internal/discovery"
	drillsint "data-backup-manager/internal/drills"
	"data-backup-manager/internal/heldcopy"
	keptint "data-backup-manager/internal/kept"
	plansint "data-backup-manager/internal/plans"
	platformreceipts "data-backup-manager/internal/platformreceipts"
	restoresint "data-backup-manager/internal/restores"
	runsint "data-backup-manager/internal/runs"
	safetyint "data-backup-manager/internal/safety"
	scenariospecint "data-backup-manager/internal/scenariospec"
	schedint "data-backup-manager/internal/scheduler"
	"data-backup-manager/internal/sources"
	"data-backup-manager/internal/sysmounts"
	targetsint "data-backup-manager/internal/targets"
	"data-backup-manager/internal/walletrecovery"
	"data-backup-manager/internal/workgate"
)

func lookupEnvTrimmed(name string) (string, bool) {
	value, ok := os.LookupEnv(name)
	value = strings.TrimSpace(value)
	return value, ok && value != ""
}

type shutdownStep struct {
	name string
	run  func(context.Context) error
}

// shutdownDBMWorkers drains every DBM-owned worker before closing the DB.
// A failed drain leaves the handle open so a still-running worker cannot write
// through a closed database connection.
func shutdownDBMWorkers(ctx context.Context, steps []shutdownStep, closeDB func() error) error {
	var shutdownErrors []error
	for _, step := range steps {
		if err := step.run(ctx); err != nil {
			shutdownErrors = append(shutdownErrors, fmt.Errorf("%s shutdown: %w", step.name, err))
		}
	}
	if err := errors.Join(shutdownErrors...); err != nil {
		return err
	}
	return closeDB()
}

func waitFor(ctx context.Context, work *sync.WaitGroup) error {
	done := make(chan struct{})
	go func() {
		work.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sqlitePath resolves this scenario's own database path. The path is needed
// separately from the DSN because databasePreflight inspects the file before
// anything opens it — an empty or vanished database is a possible data loss and
// must stop startup rather than be silently recreated.
func sqlitePath() (string, error) {
	return storage.SQLitePath(storage.SQLiteConfig{Scenario: "data-backup-manager"})
}

// databasePreflight prevents a previously initialized catalog from silently
// becoming a fresh empty catalog after a cleanup, retention, or mount mistake.
// A genuinely new installation is still allowed to create its first database;
// the marker makes subsequent absence a loud recovery condition.
func databasePreflight(path string) error {
	if strings.HasPrefix(path, "file:") {
		return nil
	}
	info, err := os.Stat(path)
	if err == nil {
		if info.Size() == 0 {
			return fmt.Errorf("data-backup-manager database %q is empty; refusing to initialize over a possible loss", path)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf("inspect data-backup-manager database %q: %w", path, err)
	}
	if _, markerErr := os.Stat(path + ".initialized"); markerErr == nil {
		return fmt.Errorf("data-backup-manager database %q is absent after prior initialization; restore it before starting", path)
	}
	return nil
}

func markDatabaseInitialized(path string) error {
	if strings.HasPrefix(path, "file:") {
		return nil
	}
	marker := path + ".initialized"
	if _, err := os.Stat(marker); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(marker, []byte("data-backup-manager database initialized\n"), 0o600)
}

// refuseRoot rejects a root launch. DBM invokes shared resource CLIs (kopia)
// whose installers rebuild themselves from the repository; under root, git
// refuses the user's work tree as "dubious ownership" and every repository
// read and write fails while the volumes themselves are healthy. The control
// plane can start a scenario through sudo by mistake, so fail loudly at the
// door instead of failing one target at a time later.
func refuseRoot(geteuid func() int) error {
	if geteuid() != 0 {
		return nil
	}
	return fmt.Errorf("data-backup-manager must not run as root: start it as the owning user")
}

func main() {
	if err := refuseRoot(os.Geteuid); err != nil {
		log.Fatalf("%v", err)
	}
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "data-backup-manager"}) {
		return
	}
	eventpublishing.Register()
	if err := run(context.Background()); err != nil {
		log.Fatalf("%v", err)
	}
}

func healthHandler(handler http.Handler) http.HandlerFunc {
	return handler.ServeHTTP
}

func run(ctx context.Context) error {
	databasePath, err := sqlitePath()
	if err != nil {
		return fmt.Errorf("sqlite configuration failed: %w", err)
	}
	if err := databasePreflight(databasePath); err != nil {
		return fmt.Errorf("database preflight failed: %w", err)
	}
	dsn, err := storage.SQLiteDSNAt(databasePath, storage.SQLiteTuning{})
	if err != nil {
		return fmt.Errorf("sqlite configuration failed: %w", err)
	}

	db, err := database.Open(ctx, database.Config{
		Driver:       database.DriverSQLite,
		DSN:          dsn,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		return fmt.Errorf("database connection failed: %w", err)
	}

	if err := database.EnsureSchemas(ctx, db.Primary(), modulecatalog.AllSchemas()...); err != nil {
		_ = db.Close()
		return fmt.Errorf("schema initialization failed: %w", err)
	}
	if err := markDatabaseInitialized(databasePath); err != nil {
		_ = db.Close()
		return fmt.Errorf("record database initialization marker: %w", err)
	}

	// Additive column migration for the destinations table (SQLite has no
	// ADD COLUMN IF NOT EXISTS); idempotent on fresh and existing databases.
	if err := destint.EnsureColumns(ctx, db.Primary()); err != nil {
		_ = db.Close()
		return fmt.Errorf("destinations column migration failed: %w", err)
	}
	if err := drillsint.EnsureColumns(ctx, db.Primary()); err != nil {
		_ = db.Close()
		return fmt.Errorf("recovery-drills column migration failed: %w", err)
	}
	if err := plansint.EnsureColumns(ctx, db.Primary()); err != nil {
		_ = db.Close()
		return fmt.Errorf("plans column migration failed: %w", err)
	}
	if err := targetsint.EnsureColumns(ctx, db.Primary()); err != nil {
		_ = db.Close()
		return fmt.Errorf("targets column migration failed: %w", err)
	}

	// Additive column migration for the runs table (error, updated_at) so the
	// async-execution columns land on a database that predates them without
	// losing run history.
	if err := runsint.EnsureColumns(ctx, db.Primary()); err != nil {
		_ = db.Close()
		return fmt.Errorf("runs column migration failed: %w", err)
	}

	// Additive column migration for the restores table (updated_at heartbeat) so
	// async-restore columns land on a database that predates them.
	if err := restoresint.EnsureColumns(ctx, db.Primary()); err != nil {
		_ = db.Close()
		return fmt.Errorf("restores column migration failed: %w", err)
	}

	// The backup engine (resource-kopia) wrapped behind the KopiaEngine seam,
	// and the storage root the manager protects (a destination must not point
	// under it — the separate-root rule). SCENARIO_DATA_DIR is set by the
	// lifecycle; empty in bare dev runs, which makes the rule permissive.
	clk := schedule.System()
	logger := log.Default()
	protectedRoot, _ := lookupEnvTrimmed("SCENARIO_DATA_DIR")
	fileResolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return fmt.Errorf("create file storage resolver: %w", err)
	}
	filePaths, err := fileResolver.Resolve(storage.Options{ScenarioID: "data-backup-manager"})
	if err != nil {
		return fmt.Errorf("resolve file storage roots: %w", err)
	}
	operatorHome, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve operator home for backup volume policy: %w", err)
	}
	hostConfigRoot, err := repocontract.RuntimeHomeEntryPath(operatorHome, repocontract.HomeKeyConfig)
	if err != nil {
		return fmt.Errorf("resolve host config for backup volume policy: %w", err)
	}
	hostPolicyDir := filepath.Join(hostConfigRoot, "vrooli", "data-backup-manager")
	requiredVolumeUUID, err := destint.LoadRequiredVolumeUUID(hostPolicyDir, filePaths.ConfigDir)
	if err != nil {
		return err
	}
	kopiaCLI := engine.NewKopiaCLI(requiredVolumeUUID)
	fileRoots := filerouting.New(filePaths)

	// Every repository usage measurement (preflight, destination usage, cap
	// checks, run accounting) goes through one rule: kopia's answer wins, and a
	// failure is excused only by an operator-recorded exception for the exact
	// unreadable leftover path it names. The locator is bound once destinations
	// exist.
	backupExceptions := &repohealth.FileExceptionStore{Root: filepath.Join(filePaths.StateDir, "backup-exceptions")}
	var destinationCatalog destint.Service
	kopia := &repohealth.UsageEngine{
		KopiaEngine: kopiaCLI, Exceptions: backupExceptions, Scanner: &repohealth.Scanner{},
		Locate: func(ctx context.Context, repoName string) (string, string, bool) {
			if destinationCatalog == nil {
				return "", "", false
			}
			list, err := destinationCatalog.ListDestinations(ctx, 500)
			if err != nil {
				return "", "", false
			}
			for _, d := range list {
				if d.Name == repoName && d.BackendKind == destint.BackendFilesystem && d.RepositoryLocation != "" {
					return d.ID, d.RepositoryLocation, true
				}
			}
			return "", "", false
		},
	}

	// Concrete domain services used both for mounting (via each module) and as
	// the backing for the cross-domain adapters the run orchestration needs.
	targetsSvc := targetsint.NewService(targetsint.NewSQLiteRepository(db, clk))
	readinessInspector := destinationreadiness.NewReadOnlyInspector(sysmounts.New())
	requiredVolume := destint.NewRequiredVolumePolicy(requiredVolumeUUID, readinessInspector)
	var openScratch func(context.Context, string, bool) (string, func(), error)
	if requiredVolume != nil {
		openScratch = requiredVolume.OpenScratch
	}
	planReadiness := destinationreadiness.NewService(
		readinessInspector,
		destinationreadiness.NewLocalPreparer(),
	).WithWriteProber(destinationreadiness.NewFileWriteProber())
	destSvc := destint.NewService(
		destint.NewSQLiteRepository(db, clk), kopia, &destint.FSBundleWriter{}, protectedRoot,
		destint.WithReadinessGate(planReadiness),
		destint.WithVolumeOperationLease(destint.NewHostVolumeOperationLease("vrooli")),
		destint.WithRequiredVolumePolicy(requiredVolume),
	)
	destinationCatalog = destSvc
	if err := destSvc.ReconcileCredentialReferences(ctx); err != nil {
		// A destination may be mounted read-only while the manager is still
		// able to serve catalog/readiness requests. Keep the service available,
		// surface the exact pending migration, and retry on the next boot.
		logger.Printf("destination credential-reference reconciliation pending: %v", err)
	}
	// Discovery: read-only onboarding suggestions. Scans well-known runtime
	// state (~/.vrooli) for targets and mounted volumes for destinations,
	// filtering against the live catalog + a dismissals table. Suggestions are
	// derived; only dismissals persist. The protected-path set is computed here
	// (runtime root + registered destinations + registered target locators) —
	// wider than the destinations service's own protectedRoot (D4). Built before
	// plans because the plan coverage guard reads its recommendations.
	repoRoot, _ := repocontract.FindRepoRootFromEnvOrCWD() // Finder says so when there is none.
	liveData := &livedata.Keeper{
		Finder:  livedata.Finder{RepoRoot: repoRoot, Inventory: storage.LoadOwnerInventory, OpenFiles: livedata.OpenFiles},
		Catalog: liveDataCatalog{svc: targetsSvc},
		Logger:  logger,
	}
	postgresServer := &livedata.Postgres{
		Databases: func(ctx context.Context) ([]string, error) {
			ctx, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			return sources.PostgresDatabases(ctx, sources.ExecRunner{})
		},
		Apps:    func() ([]string, error) { return scenarioNames(repoRoot) },
		Catalog: liveDataCatalog{svc: targetsSvc},
		Logger:  logger,
	}
	sourceScanner := discoveryint.NewCachedTargetSourceScanner(
		discoveryint.NewCompositeScanner(
			discoveryint.NewWellKnownScanner(),
			discoveryint.NewResourceDataScanner(),
			liveDataScanner{keeper: liveData, targets: targetsSvc},
			postgresScanner{server: postgresServer, targets: targetsSvc},
		),
		30*time.Second,
	)
	// Warm the bounded read-only inventory before advertising API health. The
	// first overview request must not pay the full repository walk, and later
	// concurrent coverage/suggestions requests reuse this snapshot.
	if _, err := sourceScanner.Scan(ctx); err != nil {
		logger.Printf("discovery inventory warm-up unavailable: %v", err)
	}

	discoverySvc := discoveryint.NewService(discoveryint.Deps{
		Volumes: sysmounts.New(),
		// Two source scanners behind one seam: Vrooli's own runtime home
		// (~/.vrooli) plus every declared non-regenerable owner storage entry.
		Sources:      sourceScanner,
		Targets:      discoveryTargetCatalog{svc: targetsSvc},
		Destinations: discoveryDestCatalog{svc: destSvc},
		Protected:    discoveryProtectedPaths{runtimeRoot: discoveryint.RuntimeRoot(), targets: targetsSvc, dests: destSvc},
		Dismissals:   discoveryint.NewSQLiteDismissalStore(db, clk),
	})

	// Plan coverage guard: a suggestions-only coverage instance backs the plans
	// service so create/update can block on incomplete non-sensitive default
	// coverage. It depends only on discovery (not plans), which keeps the
	// construction graph acyclic — the full coverage service below reads plans.
	guardCoverage := coverageint.NewService(coverageint.Deps{
		Suggestions: coverageSuggestions{svc: discoverySvc},
		Targets:     coverageTargetCatalog{svc: targetsSvc},
	})
	hostID, _ := lookupEnvTrimmed("VROOLI_HOST_ID")
	criticalDestinationPolicy := planCriticalDestinationPolicy{targets: targetsSvc, destinations: destSvc, readiness: planReadiness, hostID: hostID}
	plansSvc := plansint.NewServiceWithPolicies(
		plansint.NewSQLiteRepository(db, clk),
		planCoverageGuard{svc: guardCoverage},
		planCriticalTargetPolicy{svc: targetsSvc},
		criticalDestinationPolicy,
	)
	plansSvc = plansint.WithTargetCatalog(plansSvc, plansTargetCatalog{svc: targetsSvc, safety: safetyDestinationID(destSvc)})

	// The run orchestration: capture (sources) + snapshot/retention (engine),
	// cap-block via destinations, reading plans/targets through adapters. Runs
	// execute on a background worker bound to execCtx (server lifetime), so a
	// client/proxy disconnect cannot cancel an in-flight backup. execCtx is
	// cancelled on graceful shutdown to interrupt and drain in-flight work.
	execCtx, cancelExec := context.WithCancel(ctx)
	defer cancelExec()
	concurrency, err := runConcurrency()
	if err != nil {
		cancelExec()
		_ = db.Close()
		return err
	}
	overdueAfterDur, err := overdueAfter()
	if err != nil {
		cancelExec()
		_ = db.Close()
		return err
	}
	sourceRegistry := sources.NewProductionRegistry(sources.ExecRunner{})
	// Late-bound: the scheduler is constructed below (it needs runsSvc as its
	// trigger), then assigned into this adapter before any request runs.
	nextSched := &nextScheduleAdapter{plans: plansSvc}
	disks := makeway.New()
	work := &workgate.Gate{Pause: disks.Pause}
	runsRepo := runsint.NewSQLiteRepository(db, clk)
	walletReservations := walletrecovery.SQLiteReservations{DB: db.Primary()}
	if err := walletReservations.EnsureSchema(ctx); err != nil {
		cancelExec()
		_ = db.Close()
		return fmt.Errorf("wallet recovery reservation schema failed: %w", err)
	}
	platformReceiptSink := platformreceipts.NewFileSink()
	runsSvc := runsint.NewService(runsint.Deps{
		Work:                 work,
		Repo:                 runsRepo,
		Plans:                planLookup{svc: plansSvc},
		Targets:              targetLookup{svc: targetsSvc, live: liveFiles{keeper: liveData, targets: targetsSvc}},
		ActiveTargets:        targetLookup{svc: targetsSvc},
		Destinations:         destinationLookup{svc: destSvc},
		Engine:               kopia,
		Sources:              sourceRegistry,
		Events:               logEventSink{logger: logger},
		Clock:                clk,
		Logger:               logger,
		BaseContext:          execCtx,
		TargetConcurrency:    concurrency,
		OverdueAfter:         overdueAfterDur,
		NextSchedule:         nextSched,
		PreflightSourcePaths: true,
		Readiness:            planReadiness,
		RoutedRoots:          fileRoots,
		OpenScratch:          openScratch,
		PlatformReceipts:     platformReceiptSink,
		WalletRecoveryGate:   walletReservations,
		Disks:                disks,
	})

	// Startup reconciliation: close any run left non-terminal by a prior
	// crash/restart/disconnect so no run can wedge in pending/capturing forever.
	if err := runsSvc.Reconcile(ctx); err != nil {
		cancelExec()
		_ = db.Close()
		return fmt.Errorf("run reconciliation failed: %w", err)
	}
	// Remove staging left by an interrupted process: it can hold a full source
	// copy and is never needed once its run is terminal.
	if _, err := runsSvc.SweepStaleStaging(ctx); err != nil {
		logger.Printf("staging sweep failed (non-fatal): %v", err)
	}

	// Restore + verify gate: restore a target to a location, or test-restore to
	// scratch + checksum (verify), recording last-verified (OT-P0-006).
	restoresSvc := restoresint.NewService(restoresint.Deps{
		Work:         work,
		Repo:         restoresint.NewSQLiteRepository(db, clk),
		Targets:      restoreTargetLookup{svc: targetsSvc},
		Destinations: restoreDestinationLookup{svc: destSvc},
		Engine:       kopia,
		Sources:      sourceRegistry,
		Clock:        clk,
		// Restores run async on a background worker bound to the server-lifetime
		// context, so the request RPC returns immediately and a client disconnect
		// cannot sever an in-flight restore (no more 6h WriteTimeout).
		BaseContext:       execCtx,
		Workers:           concurrency,
		Logger:            logger,
		PlatformReceipts:  platformReceiptSink,
		VerifyScratchRoot: filepath.Join(filePaths.CacheDir, "restore-scratch"),
		Sizes:             snapshotSizes{repo: runsRepo},
		Disks:             disks,
		OpenScratch:       openScratch,
	})

	// Startup reconciliation: close any restore left non-terminal by a prior
	// crash/restart/disconnect, fail-not-resume (never falsely "verified").
	if err := restoresSvc.Reconcile(ctx); err != nil {
		cancelExec()
		_ = db.Close()
		return fmt.Errorf("restore reconciliation failed: %w", err)
	}

	// Generic snapshot audit: restore a snapshot to scratch, capture the live
	// target to scratch (read-only on live), walk both, and compare by generic
	// signals only. Scenario-agnostic — DBM never learns a domain's objects.
	// Runs async on a background worker bound to the server-lifetime context.
	auditsSvc := auditsint.NewService(auditsint.Deps{
		Work:         work,
		Repo:         auditsint.NewSQLiteRepository(db, clk),
		Targets:      auditTargetLookup{svc: targetsSvc, live: liveFiles{keeper: liveData, targets: targetsSvc}},
		Destinations: auditDestinationLookup{svc: destSvc},
		Engine:       kopia,
		Sources:      sourceRegistry,
		Clock:        clk,
		BaseContext:  execCtx,
		Workers:      concurrency,
		Logger:       logger,
		OpenScratch:  openScratch,
		Disks:        disks,
	})

	// Startup reconciliation: close any audit left non-terminal by a prior
	// crash/restart/disconnect, fail-not-resume.
	if err := auditsSvc.Reconcile(ctx); err != nil {
		cancelExec()
		_ = db.Close()
		return fmt.Errorf("audit reconciliation failed: %w", err)
	}

	// Coverage: the first-real-backup readiness surface. Composes discovery
	// suggestions with the targets/plans/runs/restores catalogs into one report
	// plus bulk default acceptance. Owns no scanner logic; reads no file
	// contents; persists nothing.
	coverageSvc := coverageint.NewService(coverageint.Deps{
		Suggestions: coverageSuggestions{svc: discoverySvc},
		Targets:     coverageTargetCatalog{svc: targetsSvc},
		Plans:       coveragePlanCatalog{svc: plansSvc, destinations: destSvc, readiness: planReadiness},
		Runs:        coverageRunStatus{svc: runsSvc},
		Restores:    coverageVerified{svc: restoresSvc},
	})

	// In-process scheduler: fires due plans on their cadence (OT-P0-005).
	scheduler := schedint.New(clk, planSource{svc: plansSvc, runs: runsSvc}, runTrigger{svc: runsSvc})
	nextSched.sched = scheduler // late bind: see nextScheduleAdapter
	go liveData.Run(execCtx)
	if err := startScheduler(ctx, scheduler, logger); err != nil {
		_ = db.Close()
		return err
	}

	// Health reports backup posture (degraded when targets are overdue/failed)
	// in addition to liveness, and emits a posture event for monitoring. It
	// reads the same per-target Overdue the runs service computes from
	// overdueAfterDur, so /health and `runs status` never disagree.
	// The probe is answered from the last posture result (see
	// health.NewCachedPosture): a busy drive can hold up even the look whether it is
	// there, and a probe that times out gets the service restarted mid-run.
	posture := healthH.NewCachedPosture(backupPosture{runs: runsSvc, plans: plansSvc, targets: targetsSvc, destinations: destSvc, now: time.Now}, 15*time.Second, 10*time.Minute)

	// Recovery decisions and ordinary drive notices use the shared Vrooli Events
	// rail. A signing-secret failure disables decision approvals, while the
	// publisher can still deliver informational mount/recovery notifications.
	decisionPublisher := eventbus.NewDiscoveredClient(ctx)
	eventsWebhookSecret, secretErr := resolveEventsWebhookSecret()
	if secretErr != nil {
		logger.Printf("volume recovery decision callback unavailable: %v", secretErr)
	}
	coverageDecisions := coverageH.NewSensitiveDecisionFlow(
		coverageSvc,
		&destinationreadiness.FileDecisionStore{Root: filepath.Join(filePaths.StateDir, "sensitive-coverage-decisions")},
		decisionPublisher,
		strings.TrimSpace(eventsWebhookSecret) != "",
		logger,
	)
	coverageDecisions.WithAskReader(hubidentity.NewAskReader("data-backup-manager"))
	go runSensitiveSweep(ctx, coverageDecisions, logger)
	postgresServer.Excluded = func(ctx context.Context, owner, name string) (bool, error) {
		policy, err := coverageDecisions.Policy(ctx)
		return slices.ContainsFunc(policy.Excluded, func(e coverageH.PolicyExclusion) bool { return e.Owner == owner && e.Name == name }), err
	}
	go postgresServer.Run(execCtx)

	// Baseline Modes safety substrate: pure orchestration over the
	// destinations/targets/plans/runs services (no tables of its own) that the
	// platform recovery floor shells out to for pre-promote scenario snapshots.
	safetyDeps := safetyint.Deps{
		Work:         work,
		Destinations: safetyDestinations{svc: destSvc},
		Targets:      safetyTargets{svc: targetsSvc, postgres: postgresServer},
		Plans:        safetyPlans{svc: plansSvc},
		Runs:         safetyRuns{svc: runsSvc},
		Restores:     safetyRestores{svc: restoresSvc},
		Inspector:    safetyScenarioInspector{insp: scenariospecint.NewInspector()},
		RuntimeRoot:  discoveryint.RuntimeRoot,
	}
	if requiredVolume != nil {
		safetyDeps.DestinationLocation = requiredVolume.SafetyLocation
		safetyDeps.ResolveExistingDestination = func(ctx context.Context, id string) (safetyint.DestinationRef, error) {
			d, err := destSvc.ResolveForUse(ctx, id)
			return safetyDestRef(d), err
		}
	}
	safetySvc := safetyint.NewService(safetyDeps)

	// The same disk reserve covers both kinds of restored copies.
	rooms := &folders.Rooms{Keep: capacity.DefaultReserveBytes}
	held := &heldcopy.RecoveryService{
		Service: heldcopy.Service{Bundle: &destint.FSBundleWriter{}, Engine: kopiaCLI},
		Catalog: destSvc, Restorer: kopia, Work: work, Rooms: rooms, Base: execCtx,
		Root: filepath.Join(filePaths.StateDir, "recovered"),
	}
	recoveryAuth, authErr := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if authErr != nil {
		logger.Print("Owner authentication is not configured correctly. Personal recovery is disabled.")
		recoveryAuth = authn.Config{}
	} else {
		recoveryAuth = recoveryAuth.WithOwnerSignIn("vrooli-onboarding")
	}
	keptSvc := keptint.NewService(keptint.Deps{
		DB:           db,
		Destinations: destSvc,
		Engine:       kopia,
		Work:         work,
		Clock:        clk,
		Logger:       logger,
		BaseContext:  execCtx,
		IndexDir:     filepath.Join(filePaths.StateDir, "kept"),
		Scratch:      filepath.Join(filePaths.CacheDir, "kept-scratch"),
		OpenScratch:  openScratch,
		Rooms:        rooms,
	})
	if err := keptSvc.Resume(ctx); err != nil {
		cancelExec()
		_ = db.Close()
		return fmt.Errorf("kept copies could not resume: %w", err)
	}

	// Recovery drills reuse the verified-restore gate but add durable policy,
	// idempotency, latest-successful-snapshot selection, and scheduled operator
	// evidence. They never write to a live target.
	traffic := destinationTraffic{
		destinations: destSvc,
		history:      backupHistory{plans: plansSvc, runs: runsSvc, repo: runsRepo, targets: targetsSvc},
		scheduler:    scheduler, restores: restoresSvc, kept: keptSvc, audits: auditsSvc,
	}
	// Nothing else deletes what no snapshot needs: resource-kopia keeps kopia
	// from doing it at the end of a backup.
	cleans, err := cleansUp()
	if err != nil {
		cancelExec()
		_ = db.Close()
		return err
	}
	upkeep := &destint.Upkeep{Destinations: destSvc, Disks: disks, Work: work, InUse: traffic.InUse, Cleans: cleans, Logger: logger}
	if _, explicit := os.LookupEnv("DBM_CLEAN_UP"); !explicit {
		upkeep.CleanAllowed = destint.HostMaintenancePermission(hostPolicyDir, requiredVolumeUUID)
	}
	traffic.upkeep = upkeep // From here on: upkeep must not wait for itself.
	drillsSvc := drillsint.NewService(drillsint.Deps{
		Work:          work,
		Repo:          drillsint.NewSQLiteRepository(db),
		Plans:         drillPlanLookup{svc: plansSvc},
		Snapshots:     drillSnapshotLookup{svc: runsSvc},
		Readiness:     drillDestinationReadiness{destinations: destSvc, readiness: planReadiness},
		Restores:      drillRestoreRunner{svc: restoresSvc},
		Traffic:       traffic,
		Notifications: eventbus.NewDiscoveredClient(ctx),
		Clock:         clk,
		BaseContext:   execCtx,
		Workers:       concurrency,
		Logger:        logger,
	})
	if err := drillsSvc.Reconcile(ctx); err != nil {
		cancelExec()
		_ = db.Close()
		return fmt.Errorf("recovery-drill reconciliation failed: %w", err)
	}
	if err := startDrillScheduler(ctx, drillsSvc, logger); err != nil {
		_ = db.Close()
		return err
	}

	var upkeepDone sync.WaitGroup
	upkeepDone.Go(func() { upkeep.Run(execCtx) })

	migrationEffects := &repomigration.DBMEffects{
		Plans: plansSvc, Destinations: destSvc, Targets: targetsSvc, Readiness: planReadiness,
		Engine: kopia, Runs: runsSvc, Drills: drillsSvc,
	}
	migrationOwner := repomigration.New(
		&repomigration.FileStore{Root: filepath.Join(filePaths.StateDir, "fresh-repository-migrations")},
		migrationEffects, nil,
	)
	freshMigrations := destinationsH.NewRepositoryMigrationCoordinator(migrationEffects, migrationOwner)

	destinationsModule, recoveryWorkers := destinationsH.ModuleWithBackupRecoveryLifecycle(
		execCtx, db, clk, kopia, protectedRoot, filePaths.StateDir, logger, decisionPublisher, eventsWebhookSecret,
		destinationsH.BackupFailureConfig{
			Work:           work,
			History:        backupHistory{plans: plansSvc, runs: runsSvc, repo: runsRepo, targets: targetsSvc},
			Usage:          kopia,
			Disks:          disks,
			Exceptions:     backupExceptions,
			RepoRepair:     kopiaCLI,
			DecisionEffect: coverageDecisions,
			Migrations:     freshMigrations,
		},
	)
	if err := recoveryWorkers.Start(); err != nil {
		cancelExec()
		_ = db.Close()
		return fmt.Errorf("start volume recovery monitor: %w", err)
	}

	srv := server.New(
		server.Deps{Clock: clk, Logger: logger},
		healthH.ModuleWithPosture(healthH.Deps{
			Pinger: db, Service: "data-backup-manager-api", Version: "1.0.0", Posture: posture, Events: logEventSink{logger: logger},
			Program:   healthH.NewCachedPosture(backupProgram{find: engine.FindOutdated, now: time.Now}, 10*time.Minute, time.Hour),
			Databases: healthH.NewCachedPosture(liveDatabases{keeper: liveData, postgres: postgresServer, plans: plansSvc, runs: runsSvc, targets: targetsSvc, now: time.Now}, 15*time.Second, 10*time.Minute),
		}),
		auditsH.Module(auditsSvc, logger),
		coverageH.ModuleWithSensitiveReview(coverageSvc, coverageDecisions, logger),
		destinationsModule,
		discoveryH.Module(discoverySvc, logger),
		heldcopyH.Module(held, recoveryAuth),
		keptH.Module(keptSvc, logger),
		plansH.Module(plansSvc, logger),
		restoresH.Module(restoresSvc, logger),
		drillsH.Module(drillsSvc, logger),
		runsH.Module(runsSvc, verifiedLookup{svc: restoresSvc, plans: plansSvc}, logger),
		safetyH.Module(safetySvc, logger),
		targetsH.Module(db, clk, logger),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, db, fileRoots)
	// The CA-backed signer is only a reference to an existing credential field;
	// construction never creates a key. The CLI contract remains fail-closed
	// until the authenticated service authorizer and operator-approved signer
	// key exist. Evidence is independently rebuilt from DBM's run, snapshot,
	// restore and source-generation owners. This does not provision a key.
	var walletRecoverySigner walletrecovery.Signer
	walletIdentity, walletIdentityErr := credentialauthority.ParseIdentity("scenario/data-backup-manager/wallet-recovery")
	if walletIdentityErr == nil {
		ca, caErr := credentialauthority.Default()
		if caErr == nil {
			walletRecoverySigner, caErr = credentialauthoritysigning.New(credentialauthoritysigning.Config{
				Identity: walletIdentity, Field: "rotation-attestation-key-ring", PublicField: "rotation-attestation-public-key-ring", Store: ca,
				AllowedPurposes: []apireceiptsigning.Purpose{apireceiptsigning.PurposeWalletRecoveryPublicationReceipt},
			})
		}
		if caErr != nil {
			log.Printf("DBM wallet-recovery signer reference unavailable; no key is created and attestation stays fail-closed: %v", caErr)
		}
	} else {
		log.Printf("DBM wallet-recovery signer identity unavailable; no key is created and attestation stays fail-closed: %v", walletIdentityErr)
	}
	walletAttestor := walletrecovery.Service{
		Evidence: dbmWalletRecoveryEvidenceReader{
			Work: work,
			Runs: runsSvc, Restores: restoresSvc, Plans: plansSvc, Targets: targetsSvc,
			Destinations: destSvc, Engine: kopia, Generation: walletReservations,
			OpenScratch: openScratch,
		},
		Reservations: walletReservations,
		Signer:       walletRecoverySigner,
	}
	rootMux.Handle("/api/wallet-recovery/attest", walletrecovery.NewHTTPHandler(walletAttestor, nil))
	var treasuryCommitAckVerifier walletrecovery.CommitAckVerifier
	treasuryAckIdentity, treasuryAckIdentityErr := credentialauthority.ParseIdentity("scenario/treasury/wallet-recovery-commit-ack")
	if treasuryAckIdentityErr == nil {
		ca, caErr := credentialauthority.Default()
		if caErr == nil {
			treasuryCommitAckVerifier, caErr = credentialauthoritysigning.NewPublicVerifier(
				treasuryAckIdentity, "commit-ack-public-key-ring", ca,
				[]apireceiptsigning.Purpose{apireceiptsigning.PurposeWalletRecoveryCommitAcknowledgement},
			)
		}
		if caErr != nil {
			log.Printf("Treasury commit acknowledgement verifier unavailable; DBM reservation release stays fail-closed: %v", caErr)
		}
	} else {
		log.Printf("Treasury commit acknowledgement identity unavailable; DBM reservation release stays fail-closed: %v", treasuryAckIdentityErr)
	}
	rootMux.Handle("/api/wallet-recovery/reservation/finish", walletrecovery.NewReservationFinishHandler(walletReservations, nil, treasuryCommitAckVerifier))
	walletReadLease := walletrecovery.ReadLeaseService{
		Catalog: dbmWalletRecoverySnapshotCatalog{Targets: targetsSvc, Destinations: destSvc, Generation: walletReservations},
		Store:   walletReservations, TTL: 15 * time.Minute,
	}
	readLeaseAuth := walletrecovery.VerifiedHumanAuthorizer{
		Verifier: walletrecovery.NewDBMReadLeaseVerifier(),
	}
	readLeaseHTTP := walletrecovery.ReadLeaseHTTP{Service: walletReadLease, Auth: readLeaseAuth}
	rootMux.Handle("/api/wallet-recovery/read-lease/acquire", readLeaseHTTP.Handler("acquire"))
	rootMux.Handle("/api/wallet-recovery/read-lease/renew", readLeaseHTTP.Handler("renew"))
	rootMux.Handle("/api/wallet-recovery/read-lease/release", readLeaseHTTP.Handler("release"))
	rootMux.HandleFunc("/health", healthHandler(srv.Handler()))
	// Relocation inventories both filesystems from cold, isolated Kopia
	// connections. Give this RPC its own bounded response deadline.
	relocationHandler, err := apiserver.WithOperationBudget(srv.Handler(), 15*time.Minute)
	if err != nil {
		return fmt.Errorf("configure repository relocation deadline: %w", err)
	}
	rootMux.Handle(destinationsconnect.DestinationsServiceBindDestinationRecoveryIdentityProcedure, relocationHandler)
	// Large explicit preflights walk every local source before opening the
	// repository. A cold 423-target pass took over five minutes. Keep this
	// exception scoped to preflight and leave scheduled admission unchanged.
	preflightHandler, err := apiserver.WithOperationBudget(srv.Handler(), 15*time.Minute)
	if err != nil {
		return fmt.Errorf("configure backup preflight deadline: %w", err)
	}
	rootMux.Handle(runsconnect.RunsServicePreflightRunProcedure, preflightHandler)
	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := effectguard.ProtectProduction(apihttp.TestModeMiddleware(rootMux))

	if err := apiserver.Run(apiserver.Config{
		Handler: handler,
		// Both backup runs AND restores/verifies are now async: their RPCs persist
		// a record, schedule the kopia work on a server-lifetime background worker,
		// and return immediately. Nothing blocks the HTTP handler for the duration
		// of a kopia operation anymore. Explicit preflight and relocation
		// have separate bounded deadlines above.
		WriteTimeout: 2 * time.Minute,
		Cleanup: func(cctx context.Context) error {
			// Interrupt and drain in-flight runs + restores before closing the DB
			// so no worker can write to a closed handle.
			cancelExec()
			return shutdownDBMWorkers(cctx, []shutdownStep{
				{name: "destination recovery workers", run: recoveryWorkers.Stop},
				{name: "runs", run: runsSvc.Shutdown},
				{name: "restores", run: restoresSvc.Shutdown},
				{name: "kept copies", run: keptSvc.Shutdown},
				{name: "personal recovery", run: held.Shutdown},
				{name: "audits", run: auditsSvc.Shutdown},
				{name: "drills", run: drillsSvc.Shutdown},
				{name: "upkeep", run: func(ctx context.Context) error { return waitFor(ctx, &upkeepDone) }},
			}, db.Close)
		},
		LifecycleHooks: work.Hooks(recoveryWorkers.LifecycleHooks()),
	}); err != nil {
		return fmt.Errorf("server error: %w", err)
	}
	return nil
}
