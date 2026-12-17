//go:build !linux

package main

import "github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"

type waylandCompanion interface {
	desktopwebrtc.Provider
	Shutdown() error
}

func newWaylandCompanion(string, int, string, string) (waylandCompanion, error) {
	return nil, desktopwebrtc.ErrNotReady
}
