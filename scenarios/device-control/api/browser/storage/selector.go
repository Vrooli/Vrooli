package storage

import (
	"errors"
	"os"
	"strings"

	"github.com/sirupsen/logrus"
)

const selector = "DEVICE_CONTROL_BROWSER_SCREENSHOT_STORAGE"

// NewScreenshotStorage binds the ordinary evidence destination at startup.
// A validation lease selects its own private root before any object operation.
func NewScreenshotStorage(log *logrus.Logger, recordingsRoot string) (StorageInterface, error) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(selector))) {
	case "", "local":
		files, err := NewFileStorage(recordingsRoot, log)
		if err != nil {
			return nil, err
		}
		return files, nil
	case "minio":
		return newMinIO(log)
	default:
		return nil, errors.New(selector + " must be local (default) or minio (requires an available bucket)")
	}
}
