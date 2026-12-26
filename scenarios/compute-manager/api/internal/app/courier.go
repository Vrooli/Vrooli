//go:build !rehearsal || !linux

package app

import (
	"compute-manager/internal/computers"
	appconfig "compute-manager/internal/config"
)

// startable has nothing against any setting. Only a program built for the
// rehearsal does.
func startable(appconfig.Config) error { return nil }

// courier is what brings System Monitor to a rented computer. Until Bridge can
// carry a finished program there is none, and a rental takes no tasks.
func courier(*computers.Remote) computers.Courier { return nil }
