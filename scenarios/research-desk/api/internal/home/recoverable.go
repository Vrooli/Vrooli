package home

import (
	"fmt"
	"slices"
)

// Recoverable says a stopped commission was running when its Codex window
// went away (a host restart, a crash) and nothing a person did ended it, so
// the steward may relaunch it onto the same folder. The desk derives it and
// never relaunches by itself: a relaunch starts a session, which needs the
// steward's authority (SYSTEM.md §4).
type Recoverable struct {
	// Goal is the goal status the window died with.
	Goal string
}

// recoverableGoals are the goal statuses of a commission that was running or
// was waiting on a limit or an error to clear. A paused goal was stopped by
// someone; a complete one is ended.
var recoverableGoals = map[string]bool{"active": true, "usage_limited": true, "budget_limited": true, "blocked": true}

// recoverable returns the commission's recovery, or nil when it has none: it
// was not running, its allowance may have ended, a person or another manager
// ended or took it over, or its folder is not intact.
func (c *Commission) recoverable() *Recoverable {
	if c.State != StateStopped || c.Session == nil || !c.AllowanceEnd.Known || !recoverableGoals[c.Session.GoalStatus] {
		return nil
	}
	if !c.PacketComplete || len(c.RecordErrors) > 0 || len(c.Unreadable) > 0 {
		return nil
	}
	if l := c.Launch; l != nil {
		if l.ManagerRuntime != "" || l.SupersededBy != "" || slices.ContainsFunc(l.Controls, func(e ControlEntry) bool { return e.Action == "stop" }) {
			return nil
		}
	}
	return &Recoverable{Goal: c.Session.GoalStatus}
}

// flag is the line `now` and the steward read.
func (r *Recoverable) flag() string {
	return fmt.Sprintf("recoverable: its Codex window is gone but nothing ended it (goal was %s, folder intact); the steward may relaunch it with `research-desk build --relaunch-of`; the desk does not relaunch by itself", r.Goal)
}
