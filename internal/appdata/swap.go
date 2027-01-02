package appdata

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/vrooli/vrooli/internal/config"
)

// Swap is written down before the first folder gets another name. From then on
// there is one way, forward, and one function that goes it: finish. The first
// attempt, the next one after a fault, and the next start of the app all do the
// same, and find out from the disk what is left to do.
//
// Everything that comes in is whole and on the disk before this is written. So
// finish only renames folders and writes small files. It deletes nothing, and
// gives no folder a name that is taken.
type Swap struct {
	SchemaVersion int `json:"schema_version"`
	// Kept becomes the copy of what is there now.
	Kept Copy `json:"kept"`
	// Also become the copies of folders that somebody made again in between.
	Also []Copy `json:"also,omitempty"`
	// Places are what changes, by the name each has in a copy.
	Places map[string]Place `json:"places"`
	// Uses is a copy that is in place afterwards, and no longer a copy.
	Uses string `json:"uses,omitempty"`
}

// Place is one folder that an app keeps things in.
type Place struct {
	Live string `json:"live"`
	// Waiting gets the name Live. When it is gone, that has happened. There is
	// one for every place, also when nothing comes in: then it is empty.
	Waiting string `json:"waiting"`
	// Linked: a person moved it, perhaps to a disk that can be taken away.
	Linked bool `json:"linked,omitempty"`
}

// swap puts what is in sources, by the name of the place, where the app looks
// for it. What is there now becomes a copy. The caller holds the lock and the
// app is stopped.
func (s Store) swap(ctx context.Context, sources map[string]string, uses string, left Left) (Copy, error) {
	if err := s.finish(); err != nil {
		return Copy{}, err
	}
	places, err := s.places()
	if err != nil {
		return Copy{}, err
	}
	if left.KeptAt.IsZero() {
		// What cannot be read is not known to be the same.
		same, err := sameAs(ctx, places, sources)
		if ctx.Err() != nil {
			return Copy{}, ctx.Err()
		}
		if err == nil && same {
			return Copy{}, s.useUp(uses)
		}
		left.KeptAt = s.NextCopy()
	}
	next := Swap{SchemaVersion: RecordVersion, Uses: uses, Places: map[string]Place{},
		Kept: Copy{SchemaVersion: RecordVersion, Release: left.Release, ReleasedAt: left.ReleasedAt, Why: left.Why, KeptAt: left.KeptAt}}
	if err := s.prepare(ctx, &next, places, sources); err != nil {
		return Copy{}, errors.Join(err, s.tidy())
	}
	if err := s.write(SwapFile, next); err != nil {
		// It may be there all the same. Then it counts, and tidy leaves it alone.
		return Copy{}, errors.Join(err, s.tidy())
	}
	return s.carryOut(next)
}

// prepare does everything that can fail for lack of room or rights, and touches
// nothing that is in use.
func (s Store) prepare(ctx context.Context, next *Swap, places, sources map[string]string) error {
	if err := s.disk.Mkdir(s.path(next.Kept.ID()), 0o755); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(places)) {
		live, coming := places[name], sources[name]
		parent := filepath.Dir(live)
		if err := s.disk.Mkdir(parent, 0o755); err != nil {
			return err
		}
		if near, err := s.canMove(parent, s.dir); err != nil {
			return err
		} else if !near {
			next.Kept.elsewhere(name, live)
		} else if mayChange(live) != nil {
			return mayNotChange(live)
		}
		linked, err := s.linked(live)
		if err != nil {
			return err
		}
		place := Place{Live: live, Waiting: waitingFor(live), Linked: linked}
		if err := s.disk.RemoveAll(place.Waiting); err != nil {
			return err
		}
		comes, err := isThere(coming)
		if err != nil {
			return err
		}
		whole := false // It can go in as it is.
		if comes && next.Uses != "" {
			if whole, err = s.canMove(filepath.Dir(coming), parent); err != nil {
				return err
			}
		}
		if s.desktop && whole {
			// Moving a directory preserves its owner. An older copy made with
			// the creating token's default owner must be rebuilt privately
			// before it can become a verified desktop class root.
			if info, statErr := os.Lstat(coming); statErr != nil ||
				config.VerifyPrivatePath(coming, info, config.PrivatePathPolicy{}) != nil {
				whole = false
			}
		}
		if s.desktop && !whole {
			// A directory moved over an old class root keeps its ACL. Never
			// stage data with the ambient permissions of the parent folder.
			if err := config.EnsurePrivateDirectory(place.Waiting, config.PrivatePathPolicy{}); err != nil {
				return err
			}
		}
		switch {
		case !comes:
			err = s.disk.Mkdir(place.Waiting, 0o700)
		case whole:
			place.Waiting = coming
		default:
			err = errors.Join(notAllowed(copyTree(ctx, s.disk, coming, place.Waiting)), s.disk.SyncTree(place.Waiting))
		}
		if err := errors.Join(err, s.disk.SyncDir(parent)); err != nil {
			return err
		}
		next.Places[name] = place
	}
	return s.disk.SyncDir(s.dir)
}

// finish ends a swap that is on record, whoever began it and however far it
// came. Without one it does nothing.
func (s Store) finish() error {
	next, found, err := s.unfinished()
	if err != nil || !found {
		return err
	}
	if next.Kept.Why == WhySilent {
		next.Kept.Why = WhyCutOff // Time has passed, and somebody may have worked.
	}
	_, err = s.carryOut(next)
	return err
}

func (s Store) unfinished() (Swap, bool, error) {
	var next Swap
	err := readRecord(s.path(SwapFile), &next)
	if errors.Is(err, fs.ErrNotExist) {
		return Swap{}, false, nil
	}
	if err == nil {
		err = s.validateSwap(next)
	}
	return next, err == nil, err
}

// carryOut can be stopped anywhere and called again.
func (s Store) carryOut(next Swap) (Copy, error) {
	fail := func(err error) (Copy, error) {
		return Copy{}, fmt.Errorf("what you made with %s is not in its place yet: %w", s.app, err)
	}
	for _, name := range slices.Sorted(maps.Keys(next.Places)) {
		if err := s.put(&next, name); err != nil {
			return fail(err)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(next.Places)) {
		// Again for those that somebody else renamed and was cut off before this.
		place := next.Places[name]
		if err := s.disk.SyncDir(filepath.Dir(place.Live)); err != nil {
			return fail(err)
		}
	}
	for i, kept := range append([]Copy{next.Kept}, next.Also...) {
		if err := s.recordKept(&kept, next.Places); err != nil {
			return fail(err)
		}
		if i == 0 {
			next.Kept = kept
		}
	}
	if err := s.useUp(next.Uses); err != nil {
		return fail(err)
	}
	if err := removeFile(s.disk, s.path(SwapFile)); err != nil {
		return fail(err)
	}
	return next.Kept, nil
}

// put gives one waiting folder its name, after what has that name is kept.
func (s Store) put(next *Swap, name string) error {
	place := next.Places[name]
	waits, err := isThere(place.Waiting)
	if err != nil {
		return err
	}
	lives, err := isThere(place.Live)
	if err != nil {
		return err
	}
	if !waits {
		if parent, err := isThere(filepath.Dir(place.Live)); err != nil || !lives && (place.Linked || !parent) {
			return errors.Join(err, notConnected(place.Live))
		}
		return nil
	}
	if lives {
		to := s.in(next.Kept, name)
		if taken, err := isThere(to); err != nil {
			return err
		} else if taken {
			if to, err = s.aside(next, name); err != nil {
				return err
			}
		}
		if err := s.move(place.Live, to); err != nil {
			return err
		}
	}
	return s.move(place.Waiting, place.Live)
}

// aside is where something goes that came to lie in the way after the swap
// began. It is on record before it moves.
func (s Store) aside(next *Swap, name string) (string, error) {
	for _, also := range next.Also {
		if taken, err := isThere(s.in(also, name)); err != nil || !taken {
			return s.in(also, name), errors.Join(err, s.disk.Mkdir(s.path(also.ID()), 0o755))
		}
	}
	also := Copy{SchemaVersion: RecordVersion, Release: next.Kept.Release, ReleasedAt: next.Kept.ReleasedAt, Why: WhyMeanwhile, KeptAt: s.NextCopy(), Elsewhere: map[string]string{}}
	for name := range next.Kept.Elsewhere {
		also.elsewhere(name, next.Places[name].Live)
	}
	if err := s.disk.Mkdir(s.path(also.ID()), 0o755); err != nil {
		return "", err
	}
	next.Also = append(next.Also, also)
	return s.in(also, name), s.write(SwapFile, *next)
}

func (s Store) move(from, to string) error {
	if err := s.disk.Rename(from, to); err != nil {
		return err
	}
	return errors.Join(s.disk.SyncDir(filepath.Dir(to)), s.disk.SyncDir(filepath.Dir(from)))
}

// recordKept makes a folder a copy, with what it really holds. What cannot be
// opened is in it all the same, because moving it needed no look inside.
func (s Store) recordKept(kept *Copy, places map[string]Place) error {
	if there, err := isThere(s.path(kept.ID())); err != nil || !there {
		return err // A person deleted it, or it was never needed.
	}
	kept.Bytes, kept.Nothing = 0, true
	for name := range places {
		_ = kept.include(context.Background(), s.in(*kept, name))
	}
	return errors.Join(s.disk.SyncDir(s.path(kept.ID())), s.record(*kept))
}

// useUp marks a copy that is what the app uses now.
func (s Store) useUp(id string) error {
	if id == "" {
		return nil
	}
	used, found, err := s.copy(id)
	if err != nil || !found {
		return err
	}
	used.Why = WhyUsed
	return s.record(used)
}

// tidy clears what was prepared for a copy or a swap that never began.
func (s Store) tidy() error {
	if _, found, err := s.unfinished(); err != nil || found {
		return err
	}
	leftovers := []string{s.path(incomingCopy), s.probe(s.dir), s.probe(s.dir) + "-moved"}
	if places, err := s.places(); err == nil {
		for _, live := range places {
			probe := s.probe(filepath.Dir(live))
			leftovers = append(leftovers, waitingFor(live), probe, probe+"-moved")
		}
	}
	var failures []error
	for _, path := range leftovers {
		if exists(path) {
			failures = append(failures, s.disk.RemoveAll(path))
		}
	}
	folders, err := filepath.Glob(filepath.Join(s.dir, copyPrefix+"*"))
	failures = append(failures, err)
	for _, dir := range folders {
		// Whatever has no record and holds something is left for a person.
		if left, err := os.ReadDir(dir); err == nil && len(left) == 0 && !exists(dir+CopySuffix) {
			failures = append(failures, s.disk.Remove(dir))
		}
	}
	return errors.Join(failures...)
}

// waitingFor lies beside a place, so that it can get its name in one step.
func waitingFor(live string) string {
	return filepath.Join(filepath.Dir(live), IncomingPrefix+filepath.Base(live))
}

func (s Store) linked(live string) (bool, error) {
	paths, err := s.resolve()
	return err == nil && !slices.Contains([]string{paths.DataDir, paths.ConfigDir, paths.StateDir}, live), err
}

// canMove tries whether a name in one folder can become a name in another. It
// cannot when they are on different disks; everything else is a failure.
func (s Store) canMove(from, to string) (bool, error) {
	probe, there := s.probe(from), s.probe(to)+"-moved"
	err := errors.Join(s.disk.Mkdir(probe, 0o700), s.disk.Remove(there))
	if err == nil {
		err = s.disk.Rename(probe, there)
	}
	other := otherDisk(err)
	if other {
		err = nil
	}
	return err == nil && !other, errors.Join(err, s.disk.Remove(probe), s.disk.Remove(there))
}

func (s Store) probe(in string) string { return filepath.Join(in, IncomingPrefix+"probe-"+s.app) }

func sameAs(ctx context.Context, places, sources map[string]string) (bool, error) {
	for name, live := range places {
		if same, err := sameTree(ctx, live, sources[name]); err != nil || !same {
			return false, err
		}
	}
	return true, nil
}

// NextCopy is a moment that no copy has yet, for Left.KeptAt.
func (s Store) NextCopy() time.Time {
	moment := time.Now().UTC().Truncate(time.Millisecond)
	for exists(s.path(idAt(moment))) || exists(s.path(idAt(moment)+CopySuffix)) {
		moment = moment.Add(time.Millisecond)
	}
	return moment
}
