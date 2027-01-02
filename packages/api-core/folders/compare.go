package folders

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// Difference is one way a folder does not match its manifest.
type Difference struct {
	Path string `json:"path"`
	// missing, extra, contents, kind, target or mode.
	What string `json:"what"`
}

const maxDifferences = 100

// Compare reads folder against the manifest a scan left in workDir, file by
// file, and returns the first differences. An empty result means the folder is
// the one that was scanned.
func Compare(ctx context.Context, folder, workDir string, d Description) ([]Difference, error) {
	return compare(ctx, folder, workDir, d, runtime.GOOS != "windows")
}

// CompareOn is Compare for a folder that was just written to a disk of
// unknown kind. Permissions only count where the disk can hold them.
func CompareOn(ctx context.Context, folder, workDir string, d Description) ([]Difference, error) {
	return compare(ctx, folder, workDir, d, keepsModes(filepath.Dir(folder)))
}

func keepsModes(dir string) bool {
	probe, err := os.CreateTemp(dir, stagePrefix+"probe-")
	if err != nil {
		return true // A strict comparison never hides a difference.
	}
	defer os.Remove(probe.Name())
	defer probe.Close()
	for _, mode := range []fs.FileMode{0o640, 0o701} {
		if probe.Chmod(mode) != nil {
			return false
		}
		if info, err := probe.Stat(); err != nil || info.Mode().Perm() != mode {
			return false
		}
	}
	return true
}

func compare(ctx context.Context, folder, workDir string, d Description, modes bool) ([]Difference, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, refuse(ReasonMissing, "%v", err)
	}
	defer root.Close()
	manifest, err := os.Open(filepath.Join(workDir, manifestName))
	if err != nil {
		return nil, refuse(ReasonMissing, "%v", err)
	}
	defer manifest.Close()

	var found []Difference
	differ := func(name, what string) error {
		found = append(found, Difference{Path: name, What: what})
		if len(found) == maxDifferences {
			return errStop
		}
		return nil
	}
	buffer := make([]byte, 1<<20)
	var matched int64
	err = eachEntry(manifest, 0, d.ManifestBytes, func(_ int64, e Entry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.FromSlash(e.Path)
		info, err := root.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			return differ(e.Path, "missing")
		}
		if err != nil {
			return refuse(ReasonCannotRead, "%s: %v", e.Path, err)
		}
		matched++
		switch e.Kind {
		case KindLink:
			target, err := root.Readlink(name)
			if err != nil || filepath.ToSlash(target) != e.Target {
				return differ(e.Path, "target")
			}
			return nil
		case KindDir:
			if !info.IsDir() {
				return differ(e.Path, "kind")
			}
		case KindFile:
			if !info.Mode().IsRegular() {
				return differ(e.Path, "kind")
			}
			file, err := root.Open(name)
			if err != nil {
				return refuse(ReasonCannotRead, "%s: %v", e.Path, err)
			}
			size, sum, err := hashReader(ctx, file, buffer)
			_ = file.Close()
			if err != nil {
				return err
			}
			if size != e.Size || sum != e.SHA256 {
				return differ(e.Path, "contents")
			}
		}
		if modes && uint32(info.Mode().Perm()) != e.Mode {
			return differ(e.Path, "mode")
		}
		return nil
	})
	if err != nil || len(found) > 0 {
		return found, err
	}
	var present int64
	err = fs.WalkDir(root.FS(), ".", func(name string, item fs.DirEntry, err error) error {
		if err != nil {
			return refuse(ReasonCannotRead, "%s: %v", name, err)
		}
		if item.IsDir() && halfArrived(name) {
			return fs.SkipDir
		}
		if name != "." && !isMark(name) {
			present++
		}
		return ctx.Err()
	})
	if err == nil && present > matched {
		found = append(found, Difference{What: "extra"})
	}
	return found, err
}
