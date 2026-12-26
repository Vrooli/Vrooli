//go:build !linux

package emergencywatchdog

import (
	"errors"
	"os"
)

func currentExecutableInfo() (os.FileInfo, error) {
	return nil, errors.New("installed watchdog identity check requires Linux")
}
