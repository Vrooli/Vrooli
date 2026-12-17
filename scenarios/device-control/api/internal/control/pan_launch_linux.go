//go:build linux

package control

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktoprelease"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"

	"golang.org/x/sys/unix"
)

// panLaunchSession is read from the Device Control owner's trusted local
// desktop provisioning. Caller arguments and the inherited shell environment
// do not enter the new process.
type panLaunchSession struct {
	Display, Authority, RuntimeDir, SessionBus, Home string
}

func (s panLaunchSession) valid() bool {
	display, found := strings.CutPrefix(s.Display, ":")
	if _, err := strconv.ParseUint(display, 10, 16); !found || err != nil {
		return false
	}
	for _, path := range []string{s.Authority, s.RuntimeDir, s.Home} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return false
		}
	}
	address, found := strings.CutPrefix(s.SessionBus, "unix:path=")
	path, _, _ := strings.Cut(address, ",")
	return found && filepath.IsAbs(path) && !strings.ContainsAny(address, ";\n\r")
}

func (s panLaunchSession) environment() []string {
	return []string{
		"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "XDG_SESSION_TYPE=x11", "GDK_BACKEND=x11",
		"DISPLAY=" + s.Display, "XAUTHORITY=" + s.Authority, "XDG_RUNTIME_DIR=" + s.RuntimeDir,
		"DBUS_SESSION_BUS_ADDRESS=" + s.SessionBus, "HOME=" + s.Home,
	}
}

type panLaunchWire struct {
	*net.UnixConn
	launcherPID, senderPID     int
	launcherStart, senderStart string
}

func (w *panLaunchWire) Read(dst []byte) (int, error) {
	var ancillary [128]byte
	n, oobn, flags, _, err := w.ReadMsgUnix(dst, ancillary[:])
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, io.EOF
	}
	messages, err := unix.ParseSocketControlMessage(ancillary[:oobn])
	if err != nil || flags&unix.MSG_CTRUNC != 0 || len(messages) != 1 {
		return 0, sessions.ErrDesktopAdmission
	}
	creds, err := unix.ParseUnixCredentials(&messages[0])
	if err != nil || creds.Uid != uint32(os.Getuid()) || creds.Pid <= 1 ||
		(w.senderPID != 0 && w.senderPID != int(creds.Pid)) ||
		!inPanLaunchTree(int(creds.Pid), w.launcherPID, w.launcherStart) {
		return 0, sessions.ErrDesktopAdmission
	}
	_, start := panProcessIdentity(int(creds.Pid))
	if start == "" || (w.senderStart != "" && w.senderStart != start) {
		return 0, sessions.ErrDesktopAdmission
	}
	w.senderPID, w.senderStart = int(creds.Pid), start
	return n, nil
}

func (w *panLaunchWire) authenticatedPID(ctx context.Context) (uint32, error) {
	_, start := panProcessIdentity(w.senderPID)
	if ctx.Err() != nil || start != w.senderStart || !inPanLaunchTree(w.senderPID, w.launcherPID, w.launcherStart) {
		return 0, sessions.ErrDesktopAdmission
	}
	return uint32(w.senderPID), nil
}

// Read kernel-owned process ancestry. A Unix socketpair's ordinary SO_PEERCRED
// describes its creator. Per-write SCM_CREDENTIALS prove the actual process
// writing the inherited channel (including a signed AppImage runtime exec).
func inPanLaunchTree(pid, root int, started string) bool {
	if pid <= 1 || root <= 1 || started == "" {
		return false
	}
	for depth := 0; depth < 32 && pid > 1; depth++ {
		parent, start := panProcessIdentity(pid)
		if start == "" {
			return false
		}
		if pid == root {
			return start == started
		}
		pid = parent
	}
	return false
}

func panProcessIdentity(pid int) (int, string) {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, ""
	}
	endName := strings.LastIndexByte(string(stat), ')')
	if endName < 1 {
		return 0, ""
	}
	fields := strings.Fields(string(stat[endName+1:]))
	// Fields begin with state (field 3), then PPid (4) and starttime (22).
	if len(fields) < 20 || fields[0] == "Z" {
		return 0, ""
	}
	parent, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0, ""
	}
	return parent, fields[19]
}

func newPanLaunchChannel() (*net.UnixConn, *os.File, error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	ownerFile := os.NewFile(uintptr(fds[0]), "pan-owner")
	defer ownerFile.Close()
	child := os.NewFile(uintptr(fds[1]), "pan-insertion")
	if err := unix.SetsockoptInt(fds[0], unix.SOL_SOCKET, unix.SO_PASSCRED, 1); err != nil {
		_ = child.Close()
		return nil, nil, err
	}
	conn, err := net.FileConn(ownerFile)
	if err != nil {
		_ = child.Close()
		return nil, nil, err
	}
	owner, ok := conn.(*net.UnixConn)
	if !ok {
		_ = conn.Close()
		_ = child.Close()
		return nil, nil, sessions.ErrDesktopAdmission
	}
	return owner, child, nil
}

// launchVerifiedPan is available to an enrolled local installer/launcher.
// Runtime execution and helper provisioning are tied to the same exact signed
// artifact. No extraction fallback or launch-time application flags are
// accepted here. Only this process tree inherits the insertion descriptor.
func (p *desktopOwnerRPC) launchVerifiedPan(ctx context.Context, release desktoprelease.LinuxAppImage, session panLaunchSession) error {
	if os.Geteuid() == 0 || !session.valid() {
		return sessions.ErrDesktopAdmission
	}
	image, err := release.OpenInstalled(ctx)
	if err != nil {
		return err
	}
	defer image.Close()
	return p.launchPanImage(ctx, image, session)
}

func (p *desktopOwnerRPC) launchPanImage(ctx context.Context, image *os.File, session panLaunchSession) error {
	owner, child, err := newPanLaunchChannel()
	if err != nil {
		return err
	}
	defer owner.Close()
	defer child.Close()
	command := exec.CommandContext(ctx, "/proc/self/fd/4", "--vrooli-pan-insertion-fd=3")
	command.Env = session.environment()
	command.ExtraFiles = []*os.File{child, image}
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.WaitDelay = 2 * time.Second
	command.Cancel = func() error {
		if err := unix.Kill(-command.Process.Pid, unix.SIGTERM); err != nil {
			if errors.Is(err, unix.ESRCH) {
				return os.ErrProcessDone
			}
			return err
		}
		return nil
	}
	if err := command.Start(); err != nil {
		return err
	}
	_ = child.Close()
	_, start := panProcessIdentity(command.Process.Pid)
	if start == "" {
		_ = command.Cancel()
		_ = command.Wait()
		return sessions.ErrDesktopAdmission
	}
	wire := &panLaunchWire{UnixConn: owner, launcherPID: command.Process.Pid, launcherStart: start}
	brokerCtx, stopBroker := context.WithCancel(ctx)
	defer stopBroker()
	brokerDone := make(chan error, 1)
	go func() { brokerDone <- p.servePanInsertionForLaunch(brokerCtx, wire, owner, wire.authenticatedPID) }()
	processErr := command.Wait()
	stopBroker()
	return errors.Join(processErr, <-brokerDone)
}
