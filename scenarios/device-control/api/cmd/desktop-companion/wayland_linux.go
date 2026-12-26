//go:build linux

package main

import (
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopcompanion"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
)

type waylandCompanion interface {
	desktopwebrtc.Provider
	Shutdown() error
}

func newWaylandCompanion(session string, peer int, compositor, version string) (waylandCompanion, error) {
	return desktopcompanion.NewWayland(session, peer, compositor, version)
}
