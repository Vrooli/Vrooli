//go:build !linux || !amd64

package verification

import "os"

func browserFilter() (*os.File, error) { return nil, os.ErrInvalid }
