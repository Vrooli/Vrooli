//go:build !linux && !darwin && !windows

package modelstray

import "errors"

func renameNoReplace(_, _ string) error {
	return errors.New("safe non-overwriting adoption is unsupported on this platform")
}
