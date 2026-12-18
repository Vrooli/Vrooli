package opencodeversion

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// PaneBinding records which native OpenCode session an attributed terminal
// pane launched. OpenCode keeps every session in one shared store, so a
// directory and a creation time cannot tell two panes in the same project
// apart. OpenCode 2 lets the launcher choose the session id up front (see
// Capabilities.SessionPreselect); the launcher writes that id here, and the
// capture side binds the pane to it by identity instead of by inference.
type PaneBinding struct {
	NativeSessionID string    `json:"native_session_id"`
	ProviderMajor   int       `json:"provider_major"`
	BoundAt         time.Time `json:"bound_at"`
	// Source says who established the binding: "launcher" for a launch-time
	// preselected id, "explicit" when the operator named the session, or
	// "backfill" for a binding recorded after the fact from evidence.
	Source string `json:"source"`
	// Evidence explains a backfilled binding; launch bindings leave it empty.
	Evidence string `json:"evidence,omitempty"`
}

const (
	PaneBindingSourceLauncher = "launcher"
	PaneBindingSourceExplicit = "explicit"
	PaneBindingSourceBackfill = "backfill"

	// paneBindingStateDir is the per-pane directory under the Web Console
	// session state root, alongside the Codex and Grok private homes.
	paneBindingStateDir = "opencode"
	paneBindingFile     = "binding.json"
)

var errInvalidPaneID = errors.New("opencode pane binding: invalid pane id")

// PaneBindingPath is where the binding for one pane lives under a Web Console
// session state root.
func PaneBindingPath(stateRoot, paneID string) (string, error) {
	if !validPaneID(paneID) || strings.TrimSpace(stateRoot) == "" {
		return "", errInvalidPaneID
	}
	return filepath.Join(stateRoot, paneBindingStateDir, paneID, paneBindingFile), nil
}

// WritePaneBinding atomically replaces the pane's binding. A pane that starts
// OpenCode again records the newer session; the previous one stays captured
// through the claim the capture side already holds.
func WritePaneBinding(stateRoot, paneID string, binding PaneBinding) error {
	if !ValidSessionID(binding.NativeSessionID) {
		return fmt.Errorf("opencode pane binding: invalid native session id %q", binding.NativeSessionID)
	}
	path, err := PaneBindingPath(stateRoot, paneID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(binding)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), paneBindingFile+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// ReadPaneBinding returns the pane's binding. A missing file is not an error:
// panes launched before bindings existed, or outside Web Console, have none.
func ReadPaneBinding(stateRoot, paneID string) (PaneBinding, bool, error) {
	path, err := PaneBindingPath(stateRoot, paneID)
	if err != nil {
		return PaneBinding{}, false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return PaneBinding{}, false, nil
	}
	if err != nil {
		return PaneBinding{}, false, err
	}
	var binding PaneBinding
	if err := json.Unmarshal(data, &binding); err != nil {
		return PaneBinding{}, false, fmt.Errorf("opencode pane binding %s: %w", path, err)
	}
	if !ValidSessionID(binding.NativeSessionID) {
		return PaneBinding{}, false, fmt.Errorf("opencode pane binding %s: invalid native session id %q", path, binding.NativeSessionID)
	}
	return binding, true, nil
}

// ValidSessionID accepts OpenCode's session id shape: the "ses" prefix the
// OpenCode 2 API schema requires, followed by an id-safe tail.
func ValidSessionID(id string) bool {
	if !strings.HasPrefix(id, "ses_") || len(id) < len("ses_")+8 || len(id) > 128 {
		return false
	}
	for _, r := range id[len("ses_"):] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

const sessionIDAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// NewSessionID mints a session id in OpenCode's own descending format:
// "ses_" + 12 hex digits of the bitwise-inverted low 48 bits of
// (unix milliseconds * 0x1000 + counter), then 14 base62 random characters.
// Inversion makes newer sessions sort first, exactly as OpenCode-minted ids do.
func NewSessionID(now time.Time, random io.Reader) (string, error) {
	if random == nil {
		random = rand.Reader
	}
	const mask = (uint64(1) << 48) - 1
	stamp := (uint64(now.UnixMilli())*0x1000 + 1) & mask
	var b strings.Builder
	b.WriteString("ses_")
	fmt.Fprintf(&b, "%012x", ^stamp&mask)
	limit := big.NewInt(int64(len(sessionIDAlphabet)))
	for i := 0; i < 14; i++ {
		n, err := rand.Int(random, limit)
		if err != nil {
			return "", err
		}
		b.WriteByte(sessionIDAlphabet[n.Int64()])
	}
	return b.String(), nil
}

func validPaneID(paneID string) bool {
	paneID = strings.TrimSpace(paneID)
	return paneID != "" && paneID != "." && paneID != ".." && filepath.Base(paneID) == paneID
}
