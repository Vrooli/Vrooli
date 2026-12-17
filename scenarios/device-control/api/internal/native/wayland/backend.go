// Package wayland implements the compositor-mediated Linux desktop boundary.
// It deliberately uses the XDG desktop portals instead of XWayland or shell
// helpers. A portal grant is established in the logged-in user session and
// every operation remains bound to that session.
package wayland

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"device-control/internal/desktopinput"
	"device-control/internal/sessions"
	"github.com/godbus/dbus/v5"
	"github.com/google/uuid"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	portalName              = "org.freedesktop.portal.Desktop"
	portalPath              = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	requestIface            = "org.freedesktop.portal.Request"
	maxCaptureBytes         = 32 << 20
	maxCapturePixels        = 64 << 20
	portalTimeout           = 30 * time.Second
	deviceKeyboard   uint32 = 1
	devicePointer    uint32 = 2
)

var (
	ErrUnavailable      = errors.New("Wayland portal desktop unavailable")
	ErrPermissionDenied = errors.New("Wayland portal permission denied")
)

// Backend is safe for concurrent controller calls. Portal requests are
// serialized because a single helper owns one short-lived remote-desktop
// grant. The portal never receives a caller-supplied object path.
type Backend struct {
	mu             sync.Mutex
	conn           *dbus.Conn
	busID          string
	compositor     string
	session        dbus.ObjectPath
	screenSession  dbus.ObjectPath
	stream         uint32
	streamSerial   uint64
	logicalWidth   int32
	logicalHeight  int32
	started        bool
	heldKeys       map[int32]bool
	heldButtons    map[uint32]bool
	displayID      string
	revision       string
	geometryStream bool
	width          int
	height         int
	closeOnce      sync.Once
	closeErr       error
	requestFn      func(context.Context, string, string, ...any) (map[string]dbus.Variant, error)
	callFn         func(context.Context, string, ...any) error
	sessionCheckFn func(context.Context) error
	login          *SessionProbe
	loginID        string
	restore        *RestoreGrant
	openRemoteFn   func(context.Context, dbus.ObjectPath) (*os.File, error)
}

func PortalDisplayID(compositor string) string { return "wayland-" + compositor + "-portal" }

func New(ctx context.Context, compositor string) (*Backend, error) {
	compositor = strings.ToLower(strings.TrimSpace(compositor))
	if compositor != "gnome" && compositor != "kde" {
		return nil, ErrUnavailable
	}
	// Bind to the current user's runtime bus, not an inherited or remotely
	// supplied DBUS_SESSION_BUS_ADDRESS that could select a different bus.
	conn, err := dbus.Connect("unix:path=/run/user/" + strconv.Itoa(os.Getuid()) + "/bus")
	if err != nil {
		return nil, ErrUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		conn.Close()
		return nil, ctx.Err()
	}
	var busID string
	checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = conn.BusObject().CallWithContext(checkCtx, "org.freedesktop.DBus.GetId", dbus.FlagNoAutoStart).Store(&busID)
	cancel()
	if err != nil || strings.TrimSpace(busID) == "" {
		conn.Close()
		return nil, ErrUnavailable
	}
	return &Backend{conn: conn, busID: busID, compositor: compositor, displayID: PortalDisplayID(compositor), heldKeys: make(map[int32]bool), heldButtons: make(map[uint32]bool)}, nil
}

// NewForSession binds a helper to the exact login in its private bootstrap.
// The per-user D-Bus can survive a graphical logout and login.
func NewForSession(ctx context.Context, compositor, sessionID string) (*Backend, error) {
	if sessionID == "" || sessionID == "active-user" {
		return nil, ErrUnavailable
	}
	b, err := New(ctx, compositor)
	if err != nil {
		return nil, err
	}
	b.login = &SessionProbe{}
	b.loginID = sessionID
	if err = b.CheckSession(ctx); err != nil {
		_ = b.Close()
		return nil, err
	}
	return b, nil
}

func (b *Backend) CheckSession(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.checkSessionLocked(ctx)
}

type PipeWireStream struct {
	NodeID        uint32
	Serial        uint64
	LogicalWidth  int32
	LogicalHeight int32
}

// OpenPipeWireStream returns a caller-owned connection to the exact monitor
// stream granted by the portal. Closing the returned file does not close the
// portal session; Close releases the session and held input separately.
func (b *Backend) OpenPipeWireStream(ctx context.Context) (*os.File, PipeWireStream, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.checkSessionLocked(ctx); err != nil {
		return nil, PipeWireStream{}, err
	}
	if err := b.ensureRemoteDesktop(ctx); err != nil {
		return nil, PipeWireStream{}, err
	}
	if b.stream == 0 || b.screenSession == "" || b.screenSession != b.session {
		return nil, PipeWireStream{}, ErrUnavailable
	}
	stream := PipeWireStream{NodeID: b.stream, Serial: b.streamSerial, LogicalWidth: b.logicalWidth, LogicalHeight: b.logicalHeight}
	if b.openRemoteFn != nil {
		f, err := b.openRemoteFn(ctx, b.session)
		if err != nil || f == nil {
			return nil, PipeWireStream{}, ErrUnavailable
		}
		return f, stream, nil
	}
	if b.conn == nil {
		return nil, PipeWireStream{}, ErrUnavailable
	}
	bounded, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	var fd dbus.UnixFD
	if err := b.conn.Object(portalName, portalPath).CallWithContext(bounded, "org.freedesktop.portal.ScreenCast.OpenPipeWireRemote", 0, b.session, map[string]dbus.Variant{}).Store(&fd); err != nil || int(fd) < 0 {
		return nil, PipeWireStream{}, ErrUnavailable
	}
	f := portalRemoteFile(fd)
	if f == nil {
		return nil, PipeWireStream{}, ErrUnavailable
	}
	return f, stream, nil
}

// BindStreamFrame ties input geometry to the same granted stream that produced
// the frame. A portal screenshot can cover a different monitor and must never
// be used as a coordinate authority for that stream.
func (b *Backend) BindStreamFrame(ctx context.Context, stream PipeWireStream, width, height int) (string, string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.checkSessionLocked(ctx); err != nil {
		return "", "", err
	}
	if !b.started || b.screenSession == "" || b.screenSession != b.session || stream.NodeID == 0 || stream.NodeID != b.stream || stream.Serial != b.streamSerial || b.logicalWidth <= 0 || b.logicalHeight <= 0 || width <= 0 || height <= 0 || width > 8192 || height > 8192 || int64(width)*int64(height) > maxCapturePixels {
		return "", "", ErrUnavailable
	}
	// Scaling must preserve the selected monitor's aspect ratio. Allow one
	// output pixel of rounding error at either edge.
	diff := int64(width)*int64(b.logicalHeight) - int64(height)*int64(b.logicalWidth)
	if diff < 0 {
		diff = -diff
	}
	if diff > int64(b.logicalWidth)+int64(b.logicalHeight) {
		return "", "", ErrUnavailable
	}
	if !b.geometryStream || b.revision == "" || b.width != width || b.height != height {
		b.width, b.height = width, height
		b.revision = fmt.Sprintf("%s/%dx%d/%s", b.displayID, width, height, uuid.NewString())
	}
	b.geometryStream = true
	return b.displayID, b.revision, nil
}

// checkSessionLocked verifies that the helper is still attached to the same
// user session that established the portal connection. Callers already holding
// b.mu use this form so every operation can enforce the boundary without a
// lock re-entry.
func (b *Backend) checkSessionLocked(ctx context.Context) error {
	if b.sessionCheckFn != nil {
		return b.sessionCheckFn(ctx)
	}
	if b.conn == nil && b.requestFn == nil {
		return ErrUnavailable
	}
	if b.login != nil {
		facts, err := b.login.Check(ctx)
		if err != nil || VerifySession(facts, b.loginID, 0, uint32(os.Getuid()), time.Now()) != nil {
			return ErrUnavailable
		}
	}
	if b.conn != nil && b.busID != "" {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var current string
		if err := b.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetId", dbus.FlagNoAutoStart).Store(&current); err != nil || current != b.busID {
			return ErrUnavailable
		}
	}
	return nil
}

func (b *Backend) Observe(ctx context.Context) (sessions.DesktopObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.checkSessionLocked(ctx); err != nil {
		return sessions.DesktopObservation{}, err
	}
	if b.conn == nil && b.requestFn == nil {
		return sessions.DesktopObservation{}, ErrUnavailable
	}
	data, err := b.screenshot(ctx)
	if err != nil {
		return sessions.DesktopObservation{}, err
	}
	img, err := decodePNG(data)
	if err != nil {
		return sessions.DesktopObservation{}, err
	}
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if b.geometryStream || b.revision == "" || b.width != width || b.height != height {
		b.width, b.height = width, height
		b.revision = fmt.Sprintf("%s/%dx%d/%s", b.displayID, width, height, uuid.NewString())
	}
	b.geometryStream = false
	return sessions.DesktopObservation{Image: img, DisplayID: b.displayID, GeometryRevision: b.revision, CapturedAt: time.Now().UTC()}, nil
}

func (b *Backend) Validate(ctx context.Context, command sessions.DesktopCommand) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.checkSessionLocked(ctx); err != nil {
		return err
	}
	if b.conn == nil && b.requestFn == nil || command.GeometryRevision == "" || command.GeometryRevision != b.revision {
		return ErrUnavailable
	}
	return b.validateAction(ctx, command)
}

func (b *Backend) Apply(ctx context.Context, command sessions.DesktopCommand) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.checkSessionLocked(ctx); err != nil {
		return err
	}
	if b.conn == nil && b.requestFn == nil || command.GeometryRevision == "" || command.GeometryRevision != b.revision {
		return ErrUnavailable
	}
	if err := b.validateAction(ctx, command); err != nil {
		return err
	}
	var action desktopv1.Action
	if err := protojson.Unmarshal(command.Payload, &action); err != nil {
		return ErrUnavailable
	}
	if p := action.GetPointer(); p != nil {
		return b.pointer(ctx, p)
	}
	if k := action.GetKey(); k != nil {
		return b.key(ctx, k)
	}
	if w := action.GetWheel(); w != nil {
		return b.wheel(ctx, w)
	}
	return ErrUnavailable
}

func (b *Backend) ReleaseHeld(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.heldKeys) == 0 && len(b.heldButtons) == 0 {
		return nil
	}
	if !b.started || b.session == "" {
		return ErrUnavailable
	}
	var result error
	for keysym := range b.heldKeys {
		if err := b.call(ctx, "NotifyKeyboardKeysym", b.session, map[string]dbus.Variant{}, keysym, uint32(0)); err != nil {
			result = errors.Join(result, err)
		} else {
			delete(b.heldKeys, keysym)
		}
	}
	for button := range b.heldButtons {
		if err := b.call(ctx, "NotifyPointerButton", b.session, map[string]dbus.Variant{}, int32(button), uint32(0)); err != nil {
			result = errors.Join(result, err)
		} else {
			delete(b.heldButtons, button)
		}
	}
	return result
}

func (b *Backend) Close() error {
	b.closeOnce.Do(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), portalTimeout)
		b.closeErr = b.ReleaseHeld(cleanupCtx)
		cancel()
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.login != nil {
			b.login.Close()
		}
		if b.started && b.session != "" && (b.conn != nil || b.callFn != nil) {
			ctx, cancel := context.WithTimeout(context.Background(), portalTimeout)
			b.closeErr = errors.Join(b.closeErr, b.closeSession(ctx, b.session))
			cancel()
		}
		if b.conn != nil {
			b.conn.Close()
			b.conn = nil
		}
	})
	return b.closeErr
}

func (b *Backend) validateAction(ctx context.Context, command sessions.DesktopCommand) error {
	var action desktopv1.Action
	if len(command.Payload) == 0 || len(command.Payload) > 64*1024 || protojson.Unmarshal(command.Payload, &action) != nil {
		return ErrUnavailable
	}
	if p := action.GetPointer(); p != nil {
		if !b.geometryStream {
			return ErrUnavailable
		}
		if p.Kind >= desktopv1.PointerAction_KIND_RELATIVE_MOVE && p.Kind <= desktopv1.PointerAction_KIND_RELATIVE_UP {
			if p.DisplayId != b.displayID || !desktopinput.RelativePointer(p) {
				return ErrUnavailable
			}
			return b.ensureRemoteDesktop(ctx)
		}
		if p.DisplayId != b.displayID || p.Kind < desktopv1.PointerAction_KIND_MOVE || p.Kind > desktopv1.PointerAction_KIND_CLICK || p.X < 0 || p.Y < 0 || p.X >= float64(b.width) || p.Y >= float64(b.height) {
			return ErrUnavailable
		}
		if p.Kind != desktopv1.PointerAction_KIND_MOVE && p.Button == desktopv1.PointerAction_BUTTON_UNSPECIFIED {
			return ErrUnavailable
		}
		if err := b.ensureRemoteDesktop(ctx); err != nil {
			return err
		}
		if b.stream == 0 {
			return ErrUnavailable
		}
		return nil
	}
	if k := action.GetKey(); k != nil {
		if k.Key == "" || k.Kind < desktopv1.KeyAction_KIND_DOWN || k.Kind > desktopv1.KeyAction_KIND_PRESS {
			return ErrUnavailable
		}
		return b.ensureRemoteDesktop(ctx)
	}
	if w := action.GetWheel(); w != nil {
		if !b.geometryStream {
			return ErrUnavailable
		}
		if w.DisplayId != b.displayID || w.X < 0 || w.Y < 0 || w.X >= float64(b.width) || w.Y >= float64(b.height) || w.VerticalTicks < -20 || w.VerticalTicks > 20 || w.HorizontalTicks < -20 || w.HorizontalTicks > 20 || (w.VerticalTicks == 0 && w.HorizontalTicks == 0) {
			return ErrUnavailable
		}
		return b.ensureRemoteDesktop(ctx)
	}
	return ErrUnavailable
}

func (b *Backend) screenshot(ctx context.Context) ([]byte, error) {
	options := map[string]dbus.Variant{"interactive": dbus.MakeVariant(false)}
	results, err := b.portalRequest(ctx, "org.freedesktop.portal.Screenshot", "Screenshot", "", options)
	if err != nil {
		return nil, err
	}
	value, ok := results["uri"]
	uri, ok2 := value.Value().(string)
	if !ok || !ok2 {
		return nil, ErrUnavailable
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Host != "" || !filepath.IsAbs(u.Path) {
		return nil, ErrPermissionDenied
	}
	f, err := os.Open(u.Path)
	if err != nil {
		return nil, ErrPermissionDenied
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxCaptureBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxCaptureBytes {
		return nil, ErrUnavailable
	}
	return data, nil
}

// RestoreGrant is held in memory by one serialized companion for one login.
// Helpers and other callers retain the default one-session behavior.
type RestoreGrant struct{ token string }

func NewForSharing(ctx context.Context, compositor string, grant *RestoreGrant) (*Backend, error) {
	b, err := New(ctx, compositor)
	if err != nil {
		return nil, err
	}
	if b.portalUint(ctx, "org.freedesktop.portal.RemoteDesktop", "version") >= 2 {
		b.restore = grant
	}
	return b, nil
}

func (b *Backend) ensureRemoteDesktop(ctx context.Context) (err error) {
	if b.started {
		return nil
	}
	created, err := b.portalRequest(ctx, "org.freedesktop.portal.RemoteDesktop", "CreateSession", sessionOptions())
	if err != nil {
		return err
	}
	variant, ok := created["session_handle"]
	if !ok {
		return ErrPermissionDenied
	}
	path, ok := sessionPath(variant)
	if !ok || path == "" {
		return ErrPermissionDenied
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		b.screenSession = ""
		if b.conn != nil || b.callFn != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err = errors.Join(err, b.closeSession(cleanup, path))
		}
	}()
	options := map[string]dbus.Variant{"types": dbus.MakeVariant(deviceKeyboard | devicePointer)}
	if b.restore != nil {
		options["persist_mode"] = dbus.MakeVariant(uint32(1))
		if b.restore.token != "" {
			options["restore_token"] = dbus.MakeVariant(b.restore.token)
			b.restore.token = ""
		}
	}
	if _, err = b.portalRequest(ctx, "org.freedesktop.portal.RemoteDesktop", "SelectDevices", path, options); err != nil {
		return err
	}
	// Select monitor sources on the same RemoteDesktop session before Start.
	// RemoteDesktop.Start then returns the stream list, which is the only safe
	// coordinate space for absolute pointer notifications.
	if _, err = b.portalRequest(ctx, "org.freedesktop.portal.ScreenCast", "SelectSources", path, screenSourceOptions(b.portalUint(ctx, "org.freedesktop.portal.ScreenCast", "AvailableCursorModes"))); err != nil {
		return err
	}
	b.screenSession = path
	started, err := b.portalRequest(ctx, "org.freedesktop.portal.RemoteDesktop", "Start", path, "", map[string]dbus.Variant{})
	if err != nil {
		return err
	}
	if b.restore != nil {
		b.restore.token, _ = started["restore_token"].Value().(string)
	}
	// An absolute pointer requires a ScreenCast stream. The portal may omit it
	// for keyboard-only grants; refusing in that case prevents a wrong-target
	// relative motion from being mistaken for a coordinate action.
	if stream, serial, width, height, ok := extractStream(started["streams"]); ok {
		b.stream, b.streamSerial, b.logicalWidth, b.logicalHeight = stream, serial, width, height
	}
	b.session, b.started = path, true
	committed = true
	return nil
}

func (b *Backend) portalUint(ctx context.Context, iface, property string) uint32 {
	if b.conn == nil {
		return 0
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var value dbus.Variant
	if err := b.conn.Object(portalName, portalPath).CallWithContext(bounded, "org.freedesktop.DBus.Properties.Get", 0, iface, property).Store(&value); err != nil {
		return 0
	}
	modes, _ := value.Value().(uint32)
	return modes
}

func screenSourceOptions(cursorModes uint32) map[string]dbus.Variant {
	options := map[string]dbus.Variant{"types": dbus.MakeVariant(uint32(1))}
	const embeddedCursor = uint32(2)
	if cursorModes&embeddedCursor != 0 {
		options["cursor_mode"] = dbus.MakeVariant(embeddedCursor)
	}
	return options
}

func sessionOptions() map[string]dbus.Variant {
	// Portal session tokens become object-path elements. Keep them random and
	// path-safe so concurrent helpers cannot collide on a shared user bus.
	return map[string]dbus.Variant{"session_handle_token": dbus.MakeVariant("vrooli" + strings.ReplaceAll(uuid.NewString(), "-", ""))}
}

func sessionPath(value dbus.Variant) (dbus.ObjectPath, bool) {
	switch v := value.Value().(type) {
	case dbus.ObjectPath:
		if v != "" && v.IsValid() {
			return v, true
		}
	case string:
		path := dbus.ObjectPath(v)
		if strings.HasPrefix(v, "/") && path.IsValid() {
			return path, true
		}
	}
	return "", false
}

func extractStream(v dbus.Variant) (uint32, uint64, int32, int32, bool) {
	var streams []struct {
		ID         uint32
		Properties map[string]dbus.Variant
	}
	// The D-Bus decoder represents structs as []interface{} even inside
	// arrays; Store converts that wire representation to the typed tuple.
	if v.Value() == nil {
		return 0, 0, 0, 0, false
	}
	if err := dbus.Store([]any{v.Value()}, &streams); err != nil || len(streams) != 1 {
		return 0, 0, 0, 0, false
	}
	var width, height int32
	var serial uint64
	if value, ok := streams[0].Properties["pipewire-serial"]; ok {
		serial, _ = value.Value().(uint64)
	}
	if size, ok := streams[0].Properties["size"]; ok {
		switch value := size.Value().(type) {
		case []any:
			if len(value) == 2 {
				width, _ = value[0].(int32)
				height, _ = value[1].(int32)
			}
		case struct{ Width, Height int32 }:
			width, height = value.Width, value.Height
		}
	}
	return streams[0].ID, serial, width, height, true
}

func (b *Backend) pointer(ctx context.Context, p *desktopv1.PointerAction) error {
	if b.stream == 0 || b.logicalWidth <= 0 || b.logicalHeight <= 0 || b.width <= 0 || b.height <= 0 {
		return ErrUnavailable
	}
	if p.Kind == desktopv1.PointerAction_KIND_RELATIVE_MOVE {
		return b.call(ctx, "NotifyPointerMotion", b.session, map[string]dbus.Variant{}, p.X, p.Y)
	}
	if p.Kind != desktopv1.PointerAction_KIND_RELATIVE_DOWN && p.Kind != desktopv1.PointerAction_KIND_RELATIVE_UP {
		if err := b.call(ctx, "NotifyPointerMotionAbsolute", b.session, map[string]dbus.Variant{}, b.stream, p.X*float64(b.logicalWidth)/float64(b.width), p.Y*float64(b.logicalHeight)/float64(b.height)); err != nil {
			return err
		}
	}
	if p.Kind == desktopv1.PointerAction_KIND_MOVE {
		return nil
	}
	button := uint32(0x110) // Linux input-event-codes.h: BTN_LEFT.
	if p.Button == desktopv1.PointerAction_BUTTON_SECONDARY {
		button = 0x111 // BTN_RIGHT
	} else if p.Button == desktopv1.PointerAction_BUTTON_MIDDLE {
		button = 0x112 // BTN_MIDDLE
	}
	down := p.Kind == desktopv1.PointerAction_KIND_DOWN || p.Kind == desktopv1.PointerAction_KIND_RELATIVE_DOWN
	up := p.Kind == desktopv1.PointerAction_KIND_UP || p.Kind == desktopv1.PointerAction_KIND_RELATIVE_UP
	if down && b.heldButtons[button] {
		return nil
	}
	if up && !b.heldButtons[button] {
		return ErrUnavailable
	}
	if p.Kind == desktopv1.PointerAction_KIND_CLICK && b.heldButtons[button] {
		return ErrUnavailable
	}
	if down || p.Kind == desktopv1.PointerAction_KIND_CLICK {
		if b.heldButtons == nil {
			b.heldButtons = make(map[uint32]bool)
		}
		// Record before sending; a transport failure may follow the press effect.
		b.heldButtons[button] = true
		if err := b.call(ctx, "NotifyPointerButton", b.session, map[string]dbus.Variant{}, int32(button), uint32(1)); err != nil {
			return err
		}
	}
	if up || p.Kind == desktopv1.PointerAction_KIND_CLICK {
		if err := b.call(ctx, "NotifyPointerButton", b.session, map[string]dbus.Variant{}, int32(button), uint32(0)); err != nil {
			return err
		}
		delete(b.heldButtons, button)
	}
	return nil
}

func (b *Backend) wheel(ctx context.Context, w *desktopv1.WheelAction) error {
	if b.stream == 0 || b.logicalWidth <= 0 || b.logicalHeight <= 0 || b.width <= 0 || b.height <= 0 {
		return ErrUnavailable
	}
	if err := b.call(ctx, "NotifyPointerMotionAbsolute", b.session, map[string]dbus.Variant{}, b.stream, w.X*float64(b.logicalWidth)/float64(b.width), w.Y*float64(b.logicalHeight)/float64(b.height)); err != nil {
		return err
	}
	return b.call(ctx, "NotifyPointerAxis", b.session, map[string]dbus.Variant{}, float64(w.HorizontalTicks*15), float64(w.VerticalTicks*15))
}

func (b *Backend) key(ctx context.Context, k *desktopv1.KeyAction) error {
	keysym, ok := keySym(k.Key)
	if !ok {
		return ErrUnavailable
	}
	send := func(state uint32) error {
		return b.call(ctx, "NotifyKeyboardKeysym", b.session, map[string]dbus.Variant{}, keysym, state)
	}
	switch k.Kind {
	case desktopv1.KeyAction_KIND_DOWN:
		if b.heldKeys == nil {
			b.heldKeys = make(map[int32]bool)
		}
		if b.heldKeys[keysym] {
			return nil
		}
		// Record before sending; a transport failure may follow the press effect.
		b.heldKeys[keysym] = true
		return send(1)
	case desktopv1.KeyAction_KIND_UP:
		if !b.heldKeys[keysym] {
			return ErrUnavailable
		}
		if err := send(0); err != nil {
			return err
		}
		delete(b.heldKeys, keysym)
		return nil
	case desktopv1.KeyAction_KIND_PRESS:
		if b.heldKeys != nil && b.heldKeys[keysym] {
			return ErrUnavailable
		}
		if b.heldKeys == nil {
			b.heldKeys = make(map[int32]bool)
		}
		b.heldKeys[keysym] = true
		if err := send(1); err != nil {
			return err
		}
		if err := send(0); err != nil {
			return err
		}
		delete(b.heldKeys, keysym)
		return nil
	}
	return ErrUnavailable
}

func keySym(key string) (int32, bool) {
	key = strings.TrimSpace(key)
	if len([]rune(key)) == 1 {
		return int32([]rune(key)[0]), true
	}
	m := map[string]int32{
		"ENTER": 0xff0d, "RETURN": 0xff0d, "ESC": 0xff1b, "ESCAPE": 0xff1b,
		"TAB": 0xff09, "BACKSPACE": 0xff08, "SPACE": 0x20,
		"HOME": 0xff50, "LEFT": 0xff51, "UP": 0xff52, "RIGHT": 0xff53, "DOWN": 0xff54,
		"PAGEUP": 0xff55, "PAGEDOWN": 0xff56, "END": 0xff57, "INSERT": 0xff63, "DELETE": 0xffff,
		"SHIFT": 0xffe1, "SHIFTLEFT": 0xffe1, "SHIFTRIGHT": 0xffe2,
		"CTRL": 0xffe3, "CONTROL": 0xffe3, "CTRLLEFT": 0xffe3, "CONTROLLEFT": 0xffe3,
		"CTRLRIGHT": 0xffe4, "CONTROLRIGHT": 0xffe4,
		"ALT": 0xffe9, "ALTLEFT": 0xffe9, "ALTRIGHT": 0xffea,
		"META": 0xffeb, "METALEFT": 0xffeb, "METARIGHT": 0xffec, "SUPER": 0xffeb, "COMMAND": 0xffeb,
		"F1": 0xffbe, "F2": 0xffbf, "F3": 0xffc0, "F4": 0xffc1, "F5": 0xffc2, "F6": 0xffc3,
		"F7": 0xffc4, "F8": 0xffc5, "F9": 0xffc6, "F10": 0xffc7, "F11": 0xffc8, "F12": 0xffc9,
	}
	v, ok := m[strings.ToUpper(key)]
	return v, ok
}

func (b *Backend) call(ctx context.Context, method string, args ...any) error {
	if b.callFn != nil {
		return b.callFn(ctx, method, args...)
	}
	ctx, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	return b.conn.Object(portalName, portalPath).CallWithContext(ctx, "org.freedesktop.portal.RemoteDesktop."+method, 0, args...).Err
}

func (b *Backend) closeSession(ctx context.Context, path dbus.ObjectPath) error {
	if b.callFn != nil {
		return b.callFn(ctx, "Session.Close", path)
	}
	ctx, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	return b.conn.Object(portalName, path).CallWithContext(ctx, "org.freedesktop.portal.Session.Close", 0).Err
}

func (b *Backend) portalRequest(ctx context.Context, iface, method string, args ...any) (map[string]dbus.Variant, error) {
	if len(args) == 0 {
		return nil, ErrUnavailable
	}
	options, ok := args[len(args)-1].(map[string]dbus.Variant)
	if !ok {
		return nil, ErrUnavailable
	}
	// Each portal Request object lives on the shared session bus. Reusing the
	// portal's default token can collide with an earlier request, even after
	// its response has arrived.
	copyOptions := make(map[string]dbus.Variant, len(options)+1)
	for key, value := range options {
		copyOptions[key] = value
	}
	copyOptions["handle_token"] = dbus.MakeVariant("vrooli" + strings.ReplaceAll(uuid.NewString(), "-", ""))
	args = append([]any(nil), args...)
	args[len(args)-1] = copyOptions
	if b.requestFn != nil {
		return b.requestFn(ctx, iface, method, args...)
	}
	ctx, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	ch := make(chan *dbus.Signal, 8)
	b.conn.Signal(ch)
	defer b.conn.RemoveSignal(ch)
	matchIface := dbus.WithMatchInterface(requestIface)
	matchMember := dbus.WithMatchMember("Response")
	if err := b.conn.AddMatchSignal(matchIface, matchMember); err != nil {
		return nil, ErrUnavailable
	}
	defer b.conn.RemoveMatchSignal(matchIface, matchMember)
	var request dbus.ObjectPath
	if err := b.conn.Object(portalName, portalPath).CallWithContext(ctx, iface+"."+method, 0, args...).Store(&request); err != nil || request == "" {
		return nil, ErrPermissionDenied
	}
	for {
		select {
		case <-ctx.Done():
			// Cancellation of the D-Bus method call does not cancel the portal
			// Request object or dismiss its consent dialog.
			cleanup, stop := context.WithTimeout(context.Background(), 2*time.Second)
			_ = b.conn.Object(portalName, request).CallWithContext(cleanup, requestIface+".Close", 0).Err
			stop()
			return nil, ctx.Err()
		case signal := <-ch:
			if signal == nil || signal.Path != request || len(signal.Body) != 2 {
				continue
			}
			code, ok := signal.Body[0].(uint32)
			if !ok {
				return nil, ErrUnavailable
			}
			if code != 0 {
				return nil, ErrPermissionDenied
			}
			results, ok := signal.Body[1].(map[string]dbus.Variant)
			if !ok {
				return nil, ErrUnavailable
			}
			return results, nil
		}
	}
}

func decodePNG(data []byte) (*image.RGBA, error) {
	if len(data) == 0 || len(data) > maxCaptureBytes {
		return nil, ErrUnavailable
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxCapturePixels {
		return nil, ErrUnavailable
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnavailable
	}
	rgba := image.NewRGBA(decoded.Bounds())
	for y := decoded.Bounds().Min.Y; y < decoded.Bounds().Max.Y; y++ {
		for x := decoded.Bounds().Min.X; x < decoded.Bounds().Max.X; x++ {
			rgba.Set(x, y, decoded.At(x, y))
		}
	}
	return rgba, nil
}

var _ sessions.DesktopNative = (*Backend)(nil)
