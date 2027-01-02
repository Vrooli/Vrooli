package evidence

import (
	"bytes"
	"fmt"
	"image"
)

const (
	MaxScreenshotBytes  = 16 << 20
	MaxScreenshotPixels = 40_000_000
)

// InspectScreenshot checks the decoded size before any full image allocation.
// Each consumer also checks its supported formats.
func InspectScreenshot(data []byte) (image.Config, string, error) {
	if len(data) == 0 || len(data) > MaxScreenshotBytes {
		return image.Config{}, "", fmt.Errorf("Device Control screenshot exceeds the %d-byte limit or is empty", MaxScreenshotBytes)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Config{}, "", fmt.Errorf("inspect Device Control screenshot: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > MaxScreenshotPixels {
		return image.Config{}, "", fmt.Errorf("Device Control screenshot dimensions exceed the %d-pixel limit", MaxScreenshotPixels)
	}
	return config, format, nil
}
