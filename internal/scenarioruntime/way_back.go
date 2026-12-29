package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
)

var (
	// ErrNoWayBack: no copy from before an upgrade is here.
	ErrNoWayBack = errors.New("there is no copy of the runtime registry from before an upgrade")
	// ErrRegistryOpen: a program still uses the registry.
	ErrRegistryOpen = errors.New("a Vrooli program still uses the runtime registry; nothing was changed")
)

// WayBack is the return to the registry as it was before its last upgrade.
type WayBack struct {
	Path     string    `json:"path"`
	Copy     string    `json:"copy"`
	CopiedAt time.Time `json:"copied_at"`
	From     int       `json:"from_version"`
	To       int       `json:"to_version"`
	// NotInCopy are the apps that have run here only since the copy.
	NotInCopy []string `json:"apps_not_in_copy"`
}

// FindWayBack looks at the registry of a home and at its newest older copy. It
// changes nothing.
func FindWayBack(ctx context.Context, home string) (WayBack, error) {
	path, err := DefaultDBPath(home)
	if err != nil {
		return WayBack{}, err
	}
	return findWayBack(ctx, path)
}

func findWayBack(ctx context.Context, path string) (WayBack, error) {
	back := WayBack{Path: path}
	now, version, err := appsIn(ctx, path)
	if err != nil {
		return WayBack{}, err
	}
	back.From = version
	copies, err := filepath.Glob(path + copyMark + "*")
	if err != nil {
		return WayBack{}, err
	}
	slices.Sort(copies) // the time is in the name
	for _, kept := range slices.Backward(copies) {
		stamp, number, ok := strings.Cut(strings.TrimPrefix(kept, path+copyMark), "-v")
		at, errTime := time.Parse(copyTime, stamp)
		older, errVersion := strconv.Atoi(number)
		if !ok || errTime != nil || errVersion != nil || older >= version {
			continue
		}
		if err := checkCopy(ctx, kept, older); err != nil {
			return WayBack{}, fmt.Errorf("%s: %w", kept, err)
		}
		then, _, err := appsIn(ctx, kept)
		if err != nil {
			return WayBack{}, err
		}
		back.Copy, back.CopiedAt, back.To = kept, at, older
		back.NotInCopy = slices.DeleteFunc(now, func(app string) bool { return slices.Contains(then, app) })
		return back, nil
	}
	return WayBack{}, ErrNoWayBack
}

func appsIn(ctx context.Context, path string) ([]string, int, error) {
	db, err := sql.Open("sqlite", buildReadOnlyDSN(path))
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()
	version, err := readSchemaVersion(ctx, db)
	if err != nil {
		return nil, 0, fmt.Errorf("read %s: %w", path, err)
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT scenario FROM runtime_instances ORDER BY scenario`)
	if err != nil {
		return nil, 0, fmt.Errorf("read the apps in %s: %w", path, err)
	}
	defer rows.Close()
	apps := []string{}
	for rows.Next() {
		var app string
		if err := rows.Scan(&app); err != nil {
			return nil, 0, err
		}
		apps = append(apps, app)
	}
	return apps, version, rows.Err()
}

// RegistryUnused reports ErrRegistryOpen while any program has the registry of a
// home open.
func RegistryUnused(ctx context.Context, home string) error {
	path, err := DefaultDBPath(home)
	if err != nil {
		return err
	}
	return WayBack{Path: path}.Unused(ctx)
}

// Unused reports ErrRegistryOpen while any program has the registry open. SQLite
// lets a database leave its write-ahead mode only when nobody else has it open,
// on every system, and puts all its content into the one file while it does.
func (w WayBack) Unused(ctx context.Context) error {
	db, err := sql.Open("sqlite", "file:"+url.PathEscape(w.Path)+"?_pragma=busy_timeout(500)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode = DELETE`).Scan(&mode); err != nil || mode != "delete" {
		if users := openedBy(w.Path); len(users) > 0 {
			return fmt.Errorf("%w. It is open in: %s", ErrRegistryOpen, strings.Join(users, ", "))
		}
		return errors.Join(ErrRegistryOpen, err)
	}
	return nil
}

// openedBy names the other programs that have a file open, where the system tells.
func openedBy(path string) []string {
	links, _ := filepath.Glob("/proc/[0-9]*/fd/*")
	var users []string
	for _, link := range links {
		if target, err := os.Readlink(link); err != nil || target != path {
			continue
		}
		process := filepath.Dir(filepath.Dir(link))
		if filepath.Base(process) == strconv.Itoa(os.Getpid()) {
			continue
		}
		name, _ := os.ReadFile(filepath.Join(process, "comm")) // #nosec G304 -- procfs.
		user := fmt.Sprintf("%s (%s)", strings.TrimSpace(string(name)), filepath.Base(process))
		if !slices.Contains(users, user) {
			users = append(users, user)
		}
	}
	return users
}

// Take puts the copy in the place of the registry and returns where the newer
// one is kept. At every moment a whole registry is in its place.
func (w WayBack) Take(ctx context.Context) (string, error) {
	release, err := platform.AcquireFileLockContext(ctx, w.Path+".upgrade.lock")
	if err != nil {
		return "", err
	}
	defer release()
	if err := w.Unused(ctx); err != nil {
		return "", err
	}
	for _, rest := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(w.Path + rest); !errors.Is(err, os.ErrNotExist) {
			return "", errors.Join(ErrRegistryOpen, err)
		}
	}
	aside := fmt.Sprintf("%s.set-aside-%s-v%d", w.Path, time.Now().UTC().Format(copyTime), w.From)
	if err := os.Link(w.Path, aside); err != nil {
		return "", fmt.Errorf("set the newer registry aside: %w; nothing was changed", err)
	}
	if err := os.Rename(w.Copy, w.Path); err != nil {
		return "", errors.Join(fmt.Errorf("put the copy in its place: %w; nothing was changed", err), os.Remove(aside))
	}
	return aside, nil
}
