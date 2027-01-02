package clifreshness

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	platformgo "github.com/vrooli/platform-go"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/config"
)

// A computer without Go can't build its own vrooli. It was given one ready
// built, together with its files, so that program is right for them and runs as
// it is. Blocking it would block every changing command there for good.

// runsAsGiven says so for this program, when the build context failed with err.
// Files that hold a build of their own, or the receipt of one, were not given
// one: Go was there, and only this process doesn't see it, as under cron or a
// service. In a git checkout somebody may be changing the files, so
// there one line says that this program doesn't contain those changes.
func runsAsGiven(err error, root string, stderr io.Writer) bool {
	if !errors.Is(err, exec.ErrNotFound) || !given(root) {
		return false
	}
	if _, err := os.Lstat(filepath.Join(root, ".git")); err == nil {
		_, _ = fmt.Fprintf(stderr, "vrooli: Go was not found, so this runs without your changes in %s.\n", root)
	}
	return true
}

// given says that this computer never built its own vrooli and can't.
func given(root string) bool {
	if !withoutGo() {
		return false
	}
	local := LocalCLIPath(root)
	for _, trace := range []string{local, buildinfo.VersionedBuildReceiptPath(local)} {
		if _, err := os.Lstat(trace); !errors.Is(err, os.ErrNotExist) {
			return false
		}
	}
	return true
}

// GivenApart says that this computer was given a vrooli and files that don't
// belong together, as after a sending that broke off.
func GivenApart(root string) bool {
	if !given(root) {
		return false
	}
	together, err := builtFrom(root)
	return err == nil && !together
}

var builtFrom = buildinfo.BuiltFrom

var usualFolders = platformgo.DefaultPathEntries

// withoutGo is certain only when every place where Go could be was looked at
// and holds nothing of that name. exec.LookPath is not enough: it calls a Go
// that can't be started, or a dead link to one, "not found" too. Such a Go is
// broken, and that is for somebody to mend.
func withoutGo() bool {
	home, err := config.HomeDir()
	if err != nil {
		return false
	}
	vrooliHome, err := config.VrooliHome()
	if err != nil {
		return false
	}
	places := []string{filepath.Join(vrooliHome, "opt", "go")}
	dirs := append(filepath.SplitList(os.Getenv("PATH")), filepath.Join(vrooliHome, "bin"))
	for _, dir := range append(dirs, usualFolders(runtime.GOOS, home, os.Getenv("LOCALAPPDATA"))...) {
		places = append(places, filepath.Join(dir, "go"), filepath.Join(dir, "go.exe"))
	}
	if root := os.Getenv("GOROOT"); root != "" {
		places = append(places, root)
	}
	for _, place := range places {
		if _, err := os.Lstat(place); !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return false
		}
	}
	return true
}
