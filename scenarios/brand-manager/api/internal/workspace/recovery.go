package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Backups and startup must agree about whether an interrupted write can be
// replayed. Reading the pending record never edits the source library.
func pendingChange(dir string) (doc, bool, error) {
	pending, err := read(filepath.Join(dir, "pending.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	b, ok := pending["brand"].(doc)
	approve, flagOK := pending["approve"].(bool)
	id := filepath.Base(dir)
	if !ok || !flagOK || validateBrand(id, b) != nil {
		return nil, false, fs.ErrInvalid
	}
	current, err := read(filepath.Join(dir, "brand.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	if err := checkReplayRevision(pending, current, b); err != nil {
		return nil, false, err
	}
	return recoverVersion(dir, b, current, approve)
}

func checkReplayRevision(pending, current, b doc) error {
	// A replay may see the original document or the one it published
	// before the interruption. A third draft can share the approval number.
	// Older pending records predate baseRevision and retain the version checks.
	if base, exists := pending["baseRevision"]; exists {
		if !isString(base) {
			return fs.ErrInvalid
		}
		actual := revision(current)
		if actual != base && actual != revision(b) {
			return errChanged
		}
	}
	return nil
}

func recoverVersion(dir string, b, current doc, approve bool) (doc, bool, error) {
	id := filepath.Base(dir)
	previous := 0
	legacy := id
	if current != nil {
		previous = number(current["ver"])
		if previous < 0 {
			return nil, false, fs.ErrInvalid
		}
		if stored := str(current, "legacyId"); stored != "" {
			legacy = stored
		}
	}
	if str(b, "legacyId") != legacy {
		return nil, false, fs.ErrInvalid
	}
	next := number(b["ver"])
	if !approve {
		if next != previous {
			return nil, false, errVersionConflict
		}
		return b, false, nil
	}

	return recoverApproval(dir, b, current, previous, next)
}

func recoverApproval(dir string, b, current doc, previous, next int) (doc, bool, error) {
	// Publication can stop before the immutable version, after it, or after
	// brand.json. Never replace an existing approval or a newer draft.
	alreadyPublished := next == previous && revision(current) == revision(b)
	if next == 0 || (next != previous+1 && !alreadyPublished) {
		return nil, false, errVersionConflict
	}
	existing, err := os.ReadFile(versionFile(dir, next))
	if errors.Is(err, fs.ErrNotExist) && next == previous+1 {
		return b, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	data, err := json.Marshal(b)
	if err != nil {
		return nil, false, err
	}
	if !bytes.Equal(existing, data) {
		return nil, false, errVersionConflict
	}
	return b, true, nil
}
