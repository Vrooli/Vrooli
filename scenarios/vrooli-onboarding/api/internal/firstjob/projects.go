package firstjob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	lookDepth   = 4
	lookFolders = 6000
	lookTime    = 1500 * time.Millisecond
	showCount   = 12
)

// Project is a folder of a person that can say whether it works.
type Project struct {
	// ID is the folder as seen from the home folder.
	ID, Name string
	Changed  time.Time
	path     string
	kit      toolkit
}

// Projects finds projects in a home folder. It never leaves that folder, follows
// no links, and stops when it looked long enough.
type Projects struct {
	Home string
	// Skip are folders that are not a person's own project, such as Vrooli itself.
	Skip []string
	Now  func() time.Time
}

// ErrProject says that a named folder is not a project we can run.
var ErrProject = errors.New("this is not a project with tests in your home folder")

// Find lists projects, the last changed first.
func (p Projects) Find(ctx context.Context) []Project {
	ctx, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()
	type folder struct {
		path  string
		depth int
	}
	var found []Project
	queue := []folder{{p.Home, 0}}
	for looked := 0; len(queue) > 0 && looked < lookFolders && ctx.Err() == nil; looked++ {
		now := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(now.path)
		if err != nil {
			continue
		}
		if now.depth > 0 && isRepository(entries) {
			if project, err := p.read(now.path); err == nil {
				found = append(found, project)
			}
			continue // A project in a project is part of it.
		}
		if now.depth == lookDepth {
			continue
		}
		for _, entry := range entries {
			// A link is not a folder here, so it is never followed.
			if path := filepath.Join(now.path, entry.Name()); entry.IsDir() && !p.skips(path, entry.Name(), now.depth) {
				queue = append(queue, folder{path, now.depth + 1})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b Project) int { return b.Changed.Compare(a.Changed) })
	return found[:min(showCount, len(found))]
}

func (p Projects) skips(path, name string, depth int) bool {
	return strings.HasPrefix(name, ".") || slices.Contains(kits.Skip, name) || slices.Contains(p.Skip, path) ||
		(depth == 0 && slices.Contains(kits.AskFirst[runtime.GOOS], name))
}

func isRepository(entries []os.DirEntry) bool {
	return slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == ".git" && entry.IsDir() })
}

// Open returns one project by its id. The folder must really be inside the home
// folder, also after every link in its path is followed.
func (p Projects) Open(id string) (Project, error) {
	if p.Home == "" || id == "" || !filepath.IsLocal(id) || id != filepath.Clean(id) {
		return Project{}, ErrProject
	}
	path := p.Home
	for depth, name := range strings.Split(id, string(filepath.Separator)) {
		path = filepath.Join(path, name)
		if p.skips(path, name, depth) {
			return Project{}, ErrProject
		}
	}
	home, err := filepath.EvalSymlinks(p.Home)
	if err != nil {
		return Project{}, ErrProject
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Project{}, ErrProject
	}
	if inside, err := filepath.Rel(home, real); err != nil || inside == "." || !filepath.IsLocal(inside) || inside != filepath.Clean(id) {
		return Project{}, ErrProject
	}
	entries, err := os.ReadDir(path)
	if err != nil || !isRepository(entries) {
		return Project{}, ErrProject
	}
	return p.read(path)
}

func (p Projects) read(path string) (Project, error) {
	id, err := filepath.Rel(p.Home, path)
	if err != nil {
		return Project{}, err
	}
	for _, kit := range kits.Toolkits {
		if fits, command := kit.fits(path); fits {
			kit.Command = command
			return Project{ID: id, Name: filepath.Base(path), Changed: lastChange(path), path: path, kit: kit}, nil
		}
	}
	return Project{}, ErrProject
}

func (k toolkit) fits(path string) (bool, []string) {
	has := func(name string) bool {
		info, err := os.Lstat(filepath.Join(path, name))
		return err == nil && (info.Mode().IsRegular() || info.IsDir())
	}
	if !has(k.File) && !slices.ContainsFunc(k.Also, has) {
		return false, nil
	}
	if len(k.Folder) > 0 && !slices.ContainsFunc(k.Folder, has) {
		return false, nil
	}
	if k.Script != "" && !hasScript(filepath.Join(path, k.File), k.Script) {
		return false, nil
	}
	// Pick the same tool before and after the work even with stale lockfiles.
	for _, lock := range slices.Sorted(maps.Keys(k.Locks)) {
		if has(lock) {
			return true, k.Locks[lock]
		}
	}
	return true, k.Command
}

// noTests is what a new package file says before anybody wrote a test.
const noTests = "no test specified"

func hasScript(file, name string) bool {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return false
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	var said struct {
		Scripts map[string]string `json:"scripts"`
	}
	return json.Unmarshal(data, &said) == nil && said.Scripts[name] != "" && !strings.Contains(said.Scripts[name], noTests)
}

// lastChange looks at what every commit, checkout and add touches. Reading every
// file would take too long.
func lastChange(path string) time.Time {
	var last time.Time
	for _, name := range []string{".", ".git/index", ".git/HEAD", ".git/logs/HEAD"} {
		if info, err := os.Lstat(filepath.Join(path, name)); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

// ago says when something changed the way a person says it.
func ago(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC) }
	switch days := int(day(now).Sub(day(at)).Hours() / 24); {
	case days <= 0:
		return "Changed today."
	case days == 1:
		return "Changed yesterday."
	case days < 7:
		return "Changed on " + at.Weekday().String() + "."
	case at.Year() == now.Year():
		return fmt.Sprintf("Changed on %d %s.", at.Day(), at.Month())
	default:
		return fmt.Sprintf("Changed in %s %d.", at.Month(), at.Year())
	}
}
