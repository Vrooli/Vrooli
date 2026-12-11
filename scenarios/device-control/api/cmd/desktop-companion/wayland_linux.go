//go:build linux

package main

import (
	"device-control/internal/desktopcompanion"
	"device-control/internal/desktopwebrtc"
)

type waylandCompanion interface {
	desktopwebrtc.Provider
	Shutdown() error
}

func newWaylandCompanion(session string, peer int, compositor, version string) (waylandCompanion, error) {
	return desktopcompanion.NewWayland(session, peer, compositor, version)
}
