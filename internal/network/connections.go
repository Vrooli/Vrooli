package network

import (
	"context"
	"net/netip"
)

// Connection is one established TCP connection as one end sees it. A connection
// between two programs on this computer appears twice, once from each end.
type Connection struct {
	Local, Remote netip.AddrPort
	// PID owns the local end. Zero means it could not be told, for example
	// because it belongs to another user.
	PID int
}

// Connections lists the established TCP connections of this computer. An error
// means nobody knows who is connected, which is not the same as nobody.
func Connections(ctx context.Context) ([]Connection, error) {
	connections, err := captureConnections(ctx)
	if err != nil {
		return nil, err
	}
	for i := range connections {
		connections[i].Local = unmapped(connections[i].Local)
		connections[i].Remote = unmapped(connections[i].Remote)
	}
	return connections, nil
}

// unmapped writes ::ffff:127.0.0.1 as 127.0.0.1, so both ends compare equal.
func unmapped(address netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(address.Addr().Unmap(), address.Port())
}
