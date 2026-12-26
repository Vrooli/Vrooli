//go:build windows

package host

import (
	"context"
	"image"
	"os"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"
	"unsafe"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"golang.org/x/sys/windows"
)

// Use this process's interactive desktop only. Never attach a service to
// another login or switch to the secure desktop.
type windowsDesktop struct {
	session      uint32
	user, domain string
}

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	gdi           = windows.NewLazySystemDLL("gdi32.dll")
	wtsQuery      = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")
	openDesktop   = user32.NewProc("OpenInputDesktop")
	closeDesktop  = user32.NewProc("CloseDesktop")
	getObjectInfo = user32.NewProc("GetUserObjectInformationW")
	getMetrics    = user32.NewProc("GetSystemMetrics")
	getDC         = user32.NewProc("GetDC")
	releaseDC     = user32.NewProc("ReleaseDC")
	setDPI        = user32.NewProc("SetThreadDpiAwarenessContext")
	sendInput     = user32.NewProc("SendInput")
	newDC         = gdi.NewProc("CreateCompatibleDC")
	deleteDC      = gdi.NewProc("DeleteDC")
	dibSection    = gdi.NewProc("CreateDIBSection")
	deleteObject  = gdi.NewProc("DeleteObject")
	selectObject  = gdi.NewProc("SelectObject")
	bitBlt        = gdi.NewProc("BitBlt")
	flushGDI      = gdi.NewProc("GdiFlush")
)

func bindWindowsDesktop(b *Backend) error {
	var w windowsDesktop
	token := windows.GetCurrentProcessToken()
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &w.session) != nil || w.session == 0 || token.IsElevated() || setDPI.Find() != nil {
		return ErrUnavailable
	}
	if b.session != "" && b.session != strconv.FormatUint(uint64(w.session), 10) {
		return ErrUnavailable
	}
	account, err := token.GetTokenUser()
	if err != nil {
		return ErrUnavailable
	}
	w.user, w.domain, _, err = account.User.Sid.LookupAccount("")
	if err != nil || w.user == "" || w.domain == "" {
		return ErrUnavailable
	}
	b.win = &w
	b.display = "main"
	b.nativeCapture = w.capture
	b.displayFacts = w.facts
	return nil
}

// OpenInputDesktop also succeeds for disconnected logins, so require the
// process user, domain and active WTS state on every check.
func (w *windowsDesktop) matches(class uintptr, want string) bool {
	var data *uint16
	var n uint32
	ok, _, _ := wtsQuery.Call(0, uintptr(w.session), class, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || data == nil {
		return false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(data)))
	if class == 8 {
		return n == 4 && *(*uint32)(unsafe.Pointer(data)) == windows.WTSActive
	}
	return n > 2 && n <= 2048 && n%2 == 0 && strings.EqualFold(windows.UTF16ToString(unsafe.Slice(data, n/2)), want)
}

func (w *windowsDesktop) facts(ctx context.Context) (desktopDisplay, error) {
	var facts desktopDisplay
	if ctx.Err() != nil || !w.matches(8, "") || !w.matches(5, w.user) || !w.matches(7, w.domain) {
		return facts, ErrUnavailable
	}
	desktop, _, _ := openDesktop.Call(0, 0, 1) // DESKTOP_READOBJECTS
	if desktop == 0 {
		return facts, ErrScreenLocked
	}
	defer closeDesktop.Call(desktop)
	var name [128]uint16
	var used uint32
	ok, _, _ := getObjectInfo.Call(desktop, 2, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&used)))
	if ok == 0 || !strings.EqualFold(windows.UTF16ToString(name[:]), "Default") {
		return facts, ErrScreenLocked
	}
	restore, err := pixelCoordinates()
	if err != nil {
		return facts, err
	}
	defer restore()
	width, _, _ := getMetrics.Call(0)
	height, _, _ := getMetrics.Call(1)
	if !validNativeFrame(int(width), int(height)) {
		return facts, ErrNoDisplay
	}
	return desktopDisplay{user: w.user, id: w.session, width: int(width), height: int(height), screen: true, input: true}, nil
}

func pixelCoordinates() (func(), error) {
	runtime.LockOSThread()
	prev, _, _ := setDPI.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2
	if prev == 0 {
		runtime.UnlockOSThread()
		return nil, ErrUnavailable
	}
	return func() { setDPI.Call(prev); runtime.UnlockOSThread() }, nil
}

// A top-down DIB covers only the primary monitor. Read directly from its
// BGRA memory while selected instead of going through PowerShell and PNG.
func (w *windowsDesktop) capture(ctx context.Context) (*image.RGBA, error) {
	f, err := w.facts(ctx)
	if err != nil {
		return nil, err
	}
	restore, err := pixelCoordinates()
	if err != nil {
		return nil, err
	}
	defer restore()
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		return nil, ErrNoDisplay
	}
	defer releaseDC.Call(0, screen)
	dc, _, _ := newDC.Call(screen)
	if dc == 0 {
		return nil, ErrUnavailable
	}
	defer deleteDC.Call(dc)
	info := [11]uint32{40, uint32(f.width), uint32(-f.height), 1 | 32<<16}
	var pixels *byte
	bmp, _, _ := dibSection.Call(screen, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bmp == 0 {
		return nil, ErrUnavailable
	}
	defer deleteObject.Call(bmp)
	old, _, _ := selectObject.Call(dc, bmp)
	if old == 0 || pixels == nil {
		return nil, ErrUnavailable
	}
	defer selectObject.Call(dc, old)
	ok, _, _ := bitBlt.Call(dc, 0, 0, uintptr(f.width), uintptr(f.height), screen, 0, 0, 0x40cc0020)
	flushed, _, _ := flushGDI.Call()
	if ok == 0 || flushed == 0 || ctx.Err() != nil {
		return nil, ErrUnavailable
	}
	return fromBGRA(unsafe.Slice(pixels, f.width*f.height*4), f.width, f.height, 4*f.width)
}

// Both shipped Windows targets (amd64 and arm64) use an eight-byte aligned
// INPUT union. SendInput reports how many records Windows accepted.
type windowsEvent struct {
	kind, pad uint32
	data      [8]uint32
}

func (w *windowsDesktop) send(ctx context.Context, events ...windowsEvent) error {
	if _, err := w.facts(ctx); err != nil {
		return err
	}
	if len(events) == 0 || unsafe.Sizeof(uintptr(0)) != 8 || ctx.Err() != nil {
		return ErrUnavailable
	}
	n, _, _ := sendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(events[0]))
	if n != uintptr(len(events)) {
		return ErrUnavailable
	}
	return nil
}

func (w *windowsDesktop) key(ctx context.Context, code uint16, down bool) error {
	event := windowsEvent{kind: 1}
	event.data[0] = uint32(code)
	if !down {
		event.data[1] = 2
	}
	if code >= 0x21 && code <= 0x2e || code == 0xa3 || code == 0xa5 {
		event.data[1] |= 1
	}
	return w.send(ctx, event)
}
func (w *windowsDesktop) character(ctx context.Context, ch rune) error {
	var keys []windowsEvent
	for _, unit := range utf16.Encode([]rune{ch}) {
		keys = append(keys, windowsEvent{kind: 1, data: [8]uint32{uint32(unit) << 16, 4}}, windowsEvent{kind: 1, data: [8]uint32{uint32(unit) << 16, 6}})
	}
	return w.send(ctx, keys...)
}
func mouseButton(button desktopv1.PointerAction_Button) uint32 {
	switch button {
	case desktopv1.PointerAction_BUTTON_PRIMARY:
		return 2
	case desktopv1.PointerAction_BUTTON_SECONDARY:
		return 8
	case desktopv1.PointerAction_BUTTON_MIDDLE:
		return 32
	}
	return 0
}
func (w *windowsDesktop) buttonUp(ctx context.Context, button desktopv1.PointerAction_Button) error {
	flag := mouseButton(button)
	if flag == 0 {
		return ErrUnavailable
	}
	return w.send(ctx, windowsEvent{data: [8]uint32{0, 0, 0, flag << 1}})
}
func (w *windowsDesktop) mouse(ctx context.Context, a *desktopv1.Action) error {
	f, err := w.facts(ctx)
	if err != nil {
		return err
	}
	var x, y int
	var events []windowsEvent
	if p := a.GetPointer(); p != nil {
		x, y = int(p.X), int(p.Y)
		if p.Kind != desktopv1.PointerAction_KIND_MOVE {
			flag := mouseButton(p.Button)
			if flag == 0 {
				return ErrUnavailable
			}
			if p.Kind == desktopv1.PointerAction_KIND_DOWN || p.Kind == desktopv1.PointerAction_KIND_CLICK {
				events = append(events, windowsEvent{data: [8]uint32{0, 0, 0, flag}})
			}
			if p.Kind == desktopv1.PointerAction_KIND_UP || p.Kind == desktopv1.PointerAction_KIND_CLICK {
				events = append(events, windowsEvent{data: [8]uint32{0, 0, 0, flag << 1}})
			}
			if len(events) == 0 {
				return ErrUnavailable
			}
		}
	} else if v := a.GetWheel(); v != nil {
		x, y = int(v.X), int(v.Y)
		if v.VerticalTicks != 0 {
			events = append(events, windowsEvent{data: [8]uint32{0, 0, uint32(v.VerticalTicks * 120), 0x0800}})
		}
		if v.HorizontalTicks != 0 {
			events = append(events, windowsEvent{data: [8]uint32{0, 0, uint32(v.HorizontalTicks * 120), 0x1000}})
		}
	} else {
		return ErrUnavailable
	}
	if x < 0 || x >= f.width || y < 0 || y >= f.height {
		return ErrUnavailable
	}
	move := windowsEvent{data: [8]uint32{uint32((x*65536 + 32768) / f.width), uint32((y*65536 + 32768) / f.height), 0, 0x8001}}
	return w.send(ctx, append([]windowsEvent{move}, events...)...)
}
