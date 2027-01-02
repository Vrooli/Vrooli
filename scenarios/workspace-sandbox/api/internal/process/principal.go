package process

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

var ErrSandboxPrincipalUnavailable = errors.New("sandbox process principal is unavailable")

// SandboxPrincipal is resolved by the server from an authenticated peer PID
// and its live ancestry to a process the tracker owns. Request fields and
// environment markers are not principals.
type SandboxPrincipal struct {
	SandboxID uuid.UUID
	PeerPID   int
	OwnerPID  int
}

type sandboxPrincipalContextKey struct{}

func WithSandboxPrincipal(ctx context.Context, principal SandboxPrincipal) context.Context {
	return context.WithValue(ctx, sandboxPrincipalContextKey{}, principal)
}

func SandboxPrincipalFromContext(ctx context.Context) (SandboxPrincipal, bool) {
	if ctx == nil {
		return SandboxPrincipal{}, false
	}
	principal, ok := ctx.Value(sandboxPrincipalContextKey{}).(SandboxPrincipal)
	return principal, ok && principal.SandboxID != uuid.Nil && principal.PeerPID > 0 && principal.OwnerPID > 0
}
