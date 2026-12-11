//go:build !linux

package main

import "device-control/internal/desktopwebrtc"

type waylandCompanion interface {
	desktopwebrtc.Provider
	Shutdown() error
}

func newWaylandCompanion(string, int, string, string) (waylandCompanion, error) {
	return nil, desktopwebrtc.ErrNotReady
}
