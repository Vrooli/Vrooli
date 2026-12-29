package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"data-backup-manager/internal/discovery"
	"data-backup-manager/internal/livedata"
	plansint "data-backup-manager/internal/plans"
	runsint "data-backup-manager/internal/runs"
	"data-backup-manager/internal/sources"
	targetsint "data-backup-manager/internal/targets"

	"github.com/vrooli/api-core/operatordecision"
)

// liveDataCatalog lets the keeper of live data read and extend the targets.
type liveDataCatalog struct{ svc targetsint.Service }

func (c liveDataCatalog) List(ctx context.Context) ([]livedata.Target, error) {
	ts, err := c.svc.List(ctx, "", catalogScanLimit)
	if err != nil {
		return nil, err
	}
	out := make([]livedata.Target, 0, len(ts))
	for _, t := range ts {
		out = append(out, livedata.Target{ID: t.ID, App: t.Owner, Name: t.Name, Kind: t.SourceKind, Path: t.Locator, PartOf: t.PartOf})
	}
	return out, nil
}

func (c liveDataCatalog) Add(ctx context.Context, piece livedata.Piece, partOf string) error {
	_, err := c.svc.Register(ctx, targetsint.RegisterInput{
		Owner: piece.App, Name: piece.Name, SourceKind: piece.Kind, Locator: piece.Path, PartOf: partOf,
	})
	return err
}

func (c liveDataCatalog) Refused(ctx context.Context, piece livedata.Piece) (bool, error) {
	return c.svc.Refused(ctx, piece.App, piece.Path)
}

// liveFiles knows what the folder targets that hold live data leave out.
type liveFiles struct {
	keeper  *livedata.Keeper
	targets targetsint.Service
}

// leavesOut is nil for a target that is all of its folder.
func (l liveFiles) leavesOut(ctx context.Context, t targetsint.Target) (func(path string, dir bool) bool, error) {
	switch {
	case t.SourceKind != sources.KindFilesystem:
		return nil, nil
	case t.PartOf != "":
		whole, err := l.targets.Get(ctx, t.PartOf)
		if err != nil {
			return nil, fmt.Errorf("find what %s/%s is a part of: %w", t.Owner, t.Name, err)
		}
		return l.keeper.LeavesOut(ctx, t.Owner, whole.Name)
	case t.Name == livedata.Undeclared:
		return l.keeper.LeavesOut(ctx, t.Owner, "")
	}
	return nil, nil
}

// liveDataScanner proposes the live data of apps that declare none. Nobody has
// said what is in it, so it counts as sensitive: the operator's standing rule
// registers it if that is active, and otherwise a person decides.
type liveDataScanner struct {
	keeper  *livedata.Keeper
	targets targetsint.Service
}

func (s liveDataScanner) Scan(ctx context.Context) ([]discovery.TargetCandidate, error) {
	targets, err := liveDataCatalog{svc: s.targets}.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []discovery.TargetCandidate
	for _, piece := range s.keeper.Strangers(targets) {
		out = append(out, discovery.TargetCandidate{
			Owner: piece.App, OwnerKind: "scenario", Name: piece.Name, SourceKind: piece.Kind, Locator: piece.Path,
			ApproxBytes: piece.Bytes, Sensitive: true,
			Rationale: "The app works with this data, and its manifest does not mention it.",
		})
	}
	return out, nil
}

// scenarioNames lists the scenarios of this installation.
func scenarioNames(repoRoot string) ([]string, error) {
	folders, err := os.ReadDir(filepath.Join(repoRoot, "scenarios"))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, folder := range folders {
		if folder.IsDir() {
			names = append(names, folder.Name())
		}
	}
	return names, nil
}

// postgresScanner proposes to back the Postgres server up, once, for all of its
// databases. What is in them nobody has said, so it counts as sensitive.
type postgresScanner struct {
	server  *livedata.Postgres
	targets targetsint.Service
}

func (s postgresScanner) Scan(ctx context.Context) ([]discovery.TargetCandidate, error) {
	look := s.server.Last()
	if len(look.Databases) == 0 {
		return nil, nil
	}
	targets, err := liveDataCatalog{svc: s.targets}.List(ctx)
	if err != nil {
		return nil, err
	}
	if _, agreed := livedata.PostgresServer(targets); agreed {
		return nil, nil
	}
	return []discovery.TargetCandidate{{
		Owner: livedata.PostgresOwner, OwnerKind: "resource", Name: livedata.PostgresAll,
		SourceKind: sources.KindPostgresUsers, Locator: sources.PostgresUsers, Sensitive: true,
		Rationale: fmt.Sprintf("The Postgres server has %d databases. Each one becomes a backup of its own, later ones too. The server's users are saved without their passwords.", len(look.Databases)),
	}}, nil
}

// firstLook is how long the first look after a start may take.
const firstLook = 10 * time.Minute

// liveDatabases answers health's question whether the databases that apps work
// with are saved. An app whose database is not saved is not backed up, whatever
// else of it is.
type liveDatabases struct {
	keeper   *livedata.Keeper
	postgres *livedata.Postgres
	plans    plansint.Service
	runs     runsint.Service
	targets  targetsint.Service
	now      func() time.Time
}

func (a liveDatabases) OverdueOrFailed(ctx context.Context) (bool, string, error) {
	know, err := a.saved(ctx)
	if err != nil {
		return false, "", err
	}
	files, err := a.files(ctx, know)
	if err != nil {
		return false, "", err
	}
	server, err := a.server(ctx, know)
	if err != nil {
		return false, "", err
	}
	parts := append(files, server...)
	return len(parts) > 0, strings.Join(parts, ". "), nil
}

// files tells about the databases that running apps have open.
func (a liveDatabases) files(ctx context.Context, know savedTargets) ([]string, error) {
	look := a.keeper.Last()
	if look.At.IsZero() {
		if a.starting(look.Started) {
			return nil, nil
		}
		why := "the first look has not ended"
		if look.Problem != nil {
			why = look.Problem.Error()
		}
		return []string{"Nobody knows whether the databases the apps work with are backed up: " + why}, nil
	}
	states := map[databaseState][]string{}
	for _, database := range look.Open {
		target, has := livedata.Saved(database, know.targets)
		state, err := know.state(target, has, func() (bool, error) { return a.targets.Refused(ctx, database.App, database.Path) })
		if err != nil {
			return nil, err
		}
		states[state] = append(states[state], database.App)
	}
	parts := unsaved(states, whyApp, "app is", "apps are")
	if n := len(look.Unread); n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s could not be read, so a database there may be missing from the backups (first: %s)",
			n, operatordecision.Plural(n, "place with app data", "places with app data"), look.Unread[0]))
	}
	if age := a.now().Sub(look.At); age > time.Hour {
		parts = append(parts, fmt.Sprintf("Which databases the apps work with was last checked %d hours ago", int(age.Hours())))
	}
	return parts, nil
}

// server tells about the databases of the Postgres server.
func (a liveDatabases) server(ctx context.Context, know savedTargets) ([]string, error) {
	look := a.postgres.Last()
	whole, agreed := livedata.PostgresServer(know.targets)
	if look.At.IsZero() {
		if !agreed || a.starting(look.Started) {
			return nil, nil // Not every computer has a Postgres server.
		}
		return []string{"Nobody knows whether all Postgres databases are backed up: the server has not answered yet"}, nil
	}
	if len(look.Databases) > 0 && !agreed {
		n := len(look.Databases)
		out, err := a.postgres.KeptOut(ctx, livedata.Piece{App: livedata.PostgresOwner, Name: livedata.PostgresAll, Path: sources.PostgresUsers})
		if err != nil {
			return nil, err
		}
		why := "nobody has agreed to it yet"
		if out {
			why = "somebody keeps them out of the backups"
		}
		return []string{fmt.Sprintf("%d %s not backed up: %s", n, operatordecision.Plural(n, "Postgres database is", "Postgres databases are"), why)}, nil
	}
	pieces := look.Databases
	if agreed {
		pieces = append(pieces, livedata.Piece{App: whole.App, Name: "the server's users", Kind: whole.Kind, Path: whole.Path})
	}
	states := map[databaseState][]string{}
	for _, database := range pieces {
		target, has := livedata.SavedDatabase(database, know.targets)
		label := database.Path
		if database.Kind == sources.KindPostgresUsers {
			label = database.Name
		}
		state, err := know.state(target, has, func() (bool, error) { return a.postgres.KeptOut(ctx, database) })
		if err != nil {
			return nil, err
		}
		states[state] = append(states[state], label)
	}
	parts := unsaved(states, whyPostgres, "Postgres database is", "Postgres databases are")
	if age := a.now().Sub(look.At); age > time.Hour {
		parts = append(parts, fmt.Sprintf("The Postgres server has not answered for %d hours, so new databases would be missed", int(age.Hours())))
	}
	return parts, nil
}

func (a liveDatabases) starting(since time.Time) bool {
	return since.IsZero() || a.now().Sub(since) < firstLook
}

// savedTargets is what the catalog, the plans and the runs know about backups.
type savedTargets struct {
	targets         []livedata.Target
	planned, backed map[string]bool
}

func (a liveDatabases) saved(ctx context.Context) (savedTargets, error) {
	know := savedTargets{planned: map[string]bool{}, backed: map[string]bool{}}
	var err error
	if know.targets, err = (liveDataCatalog{svc: a.targets}).List(ctx); err != nil {
		return know, fmt.Errorf("read the targets: %w", err)
	}
	plans, err := a.plans.List(ctx, catalogScanLimit)
	if err != nil {
		return know, fmt.Errorf("read the plans: %w", err)
	}
	for _, p := range plans {
		for _, id := range p.TargetIDs {
			know.planned[id] = know.planned[id] || p.Enabled && p.Schedule != ""
		}
	}
	statuses, err := a.runs.ListTargetStatus(ctx, nil)
	if err != nil {
		return know, fmt.Errorf("read the last backups: %w", err)
	}
	for _, s := range statuses {
		know.backed[s.TargetID] = !s.LastSuccessAt.IsZero()
	}
	return know, nil
}

// databaseState is whether a database is saved, or what is in the way.
type databaseState int

const (
	isSaved databaseState = iota
	isUnagreed
	isRefused
	isUnplanned
	isWaiting
)

var (
	whyApp = map[databaseState]string{
		isUnagreed:  "the database in use is not registered for backups yet",
		isRefused:   "somebody took the database in use out of the backups",
		isUnplanned: "no plan with a schedule saves the database in use",
		isWaiting:   "the database in use has never been saved, the next backup is the first",
	}
	whyPostgres = map[databaseState]string{
		isUnagreed:  "not registered for backups yet",
		isRefused:   "somebody took them out of the backups",
		isUnplanned: "in no plan with a schedule",
		isWaiting:   "never saved so far, the next backup is the first",
	}
)

func (k savedTargets) state(target livedata.Target, has bool, keptOut func() (bool, error)) (databaseState, error) {
	switch {
	case !has:
		if out, err := keptOut(); err != nil || !out {
			return isUnagreed, err
		}
		return isRefused, nil
	case !k.planned[target.ID]:
		return isUnplanned, nil
	case !k.backed[target.ID]:
		return isWaiting, nil
	}
	return isSaved, nil
}

// unsaved says for each reason how many are not backed up, and names the first.
func unsaved(states map[databaseState][]string, why map[databaseState]string, one, many string) (parts []string) {
	for state := isUnagreed; state <= isWaiting; state++ {
		labels := slices.Clone(states[state])
		slices.Sort(labels)
		if labels = slices.Compact(labels); len(labels) == 0 {
			continue
		}
		count := len(labels)
		if count > maxAppsInPosture {
			labels = append(labels[:maxAppsInPosture:maxAppsInPosture], fmt.Sprintf("and %d more", count-maxAppsInPosture))
		}
		parts = append(parts, fmt.Sprintf("%d %s not backed up: %s (%s)", count, operatordecision.Plural(count, one, many), why[state], strings.Join(labels, ", ")))
	}
	return parts
}
