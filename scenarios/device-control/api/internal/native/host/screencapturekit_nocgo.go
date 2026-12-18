//go:build (darwin && !cgo) || !darwin

package host

import (
	"context"
	"image"
)

func screenCaptureKitCapture(context.Context) (*image.RGBA, error) { return nil, ErrNativeBuild }
func screenCaptureKitDisplay(context.Context) (desktopDisplay, error) {
	return desktopDisplay{}, ErrNativeBuild
}
func postQuartzEvent(quartzEvent) error { return ErrNativeBuild }
