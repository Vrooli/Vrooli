//go:build !linux && !darwin && !windows

package localhttp

import (
	"context"
	"net"
)

// Supported reports whether the platform supports private owner HTTP ingress.
const Supported = false

// Listen reports that private owner HTTP sockets are unavailable.
func Listen(string) (net.Listener, error) { return nil, ErrUnsupported }

func dial(context.Context, string) (net.Conn, error) { return nil, ErrUnsupported }
