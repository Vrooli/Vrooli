package storage

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// The person's engines keep their data in fixed folders of the account. Two
// kinds of program must never get there, because starting an engine twice on the
// same data can destroy it: a test, and a Vrooli that has a home of its own.

// accountHome is the home this computer's accounts name for this user, whatever
// HOME says.
var accountHome = func() string {
	account, err := user.Current()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(account.HomeDir)
}

// refusePersonsStorage lets a test or a Vrooli with another home have any
// folders but the person's.
func refusePersonsStorage(osName string, roots classRoots) error {
	why := whyNotThePersons()
	home := accountHome()
	if why == "" || home == "" {
		return nil
	}
	theirs := accountRoots(osName, home)
	for _, pair := range [][2]string{
		{roots.config, theirs.config},
		{roots.data, theirs.data},
		{roots.cache, theirs.cache},
		{roots.logs, theirs.logs},
		{roots.state, theirs.state},
	} {
		if samePlace(pair[0], pair[1]) {
			return &Error{Kind: ErrInvalidInput, Message: why, Details: "set " + envStorageRoot + " to a folder of its own"}
		}
	}
	return nil
}

// whyNotThePersons is empty for the Vrooli of the person, which may use it all.
func whyNotThePersons() string {
	switch {
	case testing.Testing():
		return "a test may not use the engines' data of the person at this computer"
	case hasOwnHome():
		return "this Vrooli has a home of its own, so it may not use the engines' data of the person at this computer"
	}
	return ""
}

// RefusePersonsRuntimeFolder is the same rule for a folder of engine files
// inside a Vrooli home, such as "artifacts".
func RefusePersonsRuntimeFolder(folder string) error {
	why, home := whyNotThePersons(), accountHome()
	if why == "" || home == "" {
		return nil
	}
	theirs, err := repocontract.VrooliUserRoot(home)
	if err != nil {
		return err
	}
	if within, err := filepath.Rel(followed(theirs), followed(folder)); err == nil && filepath.IsLocal(within) && !isScratch(within) {
		return &Error{Kind: ErrInvalidInput, Message: why, Details: folder}
	}
	return nil
}

// isScratch: temporary folders of tests can lie inside the person's home.
func isScratch(within string) bool {
	first, _, _ := strings.Cut(filepath.ToSlash(within), "/")
	return first == "tmp"
}

// hasOwnHome reports a VROOLI_HOME that is not the account's. A root process
// works for somebody else's home and is not meant here.
func hasOwnHome() bool {
	own := strings.TrimSpace(os.Getenv("VROOLI_HOME"))
	home := accountHome()
	if own == "" || home == "" || os.Geteuid() == 0 {
		return false
	}
	theirs, err := repocontract.VrooliUserRoot(home)
	return err == nil && !samePlace(own, theirs)
}

// accountRoots are the folders of an account that sets nothing.
func accountRoots(osName, home string) classRoots {
	nothing := func(string) string { return "" }
	under := func(parts ...string) func() (string, error) {
		return func() (string, error) { return filepath.Join(append([]string{home}, parts...)...), nil }
	}
	e := env{get: nothing, os: osName, userHomeDir: under(), userConfigDir: under(".config"), userCacheDir: under(".cache")}
	switch osName {
	case string(hostreqspec.PlatformWindows):
		e.userConfigDir, e.userCacheDir = under("AppData", "Roaming"), under("AppData", "Local")
	case string(hostreqspec.PlatformDarwin):
		e.userConfigDir, e.userCacheDir = under("Library", "Application Support"), under("Library", "Caches")
	}
	roots, _ := defaultUserClassRoots(e) // these homes never fail
	return roots
}

func samePlace(a, b string) bool {
	return a != "" && b != "" && followed(a) == followed(b)
}

// followed is where a path really leads, for one that may not exist yet.
func followed(path string) string {
	rest := ""
	for dir := filepath.Clean(path); ; dir = filepath.Dir(dir) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		if dir == filepath.Dir(dir) {
			return filepath.Clean(path)
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}
