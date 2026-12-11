//go:build !unix && !windows

package fetch

import "errors"

// Unknown platforms fail closed rather than sweeping a possibly active stage.
func tryStageFileLock(string, bool) (func(), bool, error) {
	return nil, false, errors.New("cross-process staging lock unsupported on this platform")
}
