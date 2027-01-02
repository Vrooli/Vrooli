package appdata

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/vrooli/api-core/storage"
)

// Refusal is a reason to leave everything as it is, written for a person.
type Refusal string

func (r Refusal) Error() string { return string(r) }

const refuseFull = Refusal("The disk is full, so an earlier change to this app is not finished. Make 50 MB of room, then start the app again.")

func notConnected(path string) error {
	return Refusal(fmt.Sprintf("What this app keeps lies on another disk, and that is not there now (%s). Connect it first.", path))
}

// closedTo says which file or folder kept Vrooli out.
func closedTo(err error) error {
	var at *fs.PathError
	if !errors.As(err, &at) {
		return err
	}
	return Refusal(fmt.Sprintf("Vrooli can't open %s, and this app keeps things there. Give yourself access to it, then try again.", at.Path))
}

// notAllowed is closedTo for work that can also fail in other ways.
func notAllowed(err error) error {
	if errors.Is(err, fs.ErrPermission) {
		return closedTo(err)
	}
	return err
}

func mayNotChange(dir string) error {
	return Refusal(fmt.Sprintf("Vrooli may not change the folder %s, so it could not put back what you made. Give yourself access to it, then try again.", dir))
}

var placeNames = []string{"config", "data", "state"}

// places are the folders that hold what a person made, by the name they have in
// a copy. Caches and logs come back by themselves.
//
// A person may have moved such a folder to another disk and left a link. Then
// the place is where the link leads. One that is not there now is refused,
// because it would look as if nothing had ever been made.
func (s Store) places() (map[string]string, error) {
	paths, err := s.resolve()
	if err != nil {
		return nil, err
	}
	places := map[string]string{"data": paths.DataDir, "config": paths.ConfigDir, "state": paths.StateDir}
	for name, dir := range places {
		if places[name], err = s.real(dir); err != nil {
			return nil, err
		}
	}
	return places, nil
}

func (s Store) resolve() (storage.Paths, error) {
	cfg := storage.ResolverConfig{UserHomeDir: func() (string, error) { return s.home, nil }}
	if s.desktop {
		// The child starts without the parent environment. Resolve the same
		// account's class paths for admission, backup and removal.
		cfg.EnvGet = func(string) string { return "" }
	}
	resolver, err := storage.NewResolver(cfg)
	if err != nil {
		return storage.Paths{}, err
	}
	return resolver.Resolve(storage.Options{ScenarioID: s.app})
}

func (s Store) real(dir string) (string, error) {
	// A link further up that leads nowhere hides the folder just as well.
	for up := dir; up != s.home && up != filepath.Dir(up); up = filepath.Dir(up) {
		if isLink(up) && !isFolder(up) {
			return "", notConnected(up)
		}
	}
	if !isLink(dir) {
		return dir, nil
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if !sameDisk(real, filepath.Dir(real)) {
		return "", Refusal(fmt.Sprintf("What this app keeps fills a whole disk (%s), so it could not be put back if something goes wrong. Move it into a folder on that disk first.", real))
	}
	return real, nil
}

// Look says what an app keeps, before anything is done to it.
type Look struct {
	// Locations lists real backing paths for a volume-by-volume estimate.
	// They stay internal and are never serialized into a review.
	Locations []Location `json:"-"`
	Bytes     uint64
	// Nothing excludes the storage roots themselves. An empty folder
	// created inside a storage root is still something to preserve.
	Nothing bool
	// Linked are the places that a person moved elsewhere. They count as the
	// app's own: they are copied, put back and deleted like the others.
	Linked []string
	// Outside is what links inside those places lead to. It is never copied, put
	// back or deleted.
	Outside []string
}

type Location struct {
	Class, Path        string
	Bytes              uint64
	Files, Directories int
}

// Look answers from names and sizes. A running app may change them meanwhile.
// It refuses when something there could not be copied and put back.
func (s Store) Look(ctx context.Context) (Look, error) {
	places, err := s.places()
	if err != nil {
		return Look{}, err
	}
	paths, err := s.resolve()
	if err != nil {
		return Look{}, err
	}
	look := Look{Nothing: true}
	for _, dir := range []string{paths.DataDir, paths.ConfigDir, paths.StateDir} {
		if isLink(dir) {
			real, err := s.real(dir)
			if err != nil {
				return Look{}, err
			}
			look.Linked = append(look.Linked, real)
		}
	}
	for _, class := range placeNames {
		dir := places[class]
		size, files, dirs, links, err := survey(ctx, dir)
		if err != nil {
			return Look{}, closedTo(err)
		}
		if mayChange(dir) != nil {
			return Look{}, mayNotChange(dir)
		}
		look.Locations = append(look.Locations, Location{Class: class, Path: dir, Bytes: size, Files: files, Directories: dirs})
		look.Bytes += size
		look.Nothing = look.Nothing && files == 0 && dirs <= 1
		for _, link := range links {
			if to := leadsTo(link); !within(to, places) && !slices.Contains(look.Outside, to) {
				look.Outside = append(look.Outside, to)
			}
		}
	}
	slices.Sort(look.Outside)
	return look, nil
}

// survey counts what is in a tree. Links are files here, and named. It goes on
// past what this user may not open, and returns the first of those as an error
// beside what it did count.
func survey(ctx context.Context, dir string) (size uint64, files, dirs int, links []string, err error) {
	var closed error
	note := func(err error) error {
		// A running app deletes files while this looks.
		if closed == nil && !errors.Is(err, fs.ErrNotExist) {
			closed = err
		}
		return ctx.Err()
	}
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return note(err)
		}
		if entry.IsDir() {
			dirs++
			return ctx.Err()
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			links = append(links, path)
		} else if !entry.Type().IsRegular() {
			return nil
		}
		files++
		info, err := entry.Info()
		if err != nil {
			return note(err)
		}
		if info.Mode().IsRegular() {
			if info.Size() < 0 || uint64(info.Size()) > math.MaxUint64-size {
				return Refusal("The saved data is too large to measure.")
			}
			size += uint64(info.Size())
			return note(mayRead(path))
		}
		return ctx.Err()
	})
	return size, files, dirs, links, cmp.Or(err, closed)
}

// leadsTo is where a link ends, also when nothing is there.
func leadsTo(link string) string {
	if real, err := filepath.EvalSymlinks(link); err == nil {
		return real
	}
	to, err := os.Readlink(link)
	if err != nil {
		return link
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(link), to)
	}
	return filepath.Clean(to)
}

func within(path string, places map[string]string) bool {
	for _, dir := range places {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
		}
		if inner, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(inner) {
			return true
		}
	}
	return false
}

// sameTree reports whether two folders hold the same files with the same
// contents. A folder that is not there is an empty one. Times and permissions
// do not count: nobody makes those.
func sameTree(ctx context.Context, a, b string) (bool, error) {
	left, err := readDir(a)
	if err != nil {
		return false, err
	}
	right, err := readDir(b)
	if err != nil || len(left) != len(right) {
		return false, err
	}
	for i, one := range left {
		other := right[i]
		if one.Name() != other.Name() || one.Type() != other.Type() {
			return false, nil
		}
		from, to := filepath.Join(a, one.Name()), filepath.Join(b, one.Name())
		same := true
		switch {
		case one.IsDir():
			same, err = sameTree(ctx, from, to)
		case one.Type()&fs.ModeSymlink != 0:
			same, err = sameLink(from, to)
		default:
			same, err = sameFile(ctx, from, to)
		}
		if err != nil || !same {
			return false, err
		}
	}
	return true, ctx.Err()
}

// readDir leaves out what belongs to a running program, as copyTree does.
func readDir(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return slices.DeleteFunc(entries, func(entry fs.DirEntry) bool {
		return !entry.IsDir() && !entry.Type().IsRegular() && entry.Type()&fs.ModeSymlink == 0
	}), err
}

func sameLink(a, b string) (bool, error) {
	one, err := os.Readlink(a)
	if err != nil {
		return false, err
	}
	two, err := os.Readlink(b)
	return one == two, err
}

func sameFile(ctx context.Context, a, b string) (bool, error) {
	left, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer left.Close()
	right, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer right.Close()
	one, two := make([]byte, 1<<17), make([]byte, 1<<17)
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		n, errLeft := io.ReadFull(left, one)
		m, errRight := io.ReadFull(right, two)
		if !bytes.Equal(one[:n], two[:m]) {
			return false, nil
		}
		if errLeft != nil || errRight != nil {
			for _, err := range []error{errLeft, errRight} {
				if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
					return false, err
				}
			}
			return true, nil
		}
	}
}

func isLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return path != "" && err == nil && info.IsDir()
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
