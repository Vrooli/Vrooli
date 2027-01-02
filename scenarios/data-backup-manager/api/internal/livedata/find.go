// Package livedata finds the data that running apps really work on, and sees to
// it that it is backed up.
//
// An app's data can be in two folders: the one of its storage class, and the one
// it gets when it is started (storage.LifecycleDataDir). Backups were asked for
// by the first, which often still exists with old files in it, while the app
// writes to the second. So this package looks into the folder the app is
// started with, and at the databases that running programs have open.
package livedata

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"data-backup-manager/internal/sources"

	"github.com/vrooli/api-core/storage"
)

// Piece is one thing to back up by itself: a live database, or the other files
// of an app's folder.
type Piece struct {
	App  string
	Name string
	Kind sources.SourceKind
	Path string
	// Entry is the storage entry of the app's manifest that the piece belongs
	// to. Empty means the app declares none for it.
	Entry string
	Bytes int64
	// Open means that a program is using the database now.
	Open bool

	folders []string // Where the data of the app can be.
}

// Finder looks for pieces. It reads no contents but the first bytes of files
// that look like databases.
type Finder struct {
	RepoRoot string
	// Inventory lists the apps and their storage entries.
	Inventory func(storage.InventoryOptions) (storage.OwnerInventory, error)
	// OpenFiles lists the files that running programs have open.
	OpenFiles func() ([]string, error)
}

// ErrCannotTell means that this system does not say which files are open.
var ErrCannotTell = errors.New("this system does not say which files are open")

// Found is what Find saw.
type Found struct {
	Pieces []Piece
	// Unread names what it could not look into. Something may be missing there.
	Unread []string

	apps map[string]app
}

// Find lists the pieces of all apps.
func (f Finder) Find(ctx context.Context) (Found, error) {
	if f.RepoRoot == "" {
		return Found{}, errors.New("the folder with the apps is not known")
	}
	platform := storage.NormalizePlatform(runtime.GOOS)
	inventory, err := f.Inventory(storage.InventoryOptions{RepoRoot: f.RepoRoot, Platform: platform})
	if err != nil {
		return Found{}, fmt.Errorf("list apps: %w", err)
	}
	open, err := f.OpenFiles()
	cannotTell := errors.Is(err, ErrCannotTell)
	if err != nil && !cannotTell {
		return Found{}, fmt.Errorf("list open files: %w", err)
	}
	inUse := func(database string) bool {
		if !cannotTell {
			return slices.Contains(open, database)
		}
		// SQLite keeps this file while somebody has the database open.
		_, err := os.Stat(database + "-shm")
		return err == nil
	}
	out := Found{apps: map[string]app{}}
	for _, owner := range inventory.Owners {
		if err := ctx.Err(); err != nil {
			return Found{}, err
		}
		if owner.Kind != storage.OwnerScenario || owner.ID == "" {
			continue
		}
		app, err := f.look(owner, platform)
		if err != nil {
			out.Unread = append(out.Unread, owner.ID)
			continue
		}
		out.apps[app.id] = app
		pieces, unread := app.pieces(open)
		for i := range pieces {
			pieces[i].folders = app.folders
			pieces[i].Open = pieces[i].Kind == sources.KindSQLite && inUse(pieces[i].Path)
		}
		out.Pieces, out.Unread = append(out.Pieces, pieces...), append(out.Unread, unread...)
	}
	return out, nil
}

// app is where one app keeps its data.
type app struct {
	id string
	// folders are all places its data can be in. It is started with the last.
	folders []string
	entries []entry
}

type entry struct {
	name  string
	paths []string
	// again means that the app can make or fetch the data again.
	again bool
}

func (f Finder) look(owner storage.OwnerManifest, platform storage.Platform) (app, error) {
	places := func(e storage.StorageEntry) ([]string, error) {
		paths, err := storage.ResolveOwnerStorageLocations(f.RepoRoot, owner, e, platform, storage.PlatformSeams{})
		for i := range paths {
			paths[i] = realPath(paths[i])
		}
		return paths, err
	}
	folders, err := places(storage.StorageEntry{Name: "data", Kind: "dir", Class: storage.ClassData})
	if err != nil {
		return app{}, err
	}
	a := app{id: owner.ID, folders: folders}
	for _, e := range owner.StorageEntries {
		if e.Class != storage.ClassData {
			continue
		}
		// An entry that cannot be resolved here says nothing about a file here.
		if paths, err := places(e); err == nil {
			a.entries = append(a.entries, entry{name: e.Name, paths: paths, again: e.Regenerable || e.Reacquisition != nil})
		}
	}
	return a, nil
}

// pieces lists the databases one by one, and the other files by the entry they
// belong to. The second list names folders that could not be read.
func (a app) pieces(open []string) (out []Piece, unread []string) {
	folder := a.folders[len(a.folders)-1]
	files := map[string]*Piece{}
	add := func(path string, bytes int64) {
		if e, _ := a.entryOf(path); !e.again {
			out = append(out, Piece{App: a.id, Name: "live-" + a.shortName(path), Kind: sources.KindSQLite, Path: path, Bytes: bytes, Entry: e.name})
		}
	}
	// The function below ends no walk, so there is no error to look at.
	_ = filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil // The app has none yet, or removed it just now.
		case err != nil:
			unread = append(unread, path)
			return nil
		case d.IsDir():
			if e, _ := a.entryOf(path); e.again {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil // Gone since the folder was listed, or nothing to keep.
		}
		if looksLikeDatabase(path) && sources.IsSQLite(path) {
			add(path, info.Size())
			return nil
		}
		e, _ := a.entryOf(path)
		if e.again || sources.BelongsToSQLite(path) {
			return nil
		}
		if files[e.name] == nil {
			name := "live-files"
			at := e.in(folder)
			if at != folder {
				name += "-" + e.name
			}
			files[e.name] = &Piece{App: a.id, Name: name, Kind: sources.KindFilesystem, Path: at, Entry: e.name}
		}
		files[e.name].Bytes += info.Size()
		return nil
	})
	// Whatever folder it is in: what the app has open is what it works on.
	for _, path := range open {
		known := slices.ContainsFunc(out, func(p Piece) bool { return p.Path == path })
		inside := slices.ContainsFunc(a.folders, func(folder string) bool { return within(folder, path) })
		if info, err := os.Stat(path); !known && inside && err == nil && looksLikeDatabase(path) && sources.IsSQLite(path) {
			add(path, info.Size())
		}
	}
	for _, entry := range slices.Sorted(maps.Keys(files)) {
		out = append(out, *files[entry])
	}
	return out, unread
}

// leavesOut tells for the files of one entry what in their folder is not theirs:
// the databases, which are pieces of their own, and what belongs to another
// entry. Somebody may have kept that out of the backups.
func (a app) leavesOut(name string) func(path string, dir bool) bool {
	return func(path string, dir bool) bool {
		e, _ := a.entryOf(path)
		if e.name == name {
			return !dir && sources.BelongsToSQLite(path)
		}
		// On the way to something of the entry a folder is needed.
		return !dir || !slices.ContainsFunc(a.entries, func(e entry) bool {
			return e.name == name && slices.ContainsFunc(e.paths, func(at string) bool { return within(path, at) })
		})
	}
}

// in is where the entry has its data below folder. Undeclared data is anywhere.
func (e entry) in(folder string) string {
	for _, at := range slices.Backward(e.paths) {
		if within(folder, at) {
			return at
		}
	}
	return folder
}

// entryOf is the entry that says most precisely what path is.
func (a app) entryOf(path string) (entry, bool) {
	var best entry
	length := -1
	for _, e := range a.entries {
		for _, at := range e.paths {
			if (at == path || within(at, path)) && len(at) > length {
				best, length = e, len(at)
			}
		}
	}
	return best, length >= 0
}

// shortName is the path below the app's folder, as one word.
func (a app) shortName(path string) string {
	for i, folder := range slices.Backward(a.folders) {
		if below, err := filepath.Rel(folder, path); err == nil && filepath.IsLocal(below) {
			name := strings.NewReplacer("/", "-", `\`, "-", "@", "-", ":", "-").Replace(below)
			if i < len(a.folders)-1 {
				name = "class-" + name // The same file can be in both folders.
			}
			return name
		}
	}
	return filepath.Base(path)
}

func looksLikeDatabase(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	}
	return false
}

func within(folder, path string) bool {
	below, err := filepath.Rel(folder, path)
	return err == nil && below != "." && filepath.IsLocal(below)
}

// realPath follows links, because open files are listed by their real path.
func realPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return filepath.Clean(path)
}
