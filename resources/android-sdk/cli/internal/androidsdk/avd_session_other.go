//go:build !linux

package androidsdk

import "errors"

func ownGuestChildren() (func() error, error) {
	return nil, errors.New("temporary Android guests require a Linux KVM host")
}
