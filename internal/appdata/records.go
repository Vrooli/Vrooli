package appdata

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

// Recovery runs after an interruption, sometimes on newer software. Validate
// records before deriving any path or taking a destructive step from them.
var errRecord = errors.New("invalid saved app transaction. The files have been left in place")

func validCopyID(id string) bool {
	millis, err := strconv.ParseInt(strings.TrimPrefix(id, copyPrefix), 10, 64)
	return err == nil && idAt(time.UnixMilli(millis)) == id
}

func (s Store) validateTry(t Try) error {
	// A handover holds a data-only transaction while no release runs.
	if t == (Try{SchemaVersion: RecordVersion, SameRelease: true, Settled: t.Settled}) {
		return nil
	}
	if t.SchemaVersion != RecordVersion || !repocontract.IsAppRelease(t.Release) ||
		t.Before != "" && !validCopyID(t.Before) || t.Wanted != "" && !validCopyID(t.Wanted) ||
		t.DeleteData && (!t.Removing || t.Wanted != "") ||
		t.Removal != nil && (!t.Removing || !t.Removal.valid(t.Release)) ||
		s.desktop && t.Removing && t.Removal == nil ||
		t.Removing && (t.Started || t.SameRelease || t.Before != "") {
		return errRecord
	}
	return nil
}

func (s Store) validateCopy(c Copy, id string) error {
	if c.SchemaVersion != RecordVersion || c.KeptAt.IsZero() || c.ID() != id {
		return errRecord
	}
	if len(c.Elsewhere) == 0 {
		return nil
	}
	var places map[string]string
	if s.desktop {
		var err error
		places, err = s.places()
		if err != nil {
			return err
		}
	}
	for name, dir := range c.Elsewhere {
		suffix := fmt.Sprintf("-kept-%d", c.KeptAt.UnixMilli())
		if !slices.Contains(placeNames, name) || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir ||
			!strings.HasSuffix(dir, suffix) || s.desktop && dir != places[name]+suffix {
			return errRecord
		}
	}
	return nil
}

func (s Store) recordedCopy(id string) (Copy, error) {
	if !validCopyID(id) {
		return Copy{}, errRecord
	}
	var c Copy
	if err := readRecord(s.path(id+CopySuffix), &c); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// A completed deletion can be retried. An unrecorded directory
			// with the same name is never evidence of a copy.
			if _, statErr := os.Lstat(s.path(id)); errors.Is(statErr, fs.ErrNotExist) {
				return Copy{}, nil
			}
		}
		return Copy{}, err
	}
	return c, s.validateCopy(c, id)
}

func (s Store) validateSwap(next Swap) error {
	if next.SchemaVersion != RecordVersion || len(next.Places) != len(placeNames) || next.Uses != "" && !validCopyID(next.Uses) {
		return errRecord
	}
	for _, kept := range append([]Copy{next.Kept}, next.Also...) {
		if err := s.validateCopy(kept, kept.ID()); err != nil {
			return err
		}
	}
	var places map[string]string
	if s.desktop {
		var err error
		places, err = s.places()
		if err != nil {
			return err
		}
	}
	for _, name := range placeNames {
		p := next.Places[name]
		if !filepath.IsAbs(p.Live) || filepath.Clean(p.Live) != p.Live || s.desktop && (p.Live != places[name] || p.Linked) {
			return errRecord
		}
		if p.Waiting != waitingFor(p.Live) {
			if next.Uses == "" {
				return errRecord
			}
			used, err := s.recordedCopy(next.Uses)
			if err != nil || used.ID() != next.Uses || p.Waiting != s.in(used, name) {
				return errors.Join(errRecord, err)
			}
		}
	}
	return nil
}
