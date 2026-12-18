//go:build darwin && cgo

package host

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework ApplicationServices -framework ScreenCaptureKit -framework CoreGraphics -framework CoreMedia -framework CoreVideo -framework Foundation
#import <CoreGraphics/CoreGraphics.h>
#import <ApplicationServices/ApplicationServices.h>
#import <CoreMedia/CoreMedia.h>
#import <CoreVideo/CoreVideo.h>
#import <Foundation/Foundation.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <dispatch/dispatch.h>
#include <stdlib.h>
#include <string.h>

// This preflight is deliberately independent of SCShareableContent. No
// window list, screenshot, input event or pasteboard read is made on discovery.
static int vrooli_sck_display(unsigned int *display, int *width, int *height, int *screen, int *input) {
    @autoreleasepool {
        NSDictionary *session = CFBridgingRelease(CGSessionCopyCurrentDictionary());
        if (session == nil) return 0;
        if ([session[@"CGSSessionScreenIsLocked"] boolValue]) return 2;
        CGDirectDisplayID selected = CGMainDisplayID();
        if (selected == kCGNullDirectDisplay || !CGDisplayIsOnline(selected) || !CGDisplayIsActive(selected) || CGDisplayIsAsleep(selected)) return 3;
        CGRect bounds = CGDisplayBounds(selected);
        *display = selected;
        *width = (int)bounds.size.width;
        *height = (int)bounds.size.height;
        *screen = CGPreflightScreenCaptureAccess();
        *input = AXIsProcessTrusted() && CGPreflightPostEventAccess();
        return 1;
    }
}

@interface VrooliScreenCaptureOutput : NSObject <SCStreamOutput>
@property(nonatomic, strong) dispatch_semaphore_t frameSemaphore;
@property(nonatomic, assign) CVPixelBufferRef frame;
@end

@implementation VrooliScreenCaptureOutput
- (void)dealloc {
    if (_frame != NULL) CVPixelBufferRelease(_frame);
}
- (void)stream:(SCStream *)stream
 didOutputSampleBuffer:(CMSampleBufferRef)sampleBuffer
          ofType:(SCStreamOutputType)type {
    if (type != SCStreamOutputTypeScreen || self.frame != NULL ||
        !CMSampleBufferIsValid(sampleBuffer) || !CMSampleBufferDataIsReady(sampleBuffer)) return;
    CFArrayRef attachments = CMSampleBufferGetSampleAttachmentsArray(sampleBuffer, false);
    if (!attachments || !CFArrayGetCount(attachments)) return;
    NSDictionary *info = (__bridge NSDictionary *)CFArrayGetValueAtIndex(attachments, 0);
    NSNumber *status = info[SCStreamFrameInfoStatus];
    if (!status || status.integerValue != SCFrameStatusComplete) return;
    CVPixelBufferRef buffer = CMSampleBufferGetImageBuffer(sampleBuffer);
    if (buffer == NULL || CVPixelBufferGetPixelFormatType(buffer) != kCVPixelFormatType_32BGRA) return;
    self.frame = CVPixelBufferRetain(buffer);
    dispatch_semaphore_signal(self.frameSemaphore);
}
@end

// The callback keeps its own reference. Go can read the locked frame after
// the stream stops, and releases that single reference before publishing.
typedef struct {
    CVPixelBufferRef frame;
    const unsigned char *pixels;
    size_t stride;
} VrooliFrame;

static void vrooli_sck_release(VrooliFrame *out) {
    CVPixelBufferUnlockBaseAddress(out->frame, kCVPixelBufferLock_ReadOnly);
    CVPixelBufferRelease(out->frame);
}

static int vrooli_sck_capture(VrooliFrame *out, unsigned int selected, int width, int height, int timeoutMs) {
  @autoreleasepool {
    dispatch_time_t deadline = dispatch_time(DISPATCH_TIME_NOW, (int64_t)timeoutMs * NSEC_PER_MSEC);
    dispatch_semaphore_t contentSemaphore = dispatch_semaphore_create(0);
    dispatch_semaphore_t startSemaphore = dispatch_semaphore_create(0);
    __block SCShareableContent *content = nil;
    __block NSError *contentError = nil;
    [SCShareableContent getShareableContentExcludingDesktopWindows:NO
                                                 onScreenWindowsOnly:YES
                                                   completionHandler:^(SCShareableContent *value, NSError *error) {
        content = value;
        contentError = error;
        dispatch_semaphore_signal(contentSemaphore);
    }];
    if (dispatch_semaphore_wait(contentSemaphore, deadline) != 0 || contentError != nil || content.displays.count == 0) return 2;

    SCDisplay *display = nil;
    for (SCDisplay *candidate in content.displays) {
        if (candidate.displayID == selected && CGDisplayIsMain(selected)) {
            display = candidate;
            break;
        }
    }
    if (display == nil) return 2;
    SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:display excludingWindows:@[]];
    SCStreamConfiguration *configuration = [[SCStreamConfiguration alloc] init];
    configuration.width = width;
    configuration.height = height;
    configuration.pixelFormat = kCVPixelFormatType_32BGRA;
    configuration.queueDepth = 3;
    VrooliScreenCaptureOutput *output = [[VrooliScreenCaptureOutput alloc] init];
    output.frameSemaphore = dispatch_semaphore_create(0);
    SCStream *stream = [[SCStream alloc] initWithFilter:filter configuration:configuration delegate:nil];
    NSError *addError = nil;
    dispatch_queue_t sampleQueue = dispatch_queue_create("com.vrooli.device-control.screencapturekit", DISPATCH_QUEUE_SERIAL);
    if (![stream addStreamOutput:output type:SCStreamOutputTypeScreen sampleHandlerQueue:sampleQueue error:&addError]) return 3;
    __block BOOL started = NO;
    [stream startCaptureWithCompletionHandler:^(NSError *error) {
        started = (error == nil);
        dispatch_semaphore_signal(startSemaphore);
    }];
    BOOL ready = dispatch_semaphore_wait(startSemaphore, deadline) == 0 && started &&
                 dispatch_semaphore_wait(output.frameSemaphore, deadline) == 0;
    [stream stopCaptureWithCompletionHandler:nil];
    if (!ready || !output.frame) return 4;
    CVPixelBufferRef frame = output.frame;
    if (CVPixelBufferGetWidth(frame) != width || CVPixelBufferGetHeight(frame) != height) return 5;
    if (CVPixelBufferLockBaseAddress(frame, kCVPixelBufferLock_ReadOnly) != kCVReturnSuccess) return 6;
    out->frame = CVPixelBufferRetain(frame);
    out->stride = CVPixelBufferGetBytesPerRow(frame);
    out->pixels = CVPixelBufferGetBaseAddress(frame);
    return 0;
  }
}
*/
import "C"

import (
	"context"
	"image"
	"os/user"
	"time"
	"unsafe"

	"github.com/vrooli/platform-go/desktopowner"
)

func screenCaptureKitCapture(ctx context.Context) (*image.RGBA, error) {
	// Pin the exact main display before creating the stream. No capture can
	// trigger a permission prompt, even on the activation-image path.
	display, err := screenCaptureKitDisplay(ctx)
	if err != nil {
		return nil, err
	}
	if !display.screen {
		return nil, ErrPermissionDenied
	}
	if !validNativeFrame(display.width, display.height) {
		return nil, ErrUnavailable
	}
	timeout := commandTimeout
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < timeout {
		timeout = time.Until(deadline)
	}
	if timeout <= 0 {
		return nil, context.DeadlineExceeded
	}
	var frame C.VrooliFrame
	if C.vrooli_sck_capture(&frame, C.uint(display.id), C.int(display.width), C.int(display.height), C.int(timeout.Milliseconds())) != 0 {
		return nil, ErrUnavailable
	}
	defer C.vrooli_sck_release(&frame)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	after, err := screenCaptureKitDisplay(ctx)
	if err != nil || display != after || frame.pixels == nil || frame.stride > 8192*8 {
		return nil, ErrUnavailable
	}
	data := unsafe.Slice((*byte)(unsafe.Pointer(frame.pixels)), int(frame.stride)*display.height)
	return fromBGRA(data, display.width, display.height, int(frame.stride))
}

func screenCaptureKitDisplay(ctx context.Context) (desktopDisplay, error) {
	if ctx.Err() != nil {
		return desktopDisplay{}, ctx.Err()
	}
	// Check ownership on every read, including both sides of frame capture.
	// A LaunchAgent can remain loaded while the console is at loginwindow.
	if issue := desktopowner.CheckMacConsole(); issue != "" {
		return desktopDisplay{}, issue
	}
	var id C.uint
	var width, height, screen, input C.int
	switch C.vrooli_sck_display(&id, &width, &height, &screen, &input) {
	case 1:
	case 2:
		return desktopDisplay{}, ErrScreenLocked
	case 3:
		return desktopDisplay{}, ErrNoDisplay
	default:
		return desktopDisplay{}, desktopowner.MacSessionUnverified
	}
	current, err := user.Current()
	if ctx.Err() != nil {
		return desktopDisplay{}, ctx.Err()
	}
	if err != nil || current.Username == "" || current.Username == "root" {
		return desktopDisplay{}, desktopowner.MacConsoleUnverified
	}
	return desktopDisplay{user: current.Username, id: uint32(id), width: int(width), height: int(height), screen: screen != 0, input: input != 0}, nil
}
