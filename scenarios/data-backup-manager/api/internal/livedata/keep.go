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

// every is how long a new app's database waits at most until it is a part of
// the backups.
const every = 15 * time.Minute

// Target is what is registered for backups.
type Target struct {
	ID, App, Name string
	Kind          sources.SourceKind
	Path          string
	// PartOf is set for the targets that Keeper made.
	PartOf string
}

// Undeclared is the name of the target for what no storage entry of an app
// mentions.
const Undeclared = "live-data"

// Catalog holds the targets.
type Catalog interface {
	List(ctx context.Context) ([]Target, error)
	// Add registers a piece as a part of a target, so that it goes to the same
	// places, or as one of its own if partOf is empty.
	Add(ctx context.Context, piece Piece, partOf string) error
	// Refused reports whether somebody took this piece out of the backups.
	Refused(ctx context.Context, piece Piece) (bool, error)
}

// Keeper registers every live piece of an app whose data is registered. Whoever
// agreed to back that up meant the data the app works with. Nothing is taken out
// of the catalog: the old folders and their backups stay.
type Keeper struct {
	Finder  Finder
	Catalog Catalog
	Logger  *log.Logger

	mu      sync.Mutex
	started time.Time
	found   Found
	looked  time.Time
	problem error
}

// Look is what Keeper last saw. A zero At means that it never could look since
// Started.
type Look struct {
	Open        []Piece // The databases that apps had open.
	Unread      []string
	At, Started time.Time
	Problem     error
}

// Run works until ctx ends.
func (k *Keeper) Run(ctx context.Context) {
	k.mu.Lock()
	k.started = time.Now()
	k.mu.Unlock()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := k.Round(ctx); err != nil && ctx.Err() == nil {
			k.Logger.Printf("live data: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Round looks once and registers what is missing.
func (k *Keeper) Round(ctx context.Context) error {
	found, err := k.Finder.Find(ctx)
	k.mu.Lock()
	k.problem = err
	if err == nil {
		k.found, k.looked = found, time.Now()
	}
	k.mu.Unlock()
	if err != nil {
		return err
	}
	targets, err := k.Catalog.List(ctx)
	if err != nil {
		return fmt.Errorf("read the targets: %w", err)
	}
	for _, piece := range found.Pieces {
		if _, has := targetOf(piece, targets); has {
			continue
		}
		whole, ok := wholeOf(piece, targets)
		if !ok {
			continue // Its entry proposes it, or Strangers does.
		}
		if slices.ContainsFunc(targets, func(t Target) bool { return t.App == piece.App && t.Name == piece.Name }) {
			// "a/b.db" and "a-b.db" get the same name.
			sum := sha256.Sum256([]byte(piece.Path))
			piece.Name += "-" + hex.EncodeToString(sum[:4])
		}
		if refused, err := k.Catalog.Refused(ctx, piece); err != nil {
			return err
		} else if refused {
			continue
		}
		if err := k.Catalog.Add(ctx, piece, whole.ID); err != nil {
			k.Logger.Printf("live data: %v", err)
			continue
		}
		targets = append(targets, Target{App: piece.App, Name: piece.Name, Kind: piece.Kind, Path: piece.Path, PartOf: whole.ID})
		k.Logger.Printf("live data: %s/%s (%s, %d MB) is backed up from now on, wherever %s is", piece.App, piece.Name, piece.Path, piece.Bytes>>20, whole.Name)
	}
	return nil
}

// Last is what Keeper last saw.
func (k *Keeper) Last() Look {
	k.mu.Lock()
	defer k.mu.Unlock()
	return Look{
		Open:   slices.DeleteFunc(slices.Clone(k.found.Pieces), func(p Piece) bool { return !p.Open }),
		Unread: k.found.Unread, At: k.looked, Started: k.started, Problem: k.problem,
	}
}

// LeavesOut tells what a backup of the files of one entry must not contain. It
// looks first if it has not yet: without knowing the entries, anything could.
func (k *Keeper) LeavesOut(ctx context.Context, app, entry string) (func(path string, dir bool) bool, error) {
	if k.Last().At.IsZero() {
		if err := k.Round(ctx); err != nil {
			return nil, err
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	a, known := k.found.apps[app]
	if !known {
		return nil, fmt.Errorf("the storage entries of %s are not known, so its files cannot be told apart", app)
	}
	return a.leavesOut(entry), nil
}

// Strangers lists the data folders of apps whose live data nobody registered,
// and no storage entry proposes. A folder is as large as what is live in it.
func (k *Keeper) Strangers(targets []Target) []Piece {
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []Piece
	for _, p := range k.found.Pieces {
		if _, known := wholeOf(p, targets); known || p.Entry != "" {
			continue
		}
		if i := slices.IndexFunc(out, func(o Piece) bool { return o.App == p.App }); i >= 0 {
			out[i].Bytes += p.Bytes
			continue
		}
		out = append(out, Piece{App: p.App, Name: Undeclared, Kind: sources.KindFilesystem, Path: p.folders[len(p.folders)-1], Bytes: p.Bytes})
	}
	return out
}

// Saved is the target that keeps this very database, if there is one. A folder
// around it does not count: a plain copy of a database in use can be torn.
func Saved(database Piece, targets []Target) (Target, bool) {
	return targetOf(database, targets)
}

func targetOf(piece Piece, targets []Target) (Target, bool) {
	i := slices.IndexFunc(targets, func(t Target) bool {
		path := realPath(t.Path)
		if piece.Kind == sources.KindFilesystem {
			if t.PartOf != "" { // It has the files of one entry only.
				whole := slices.IndexFunc(targets, func(w Target) bool { return w.ID == t.PartOf })
				return path == piece.Path && whole >= 0 && targets[whole].Name == piece.Entry
			}
			return t.App == piece.App && t.Kind == piece.Kind && (path == piece.Path || within(path, piece.Path))
		}
		return t.Kind == piece.Kind && path == piece.Path
	})
	if i < 0 {
		return Target{}, false
	}
	return targets[i], true
}

// wholeOf is the target that a piece belongs to: the one of its storage entry. A
// database that no entry mentions goes with the first target for something in the
// folders of the app's data. Whoever has yet to agree to an entry, or to files
// nobody described, is not passed over: there is no target then.
func wholeOf(piece Piece, targets []Target) (Target, bool) {
	own := slices.DeleteFunc(slices.Clone(targets), func(t Target) bool { return t.App != piece.App || t.PartOf != "" })
	if i := slices.IndexFunc(own, func(t Target) bool { return t.Name == piece.Entry }); i >= 0 {
		return own[i], true
	}
	if piece.Entry != "" || piece.Kind != sources.KindSQLite {
		return Target{}, false
	}
	slices.SortStableFunc(own, func(a, b Target) int { return strings.Compare(a.Name, b.Name) })
	i := slices.IndexFunc(own, func(t Target) bool {
		path := realPath(t.Path)
		return slices.ContainsFunc(piece.folders, func(folder string) bool { return folder == path || within(folder, path) })
	})
	if i < 0 {
		return Target{}, false
	}
	return own[i], true
}
