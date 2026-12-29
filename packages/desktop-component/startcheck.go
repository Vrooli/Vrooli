package desktopcomponent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"
)

// StartCheckFile is what packaging leaves beside an app package after it tried
// to start the app from it.
const StartCheckFile = "started.json"

// StartCheck says whether an app started from its package and answered, in an
// empty home and with nothing of the computer it was made on.
type StartCheck struct {
	SchemaVersion int `json:"schema_version"`
	// SHA256 is the package that was tried.
	SHA256    string    `json:"sha256"`
	Started   bool      `json:"started"`
	Reason    string    `json:"reason,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

// RequireStarted refuses a staged app that has not been seen to start from
// exactly this package. Nobody may be offered an app that cannot run.
func RequireStarted(stage string, entry Entry) error {
	raw, err := readSmallFile(filepath.Join(stage, StartCheckFile))
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("nobody has seen this app start from its package yet; package it again")
	}
	if err != nil {
		return err
	}
	var check StartCheck
	if err := json.Unmarshal(raw, &check); err != nil {
		return fmt.Errorf("read the start check: %w", err)
	}
	if check.SHA256 != entry.SHA256 {
		return errors.New("the start check is about another package; package the app again")
	}
	if !check.Started {
		return fmt.Errorf("the app did not start from its package: %s", check.Reason)
	}
	return nil
}
