package hostapp

import (
	"context"
	"fmt"
	"os"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

// InspectDesktopSession observes one desktop session and its authenticated
// peer. Argument parsing and rendering belong to the CLI handler package.
func (Service) InspectDesktopSession(ctx context.Context, sessionID string, peerPID int) (hostinventory.DesktopSessionFacts, error) {
	if ctx == nil {
		return hostinventory.DesktopSessionFacts{}, context.Canceled
	}
	return hostinventory.SystemCollector().InspectDesktopSession(ctx, sessionID, peerPID)
}

func (Service) InspectActiveWaylandUserSession(ctx context.Context) (hostinventory.DesktopSessionFacts, error) {
	if ctx == nil {
		return hostinventory.DesktopSessionFacts{}, context.Canceled
	}
	uid := os.Getuid()
	if uid < 0 {
		return hostinventory.DesktopSessionFacts{}, fmt.Errorf("user identity unavailable")
	}
	return hostinventory.SystemCollector().InspectActiveWaylandUserSession(ctx, uint32(uid))
}

// InspectDesktopSessionDisplay obtains the local X-server peer for an explicit
// display and verifies it against the requested logind session.
func (Service) InspectDesktopSessionDisplay(ctx context.Context, sessionID string, display uint16) (hostinventory.DesktopSessionFacts, error) {
	if ctx == nil {
		return hostinventory.DesktopSessionFacts{}, context.Canceled
	}
	return hostinventory.SystemCollector().InspectDesktopSessionOnDisplay(ctx, sessionID, display)
}

func (Service) InspectWaylandUserSession(ctx context.Context, sessionID string) (hostinventory.DesktopSessionFacts, error) {
	if ctx == nil {
		return hostinventory.DesktopSessionFacts{}, context.Canceled
	}
	return hostinventory.SystemCollector().InspectWaylandUserSession(ctx, sessionID)
}
