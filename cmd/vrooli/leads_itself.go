package main

import (
	"os"
	"slices"
)

// leadsItself says that this very program has to carry a command out, whatever
// has changed in the checkout since it was built. A build made for another
// shell, or the installed vrooli that a build ahead of it steps aside for,
// would lead an install with rules that aren't its own. And only the installed
// vrooli may take the way back or move the settings.
func leadsItself(args []string) bool {
	begins := func(with ...string) bool { return len(args) >= len(with) && slices.Equal(args[:len(with)], with) }
	switch {
	case begins("runtime", "update", "go-back"):
		return true
	case begins("scenario", "mode"):
		return slices.Contains(args, "--move-over")
	case begins("runtime", "update", "rebaseline") && len(args) > 3:
		self, err := os.Executable()
		if err != nil {
			return false
		}
		running, errRunning := os.Stat(self)
		candidate, errCandidate := os.Stat(args[3])
		return errRunning == nil && errCandidate == nil && os.SameFile(running, candidate)
	default:
		return false
	}
}
