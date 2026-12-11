//go:build linux

package desktopcompanion

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strconv"
	"time"

	"device-control/internal/desktopwebrtc"
	"device-control/internal/native/wayland"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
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
	probe := &waylandSessionProbe{}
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
	provider, err := newWaylandProvider(version, guard, func(ctx context.Context) (waylandNative, error) { return wayland.New(ctx, compositor) })
	if err == nil {
		provider.guardReset = func() { probe.Close(); pin.reset() }
	}
	return provider, err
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
	if f == nil {
		return desktopwebrtc.ErrNotReady
	}
	observed, err := time.Parse(time.RFC3339Nano, f.ObservedAt)
	if err != nil || observed.After(now) || now.Sub(observed) > 2*time.Second || !f.Matched || f.SessionId != sessionID || f.PeerPid <= 0 || (peerPID > 0 && f.PeerPid != int64(peerPID)) || f.Uid != uid || f.PeerUid != uid || f.Type != "wayland" || !f.Active || f.Locked || f.Remote {
		return desktopwebrtc.ErrNotReady
	}
	return nil
}
