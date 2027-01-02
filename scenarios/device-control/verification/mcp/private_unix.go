//go:build !windows

package main

import (
	"os"
	"syscall"
)

func makePrivateDir(name string) error {
	return os.Mkdir(name, privateDir)
}

func createPrivate(name string) (*os.File, error) {
	return os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, privateFile)
}

func privateAccess(f *os.File) bool {
	stat, err := f.Stat()
	if err != nil {
		return false
	}
	owner, ok := stat.Sys().(*syscall.Stat_t)
	return ok && int(owner.Uid) == os.Geteuid() && stat.Mode().IsRegular() && (stat.Mode().Perm() == privateFile || stat.Mode().Perm() == 0o400)
}
