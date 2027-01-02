package folders

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// AlreadyHome is why a folder was left out that the other side has whole.
const AlreadyHome = "already_home"

// sameMoment is how far a file's time of change may lag behind the clock.
const sameMoment = 100 * time.Millisecond

// MadeByTransfer reports whether a transfer made this folder and it still
// carries the mark of that.
func MadeByTransfer(folder string) bool { return markOf(folder) != "" }

// ManifestIn is the list a Scan wrote into workDir.
func ManifestIn(workDir string) string { return filepath.Join(workDir, manifestName) }

// Unchanged reports whether folder is still exactly what a Scan that began at
// since wrote into manifest. It reads no contents: the system's own time of
// change tells about those, and programs cannot set it. Any doubt is a no, and
// so is a system that keeps no such time.
func Unchanged(ctx context.Context, folder, manifest string, since time.Time) bool {
	file, err := os.Open(manifest)
	if err != nil {
		return false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false
	}
	known := map[string]Entry{}
	if err := eachEntry(file, 0, info.Size(), func(_ int64, e Entry) error {
		known[e.Path] = e
		return nil
	}); err != nil {
		return false
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return false
	}
	defer root.Close()
	changed := errors.New("changed")
	err = fs.WalkDir(root.FS(), ".", func(name string, item fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			return err
		case name == "." || isMark(name):
			return nil
		}
		about, err := item.Info()
		if err != nil {
			return err
		}
		e, ok := known[name]
		delete(known, name)
		switch {
		case about.IsDir():
			ok = ok && e.Kind == KindDir
		case about.Mode()&fs.ModeSymlink != 0:
			target, err := root.Readlink(filepath.FromSlash(name))
			if err != nil {
				return err
			}
			if target = filepath.ToSlash(target); !ok && CheckLink(runtime.GOOS, name, target) != nil {
				return nil // It has never been part of what travels.
			}
			ok = ok && e.Kind == KindLink && e.Target == target
		case about.Mode().IsRegular():
			at, told := changedAt(about)
			ok = ok && e.Kind == KindFile && e.Size == about.Size() && e.ModTime == about.ModTime().UnixNano() && told && at.Before(since.Add(-sameMoment))
		default:
			return nil
		}
		if !ok {
			return changed
		}
		return nil
	})
	return err == nil && len(known) == 0
}
