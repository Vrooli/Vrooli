//go:build darwin && !cgo

package capacity

import (
	"context"

	platformgo "github.com/vrooli/platform-go"
)

type HostScopes struct{}

func (HostScopes) Scopes(context.Context) ([]ScopeUse, error) {
	return nil, platformgo.ErrUnsupported
}

func (HostScopes) ScopeOf(int) (string, bool) { return "", false }
