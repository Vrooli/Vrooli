package process

import (
	"fmt"
	"net"

	platform "github.com/vrooli/platform-go"
)

// ResolveSandboxPrincipalForPeer binds OS-level local-IPC authentication to
// this provider's live process tracker. Callers should place the result in
// request context; never accept a PID or sandbox ID from a message payload.
func (t *Tracker) ResolveSandboxPrincipalForPeer(conn net.Conn) (SandboxPrincipal, error) {
	pid, err := platform.PeerProcessID(conn)
	if err != nil {
		return SandboxPrincipal{}, fmt.Errorf("authenticate local process peer: %w", err)
	}
	return t.ResolveSandboxPrincipal(pid)
}
