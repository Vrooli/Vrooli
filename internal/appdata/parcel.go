package appdata

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/vrooli/api-core/folders"
	repocontract "github.com/vrooli/repo-contract-go"
)

const (
	// ParcelsDir holds what apps keep while it travels to another computer. It
	// is not among an app's copies, because those are deleted by other rules.
	ParcelsDir = ".parcels"
	arrivedDir = ".arrived"
	parcelFile = "parcel.json"
)

const (
	refuseLinks     = Refusal("Part of what this app keeps lies in another place on this computer, behind a link, and would be lost on the way.")
	refuseChanged   = Refusal("Something in this app changed while it was copied. Try again.")
	refuseNotHere   = Refusal("The copy did not arrive.")
	refuseNotWhole  = Refusal("The copy did not arrive whole.")
	refuseOutside   = Refusal("This folder is not one that another computer sent.")
	refuseOwnThings = Refusal("This app already keeps things of its own there, and they would be lost. Remove it there with everything it keeps, then move it again.")
	refuseRoom      = Refusal("There is not enough room on the disk for the copy.")
)

// Parcel is a whole copy of what an app keeps, on its way to another computer.
type Parcel struct {
	Folder string `json:"folder"`
	// Digest is the same on every computer for the same names and contents.
	Digest string `json:"digest"`
	Bytes  uint64 `json:"bytes"`
}

// parcelRecord is the last parcel of an app on this computer. It tells an old
// copy, which a parcel may replace, from things that were made here.
type parcelRecord struct {
	SchemaVersion int    `json:"schema_version"`
	Key           string `json:"key"`
	Parcel        Parcel `json:"parcel"`
	// Taken says that the parcel came in here, and was not handed over.
	Taken bool `json:"taken,omitempty"`
	// Before is the digest of what was there when the parcel was to be put in its
	// place. Whoever was cut off before that finds it again.
	Before string `json:"before,omitempty"`
}

// ArrivedDir is where a parcel from another computer is put on this one.
func ArrivedDir(appsRoot string) string { return filepath.Join(appsRoot, ParcelsDir, arrivedDir) }

func (s Store) parcelPath(name string) string {
	return filepath.Join(s.appsRoot, ParcelsDir, s.app, name)
}

func (s Store) parcelRecord() (parcelRecord, error) {
	var last parcelRecord
	err := readRecord(s.parcelPath(parcelFile), &last)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return last, err
}

func (s Store) recordParcel(last parcelRecord) error {
	if err := s.disk.Mkdir(s.parcelPath(""), 0o755); err != nil {
		return err
	}
	last.SchemaVersion = RecordVersion
	return writeRecord(s.disk, s.parcelPath(parcelFile), last)
}

// HandOver copies what the app keeps. The same key gives the same parcel again.
// When something was saved since, the answer has the digest of now and no
// folder, and nothing is copied. With done the move is over: the answer has the
// digest of now, and the copy is deleted.
//
// atRest says whether the app stands still. No start begins while this runs.
func (s Store) HandOver(ctx context.Context, key string, done bool, atRest func() error) (Parcel, error) {
	unlock, err := s.hold(ctx, atRest)
	if err != nil {
		return Parcel{}, err
	}
	defer unlock()
	last, err := s.parcelRecord()
	if err != nil {
		return Parcel{}, err
	}
	now, _, err := s.keeps(ctx)
	if err != nil {
		return Parcel{}, err
	}
	same := !last.Taken && last.Parcel.Digest == now
	switch {
	case done:
		if !last.Taken && last.Key == key {
			err = s.dropParcels()
		}
		return Parcel{Digest: now}, errors.Join(err, s.EndTry())
	case last.Key == key && !last.Taken && !same:
		return Parcel{Digest: now}, s.EndTry()
	case same && isFolder(last.Parcel.Folder):
		last.Key = key
		return last.Parcel, errors.Join(s.recordParcel(last), s.EndTry())
	}
	parcel, err := s.pack(ctx, key, now)
	if err == nil {
		err = atRest()
	}
	if err == nil {
		err = s.recordParcel(parcelRecord{Key: key, Parcel: parcel})
	}
	if err = errors.Join(plainRoom(err), s.EndTry()); err != nil {
		return Parcel{}, err
	}
	return parcel, nil
}

func (s Store) pack(ctx context.Context, key, digest string) (Parcel, error) {
	places, err := s.places()
	if err != nil {
		return Parcel{}, err
	}
	id := sha256.Sum256([]byte(key))
	name := hex.EncodeToString(id[:8])
	// The old one goes first: there may be no room for both.
	if err := s.dropParcels(); err != nil {
		return Parcel{}, err
	}
	incoming := s.parcelPath(incomingCopy)
	defer s.disk.RemoveAll(incoming)
	if err := s.disk.Mkdir(incoming, 0o755); err != nil {
		return Parcel{}, err
	}
	if err := s.copyPlaces(ctx, places, incoming); err != nil {
		return Parcel{}, err
	}
	copied, size, err := weigh(ctx, s.inside(incoming, places))
	if err != nil {
		return Parcel{}, err
	}
	if copied != digest {
		return Parcel{}, refuseChanged
	}
	if err := s.disk.Rename(incoming, s.parcelPath(name)); err != nil {
		return Parcel{}, err
	}
	return Parcel{Folder: s.parcelPath(name), Digest: digest, Bytes: size}, s.disk.SyncDir(s.parcelPath(""))
}

// dropParcels deletes the app's parcels here. The record stays: it knows what
// once left.
func (s Store) dropParcels() error {
	entries, err := os.ReadDir(s.parcelPath(""))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, entry := range entries {
		if entry.IsDir() {
			err = errors.Join(err, s.disk.RemoveAll(s.parcelPath(entry.Name())))
		}
	}
	return err
}

// TakeIn puts a parcel in its place. Things that were made here are never
// replaced: only a copy that left from here or came in here, as long as nobody
// changed it. What was there before stays as a copy, and the parcel is deleted.
// arrivals are the folders in which parcels arrive; a parcel from anywhere else
// is refused.
func (s Store) TakeIn(ctx context.Context, parcel Parcel, key string, arrivals []string, atRest func() error) error {
	unlock, err := s.hold(ctx, atRest)
	if err != nil {
		return err
	}
	defer unlock()
	left, err := s.mayTakeIn(ctx, parcel, key, arrivals)
	if err == nil && left != nil {
		err = atRest()
	}
	if err != nil {
		return errors.Join(err, s.EndTry())
	}
	if left == nil {
		return errors.Join(s.EndTry(), s.dropArrived(parcel.Folder, arrivals))
	}
	kept, err := s.Replace(ctx, parcel.Folder, *left)
	if err != nil {
		return errors.Join(plainRoom(err), s.EndTry())
	}
	if now, _, err := s.keeps(ctx); err != nil || now != parcel.Digest {
		if err == nil {
			err = errors.New("what was put in its place is not what arrived")
		}
		if kept.Why != "" {
			_, back := s.TakeBack(context.WithoutCancel(ctx), kept.ID(), Left{Why: WhyCutOff})
			err = errors.Join(err, back)
		}
		return errors.Join(err, s.EndTry())
	}
	if err := s.EndTry(); err != nil {
		return err
	}
	if kept.Nothing {
		err = s.Drop(kept.ID())
	}
	return errors.Join(err, s.dropArrived(parcel.Folder, arrivals))
}

// dropArrived deletes a parcel that is in its place. It may be gone already.
func (s Store) dropArrived(folder string, arrivals []string) error {
	if arrivedIn(folder, arrivals) != nil {
		return nil
	}
	return s.disk.RemoveAll(folder)
}

// mayTakeIn refuses what must not be put in place. It says who left what is there
// now, or nil when the parcel is in its place already.
func (s Store) mayTakeIn(ctx context.Context, parcel Parcel, key string, arrivals []string) (*Left, error) {
	now, empty, err := s.keeps(ctx)
	if err != nil {
		return nil, err
	}
	last, err := s.parcelRecord()
	if err != nil {
		return nil, err
	}
	if last.Taken && last.Key == key && now == parcel.Digest {
		return nil, nil
	}
	if err := arrivedIn(parcel.Folder, arrivals); err != nil {
		return nil, err
	}
	places, err := s.places()
	if err != nil {
		return nil, err
	}
	arrived, _, err := weigh(ctx, s.inside(parcel.Folder, places))
	if err != nil {
		return nil, err
	}
	if arrived != parcel.Digest {
		return nil, refuseNotWhole
	}
	if !empty && now != last.Parcel.Digest && now != last.Before {
		return nil, refuseOwnThings
	}
	pointer, err := repocontract.ReadAppPointer(s.dir, s.app)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	// On record first: whoever is cut off in the middle may do it again.
	if err := s.recordParcel(parcelRecord{Key: key, Parcel: parcel, Taken: true, Before: now}); err != nil {
		return nil, err
	}
	return &Left{Release: pointer.Current, Why: WhyArrived}, nil
}

// arrivedIn refuses a folder that is not beneath one of the arrivals, also when
// a link makes it look so.
func arrivedIn(folder string, arrivals []string) error {
	if !filepath.IsAbs(folder) {
		return refuseOutside
	}
	real, err := filepath.EvalSymlinks(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return refuseNotHere
	}
	if err != nil {
		return err
	}
	if !isFolder(real) {
		return refuseNotHere
	}
	for _, place := range arrivals {
		if place, err = filepath.EvalSymlinks(place); err != nil {
			continue
		}
		if inner, err := filepath.Rel(place, real); err == nil && inner != "." && filepath.IsLocal(inner) {
			return nil
		}
	}
	return refuseOutside
}

// hold admits one change, and puts it on record so that every ordinary start
// waits for the lock. See BeforeStart.
func (s Store) hold(ctx context.Context, atRest func() error) (func(), error) {
	unlock, err := s.Lock(ctx)
	if err != nil {
		return nil, err
	}
	give := func(err error) (func(), error) {
		unlock()
		return nil, err
	}
	if err := atRest(); err != nil {
		return give(err)
	}
	try, found, err := s.ReadTry()
	if err != nil {
		return give(err)
	}
	if found {
		// Only a change of the data alone can be finished here. The rest of an
		// update belongs to whoever adds and updates apps.
		if !try.SameRelease || try.Removing || try.WasRunning {
			return give(ErrBusy)
		}
		if err := errors.Join(s.Settle(ctx, WhyCutOff), s.EndTry()); err != nil {
			return give(err)
		}
	}
	if err := s.WriteTry(Try{SameRelease: true}); err != nil {
		return give(err)
	}
	// Again, now that no new start gets past the record.
	if err := atRest(); err != nil {
		return give(errors.Join(err, s.EndTry()))
	}
	return unlock, nil
}

func (s Store) keeps(ctx context.Context) (digest string, empty bool, err error) {
	places, err := s.places()
	if err != nil {
		return "", false, err
	}
	if digest, _, err = weigh(ctx, places); err != nil {
		return "", false, notAllowed(err)
	}
	nothing, _, err := weigh(ctx, nil)
	return digest, digest == nothing, err
}

func (s Store) inside(folder string, places map[string]string) map[string]string {
	found := map[string]string{}
	for name := range places {
		found[name] = filepath.Join(folder, name)
	}
	return found
}

// weigh reads every file and gives one digest for all places. A place that is
// not there, or has nothing in it, counts for nothing.
func weigh(ctx context.Context, places map[string]string) (string, uint64, error) {
	sum, total := sha256.New(), uint64(0)
	for _, name := range slices.Sorted(maps.Keys(places)) {
		info, err := os.Lstat(places[name])
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", 0, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", 0, refuseLinks
		}
		if entries, err := os.ReadDir(places[name]); err != nil {
			return "", 0, err
		} else if len(entries) == 0 {
			continue
		}
		found, left, err := scan(ctx, places[name])
		if err != nil {
			return "", 0, err
		}
		if left.Count > int64(len(left.First)) || slices.ContainsFunc(left.First, func(one folders.LeftOut) bool { return strings.HasPrefix(one.Why, "link") }) {
			return "", 0, refuseLinks
		}
		total += uint64(max(found.Bytes, 0))
		fmt.Fprintf(sum, "%s\x00%s\x00", name, found.Contents)
	}
	return hex.EncodeToString(sum.Sum(nil)), total, nil
}

func scan(ctx context.Context, folder string) (folders.Description, folders.LeftOutList, error) {
	work, err := os.MkdirTemp("", "vrooli-parcel-")
	if err != nil {
		return folders.Description{}, folders.LeftOutList{}, err
	}
	defer os.RemoveAll(work)
	return folders.Scan(ctx, folder, work)
}

func plainRoom(err error) error {
	if errors.Is(err, syscall.ENOSPC) {
		return refuseRoom
	}
	return err
}
