//go:build !linux

package agentsessioncontainment

import "errors"

func scopeOOMOmitted(string) (bool, error) {
	return false, errors.New("cgroup inspection requires Linux")
}
