package guardmodes

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	switchesFile = "guard-switches.json"
	// GuardPrefix starts every check ID that has an on/off switch.
	GuardPrefix = "agent-guard:"
)

// Switch is the operator's standing choice for one agent guard on this
// machine. It has no end. Without one, the default shipped in the policy
// file applies.
type Switch struct {
	On     bool      `json:"on"`
	SetAt  time.Time `json:"set_at"`
	Actor  string    `json:"actor"`
	Reason string    `json:"reason"`
}

// Switches live in their own file: programs that predate them refuse a
// guard-modes.json holding anything they don't know.
type switchState struct {
	Guards map[CheckID]Switch `json:"guards"`
}

// SetSwitch turns one agent guard on or off until the operator changes it.
func (s *Store) SetSwitch(check CheckID, on bool, reason, actor string) error {
	action := "turned_off"
	if on {
		action = "turned_on"
	}
	return s.changeSwitch(check, action, reason, actor, func(guards map[CheckID]Switch, now time.Time) {
		guards[check] = Switch{On: on, SetAt: now, Actor: strings.TrimSpace(actor), Reason: strings.TrimSpace(reason)}
	})
}

// ClearSwitch returns one agent guard to its shipped default.
func (s *Store) ClearSwitch(check CheckID, reason, actor string) error {
	return s.changeSwitch(check, "returned_to_default", reason, actor, func(guards map[CheckID]Switch, _ time.Time) {
		delete(guards, check)
	})
}

func (s *Store) changeSwitch(check CheckID, action, reason, actor string, change func(map[CheckID]Switch, time.Time)) error {
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return errors.New("guard mode directory is required")
	}
	if !strings.HasPrefix(check, GuardPrefix) || !validLoosenableCheck(check) {
		return fmt.Errorf("check %q is not an agent guard and has no switch", check)
	}
	reason, actor = strings.TrimSpace(reason), strings.TrimSpace(actor)
	if reason == "" || actor == "" {
		return errors.New("reason and actor are required to switch a guard")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("create guard mode directory: %w", err)
	}
	unlock, err := acquireFileLock(filepath.Join(s.Dir, guardModeLockFile))
	if err != nil {
		return err
	}
	defer unlock()
	guards, err := s.Switches()
	if err != nil {
		return err
	}
	now := s.now()
	change(guards, now)
	if err := s.appendAuditLocked(GuardModeAudit{At: now, Action: action, Check: check, Actor: actor, Reason: reason}); err != nil {
		return err
	}
	return s.replaceFileLocked(switchesFile, switchState{Guards: guards})
}

// Switches reads every standing choice. The file is replaced whole, so a hook
// reads it without the store lock.
func (s *Store) Switches() (map[CheckID]Switch, error) {
	if s == nil || strings.TrimSpace(s.Dir) == "" {
		return nil, errors.New("guard mode directory is required")
	}
	state := switchState{Guards: map[CheckID]Switch{}}
	data, err := os.ReadFile(filepath.Join(s.Dir, switchesFile))
	if errors.Is(err, os.ErrNotExist) {
		return state.Guards, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("parse guard switches: %w", err)
	}
	if state.Guards == nil {
		state.Guards = map[CheckID]Switch{}
	}
	return state.Guards, nil
}
