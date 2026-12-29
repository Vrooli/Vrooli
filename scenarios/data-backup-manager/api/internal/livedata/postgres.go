package livedata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"data-backup-manager/internal/sources"
)

// The target that stands for the whole Postgres server. It saves the users
// without their passwords; every database is a part of it. So one decision is
// enough for all of them, and for those that come later.
const (
	PostgresOwner = "postgres"
	PostgresAll   = "databases"
)

// unfinishedDatabase starts the names under which resource-postgres restores.
const unfinishedDatabase = "vrooli_restoring_"

// Postgres registers every database that the server has. The server itself is
// asked, so nobody has to remember a new one.
type Postgres struct {
	Databases func(context.Context) ([]string, error)
	// Apps lists the scenarios; the one a database belongs to owns its target.
	Apps    func() ([]string, error)
	Catalog Catalog
	// Excluded reports whether the operator keeps an item out of the backups.
	Excluded func(ctx context.Context, owner, name string) (bool, error)
	Logger   *log.Logger

	mu   sync.Mutex
	last ServerLook
}

// ServerLook is what Postgres last saw. A zero At means that the server never
// answered since Started.
type ServerLook struct {
	Databases   []Piece
	At, Started time.Time
	Problem     error
}

// Run works until ctx ends.
func (p *Postgres) Run(ctx context.Context) {
	p.mu.Lock()
	p.last.Started = time.Now()
	p.mu.Unlock()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := p.Round(ctx); err != nil && ctx.Err() == nil {
			p.Logger.Printf("postgres: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Last is what Postgres last saw.
func (p *Postgres) Last() ServerLook {
	p.mu.Lock()
	defer p.mu.Unlock()
	look := p.last
	look.Databases = slices.Clone(look.Databases)
	return look
}

// Round asks the server once and registers what is missing, if somebody agreed
// to back the server up. Without that, a computer that has no Postgres is not a
// problem to report.
func (p *Postgres) Round(ctx context.Context) error {
	databases, err := p.find(ctx)
	p.mu.Lock()
	p.last.Problem = err
	if err == nil {
		p.last.Databases, p.last.At = databases, time.Now()
	}
	p.mu.Unlock()
	targets, listErr := p.Catalog.List(ctx)
	if listErr != nil {
		return fmt.Errorf("read the targets: %w", listErr)
	}
	whole, agreed := PostgresServer(targets)
	if !agreed {
		return nil
	}
	if err != nil {
		return err
	}
	for _, piece := range databases {
		if _, has := SavedDatabase(piece, targets); has {
			continue
		}
		if out, err := p.KeptOut(ctx, piece); err != nil {
			return err
		} else if out {
			continue
		}
		if slices.ContainsFunc(targets, func(t Target) bool { return t.App == piece.App && t.Name == piece.Name }) {
			// Registering under a name that is there would change that target.
			sum := sha256.Sum256([]byte(piece.Path))
			piece.Name += "-" + hex.EncodeToString(sum[:4])
		}
		if err := p.Catalog.Add(ctx, piece, whole.ID); err != nil {
			p.Logger.Printf("postgres: %v", err)
			continue
		}
		targets = append(targets, Target{App: piece.App, Name: piece.Name, Kind: piece.Kind, Path: piece.Path, PartOf: whole.ID})
		p.Logger.Printf("postgres: %q is backed up from now on as %s/%s", piece.Path, piece.App, piece.Name)
	}
	return nil
}

// find lists the databases with the app that each one belongs to.
func (p *Postgres) find(ctx context.Context) ([]Piece, error) {
	names, err := p.Databases(ctx)
	if err != nil {
		return nil, err
	}
	apps, err := p.Apps()
	if err != nil {
		return nil, fmt.Errorf("list the scenarios: %w", err)
	}
	var out []Piece
	for _, name := range names {
		if strings.HasPrefix(name, unfinishedDatabase) {
			continue // What is in it comes from a backup.
		}
		piece := Piece{App: PostgresOwner, Name: name, Kind: sources.KindPostgres, Path: name}
		if i := slices.IndexFunc(apps, func(app string) bool { return sources.PostgresDatabaseOf(app) == name }); i >= 0 {
			piece.App, piece.Name = apps[i], "postgres"
		}
		out = append(out, piece)
	}
	return out, nil
}

// KeptOut reports whether somebody decided against a backup of this one, or of
// the whole server.
func (p *Postgres) KeptOut(ctx context.Context, piece Piece) (bool, error) {
	if out, err := p.Catalog.Refused(ctx, piece); err != nil || out {
		return out, err
	}
	if out, err := p.Excluded(ctx, piece.App, piece.Name); err != nil || out {
		return out, err
	}
	return p.Excluded(ctx, PostgresOwner, PostgresAll)
}

// PostgresServer is the target that stands for the whole server, if there is one.
func PostgresServer(targets []Target) (Target, bool) {
	i := slices.IndexFunc(targets, func(t Target) bool {
		return t.App == PostgresOwner && t.Kind == sources.KindPostgresUsers && t.PartOf == ""
	})
	if i < 0 {
		return Target{}, false
	}
	return targets[i], true
}

// SavedDatabase is the target that keeps this database, whoever registered it.
func SavedDatabase(database Piece, targets []Target) (Target, bool) {
	i := slices.IndexFunc(targets, func(t Target) bool { return t.Kind == database.Kind && t.Path == database.Path })
	if i < 0 {
		return Target{}, false
	}
	return targets[i], true
}
