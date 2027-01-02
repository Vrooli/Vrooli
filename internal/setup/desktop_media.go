package setup

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type desktopPackageSession interface {
	Active() bool
	InstallPackage(manager, name string) error
}

// Package groups correspond to tools, base plugins, PipeWire and VP8.
var desktopMediaPackages = map[string][4]string{
	"apt-get": {"gstreamer1.0-tools", "gstreamer1.0-plugins-base", "gstreamer1.0-pipewire", "ffmpeg"},
	"dnf":     {"gstreamer1", "gstreamer1-plugins-base", "pipewire-gstreamer", "ffmpeg-free"},
	"pacman":  {"gstreamer", "gst-plugins-base", "gst-plugin-pipewire", "ffmpeg"},
}

func desktopMediaReady(ctx context.Context, group int) bool {
	probe := func(name string, args ...string) bool {
		sub, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(sub, name, args...)
		if name != "ffmpeg" {
			return cmd.Run() == nil
		}
		out, err := cmd.Output()
		if err != nil {
			return false
		}
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 1 && fields[1] == "libvpx" {
				return true
			}
		}
		return false
	}
	switch group {
	case 0:
		return probe("gst-launch-1.0", "--version") && probe("gst-inspect-1.0", "queue") && probe("gst-inspect-1.0", "fdsink")
	case 1:
		return probe("gst-inspect-1.0", "videoconvert") && probe("gst-inspect-1.0", "videoscale")
	case 2:
		return probe("gst-inspect-1.0", "pipewiresrc")
	default:
		return probe("ffmpeg", "-hide_banner", "-encoders")
	}
}

func (f setupFlow) ensureDesktopMedia(manager string, session desktopPackageSession) error {
	ctx := f.opts.Context
	if manager == "apt" {
		manager = "apt-get"
	}
	packages, supported := desktopMediaPackages[manager]
	labels := [4]string{"GStreamer tools and core plugins", "videoconvert/videoscale", "pipewiresrc", "FFmpeg with libvpx"}
	var needs []string
	// Check plugins after provisioning tools so existing plugins are detected.
	for i, name := range labels {
		if desktopMediaReady(ctx, i) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if supported {
			name += " (" + packages[i] + ")"
			if session != nil && session.Active() {
				if err := session.InstallPackage(manager, packages[i]); err != nil {
					fmt.Fprintf(f.stderr, "[WARN]    Desktop media package %s: %v\n", packages[i], err)
				} else if desktopMediaReady(ctx, i) {
					continue
				}
			}
		}
		needs = append(needs, name)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(needs) > 0 {
		fmt.Fprintf(f.stderr, "[WARN]    Wayland sharing unavailable. Missing or unverified: %s\n", strings.Join(needs, ", "))
	}
	return nil
}
