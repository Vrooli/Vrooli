//go:build linux || darwin || windows

package localhttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/vrooli/api-core/localprincipal"
)

// Supported reports whether the platform has an owner HTTP socket adapter.
// The listener still verifies the host kernel's support at startup.
const Supported = true

type listener struct {
	*net.UnixListener
	owner   localprincipal.Principal
	release func() error
	once    sync.Once
	err     error
}

func (l *listener) Accept() (net.Conn, error) {
	for {
		conn, err := l.AcceptUnix()
		if err != nil {
			return nil, err
		}
		if verifyOwner(conn, l.owner) == nil {
			return ownerConn{Conn: conn}, nil
		}
		_ = conn.Close()
	}
}

func (l *listener) Close() error {
	l.once.Do(func() {
		l.err = errors.Join(l.UnixListener.Close(), l.release())
	})
	return l.err
}

func dial(ctx context.Context, namespace string) (net.Conn, error) {
	addr, release, err := openSocketDirectory(namespace, false)
	if err != nil {
		return nil, fmt.Errorf("private owner HTTP socket unavailable: %w", err)
	}
	defer release()
	owner, err := currentOwner()
	if err != nil {
		return nil, err
	}
	conn, err := dialUnix(ctx, addr)
	if err != nil {
		return nil, fmt.Errorf("private owner HTTP socket unavailable: %w", err)
	}
	if err := verifyOwner(conn, owner); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func dialUnix(ctx context.Context, path string) (*net.UnixConn, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	return conn.(*net.UnixConn), nil
}

func verifyOwner(conn *net.UnixConn, owner localprincipal.Principal) error {
	peer, err := localprincipal.Peer(conn)
	if err != nil {
		return fmt.Errorf("verify private owner HTTP peer: %w", err)
	}
	if owner == "" || peer != owner {
		return errors.New("private owner HTTP peer has a different OS user")
	}
	return nil
}
