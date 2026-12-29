// Package appdata looks after what people make with their apps while the apps
// themselves are replaced: it keeps a copy before a new release is tried, puts
// one back, and moves data out of the folders of earlier Vrooli releases. The
// rule that all of it follows is in replace.go.
//
// Every step can be stopped and done again. A copy is made for real, never with
// hard links: databases are written in place, and that would change both.
//
// TestNoFaultLosesAnything breaks every step that changes a disk, two faults
// deep, for every change this package makes. What it does not show:
//   - Reading. A file or folder that cannot be read has tests for single cases
//     only. The rule in the code is isThere: no answer is not a no.
//   - A power cut. The tests end the program, and what it wrote is still there.
//     That everything is flushed before a record names it was only read, never
//     tried by cutting the power.
//   - Windows and macOS. The tests ran on Linux. For Windows the code was only
//     compiled, and folder names are not flushed there (sync_windows.go).
package appdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
)

const (
	// RecordVersion is the format of the small files this package writes.
	RecordVersion = 1
	// TryFile is there while a change to an app is being tried.
	TryFile = "trying.json"
	// SwapFile is there while folders of an app get other names. See Swap.
	SwapFile = "swapping.json"
	// CopySuffix ends the record beside a copy.
	CopySuffix = ".copy.json"
	// CarriedDir has one file for every app whose data left a release folder.
	CarriedDir = ".carried"
	// IncomingPrefix starts every name that is not finished or not wanted any
	// more. Whoever finds one may delete it.
	IncomingPrefix = ".incoming-"

	copyPrefix   = "data-"
	incomingCopy = IncomingPrefix + "copy"
	// MaxRecordBytes bounds each recovery record, including temporary writes.
	MaxRecordBytes = 64 << 10
	lockWait       = 2 * time.Second
)

// ErrBusy means that another program is changing this app right now.
var ErrBusy = errors.New("this app is being changed right now; try again in a moment")

// Store is one app's data and the copies of it.
type Store struct {
	home, app string
	// dir is the app's folder in the apps folder. Copies are kept there.
	dir       string
	appsRoot  string
	disk      disk
	lockWait  time.Duration
	desktop   bool
	authority [32]byte
}

// Open names the places. It touches nothing.
func Open(home, appsRoot, app string) Store {
	return Store{home: home, app: app, dir: filepath.Join(appsRoot, app), appsRoot: appsRoot, disk: realDisk{}, lockWait: lockWait}
}

// Lock admits one change to an app at a time, across programs. Whoever gets it
// finds everything in its place: a swap that was cut off is finished first.
func (s Store) Lock(ctx context.Context) (func(), error) {
	unlock, err := acquire(ctx, filepath.Join(s.appsRoot, ".locks", s.app+".lock"), s.lockWait)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.Ownership(); err != nil {
		unlock()
		return nil, err
	}
	if err := s.finish(); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

// acquire waits a while for whoever has the lock. A computer that is short of
// memory can use up that time before the lock was even tried, so only a lock
// that somebody holds is busy, and any other is tried again with more time.
func acquire(ctx context.Context, path string, wait time.Duration) (func(), error) {
	for ; ; wait *= 2 {
		waiting, cancel := context.WithTimeout(ctx, wait)
		unlock, err := artifactlock.AcquireWithPathContext(waiting, path, func(string) (string, error) { return path, nil })
		ranOut := waiting.Err() != nil
		cancel()
		if err == nil || !ranOut || ctx.Err() != nil {
			return unlock, err
		}
		if held(path) {
			return nil, ErrBusy
		}
	}
}

// held looks without being in the way of another look.
func held(path string) bool {
	file, err := platform.OpenLockFile(path, 0o600)
	if err != nil {
		return false // Trying it again says what is wrong.
	}
	defer file.Close()
	release, err := platform.ReadLockFile(file, true)
	if err == nil {
		release()
	}
	return errors.Is(err, platform.ErrLockUnavailable)
}

func (s Store) path(name string) string { return filepath.Join(s.dir, name) }

func (s Store) write(name string, value any) error { return writeRecord(s.disk, s.path(name), value) }

// Try is on record from before an app is changed until the change is accepted
// or taken back. Finding one later means that the program doing it was stopped.
type Try struct {
	SchemaVersion int `json:"schema_version"`
	// Release is being tried or, with Removing, removed.
	Release    string    `json:"release,omitempty"`
	ReleasedAt time.Time `json:"released_at,omitzero"`
	// Started: the release was started. Whether it answered, and whether
	// somebody used it since, is not on record. Until then nothing but Vrooli
	// has touched the data.
	Started bool `json:"started,omitempty"`
	// WasRunning: the app ran before, so it runs again when this is taken back.
	WasRunning bool `json:"was_running"`
	// Before is the copy of the data that goes back when this is taken back.
	Before string `json:"data_before,omitempty"`
	// SameRelease: only the data changes, so the pointer cannot tell whether
	// it was accepted. It was not as long as this record is there.
	SameRelease bool `json:"same_release,omitempty"`
	// Settled: the data is what the release named by the pointer left.
	Settled bool `json:"settled,omitempty"`
	// Removing: once the pointer is gone there is no way back, only forward.
	Removing   bool     `json:"removing,omitempty"`
	DeleteData bool     `json:"delete_data,omitempty"`
	Removal    *Removal `json:"removal,omitempty"`
	// Wanted is the copy that a person asked for in the place of what is there.
	Wanted string `json:"data_wanted,omitempty"`
}

// Accepted reports whether the change went through.
func (t Try) Accepted(pointer repocontract.AppPointer) bool {
	if t.Removing {
		return pointer.Current == ""
	}
	return pointer.Current == t.Release && !t.SameRelease
}

// ReadTry returns false when nothing is being tried.
func (s Store) ReadTry() (Try, bool, error) {
	var try Try
	err := readRecord(s.path(TryFile), &try)
	if errors.Is(err, fs.ErrNotExist) {
		return Try{}, false, nil
	}
	if err != nil {
		return Try{}, false, fmt.Errorf("read what was being tried: %w", err)
	}
	if err := s.validateTry(try); err != nil {
		return Try{}, false, err
	}
	return try, true, nil
}

func (s Store) WriteTry(try Try) error {
	try.SchemaVersion = RecordVersion
	if err := s.validateTry(try); err != nil {
		return err
	}
	if err := s.disk.Mkdir(s.dir, 0o755); err != nil {
		return err
	}
	return s.write(TryFile, try)
}

func (s Store) EndTry() error { return removeFile(s.disk, s.path(TryFile)) }

// Settle does what a change that was taken back, or a removal that went
// through, means for the data. The caller holds the lock and the app is stopped.
// why is what is known of a release that is taken back: WhySilent and WhyTried
// are for the program that just tried it, WhyCutOff for everybody else.
//
// Being called again is part of it. A copy that a swap has used is no copy any
// more, so a change whose copy is gone is one that was taken back already.
func (s Store) Settle(ctx context.Context, why Why) error {
	if err := s.finish(); err != nil {
		return err
	}
	try, found, err := s.ReadTry()
	if err != nil || !found || try.Settled {
		return err
	}
	pointer, err := repocontract.ReadAppPointer(s.dir, s.app)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	back := ""
	switch accepted := try.Accepted(pointer); {
	case try.Removing && accepted && try.DeleteData:
		if err := s.settleDeletion(ctx, try.Removal); err != nil {
			if errors.Is(err, ErrRemovalChanged) {
				try.Settled = true
				return errors.Join(err, s.WriteTry(try))
			}
			return err
		}
	case try.Removing && accepted:
		back, why = try.Wanted, WhyReplaced
	case try.Removing || accepted:
	case try.Started || try.Wanted != "":
		back = try.Before
	}
	if back != "" {
		if _, found, err = s.copy(back); err == nil && found {
			_, err = s.swapWith(ctx, back, !try.Removing, Left{Release: try.Release, ReleasedAt: try.ReleasedAt, Why: why})
		}
		if err != nil {
			return err
		}
	}
	try.Settled = true
	return s.WriteTry(try)
}

// BeforeStart makes an app's data ready for an ordinary start. An app that is
// being changed must not start in between.
func BeforeStart(ctx context.Context, root, home, app, path string) error {
	// A repository contract that cannot be read keeps no app off, and must not
	// hide a change that was cut off either: then the usual place counts.
	appsRoot := filepath.Join(home, repocontractmeta.ProjectConfigDir, repocontract.HomeKeyApps)
	if contract, err := repocontract.LoadDefault(root); err == nil {
		if appsRoot, err = contract.AppsRoot(home); err != nil {
			return nil // This Vrooli has no apps folder, so nothing is ever added.
		}
	}
	return Open(home, appsRoot, app).beforeStart(ctx, path)
}

func (s Store) beforeStart(ctx context.Context, path string) (err error) {
	if _, _, err := s.Ownership(); err != nil {
		return err
	}
	try, found, err := s.ReadTry()
	if err != nil {
		return err
	}
	from, err := s.leftIn(path)
	if err != nil {
		return err
	}
	cutOff, err := isThere(s.path(SwapFile))
	if err != nil {
		return err
	}
	if (!found || try.Settled) && from == "" && !cutOff {
		return nil
	}
	defer func() {
		if errors.Is(err, syscall.ENOSPC) {
			err = refuseFull
		}
	}()
	unlock, err := s.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.Settle(ctx, WhyCutOff); err != nil {
		return fmt.Errorf("what you made with %s could not be put back: %w", s.app, err)
	}
	return s.CarryOut(ctx, path)
}

func readRecord(path string, into any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxRecordBytes {
		return fmt.Errorf("invalid app record %s", filepath.Base(path))
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxRecordBytes+1))
	if err != nil {
		return err
	}
	if len(data) > MaxRecordBytes {
		return fmt.Errorf("invalid app record %s", filepath.Base(path))
	}
	var header struct {
		Version int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil || header.Version != RecordVersion {
		return errors.Join(errRecord, err)
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

func writeRecord(d disk, path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if len(data) >= MaxRecordBytes {
		return fmt.Errorf("%s exceeds the recovery record limit", filepath.Base(path))
	}
	return d.Write(path, append(data, '\n'))
}
