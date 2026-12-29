// Package rebaselineprogress records the effects a root persistent-state
// rebaseline has already completed. It is evidence of progress, never the
// authority to perform one.
package rebaselineprogress

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/fsx"
)

// Version is the progress record's format. A shape change bumps it and updates
// the versioned store descriptor, exactly like any other stored format.
const Version = 1

// Allow a long checkout path even when JSON escapes every character.
const maxRecordBytes = 64 << 10

// Progress records effects already completed; it is never operator
// authority. Incomplete or unreadable evidence cannot establish completion.
type Progress struct {
	Version    int    `json:"version"`
	Candidate  string `json:"candidate_sha256"`
	Watchdog   string `json:"watchdog_sha256"`
	Bundle     string `json:"bundle_sha256,omitempty"`
	SourceRoot string `json:"source_root,omitempty"`
	Complete   bool   `json:"complete"`
}

func Read(path string) (*Progress, error) {
	data, err := fsx.ReadBoundedRegular(path, maxRecordBytes)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p Progress
	if !utf8.Valid(data) || json.Unmarshal(data, &p) != nil || !p.valid() {
		return nil, fmt.Errorf("invalid rebaseline progress at %s; inspect recovery state before continuing", path)
	}
	return &p, nil
}

func (p Progress) valid() bool {
	return p.Version == Version && validDigest(p.Candidate) && validDigest(p.Watchdog) &&
		(p.Bundle == "" || validDigest(p.Bundle)) && utf8.ValidString(p.SourceRoot)
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// Pending returns only unfinished progress. It never authorizes execution.
func Pending(home string) (*Progress, error) {
	state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return nil, err
	}
	progress, err := Read(filepath.Join(state, "root-rebaseline", "progress.json"))
	if err != nil || progress == nil || progress.Complete {
		return nil, err
	}
	return progress, nil
}

func Write(path string, p Progress) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if len(data) > maxRecordBytes || !p.valid() {
		return fmt.Errorf("refuse to write unreadable rebaseline progress at %s", path)
	}
	return config.WriteOwnedFileDurable(path, data, 0o600)
}
