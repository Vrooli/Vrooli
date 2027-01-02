package wayland

import (
	"context"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const sessionIface = "org.freedesktop.portal.Session"

// The portal can revoke a session while the viewer is idle. Drain only
// signals from the portal instance that issued this grant. This is also
// checked by the lease monitor while a capture waits for the next frame.
type portalGrant struct {
	mu      sync.Mutex
	path    dbus.ObjectPath
	owner   string
	signals chan *dbus.Signal
	closed  bool
}

func (g *portalGrant) matches() []dbus.MatchOption {
	return []dbus.MatchOption{dbus.WithMatchSender(g.owner), dbus.WithMatchObjectPath(g.path), dbus.WithMatchInterface(sessionIface), dbus.WithMatchMember("Closed")}
}

func (g *portalGrant) revoked() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for !g.closed {
		select {
		case signal := <-g.signals:
			if signal == nil || (signal.Sender == g.owner && signal.Path == g.path && signal.Name == sessionIface+".Closed") {
				g.closed = true
			}
		default:
			return false
		}
	}
	return true
}

func (b *Backend) watchSession(ctx context.Context, path dbus.ObjectPath) error {
	if b.conn == nil {
		return nil
	}
	g := &portalGrant{path: path, signals: make(chan *dbus.Signal, 8)}
	if err := b.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", dbus.FlagNoAutoStart, portalName).Store(&g.owner); err != nil || g.owner == "" {
		return ErrUnavailable
	}
	b.conn.Signal(g.signals)
	if err := b.conn.AddMatchSignalContext(ctx, g.matches()...); err != nil {
		b.conn.RemoveSignal(g.signals)
		return ErrUnavailable
	}
	b.grant.Store(g)
	return nil
}

func (b *Backend) stopWatching() {
	if g := b.grant.Swap(nil); g != nil {
		b.conn.RemoveSignal(g.signals)
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = b.conn.RemoveMatchSignalContext(ctx, g.matches()...)
	}
}
