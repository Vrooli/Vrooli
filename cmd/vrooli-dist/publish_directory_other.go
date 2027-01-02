//go:build !linux && !darwin

package main

import "errors"

func publishDirectoryNoReplace(string, string) error {
	return errors.New("atomic no-replace directory publication is supported only on Linux and Darwin")
}
