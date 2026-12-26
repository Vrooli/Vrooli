package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/agent/internal/maclogin"
)

type macSharing struct {
	account func(context.Context) maclogin.Account
	review  func(context.Context, string) desktopowner.MacRefusal
	console func() desktopowner.MacSessionIssue
	status  func(context.Context) (desktopowner.MacLoginState, desktopowner.MacSharingPolicy)
	dial    func(context.Context) (net.Conn, error)
}

// The desktop-enabled service runs as the paired account even at loginwindow.
// Only macOS can enable sharing or authenticate a user. Never connect to a
// caller-supplied address, accept a VNC password or write login data to disk.
func appleSharing() macSharing {
	return macSharing{
		account: maclogin.Inspect,
		review:  appleRefusal,
		console: desktopowner.CheckMacConsole,
		status:  appleSharingStatus,
		dial: func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp4", "127.0.0.1:5900")
		},
	}
}

func appleSharingStatus(ctx context.Context) (desktopowner.MacLoginState, desktopowner.MacSharingPolicy) {
	if exec.CommandContext(ctx, "/bin/launchctl", "print", "system/com.apple.screensharing").Run() != nil {
		return desktopowner.MacSharingOff, desktopowner.MacPolicyUnknown
	}
	const group = "com.apple.access_screensharing"
	exists := exec.CommandContext(ctx, "/usr/bin/dscl", ".", "-read", "/Groups/"+group, "RecordName")
	exists.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	if result, err := exists.CombinedOutput(); err != nil {
		if bytes.Contains(result, []byte("eDSRecordNotFound")) {
			return desktopowner.MacLoginReady, desktopowner.MacPolicyGroupAbsent
		}
		return desktopowner.MacLoginReady, desktopowner.MacPolicyUnknown
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/dsmemberutil", "checkmembership", "-u", strconv.Itoa(os.Geteuid()), "-G", group)
	cmd.Env = exists.Env
	result, _ := cmd.Output()
	return macMembership(result)
}

func macMembership(result []byte) (desktopowner.MacLoginState, desktopowner.MacSharingPolicy) {
	switch string(bytes.TrimSpace(result)) {
	case "user is not a member of the group":
		return desktopowner.MacSharingRestricted, desktopowner.MacPolicyUnknown
	case "user is a member of the group":
		return desktopowner.MacLoginReady, desktopowner.MacPolicyMember
	default:
		return desktopowner.MacLoginReady, desktopowner.MacPolicyUnknown
	}
}

func (s macSharing) allowed() bool {
	issue := s.console()
	return issue == "" || issue == desktopowner.MacConsoleInactive
}

func (d *desktopTransport) macLogin(parent context.Context, link net.Conn, purpose nodestate.MacLoginPurpose, sharing macSharing) {
	defer link.Close()
	ctx, cancel := context.WithTimeout(parent, desktopowner.MacLoginLimit)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { link.Close() })
	defer stop()
	reply := func(state desktopowner.MacLoginState) bool {
		_, err := link.Write([]byte{byte(state)})
		return err == nil
	}
	var n [1]byte
	if _, err := io.ReadFull(link, n[:]); err != nil || n[0] == 0 || n[0] > desktopowner.MacLoginFieldBytes {
		return
	}
	expected := make([]byte, int(n[0]))
	if _, err := io.ReadFull(link, expected); err != nil {
		return
	}
	if !sharing.allowed() {
		reply(desktopowner.MacLoginUnavailable)
		return
	}
	if !d.login.CompareAndSwap(false, true) {
		reply(desktopowner.MacLoginBusy)
		return
	}
	defer d.login.Store(false)
	check, done := context.WithTimeout(ctx, 4*time.Second)
	defer done()
	account := sharing.account(check)
	if account.Name == "" {
		reply(desktopowner.MacLoginUnavailable)
		return
	}
	if account.Name != string(expected) {
		reply(desktopowner.MacAccountMismatch)
		return
	}
	if account.Restriction != 0 {
		reply(account.Restriction)
		return
	}
	state, policy := sharing.status(check)
	if check.Err() != nil {
		reply(desktopowner.MacLoginUnavailable)
		return
	}
	if state != desktopowner.MacLoginReady {
		reply(state)
		return
	}
	if account.Management != desktopowner.MacPolicyUnknown {
		policy = account.Management
	}
	switch purpose {
	case nodestate.MacCheck:
		_, _ = link.Write([]byte{byte(state), byte(policy)})
		return
	case nodestate.MacReview:
		diagnosis, stop := context.WithTimeout(ctx, 4*time.Second)
		defer stop()
		result := sharing.review(diagnosis, account.Name)
		_, _ = link.Write([]byte{byte(state), byte(policy), byte(result)})
		return
	case nodestate.MacOpen:
	default:
		return
	}
	screen, err := sharing.dial(check)
	if err != nil {
		reply(desktopowner.MacLoginUnavailable)
		return
	}
	defer screen.Close()
	stopScreen := context.AfterFunc(ctx, func() { screen.Close() })
	defer stopScreen()
	if !negotiateApple(screen) {
		reply(desktopowner.MacLoginUnsupported)
		return
	}
	if !sharing.allowed() || !reply(desktopowner.MacLoginReady) || !admitAppleViewer(link, screen) {
		return
	}
	deadline, _ := ctx.Deadline()
	if link.SetDeadline(deadline) != nil || screen.SetDeadline(deadline) != nil {
		return
	}
	finished := make(chan struct{}, 2)
	go func() { relayAppleScreen(link, screen); finished <- struct{}{} }()
	go func() { io.Copy(screen, link); finished <- struct{}{} }()
	watch := time.NewTicker(time.Second)
	defer watch.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-finished:
			return
		case <-watch.C:
			if !sharing.allowed() {
				return
			}
		}
	}
}

// Pin the RFB handshake to the macOS account method. The browser and Apple
// negotiate the encrypted credentials directly. No fallback to weaker modes.
const (
	appleVersion       = "RFB 003.889\n"
	viewerVersion      = "RFB 003.008\n"
	appleAccount  byte = 30
)

func exchange(c net.Conn, send, expect string) bool {
	if _, err := io.WriteString(c, send); err != nil {
		return false
	}
	b := make([]byte, len(expect))
	_, err := io.ReadFull(c, b)
	return err == nil && string(b) == expect
}

func negotiateApple(screen net.Conn) bool {
	if screen.SetDeadline(time.Now().Add(5*time.Second)) != nil {
		return false
	}
	var version [12]byte
	if _, err := io.ReadFull(screen, version[:]); err != nil || (string(version[:]) != appleVersion && string(version[:]) != viewerVersion) {
		return false
	}
	if _, err := io.WriteString(screen, viewerVersion); err != nil {
		return false
	}
	var count [1]byte
	if _, err := io.ReadFull(screen, count[:]); err != nil || count[0] == 0 {
		return false
	}
	methods := make([]byte, count[0])
	_, err := io.ReadFull(screen, methods)
	return err == nil && bytes.IndexByte(methods, appleAccount) >= 0
}

func admitAppleViewer(link, screen net.Conn) bool {
	if !exchange(link, appleVersion, viewerVersion) || !exchange(link, "\x01\x1e", "\x1e") {
		return false
	}
	_, err := screen.Write([]byte{appleAccount})
	return err == nil
}

// The viewer library logs RFB error strings verbatim. Keep Apple's free-form
// diagnostics on the Mac. Pass through the public challenge, the numerical
// SecurityResult and, only after success, the untouched framebuffer stream.
// The opposite direction (including the encrypted reply) stays opaque.
func relayAppleScreen(viewer io.Writer, screen io.Reader) {
	// ARD sends two uint16s followed by two equally sized public values.
	var challenge [4 + 2*1024]byte
	if _, err := io.ReadFull(screen, challenge[:4]); err != nil {
		return
	}
	n := 2 * int(binary.BigEndian.Uint16(challenge[2:4]))
	if n == 0 || n > len(challenge)-4 {
		return
	}
	if _, err := io.ReadFull(screen, challenge[4:4+n]); err != nil {
		return
	}
	if _, err := viewer.Write(challenge[:4+n]); err != nil {
		return
	}
	var result [8]byte
	if _, err := io.ReadFull(screen, result[:4]); err != nil {
		return
	}
	if binary.BigEndian.Uint32(result[:4]) != 0 {
		// RFB 3.8 requires a uint32 length after failure. Zero omits the text.
		viewer.Write(result[:])
		return
	}
	if _, err := viewer.Write(result[:4]); err != nil {
		return
	}
	io.Copy(viewer, screen)
}
