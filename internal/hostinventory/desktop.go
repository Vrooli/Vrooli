package hostinventory

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/tuning"
)

// desktopFiles are where a Linux lists the desktops one can sign in to.
var desktopFiles = []string{"/usr/share/xsessions/*.desktop", "/usr/share/wayland-sessions/*.desktop"}

// WithoutDesktop is true for a server: a Linux on which nothing is installed
// that a person could sign in to at a screen. It asks what is installed and not
// what this process sees, because a service sees no screen on a desktop either.
// When it can't be told, the answer is false.
func WithoutDesktop(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, tuning.HostPresentationCommandTimeout())
	defer cancel()
	return SystemCollector().withoutDesktop(ctx)
}

func (c Collector) withoutDesktop(ctx context.Context) bool {
	if hostreqspec.PlatformFromGOOS(c.GOOS) != hostreqspec.PlatformLinux || c.isWSL() {
		return false
	}
	for _, pattern := range desktopFiles {
		if len(c.glob(pattern)) > 0 {
			return false
		}
	}
	// "not-found" is systemd's own word; anything else, no answer included, is
	// not a clear one.
	return strings.TrimSpace(c.commandValue(ctx, "systemctl", "show", "display-manager.service", "-p", "LoadState", "--value")) == "not-found"
}

func (c Collector) glob(pattern string) []string {
	if files, ok := c.Files.(interface{ Glob(string) []string }); ok {
		return files.Glob(pattern)
	}
	found, _ := filepath.Glob(pattern)
	return found
}
