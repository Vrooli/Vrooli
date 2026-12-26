//go:build darwin && cgo

package host

/*
#include <ApplicationServices/ApplicationServices.h>
#include <stdint.h>
#include <stdbool.h>

// Keep Core Foundation object lifetimes on the native side of the cgo call.
// A terminal release uses the current cursor, even if geometry has changed.
static int vrooli_post_event(CGEventRef event, uint32_t held, uint32_t released) {
    if (event == NULL) return 0;
    CGEventFlags flags = CGEventSourceFlagsState(kCGEventSourceStateHIDSystemState);
    CGEventSetFlags(event, (flags & ~(CGEventFlags)released) | held);
    CGEventPost(kCGHIDEventTap, event);
    CFRelease(event);
    return 1;
}

static int vrooli_pointer(CGEventType kind, CGMouseButton button, double x, double y,
                          bool releaseHere, uint32_t held, uint32_t released) {
    CGPoint position = CGPointMake(x, y);
    if (releaseHere) {
        CGEventRef current = CGEventCreate(NULL);
        if (!current) return 0;
        position = CGEventGetLocation(current);
        CFRelease(current);
    }
    return vrooli_post_event(CGEventCreateMouseEvent(NULL, kind, position, button), held, released);
}

static int vrooli_scroll(double x, double y, int vertical, int horizontal, uint32_t held, uint32_t released) {
    // Positive horizontal ticks in Device Control scroll right.
    CGEventRef event = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, 2, vertical, -horizontal);
    if (event) CGEventSetLocation(event, CGPointMake(x, y));
    return vrooli_post_event(event, held, released);
}

static int vrooli_key(uint16_t code, bool down, const uint16_t *text, int length, uint32_t held, uint32_t released) {
    CGEventRef event = CGEventCreateKeyboardEvent(NULL, code, down);
    if (event && length) CGEventKeyboardSetUnicodeString(event, length, text);
    return vrooli_post_event(event, held, released);
}
*/
import "C"

import (
	"unicode/utf16"
	"unsafe"

	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
)

func postQuartzEvent(event quartzEvent) error {
	if !bool(C.CGPreflightPostEventAccess()) {
		return ErrPermissionDenied
	}
	var sent C.int
	held, released := C.uint32_t(event.flags), C.uint32_t(event.released)
	switch {
	case event.pointer != nil:
		p := event.pointer
		button := C.CGMouseButton(C.kCGMouseButtonLeft)
		down, up, drag := C.CGEventType(C.kCGEventLeftMouseDown), C.CGEventType(C.kCGEventLeftMouseUp), C.CGEventType(C.kCGEventLeftMouseDragged)
		switch p.Button {
		case desktopv1.PointerAction_BUTTON_SECONDARY:
			button = C.kCGMouseButtonRight
			down, up, drag = C.kCGEventRightMouseDown, C.kCGEventRightMouseUp, C.kCGEventRightMouseDragged
		case desktopv1.PointerAction_BUTTON_MIDDLE:
			button = C.kCGMouseButtonCenter
			down, up, drag = C.kCGEventOtherMouseDown, C.kCGEventOtherMouseUp, C.kCGEventOtherMouseDragged
		}
		var kind C.CGEventType
		switch p.Kind {
		case desktopv1.PointerAction_KIND_MOVE:
			kind = C.kCGEventMouseMoved
			if p.Button != desktopv1.PointerAction_BUTTON_UNSPECIFIED {
				kind = drag
			}
		case desktopv1.PointerAction_KIND_DOWN:
			kind = down
		case desktopv1.PointerAction_KIND_UP:
			kind = up
		default:
			return ErrUnavailable
		}
		sent = C.vrooli_pointer(kind, button, C.double(p.X), C.double(p.Y), C.bool(event.releaseHere), held, released)
	case event.wheel != nil:
		w := event.wheel
		sent = C.vrooli_scroll(C.double(w.X), C.double(w.Y), C.int(w.VerticalTicks), C.int(w.HorizontalTicks), held, released)
	default:
		var text []uint16
		if event.character != 0 {
			text = utf16.Encode([]rune{event.character})
		}
		sent = C.vrooli_key(C.uint16_t(event.code), C.bool(event.down), (*C.uint16_t)(unsafe.Pointer(unsafe.SliceData(text))), C.int(len(text)), held, released)
	}
	if sent == 0 {
		return ErrUnavailable
	}
	return nil
}
