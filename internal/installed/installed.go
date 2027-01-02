// Package installed tells the installed control plane from every other program
// that shares its code. Apps and their commands are built from a checkout on
// their own schedule, so a stored format may only move forward with the
// programs that were installed together. Otherwise one early build leaves all
// the others unable to read what is stored.
package installed

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/config"
)

// controlPlane are the programs that are installed together.
var controlPlane = map[string]bool{"vrooli": true, "vrooli-api": true}

// OwnsEntry reports whether this process is the control plane installed in the
// Vrooli home that holds path as the named entry of the home's layout.
func OwnsEntry(key, path string) (bool, error) {
	home, err := homeOfThisProgram()
	if err != nil || home == "" {
		return false, err
	}
	return ownsEntry(home, key, path)
}

// OwnsUserHome reports whether this process is the control plane installed in
// the Vrooli home of the person it runs for.
func OwnsUserHome() (bool, error) {
	user, err := config.HomeDir()
	if err != nil {
		return false, err
	}
	bin, err := repocontract.RuntimeHomeEntryPath(user, repocontract.HomeKeyBin)
	if err != nil {
		return false, err
	}
	return OwnsEntry(repocontract.HomeKeyBin, bin)
}

func homeOfThisProgram() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find out which program this is: %w", err)
	}
	return homeOf(executable)
}

// homeOf is the Vrooli home an executable is the installed control plane of,
// or "" when it is something else, whatever it is called.
func homeOf(executable string) (string, error) {
	executable, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return "", fmt.Errorf("find out which program this is: %w", err)
	}
	if !controlPlane[strings.TrimSuffix(filepath.Base(executable), ".exe")] {
		return "", nil
	}
	home := filepath.Dir(filepath.Dir(executable))
	if owns, err := ownsEntry(home, repocontract.HomeKeyBin, filepath.Dir(executable)); err != nil || !owns {
		return "", err
	}
	return home, nil
}

func ownsEntry(home, key, path string) (bool, error) {
	entry, err := repocontract.RuntimeHomeEntryPathAtRoot(home, key)
	if err != nil {
		return false, err
	}
	a, errA := os.Stat(entry)
	b, errB := os.Stat(path)
	return errA == nil && errB == nil && os.SameFile(a, b), nil
}
