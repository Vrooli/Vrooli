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

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
)

// Version is the progress record's format. A shape change bumps it and updates
// the versioned store descriptor, exactly like any other stored format.
const Version = 1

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
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p Progress
	if len(data) > 4096 || json.Unmarshal(data, &p) != nil || p.Version != Version || !validDigest(p.Candidate) || !validDigest(p.Watchdog) || p.Bundle != "" && !validDigest(p.Bundle) {
		return nil, fmt.Errorf("invalid rebaseline progress at %s; inspect recovery state before continuing", path)
	}
	return &p, nil
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// PendingCandidate resolves the bundle locator recorded by an incomplete
// transition. Progress is evidence, never authority; callers still qualify
// the candidate before performing any operation.
func PendingCandidate(home string) (string, bool, error) {
	state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", false, err
	}
	progress, err := Read(filepath.Join(state, "root-rebaseline", "progress.json"))
	if err != nil || progress == nil || progress.Complete {
		return "", false, err
	}
	if progress.Bundle == "" {
		return "", false, fmt.Errorf("the interrupted transition has no prepared bundle locator; run `make rebaseline` to prepare a new one")
	}
	candidate := filepath.Join(state, "root-rebaseline", "prepared-bundles", progress.Bundle, "vrooli")
	if _, err := os.Stat(candidate); err != nil {
		return "", false, fmt.Errorf("the prepared bundle for the interrupted transition is gone (%v); run `make rebaseline` to prepare a new one", err)
	}
	return candidate, true, nil
}

func Write(path string, p Progress) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return config.WriteOwnedFileDurable(path, data, 0o600)
}
