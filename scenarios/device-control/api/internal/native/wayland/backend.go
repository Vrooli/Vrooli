// Package wayland implements the compositor-mediated Linux desktop boundary.
// It deliberately uses the XDG desktop portals instead of XWayland or shell
// helpers. A portal grant is established in the logged-in user session and
// every operation remains bound to that session.
package wayland

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/godbus/dbus/v5"
	"github.com/google/uuid"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopinput"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	portalName              = "org.freedesktop.portal.Desktop"
	portalPath              = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	requestIface            = "org.freedesktop.portal.Request"
	maxCapturePixels        = 64 << 20
	portalTimeout           = 30 * time.Second
	deviceKeyboard   uint32 = 1
	devicePointer    uint32 = 2
)

var (
	ErrUnavailable      = errors.New("Wayland portal desktop unavailable")
	ErrPermissionDenied = sessions.ErrDesktopSharingDeclined
)

// Backend is safe for concurrent controller calls. Portal requests are
// serialized because a single helper owns one short-lived remote-desktop
// grant. The portal never receives a caller-supplied object path.
type Backend struct {
	mu              sync.Mutex
	conn            *dbus.Conn
	busID           string
	compositor      string
	session         dbus.ObjectPath
	screenSession   dbus.ObjectPath
	stream          uint32
	streamSerial    uint64
	logicalWidth    int32
	logicalHeight   int32
	started         bool
	inputAllowed    bool
	heldKeys        map[int32]bool
	heldButtons     map[uint32]bool
	displayID       string
	revision        string
	geometryStream  bool
	width           int
	height          int
	closed          atomic.Bool
	grant           atomic.Pointer[portalGrant]
	closeOnce       sync.Once
	closeErr        error
	requestFn       func(context.Context, string, string, ...any) (map[string]dbus.Variant, error)
	callFn          func(context.Context, string, ...any) error
	sessionCheckFn  func(context.Context) error
	login           *SessionProbe
	loginID         string
	compositorOwner string
	restore         *RestoreGrant
	ownerKey        string
	restoreActor    string
	openRemoteFn    func(context.Context, dbus.ObjectPath) (*os.File, error)
	newFrames       func(context.Context, *os.File, PipeWireStream, int, int) (portalFrames, error)
	frames          portalFrames
	frameCancel     context.CancelFunc
}

func PortalDisplayID(compositor string) string { return "wayland-" + compositor + "-portal" }

func New(ctx context.Context, compositor string) (*Backend, error) {
	compositor = strings.ToLower(strings.TrimSpace(compositor))
	if compositor != "gnome" && compositor != "kde" {
		return nil, ErrUnavailable
	}
	// Bind to the current user's runtime bus, not an inherited or remotely
	// supplied DBUS_SESSION_BUS_ADDRESS that could select a different bus.
	conn, err := userBus()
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
	detected, owner, err := compositorIdentity(ctx, b.conn)
	if err != nil || detected != b.compositor {
		_ = b.Close()
		return nil, ErrCompositor
	}
	b.compositorOwner = owner
	b.login = &SessionProbe{}
	b.loginID = sessionID
	if err = b.CheckSession(ctx); err != nil {
		_ = b.Close()
		return nil, err
	}
	return b, nil
}

type PipeWireStream struct {
	NodeID        uint32
	Serial        uint64
	LogicalWidth  int32
	LogicalHeight int32
	InputAllowed  bool
}

func (b *Backend) grantedStream() PipeWireStream {
	return PipeWireStream{NodeID: b.stream, Serial: b.streamSerial, LogicalWidth: b.logicalWidth, LogicalHeight: b.logicalHeight, InputAllowed: b.inputAllowed}
}

// OpenPipeWireStream returns a caller-owned connection to the exact monitor
// stream granted by the portal. Closing the returned file does not close the
// portal session; Close releases the session and held input separately.
func (b *Backend) OpenPipeWireStream(ctx context.Context) (*os.File, PipeWireStream, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.openPipeWireStream(ctx)
}
func (b *Backend) openPipeWireStream(ctx context.Context) (*os.File, PipeWireStream, error) {
	if err := b.CheckSession(ctx); err != nil {
		return nil, PipeWireStream{}, err
	}
	if err := b.ensureRemoteDesktop(ctx); err != nil {
		return nil, PipeWireStream{}, err
	}
	if b.stream == 0 || b.screenSession == "" || b.screenSession != b.session {
		return nil, PipeWireStream{}, ErrUnavailable
	}
	stream := b.grantedStream()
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
	grant := b.grant.Load()
	if grant == nil || grant.revoked() {
		return nil, PipeWireStream{}, ErrUnavailable
	}
	if err := b.conn.Object(grant.owner, portalPath).CallWithContext(bounded, "org.freedesktop.portal.ScreenCast.OpenPipeWireRemote", dbus.FlagNoAutoStart, b.session, map[string]dbus.Variant{}).Store(&fd); err != nil || int(fd) < 0 {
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
	return b.bindStreamFrame(ctx, stream, width, height)
}
func (b *Backend) bindStreamFrame(ctx context.Context, stream PipeWireStream, width, height int) (string, string, error) {
	if err := b.CheckSession(ctx); err != nil {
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

// The lease monitor can recheck the immutable login and bus while an
// observation awaits consent. Only the transient grant uses the input lock.
func (b *Backend) CheckSession(ctx context.Context) error {
	if b.closed.Load() || ctx.Err() != nil || b.grant.Load().revoked() {
		return ErrUnavailable
	}
	if b.sessionCheckFn != nil {
		return b.sessionCheckFn(ctx)
	}
	if b.conn == nil && b.requestFn == nil {
		return ErrUnavailable
	}
	if b.login != nil {
		if !b.sameCompositor(ctx) {
			return ErrCompositor
		}
		facts, err := b.login.Check(ctx)
		if err != nil || VerifySession(facts, b.loginID, 0, uint32(os.Getuid()), time.Now()) != nil {
			return ErrUnavailable
		}
	}
	if grant := b.grant.Load(); grant != nil {
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var current string
		if err := b.conn.BusObject().CallWithContext(bounded, "org.freedesktop.DBus.GetNameOwner", dbus.FlagNoAutoStart, portalName).Store(&current); err != nil || current != grant.owner || grant.revoked() {
			return ErrUnavailable
		}
	} else if b.conn != nil && b.busID != "" {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var current string
		if err := b.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetId", dbus.FlagNoAutoStart).Store(&current); err != nil || current != b.busID {
			return ErrUnavailable
		}
	}
	return nil
}

// The helper and companion use the same monitor geometry and frame reader.
type portalFrames interface {
	Next(context.Context) ([]byte, error)
	Close() error
}

func (s PipeWireStream) FrameSize() (int, int, error) {
	w, h := int(s.LogicalWidth), int(s.LogicalHeight)
	if w <= 0 || h <= 0 || w > 65535 || h > 65535 {
		return 0, 0, ErrUnavailable
	}
	// Bound the largest edge and keep even VP8 dimensions.
	if w > 1280 || h > 1280 {
		if w >= h {
			h = h * 1280 / w
			w = 1280
		} else {
			w = w * 1280 / h
			h = 1280
		}
	}
	w -= w % 2
	h -= h % 2
	if w < 2 || h < 2 {
		return 0, 0, ErrUnavailable
	}
	return w, h, nil
}

func (b *Backend) NeedsSharing(control bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.frames == nil || (control && !b.inputAllowed)
}

// PrepareObservation runs after signed admission, outside the helper's
// database transaction. The local portal can take time to confirm a grant.
func (b *Backend) PrepareObservation(ctx context.Context, lease sessions.DesktopLease) (err error) {
	control := lease.Control
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.frames != nil {
		if control && !b.inputAllowed {
			return ErrPermissionDenied
		}
		return nil
	}
	defer func() {
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			err = errors.Join(err, b.endSharing(cleanup))
		}
	}()
	if b.ownerKey != "" {
		if lease.Actor == "" {
			return ErrPermissionDenied
		}
		if b.restoreActor != lease.Actor {
			b.restoreActor = lease.Actor
			b.restore = OwnerGrant(b.compositor, b.ownerKey, lease.Actor, credentialauthority.Default)
		}
	}
	bounded, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	remote, stream, err := b.openPipeWireStream(bounded)
	if err != nil {
		return err
	}
	defer remote.Close()
	if control && !stream.InputAllowed {
		return ErrPermissionDenied
	}
	w, h, err := stream.FrameSize()
	if err != nil {
		return err
	}
	start := b.newFrames
	if start == nil {
		start = startPortalFrames
	}
	capture, stop := context.WithCancel(context.Background())
	b.frameCancel = stop
	b.frames, err = start(capture, remote, stream, w, h)
	if err != nil || b.frames == nil {
		return ErrUnavailable
	}
	return b.CheckSession(ctx)
}

func (b *Backend) Observe(ctx context.Context) (sessions.DesktopObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.CheckSession(ctx); err != nil {
		return sessions.DesktopObservation{}, err
	}
	if b.frames == nil {
		return sessions.DesktopObservation{}, ErrUnavailable
	}
	stream := b.grantedStream()
	w, h, err := stream.FrameSize()
	if err != nil {
		return sessions.DesktopObservation{}, err
	}
	read, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	data, err := b.frames.Next(read)
	if err != nil || len(data) != w*h*4 {
		// A broken capture must retire its old input geometry immediately.
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer stop()
		return sessions.DesktopObservation{}, errors.Join(ErrUnavailable, b.endSharing(cleanup))
	}
	display, revision, err := b.bindStreamFrame(ctx, stream, w, h)
	if err != nil {
		return sessions.DesktopObservation{}, err
	}
	img := &image.RGBA{Pix: data, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	return sessions.DesktopObservation{Image: img, DisplayID: display, GeometryRevision: revision, CapturedAt: time.Now().UTC()}, nil
}

func (b *Backend) Validate(ctx context.Context, command sessions.DesktopCommand) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.CheckSession(ctx); err != nil {
		return err
	}
	if b.conn == nil && b.requestFn == nil || command.GeometryRevision == "" || command.GeometryRevision != b.revision {
		return ErrUnavailable
	}
	return b.validateAction(command)
}

func (b *Backend) Apply(ctx context.Context, command sessions.DesktopCommand) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.CheckSession(ctx); err != nil {
		return err
	}
	if b.conn == nil && b.requestFn == nil || command.GeometryRevision == "" || command.GeometryRevision != b.revision {
		return ErrUnavailable
	}
	if err := b.validateAction(command); err != nil {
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
	return b.releaseHeld(ctx)
}

func (b *Backend) releaseHeld(ctx context.Context) error {
	if b.grant.Load().revoked() {
		clear(b.heldKeys)
		clear(b.heldButtons)
		return nil
	}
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

// EndSharing closes the compositor session when the last signed admission
// ends. A later viewer must obtain a fresh grant and frame revision.
func (b *Backend) EndSharing(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.endSharing(ctx)
}

func (b *Backend) endSharing(ctx context.Context) error {
	b.revision, b.geometryStream, b.inputAllowed = "", false, false
	err := b.releaseHeld(ctx)
	if b.frameCancel != nil {
		b.frameCancel()
		b.frameCancel = nil
	}
	if b.frames != nil {
		err = errors.Join(err, b.frames.Close())
		b.frames = nil
	}
	if b.started && b.session != "" && (b.conn != nil || b.callFn != nil) {
		if closeErr := b.closeSession(ctx, b.session); closeErr != nil {
			return errors.Join(err, closeErr)
		}
	}
	b.stopWatching()
	clear(b.heldKeys)
	clear(b.heldButtons)
	b.started = false
	b.session, b.screenSession, b.revision = "", "", ""
	b.stream, b.streamSerial, b.logicalWidth, b.logicalHeight = 0, 0, 0, 0
	return err
}

func (b *Backend) Close() error {
	b.closeOnce.Do(func() {
		b.closed.Store(true)
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.login != nil {
			b.login.Close()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		b.closeErr = errors.Join(b.closeErr, b.endSharing(ctx))
		cancel()
		if b.conn != nil {
			b.stopWatching()
			b.conn.Close()
		}
	})
	return b.closeErr
}

func (b *Backend) validateAction(command sessions.DesktopCommand) error {
	if !b.started || !b.geometryStream || b.stream == 0 || b.session == "" || b.screenSession != b.session {
		return ErrUnavailable
	}
	if !b.inputAllowed {
		return ErrPermissionDenied
	}
	var action desktopv1.Action
	if len(command.Payload) == 0 || len(command.Payload) > 64*1024 || protojson.Unmarshal(command.Payload, &action) != nil {
		return ErrUnavailable
	}
	if p := action.GetPointer(); p != nil {
		if p.Kind >= desktopv1.PointerAction_KIND_RELATIVE_MOVE && p.Kind <= desktopv1.PointerAction_KIND_RELATIVE_UP {
			if p.DisplayId != b.displayID || !desktopinput.RelativePointer(p) {
				return ErrUnavailable
			}
			return nil
		}
		if math.IsNaN(p.X) || math.IsNaN(p.Y) || p.DisplayId != b.displayID || p.Kind < desktopv1.PointerAction_KIND_MOVE || p.Kind > desktopv1.PointerAction_KIND_CLICK || p.X < 0 || p.Y < 0 || p.X >= float64(b.width) || p.Y >= float64(b.height) {
			return ErrUnavailable
		}
		if p.Kind != desktopv1.PointerAction_KIND_MOVE && p.Button != desktopv1.PointerAction_BUTTON_PRIMARY && p.Button != desktopv1.PointerAction_BUTTON_SECONDARY && p.Button != desktopv1.PointerAction_BUTTON_MIDDLE {
			return ErrUnavailable
		}
		return nil
	}
	if k := action.GetKey(); k != nil {
		if _, ok := keySym(k.Key); !ok || k.Kind < desktopv1.KeyAction_KIND_DOWN || k.Kind > desktopv1.KeyAction_KIND_PRESS {
			return ErrUnavailable
		}
		return nil
	}
	if w := action.GetWheel(); w != nil {
		if math.IsNaN(w.X) || math.IsNaN(w.Y) || w.DisplayId != b.displayID || w.X < 0 || w.Y < 0 || w.X >= float64(b.width) || w.Y >= float64(b.height) || w.VerticalTicks < -20 || w.VerticalTicks > 20 || w.HorizontalTicks < -20 || w.HorizontalTicks > 20 || (w.VerticalTicks == 0 && w.HorizontalTicks == 0) {
			return ErrUnavailable
		}
		return nil
	}
	return ErrUnavailable
}

func NewForSharing(ctx context.Context, compositor string, grant *RestoreGrant) (*Backend, error) {
	b, err := New(ctx, compositor)
	if err != nil {
		return nil, err
	}
	if grant != nil && b.supportsRestore(ctx) {
		b.restore = grant
	}
	return b, nil
}

// EnableOwnerSharing binds the chooser to the signed lease actor. A Portal
// account and the local Studio operator can share the same desktop helper.
func (b *Backend) EnableOwnerSharing(ctx context.Context, signer string) {
	if signer != "" && b.supportsRestore(ctx) {
		b.ownerKey = signer
	}
}

func (b *Backend) supportsRestore(ctx context.Context) bool {
	return b.portalUint(ctx, "org.freedesktop.portal.RemoteDesktop", "version") >= 2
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
		return ErrUnavailable
	}
	path, ok := sessionPath(variant)
	if !ok || path == "" {
		return ErrUnavailable
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		b.screenSession = ""
		defer b.stopWatching()
		if b.conn != nil || b.callFn != nil {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err = errors.Join(err, b.closeSession(cleanup, path))
		}
	}()
	if err := b.watchSession(ctx, path); err != nil {
		return err
	}
	options := map[string]dbus.Variant{"types": dbus.MakeVariant(deviceKeyboard | devicePointer)}
	if b.restore != nil {
		b.restore.selectDevices(options)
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
	// An absolute pointer requires a ScreenCast stream. The portal may omit it
	// for keyboard-only grants; refusing in that case prevents a wrong-target
	// relative motion from being mistaken for a coordinate action.
	if stream, serial, width, height, ok := extractStream(started["streams"]); ok {
		b.stream, b.streamSerial, b.logicalWidth, b.logicalHeight = stream, serial, width, height
	}
	// The compositor can share a screen with remote interaction disabled.
	// Requesting keyboard and pointer access does not prove either was granted.
	devices, _ := started["devices"].Value().(uint32)
	b.inputAllowed = devices&(deviceKeyboard|devicePointer) == deviceKeyboard|devicePointer
	// Replaying a view-only approval on the next control request would
	// prevent the owner from ever choosing to enable remote interaction.
	if b.restore != nil && b.stream != 0 && b.inputAllowed {
		token, _ := started["restore_token"].Value().(string)
		b.restore.remember(token)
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
	if err := b.conn.Object(portalName, portalPath).CallWithContext(bounded, "org.freedesktop.DBus.Properties.Get", dbus.FlagNoAutoStart, iface, property).Store(&value); err != nil {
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
	if r, n := utf8.DecodeRuneInString(key); n == len(key) {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return 0, false
		}
		// XKB maps Latin-1 directly and uses the Unicode keysym range beyond it.
		if r > 0xff {
			return int32(r) | 0x01000000, true
		}
		return int32(r), true
	}
	key = strings.TrimSpace(key)
	m := map[string]int32{
		"ENTER": 0xff0d, "RETURN": 0xff0d, "ESC": 0xff1b, "ESCAPE": 0xff1b,
		"TAB": 0xff09, "BACKSPACE": 0xff08, "SPACE": 0x20,
		"ARROWLEFT": 0xff51, "ARROWUP": 0xff52, "ARROWRIGHT": 0xff53, "ARROWDOWN": 0xff54,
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
	grant := b.grant.Load()
	if grant == nil || grant.revoked() {
		return ErrUnavailable
	}
	return b.conn.Object(grant.owner, portalPath).CallWithContext(ctx, "org.freedesktop.portal.RemoteDesktop."+method, dbus.FlagNoAutoStart, args...).Err
}

func (b *Backend) closeSession(ctx context.Context, path dbus.ObjectPath) error {
	if b.callFn != nil {
		return b.callFn(ctx, "Session.Close", path)
	}
	ctx, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	owner := portalName
	if grant := b.grant.Load(); grant != nil {
		if grant.revoked() {
			return nil
		}
		owner = grant.owner
	}
	err := b.conn.Object(owner, path).CallWithContext(ctx, sessionIface+".Close", dbus.FlagNoAutoStart).Err
	var remote dbus.Error
	if errors.As(err, &remote) && (remote.Name == "org.freedesktop.DBus.Error.UnknownObject" || remote.Name == "org.freedesktop.DBus.Error.NameHasNoOwner") {
		return nil
	}
	return err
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
	if err := b.conn.Object(portalName, portalPath).CallWithContext(ctx, iface+"."+method, 0, args...).Store(&request); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var remote dbus.Error
		if errors.As(err, &remote) && (remote.Name == "org.freedesktop.portal.Error.NotAllowed" || remote.Name == "org.freedesktop.DBus.Error.AccessDenied") {
			return nil, ErrPermissionDenied
		}
		return nil, ErrUnavailable
	}
	var sender string
	if !request.IsValid() || b.conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", dbus.FlagNoAutoStart, portalName).Store(&sender) != nil || sender == "" {
		return nil, ErrUnavailable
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
			if signal == nil {
				return nil, ErrUnavailable
			}
			if signal.Sender != sender || signal.Name != requestIface+".Response" || signal.Path != request || len(signal.Body) != 2 {
				continue
			}
			code, ok := signal.Body[0].(uint32)
			if !ok {
				return nil, ErrUnavailable
			}
			if code == 1 {
				return nil, ErrPermissionDenied
			}
			if code != 0 {
				return nil, ErrUnavailable
			}
			results, ok := signal.Body[1].(map[string]dbus.Variant)
			if !ok {
				return nil, ErrUnavailable
			}
			return results, nil
		}
	}
}
