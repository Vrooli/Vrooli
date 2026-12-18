//go:build linux

package desktopcompanion

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strconv"
	"time"

	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktopwebrtc"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/wayland"
	"google.golang.org/protobuf/encoding/protojson"
)

// NewWayland binds a locally provisioned, exact session and user-owned login
// peer. Neither selector may come from a browser or a desktop session request.
func NewWayland(sessionID string, peerPID int, compositor, version string) (*WaylandProvider, error) {
	if sessionID == "" || peerPID < 0 || (sessionID == "active-user" && peerPID != 0) || os.Getuid() < 0 || (compositor != "gnome" && compositor != "kde") {
		return nil, desktopwebrtc.ErrNotReady
	}
	uid := uint32(os.Getuid())
	pin := &waylandSessionPin{requested: sessionID, peerPID: peerPID, uid: uid}
	probe := &wayland.SessionProbe{}
	guard := func(ctx context.Context) error {
		bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if sessionID == "active-user" {
			facts, err := probe.Check(bounded)
			if err != nil {
				return desktopwebrtc.ErrNotReady
			}
			return pin.accept(facts, time.Now())
		}
		args := []string{"host", "desktop-session", "--session-id", sessionID}
		if peerPID == 0 {
			args = append(args, "--wayland-user-peer")
		} else {
			args = append(args, "--peer-pid", strconv.Itoa(peerPID))
		}
		command := exec.CommandContext(bounded, "vrooli", append(args, "--json")...)
		command.WaitDelay = 100 * time.Millisecond
		var output waylandProbeOutput
		command.Stdout = &output
		if command.Run() != nil {
			return desktopwebrtc.ErrNotReady
		}
		var facts cliv1.CliDesktopSessionFacts
		if protojson.Unmarshal(output.Bytes(), &facts) != nil {
			return desktopwebrtc.ErrNotReady
		}
		return pin.accept(&facts, time.Now())
	}
	var restore *wayland.RestoreGrant
	var login string
	provider, err := newWaylandProvider(version, guard, func(ctx context.Context) (waylandNative, error) {
		if pin.bound != login {
			restore = wayland.CompanionGrant(compositor, sessionID == "active-user")
			login = pin.bound
		}
		return wayland.NewForSharing(ctx, compositor, restore)
	})
	if err == nil {
		provider.portalDisplay = wayland.PortalDisplayID(compositor)
		provider.checkSharing = func(ctx context.Context) error { return checkSharing(ctx, compositor) }
		provider.guardReset = func() { probe.Close(); pin.reset() }
	}
	return provider, err
}

func checkSharing(ctx context.Context, compositor string) error {
	backend, err := wayland.New(ctx, compositor)
	if err != nil {
		return err
	}
	defer backend.Close()
	return backend.CheckSharing(ctx)
}

// Calls are serialized by the provider mutex. A changed active login fails
// until the old portal session has been successfully closed and reset.
type waylandSessionPin struct {
	requested string
	peerPID   int
	uid       uint32
	bound     string
}

func (p *waylandSessionPin) accept(f *cliv1.CliDesktopSessionFacts, now time.Time) error {
	if f == nil || f.SessionId == "" {
		return desktopwebrtc.ErrNotReady
	}
	expected := p.requested
	if expected == "active-user" {
		expected = f.SessionId
	}
	if err := verifyWaylandSession(f, expected, p.peerPID, p.uid, now); err != nil {
		return err
	}
	if p.bound != "" && p.bound != f.SessionId {
		return desktopwebrtc.ErrNotReady
	}
	p.bound = f.SessionId
	return nil
}
func (p *waylandSessionPin) reset() { p.bound = "" }

type waylandProbeOutput struct{ bytes.Buffer }

func (b *waylandProbeOutput) Write(data []byte) (int, error) {
	if len(data) > 16*1024-b.Len() {
		return 0, desktopwebrtc.ErrNotReady
	}
	return b.Buffer.Write(data)
}
func verifyWaylandSession(f *cliv1.CliDesktopSessionFacts, sessionID string, peerPID int, uid uint32, now time.Time) error {
	if wayland.VerifySession(f, sessionID, peerPID, uid, now) != nil {
		return desktopwebrtc.ErrNotReady
	}
	return nil
}
