package desktopcompanion

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/atspi"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/x11"

	"github.com/godbus/dbus/v5"
)

type focusPrivacy struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  func()
	socket  string
	conn    *dbus.Conn
	client  *atspi.Client
	busID   string
	bound   bool
	retryAt time.Time
}

func newFocusPrivacy(socket string) *focusPrivacy {
	ctx, cancel := context.WithCancel(context.Background())
	return &focusPrivacy{ctx: ctx, cancel: cancel, socket: socket}
}

// binding learns an existing accessibility bus through the trusted local
// desktop user's session bus. No browser-supplied address or auto-start is used.
// Once bound, a probe failure cannot downgrade the owner to uncovered capture.
func (p *focusPrivacy) binding(ctx context.Context, backend *x11.Backend) (*atspi.Client, string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil && p.conn.Connected() {
		return p.client, p.busID, true
	}
	if p.socket == "" || time.Now().Before(p.retryAt) || p.ctx.Err() != nil {
		return nil, "", p.bound
	}
	p.retryAt = time.Now().Add(2 * time.Second)
	guard := func(check context.Context, _, _ uint32) error { return backend.CheckSession(check) }
	session, err := atspi.Dial(p.ctx, p.socket, guard)
	if err != nil {
		return nil, "", p.bound
	}
	defer session.Close()
	get, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	var address string
	if err := session.Object("org.a11y.Bus", "/org/a11y/bus").CallWithContext(get, "org.a11y.Bus.GetAddress", dbus.FlagNoAutoStart).Store(&address); err != nil {
		return nil, "", p.bound
	}
	pathPart, _, _ := strings.Cut(address, ",")
	encoded, ok := strings.CutPrefix(pathPart, "unix:path=")
	path, err := url.PathUnescape(encoded)
	if !ok || err != nil || strings.Contains(address, ";") {
		return nil, "", p.bound
	}
	conn, err := atspi.Dial(p.ctx, path, guard)
	if err != nil {
		return nil, "", p.bound
	}
	var id string
	if err := conn.BusObject().CallWithContext(get, "org.freedesktop.DBus.GetId", dbus.FlagNoAutoStart).Store(&id); err != nil || len(id) != 32 {
		conn.Close()
		return nil, "", p.bound
	}
	client, err := atspi.New(conn, func(_ context.Context, ref atspi.Ref) error {
		if ref.BusID != id {
			return atspi.ErrRefused
		}
		return nil
	})
	if err != nil {
		conn.Close()
		return nil, "", p.bound
	}
	p.conn, p.client, p.busID, p.bound = conn, client, id, true
	return client, id, true
}

type focusWitness struct {
	window uint64
	ref    atspi.Ref
	role   uint32
}

func (p *focusPrivacy) witness(ctx context.Context, backend *x11.Backend) (focusWitness, error) {
	client, busID, bound := p.binding(ctx, backend)
	if !bound {
		return focusWitness{}, nil
	}
	if client == nil {
		return focusWitness{}, desktopwebrtc.ErrPreviewFocusUnknown
	}
	window, pid, err := backend.FocusedProcess(ctx)
	if err != nil {
		return focusWitness{}, desktopwebrtc.ErrPreviewFocusUnknown
	}
	ref, role, err := client.FocusedRole(ctx, busID, pid)
	if err != nil {
		return focusWitness{}, desktopwebrtc.ErrPreviewFocusUnknown
	}
	if atspi.IsPasswordRole(role) {
		return focusWitness{}, desktopwebrtc.ErrPreviewProtected
	}
	return focusWitness{window, ref, role}, nil
}
