//go:build !linux && !darwin

package capacity

import (
	"context"

	platformgo "github.com/vrooli/platform-go"
)

// HostScopes reads the units of this host from the kernel's own accounting.
// Windows currently has no native host-scope accounting backend.
type HostScopes struct{}

func (HostScopes) Scopes(context.Context) ([]ScopeUse, error) {
	return nil, platformgo.ErrUnsupported
}

func (HostScopes) ScopeOf(int) (string, bool) { return "", false }
