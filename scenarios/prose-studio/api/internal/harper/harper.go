// Package harper locates the optional offline grammar engine for both setup
// and inspection, independent of the environment of the launching process.
package harper

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const Version = "3.4.0"
const Name = "harper-cli"

type Release struct {
	Target string
	SHA256 string
}

var releases = map[string]Release{
	"linux/amd64":  {"x86_64-unknown-linux-musl", "efb4c3c532fd974bd7332f148eea0dabd7ff2239b7bfc9d6d65d20740cfbb605"},
	"linux/arm64":  {"aarch64-unknown-linux-musl", "a9737811534bcc8630b6817db1703e69d86ed1801e853f30e7621d7f179ca4fc"},
	"darwin/amd64": {"x86_64-apple-darwin", "454a1c95a45c1c7421051d1c224568670282b0418bda128f32118b507ea7c4c1"},
	"darwin/arm64": {"aarch64-apple-darwin", "e69d900b99db2af761f640e0a5dc5c4fa7c40e0c69846c76e95e40b5ac454800"},
}

func Managed() (Release, string, error) {
	host := runtime.GOOS + "/" + runtime.GOARCH
	release, ok := releases[host]
	if !ok {
		return Release{}, "", fmt.Errorf("unsupported Harper host %s, install %s on PATH", host, Name)
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return Release{}, "", err
		}
		data = filepath.Join(home, ".local", "share")
	}
	return release, filepath.Join(data, "prose-studio", "harper", Version, release.Target, Name), nil
}

// Binary prefers the managed executable. Only the grammar subprocess falls
// back to PATH, so installing Harper cannot shadow unrelated API commands.
func Binary() string {
	_, path, err := Managed()
	if err == nil {
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return path
		}
	}
	return Name
}
