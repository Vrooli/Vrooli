//go:build !windows

package preflight

import (
	"errors"
	"syscall"
)

func storageQuotaError(err error) bool { return errors.Is(err, syscall.EDQUOT) }
