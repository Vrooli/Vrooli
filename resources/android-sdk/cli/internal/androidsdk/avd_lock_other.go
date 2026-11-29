//go:build !linux

package androidsdk

import "errors"

func lockAVD(string) (func(), error) {
	return nil, errors.New("AVD lifecycle requires a Linux KVM host")
}
