package folders

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// A folder that takes the place of another one is swapped in by two renames.
// Between them the old folder stands beside its place, outside the stage, so
// that nothing that clears a stage can reach it. It is deleted only once the
// new folder stands complete. In every other case it goes back.

// rename is os.Rename. Tests make it fail, or end the program after it.
var rename = os.Rename

// putBackEvery is the wait between tries to put a folder back. A program that
// has a file open for a moment is the usual reason it does not work at once.
var putBackEvery = 200 * time.Millisecond

const putBackTries = 5

// setAside is where the folder at destination waits while id takes its place.
// The name is not hidden: if it has to stay there, a person can find it.
func setAside(id, destination string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(destination)), "replaced-"+id)
}

// NotPutBack says where a folder is that could not return to its place.
// Nothing deletes it there.
type NotPutBack struct {
	Place, At string
	Err       error
}

func (n *NotPutBack) Error() string {
	return fmt.Sprintf("The folder that was at %s could not be put back at once (%v). If it is not there, it is at %s.", n.Place, n.Err, n.At)
}

func (n *NotPutBack) Unwrap() error { return &Refusal{Reason: ReasonCannotWrite, Detail: n.Error()} }

// PutBack returns the folder that transfer id had set aside to destination,
// unless the new one stands there. It is for a program that starts again and
// does not know whether it was ended between the two renames.
func PutBack(id, destination string) error {
	dir := StageDir(id, destination)
	state, _ := readState(dir)
	if state.stands(dir) {
		return nil
	}
	return putBack(id, state.place(destination))
}

// PlacedAt is where the folder of transfer id stands that destination was given
// for, or empty while it does not. It is for a program that starts again and
// may have ended before it noted that the folder had arrived.
func PlacedAt(id, destination string) string {
	dir := StageDir(id, destination)
	if state, err := readState(dir); err == nil && state.ID == id && state.stands(dir) {
		return state.Final
	}
	return ""
}

func putBack(id, destination string) error {
	destination = filepath.Clean(destination)
	// Agents before this one kept it in the stage.
	for _, at := range []string{setAside(id, destination), filepath.Join(StageDir(id, destination), oldDir)} {
		if !exists(at) {
			continue
		}
		var err error
		for try := range putBackTries {
			if try > 0 {
				time.Sleep(putBackEvery)
			}
			if err = refuseIfThere(destination); err != nil {
				break // Somebody put something there. That stays as well.
			}
			_ = os.Remove(destination) // At most an empty folder.
			if err = rename(at, destination); err == nil {
				syncDir(filepath.Dir(destination))
				break
			}
		}
		if err != nil {
			return &NotPutBack{Place: destination, At: at, Err: err}
		}
	}
	return nil
}

// stands reports whether the new folder is complete in its place. Its files
// leave the stage only by the rename that puts them there, so that is known
// also when the program ended before it wrote Placed.
func (s receiverState) stands(dir string) bool {
	return s.Placed || s.Final != "" && gone(filepath.Join(dir, filesDir)) && exists(s.Final)
}

// place is the destination the stage was made for, or otherwise when there is
// no stage.
func (s receiverState) place(otherwise string) string {
	if s.Destination.Path != "" {
		return s.Destination.Path
	}
	return otherwise
}

func gone(name string) bool {
	_, err := os.Lstat(name)
	return errors.Is(err, os.ErrNotExist)
}

// removeStage clears what is left of transfer id. The folder it was to replace
// goes if the new one stands, and otherwise back to its place.
func removeStage(id, destination string, state receiverState) error {
	dir, destination := StageDir(id, destination), state.place(destination)
	if state.stands(dir) {
		if err := removeTree(setAside(id, destination)); err != nil {
			return err // The stage still tells that it may go.
		}
		return removeTree(dir)
	}
	kept := putBack(id, destination)
	if exists(filepath.Join(dir, oldDir)) {
		return kept
	}
	// Without its state, a stage that is cleared only in part is not taken for
	// one whose files have left it for their place.
	if err := os.Remove(filepath.Join(dir, stateName)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Join(kept, err)
	}
	return errors.Join(kept, removeTree(dir))
}
