//go:build !windows

package config

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// VerifyAccountHome checks the account boundary without granting access to
// any storage under it. The directories holding app data have their own policy.
func VerifyAccountHome(path string, info os.FileInfo, principal string) error {
	owner, err := PrivatePathOwner(path, info)
	if err != nil {
		return err
	}
	if !info.IsDir() || owner != principal {
		return errors.New("home directory does not belong to the active account")
	}
	return nil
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
