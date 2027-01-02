//go:build !windows

package config

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// OperatorHomePrincipal returns the owner of an explicitly configured logical
// operator home. Non-Windows keeps the native owner, including delegated
// service-owned homes whose owner differs from the caller.
func OperatorHomePrincipal(path string, info os.FileInfo) (string, error) {
	if info == nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("operator home is an alias or non-directory")
	}
	return PrivatePathOwner(path, info)
}

func nativePrivatePathOwner(_ string, info os.FileInfo) (string, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st == nil {
		return "", errors.New("private path has no native owner")
	}
	return fmt.Sprintf("uid:%d", st.Uid), nil
}

// CurrentPrivatePrincipal uses the same native identity as PrivatePathOwner.
func CurrentPrivatePrincipal() (string, error) {
	return fmt.Sprintf("uid:%d", os.Geteuid()), nil
}
