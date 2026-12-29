package appdata

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The rule for what a person made, and the only place that carries it out:
//
// Live data is never overwritten or deleted. It is first renamed into a kept
// copy that says when, by which release and why. A copy that Vrooli made before
// a change, and that nobody worked on since, may be deleted by Vrooli. A copy
// that holds work that is nowhere else is the person's, and only the person
// deletes it.
//
// Updating, going back, finishing a cut-off change, removing, and taking in
// what another computer sent all go through swap (swap.go). Deleting copies is
// a step of its own, for when everything has its place: Prune. Delete is the one
// exception, for a person who asked for exactly that.

// Why says how a kept copy came to be.
type Why string

const (
	// WhyBefore: Vrooli copied it before a change. The app went on with the
	// original.
	WhyBefore Why = "before_change"
	// WhySilent: a release left it that took no request at any moment, and it was
	// taken back at once, so nobody worked with it.
	WhySilent Why = "never_answered"
	// WhyUsed: it is in place again, so it is no copy any more.
	WhyUsed Why = "used"
	// WhyReplaced: a person asked for an older copy in its place.
	WhyReplaced Why = "replaced"
	// WhyTried: a release left it that took requests before it failed, so
	// somebody may have worked with it.
	WhyTried Why = "tried"
	// WhyCutOff: a change was cut off, and somebody may have worked since.
	WhyCutOff Why = "cut_off"
	// WhyMeanwhile: somebody made it while a change was cut off.
	WhyMeanwhile Why = "made_meanwhile"
	// WhyArrived: what another computer sent took its place.
	WhyArrived Why = "arrived"
	// WhyReset: a person asked the app to start with no saved data. The copy
	// is kept until they delete it.
	WhyReset Why = "reset"
)

// Copy is what an app kept until one moment.
type Copy struct {
	SchemaVersion int `json:"schema_version"`
	// Release left it. Empty: the copy that came with Vrooli.
	Release string `json:"release"`
	// ReleasedAt is that release's own date. A later release can read it too.
	ReleasedAt time.Time `json:"released_at,omitzero"`
	Why        Why       `json:"why"`
	KeptAt     time.Time `json:"kept_at"`
	Bytes      uint64    `json:"bytes"`
	// Nothing excludes the storage roots, but counts their empty subfolders.
	Nothing bool `json:"nothing,omitempty"`
	// Elsewhere are the folders that stayed on another disk, beside the place
	// they were in, by the name of that place.
	Elsewhere map[string]string `json:"elsewhere,omitempty"`
}

// ID is the copy's folder name.
func (c Copy) ID() string { return idAt(c.KeptAt) }

func idAt(moment time.Time) string { return fmt.Sprintf("%s%d", copyPrefix, moment.UnixMilli()) }

// Mine reports whether the copy holds work that may be nowhere else. Then only
// a person deletes it. A reason that this program does not know counts too.
func (c Copy) Mine() bool {
	return !c.Nothing && c.Why != WhyBefore && c.Why != WhySilent && c.Why != WhyUsed
}

func (c *Copy) elsewhere(name, live string) {
	if c.Elsewhere == nil {
		c.Elsewhere = map[string]string{}
	}
	c.Elsewhere[name] = fmt.Sprintf("%s-kept-%d", live, c.KeptAt.UnixMilli())
}

// Folder is where a person can look at a copy.
func (s Store) Folder(kept Copy) string {
	if dir := kept.Elsewhere["data"]; dir != "" {
		return dir
	}
	return s.path(kept.ID())
}

// in is where a copy has one place.
func (s Store) in(kept Copy, name string) string {
	if dir := kept.Elsewhere[name]; dir != "" {
		return dir
	}
	return filepath.Join(s.path(kept.ID()), name)
}

// Left says who left what is about to be replaced, and why it is replaced.
type Left struct {
	Release    string
	ReleasedAt time.Time
	Why        Why
	// KeptAt is set by a caller that has the copy's name on record already, see
	// NextCopy. Then there is a copy in any case, also of nothing.
	KeptAt time.Time
}

// Replace puts what is in a folder in the place of what the app keeps. The
// folder has one inside it for each place, as a copy has, and stays as it is.
// It returns the copy of what was there, also of nothing, and the zero one when it
// was the same already. The app must be stopped, and the caller holds the lock.
func (s Store) Replace(ctx context.Context, with string, left Left) (Copy, error) {
	if !isFolder(with) {
		return Copy{}, fmt.Errorf("the copy %q of what you made is not there", filepath.Base(with))
	}
	sources := map[string]string{}
	for _, name := range placeNames {
		sources[name] = filepath.Join(with, name)
	}
	return s.swap(ctx, sources, "", left)
}

// Clear moves what the app keeps into a copy and leaves empty places for a
// fresh start. The app must be stopped, and the caller holds the lock. An
// interruption is finished by the next lock or start.
func (s Store) Clear(ctx context.Context, left Left) (Copy, error) {
	if left.Why == "" {
		left.Why = WhyReset
	}
	return s.swap(ctx, map[string]string{}, "", left)
}

// PutBack is Replace with one of the copies.
func (s Store) PutBack(ctx context.Context, id string, left Left) (Copy, error) {
	return s.swapWith(ctx, id, false, left)
}

// TakeBack is PutBack for a change that is undone. It uses the copy up, so it
// needs no room on the disk.
func (s Store) TakeBack(ctx context.Context, id string, left Left) (Copy, error) {
	return s.swapWith(ctx, id, true, left)
}

func (s Store) swapWith(ctx context.Context, id string, use bool, left Left) (Copy, error) {
	if err := s.finish(); err != nil {
		return Copy{}, err
	}
	kept, found, err := s.copy(id)
	if err != nil {
		return Copy{}, err
	}
	if !found {
		return Copy{}, fmt.Errorf("the copy %q of what you made is not there", id)
	}
	sources, uses := map[string]string{}, ""
	for _, name := range placeNames {
		sources[name] = s.in(kept, name)
	}
	for _, dir := range kept.Elsewhere {
		if !isFolder(dir) && !isFolder(filepath.Dir(dir)) {
			return Copy{}, notConnected(dir)
		}
	}
	if use {
		uses = id
	}
	return s.swap(ctx, sources, uses, left)
}

// Keep copies what the app keeps before a change, and leaves the original in
// use. It fails when the original could not be replaced later, because then the
// change could not be taken back. The app must be stopped.
func (s Store) Keep(ctx context.Context, left Left) (Copy, error) {
	places, err := s.places()
	if err != nil {
		return Copy{}, err
	}
	incoming := s.path(incomingCopy)
	defer s.disk.RemoveAll(incoming)
	if err := errors.Join(s.disk.RemoveAll(incoming), s.disk.Mkdir(incoming, 0o755)); err != nil {
		return Copy{}, err
	}
	for _, live := range places {
		if !exists(live) {
			continue
		}
		if _, err := s.canMove(filepath.Dir(live), filepath.Dir(live)); errors.Is(err, fs.ErrPermission) {
			return Copy{}, mayNotChange(filepath.Dir(live))
		} else if err != nil {
			return Copy{}, err
		}
		if mayChange(live) != nil {
			return Copy{}, mayNotChange(live)
		}
	}
	if err := s.copyPlaces(ctx, places, incoming); err != nil {
		return Copy{}, err
	}
	kept := Copy{SchemaVersion: RecordVersion, Release: left.Release, ReleasedAt: left.ReleasedAt, Why: WhyBefore, KeptAt: left.KeptAt}
	if kept.KeptAt.IsZero() {
		kept.KeptAt = s.NextCopy()
	}
	kept.Nothing = true
	for name := range places {
		if err := kept.include(ctx, filepath.Join(incoming, name)); err != nil {
			return Copy{}, err
		}
	}
	// The record goes first, so that a folder is never there without one.
	if err := s.record(kept); err != nil {
		return Copy{}, err
	}
	if err := s.disk.Rename(incoming, s.path(kept.ID())); err != nil {
		return Copy{}, err
	}
	return kept, s.disk.SyncDir(s.dir)
}

func (c *Copy) include(ctx context.Context, dir string) error {
	size, files, dirs, _, err := survey(ctx, dir)
	c.Bytes += size
	c.Nothing = c.Nothing && files == 0 && dirs <= 1 && err == nil
	return err
}

// copyPlaces copies each place into a folder of its name, onto the disk itself.
func (s Store) copyPlaces(ctx context.Context, places map[string]string, into string) error {
	for name, dir := range places {
		if !exists(dir) {
			continue
		}
		if err := copyTree(ctx, s.disk, dir, filepath.Join(into, name)); err != nil {
			return notAllowed(err)
		}
	}
	return s.disk.SyncTree(into)
}

func (s Store) record(kept Copy) error { return s.write(kept.ID()+CopySuffix, kept) }

// records are all copies with a record and a folder.
func (s Store) records() ([]Copy, error) {
	paths, err := filepath.Glob(filepath.Join(s.dir, copyPrefix+"*"+CopySuffix))
	if err != nil {
		return nil, err
	}
	var copies []Copy
	for _, path := range paths {
		var kept Copy
		if err := readRecord(path, &kept); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		if err := s.validateCopy(kept, strings.TrimSuffix(filepath.Base(path), CopySuffix)); err != nil {
			return nil, err
		}
		if exists(s.path(kept.ID())) {
			copies = append(copies, kept)
		}
	}
	slices.SortFunc(copies, func(a, b Copy) int { return b.KeptAt.Compare(a.KeptAt) })
	return copies, nil
}

// Copies lists the whole copies, the newest first. While a swap is cut off, the
// two that it is about are not whole.
func (s Store) Copies() ([]Copy, error) {
	copies, err := s.records()
	if err != nil {
		return nil, err
	}
	next, found, err := s.unfinished()
	return slices.DeleteFunc(copies, func(kept Copy) bool {
		return kept.Why == WhyUsed || found && (kept.ID() == next.Uses || kept.ID() == next.Kept.ID())
	}), err
}

func (s Store) copy(id string) (Copy, bool, error) {
	copies, err := s.records()
	for _, kept := range copies {
		if kept.ID() == id && kept.Why != WhyUsed {
			return kept, true, err
		}
	}
	return Copy{}, false, err
}

// Leave gives a copy that Vrooli made for a change to the person, because the
// change can't be taken back now. Nothing there or no copy is fine.
func (s Store) Leave(id string) error {
	kept, found, err := s.copy(id)
	if err != nil || !found || kept.Mine() {
		return err
	}
	kept.Why = WhyCutOff
	return s.record(kept)
}

// MayUse refuses a copy that could not be put in place, because this user may
// not read all of it.
func (s Store) MayUse(ctx context.Context, id string) error {
	_, err := s.CopyLocations(ctx, id)
	return err
}

// CopyLocations measures the copy that would be put back, class by class.
// The live directory sizes and the total in an old receipt do not tell us
// how much scratch space is required on each destination volume today.
func (s Store) CopyLocations(ctx context.Context, id string) ([]Location, error) {
	kept, found, err := s.copy(id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errRecord
	}
	var locations []Location
	for _, name := range placeNames {
		dir := s.in(kept, name)
		size, files, dirs, _, err := survey(ctx, dir)
		if err != nil {
			return nil, closedTo(err)
		}
		locations = append(locations, Location{Class: name, Path: dir, Bytes: size, Files: files, Directories: dirs})
	}
	return locations, nil
}

// MayDrop refuses what could only be deleted in part.
func (s Store) MayDrop(id string) error {
	kept, err := s.recordedCopy(id)
	if err != nil {
		return err
	}
	for _, dir := range kept.Elsewhere {
		if !isFolder(filepath.Dir(dir)) {
			return notConnected(dir)
		}
		if err := mayDelete(dir); err != nil {
			return err
		}
	}
	return mayDelete(s.path(id))
}

// MayDelete is MayDrop for everything the app stored and every copy of it.
func (s Store) MayDelete() error {
	stored, err := s.stored()
	if err != nil {
		return err
	}
	for _, dir := range stored {
		if isLink(dir) && !isFolder(dir) {
			return notConnected(dir)
		}
		if err := mayDelete(leadsTo(dir)); err != nil {
			return err
		}
	}
	copies, err := s.records()
	for _, kept := range copies {
		err = errors.Join(err, s.MayDrop(kept.ID()))
	}
	return err
}

func mayDelete(dir string) error {
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !entry.IsDir() {
			return err
		}
		return mayChange(path)
	})
	return closedTo(err)
}

// Drop deletes one copy. For one that is Mine a person has to have asked.
func (s Store) Drop(id string) error {
	if err := s.MayDrop(id); err != nil {
		return err
	}
	kept, err := s.recordedCopy(id)
	if err != nil {
		return err
	}
	for _, dir := range kept.Elsewhere {
		if err := discard(s.disk, dir); err != nil {
			return err
		}
	}
	// The record goes last. It says where the rest is.
	if err := discard(s.disk, s.path(id)); err != nil {
		return err
	}
	return removeFile(s.disk, s.path(id+CopySuffix))
}

// Prune deletes the copies that Vrooli made for itself and that have no use any
// more. Of each release only the newest counts, and keep decides about that
// one. It never deletes a copy that is a person's, and nothing at all while a
// swap is cut off.
func (s Store) Prune(keep func(Copy) bool) error {
	if _, found, err := s.unfinished(); err != nil || found {
		return err
	}
	records, err := filepath.Glob(filepath.Join(s.dir, copyPrefix+"*"+CopySuffix))
	if err != nil {
		return err
	}
	copies, err := s.records()
	if err != nil {
		return err
	}
	var failures []error
	for _, path := range records {
		// A record without its copy: something stopped in between.
		if id := strings.TrimSuffix(filepath.Base(path), CopySuffix); !exists(s.path(id)) {
			failures = append(failures, unlessRefused(s.Drop(id)))
		}
	}
	seen := map[string]bool{}
	for _, kept := range copies {
		if kept.Mine() {
			continue
		}
		if kept.Why == WhyBefore && !seen[kept.Release] && keep(kept) {
			seen[kept.Release] = true
			continue
		}
		failures = append(failures, unlessRefused(s.Drop(kept.ID())))
	}
	return errors.Join(append(failures, s.tidy())...)
}

// unlessRefused lets a copy wait that is on a disk that is not there, or that
// this user may not delete.
func unlessRefused(err error) error {
	if errors.As(err, new(Refusal)) {
		return nil
	}
	return err
}

// Delete deletes everything the app stored and every copy of it, for a person
// who asked for that. What a place leads to on another disk goes too. What links
// inside a place lead to stays, see Look.Outside. Its keys are in Secrets
// Manager.
func (s Store) Delete() error {
	if err := s.MayDelete(); err != nil {
		return err
	}
	stored, err := s.stored()
	failures := []error{err}
	for _, dir := range stored {
		if isLink(dir) {
			real, err := filepath.EvalSymlinks(dir)
			if err == nil {
				err = s.emptyFolder(real)
			}
			if err != nil {
				failures = append(failures, err) // The link stays: it says where the rest is.
				continue
			}
		}
		failures = append(failures, s.disk.RemoveAll(dir))
	}
	copies, err := s.records()
	failures = append(failures, err)
	for _, kept := range copies {
		failures = append(failures, s.Drop(kept.ID()))
	}
	return errors.Join(failures...)
}

func (s Store) stored() ([]string, error) {
	paths, err := s.resolve()
	return []string{paths.DataDir, paths.ConfigDir, paths.StateDir, paths.CacheDir, paths.LogsDir}, err
}

// emptyFolder leaves the folder itself, which may be a whole disk.
func (s Store) emptyFolder(dir string) error {
	entries, err := os.ReadDir(dir)
	for _, entry := range entries {
		err = errors.Join(err, s.disk.RemoveAll(filepath.Join(dir, entry.Name())))
	}
	return err
}
