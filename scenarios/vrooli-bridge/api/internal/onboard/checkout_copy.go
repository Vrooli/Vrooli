package onboard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/vrooli/api-core/storage"
)

// checkoutCopies keeps a copy of the files a ship sends. Agents change this
// checkout all day, and a ship takes minutes: programs built from the checkout
// and files sent from it would not belong together. Both come from the copy.
//
// The copy is kept, so the next ship writes only what changed and Go finds what
// it compiled before under the same path. Another one exists only while two
// ships run at the same time.
type checkoutCopies struct {
	dir   string
	mu    sync.Mutex
	taken map[int]bool
}

// ResolveCopyDir returns where the copies of the checkout stay. They can be made
// again at any time, so they are cache: no backup needs them.
func ResolveCopyDir() (string, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return "", fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("vrooli-bridge")
	if err != nil {
		return "", fmt.Errorf("resolve vrooli-bridge storage namespace: %w", err)
	}
	path, err := resolver.Path(storage.Options{ScenarioID: scenarioID}, storage.ClassCache, filepath.Join("checkout", "1"))
	if err != nil {
		return "", fmt.Errorf("resolve the folder for copies of the checkout: %w", err)
	}
	return filepath.Dir(path), nil
}

// take hands out a copy that no other ship uses, until release is called.
func (c *checkoutCopies) take() (dir string, release func(), err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 1
	for c.taken[n] {
		n++
	}
	dir = filepath.Join(c.dir, strconv.Itoa(n))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, fmt.Errorf("keep a copy of the checkout: %w", err)
	}
	// What go list reports about a package has its links resolved.
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return "", nil, fmt.Errorf("keep a copy of the checkout: %w", err)
	}
	if c.taken == nil {
		c.taken = map[int]bool{}
	}
	c.taken[n] = true
	return dir, sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if n > 1 {
			_ = os.RemoveAll(dir)
		}
		delete(c.taken, n)
	}), nil
}

// copyCheckout makes to consist of exactly these files as they are in from. A
// file that is gone there is gone in the copy too.
func copyCheckout(ctx context.Context, from, to string, files []string) error {
	if err := keepOnly(to, files); err != nil {
		return fmt.Errorf("clear the copy of the checkout: %w", err)
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := copyFile(filepath.Join(from, file), filepath.Join(to, file)); err != nil {
			return fmt.Errorf("copy %s: %w", file, err)
		}
	}
	return nil
}

func keepOnly(dir string, files []string) error {
	keep := make(map[string]bool, len(files))
	for _, file := range files {
		keep[filepath.Join(dir, file)] = true
	}
	var dirs []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir():
			dirs = append(dirs, path)
			return nil
		case keep[path]:
			return nil
		}
		return os.Remove(path)
	})
	for i := len(dirs) - 1; i > 0; i-- { // the deepest first, never dir itself
		_ = os.Remove(dirs[i]) // stays when something is in it
	}
	return err
}

// copyFile brings one file up to date and writes only when it differs, by its
// content and not by its date.
func copyFile(from, to string) error {
	info, link, content, err := readSettled(from)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.Remove(to); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	if err != nil {
		return err
	}
	if have, haveLink, haveContent, err := readEntry(to); err == nil && have.Mode() == info.Mode() &&
		haveLink == link && bytes.Equal(haveContent, content) {
		return nil
	}
	if err := os.Remove(to); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		return os.Symlink(link, to)
	case info.IsDir(): // a repository inside this one is listed by its folder
		return os.MkdirAll(to, 0o700)
	case !info.Mode().IsRegular():
		return nil
	}
	if err := os.WriteFile(to, content, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(to, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}

// readSettled reads a file again when it was written to in the meantime, so
// that half of a file is not taken for the whole.
func readSettled(path string) (info os.FileInfo, link string, content []byte, err error) {
	for range 5 {
		if info, link, content, err = readEntry(path); err != nil {
			return nil, "", nil, err
		}
		after, err := os.Lstat(path)
		if err == nil && after.Mode() == info.Mode() && after.Size() == info.Size() && after.ModTime().Equal(info.ModTime()) {
			break
		}
	}
	return info, link, content, nil
}

func readEntry(path string) (info os.FileInfo, link string, content []byte, err error) {
	if info, err = os.Lstat(path); err != nil {
		return nil, "", nil, err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		link, err = os.Readlink(path)
	case info.Mode().IsRegular():
		content, err = os.ReadFile(path)
	}
	return info, link, content, err
}
