//go:build linux

package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"connectrpc.com/connect"

	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"golang.org/x/sys/unix"
)

var hostOwnerName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

func hostLifecycleSocket(uid uint32, scenario string) (string, error) {
	if uid == 0 || !hostOwnerName.MatchString(scenario) {
		return "", errors.New("host lifecycle requires a non-root account and canonical scenario")
	}
	dir := fmt.Sprintf("/run/user/%d", uid)
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !trustedHostNode(info, uid, os.ModeDir) {
		return "", fmt.Errorf("untrusted host lifecycle runtime directory %s", dir)
	}
	return filepath.Join(dir, "vrooli-host-reboot-"+scenario+".sock"), nil
}

func trustedHostNode(info os.FileInfo, uid uint32, kind os.FileMode) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uid && info.Mode().Type() == kind && info.Mode().Perm()&0o077 == 0
}

// ServeHostLifecycle serves the maintenance RPCs on a dedicated native
// listener. Only peer UID zero is admitted. Share the owner gate/store with
// the scenario's ordinary lifecycle service.
func ServeHostLifecycle(ctx context.Context, scenario string, service commonconnect.LifecycleMaintenanceServiceHandler) error {
	if service == nil {
		return errors.New("host lifecycle service is required")
	}
	uid := uint32(os.Geteuid())
	path, err := hostLifecycleSocket(uid, scenario)
	if err != nil {
		return err
	}
	listener, err := listenHostLifecycle(ctx, path, uid)
	if err != nil {
		return err
	}
	defer listener.Close()
	route, handler := commonconnect.NewLifecycleMaintenanceServiceHandler(service, connect.WithReadMaxBytes(64<<10), connect.WithSendMaxBytes(2<<20))
	mux := http.NewServeMux()
	mux.Handle(route, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		budget := 30 * time.Second
		if r.URL.Path == maintenanceServicePath+"Drain" {
			budget = 5 * time.Minute
		}
		operation, cancel := context.WithTimeout(r.Context(), budget)
		defer cancel()
		deadline, _ := operation.Deadline()
		if err := http.NewResponseController(w).SetWriteDeadline(deadline.Add(time.Second)); err != nil {
			http.Error(w, "host lifecycle response deadline unavailable", http.StatusInternalServerError)
			return
		}
		handler.ServeHTTP(w, r.WithContext(operation))
	}))
	server := &http.Server{
		Handler: mux, BaseContext: func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 35 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	shutdown := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() {
		// BaseContext cancellation tells admitted handlers to stop. Wait for
		// them before giving their state store back to the scenario owner.
		shutdown <- server.Shutdown(context.Background())
	})
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	if !stop() {
		return errors.Join(err, <-shutdown)
	}
	return errors.Join(err, server.Shutdown(context.Background()))
}

func listenHostLifecycle(ctx context.Context, path string, uid uint32) (*hostLifecycleListener, error) {
	// The containing directory is private to the native service account.
	// Linux normally creates a socket with mode 0755 before chmod. Peer
	// credentials are checked even if a caller connects in that interval.
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if errors.Is(err, syscall.EADDRINUSE) {
		old, statErr := os.Lstat(path)
		if statErr != nil {
			return nil, statErr
		}
		if !trustedHostNode(old, uid, os.ModeSocket) {
			return nil, errors.New("host lifecycle path is occupied by an untrusted file")
		}
		probeCtx, cancel := context.WithTimeout(ctx, time.Second)
		conn, probeErr := (&net.Dialer{}).DialContext(probeCtx, "unix", path)
		cancel()
		if conn != nil {
			_ = conn.Close()
		}
		if !errors.Is(probeErr, syscall.ECONNREFUSED) {
			return nil, err
		}
		if err := removeExactSocket(path, old); err != nil {
			return nil, err
		}
		listener, err = net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	}
	if err != nil {
		return nil, err
	}
	listener.SetUnlinkOnClose(false)
	info, err := os.Lstat(path)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || stat.Uid != uid || info.Mode().Type() != os.ModeSocket {
		_ = listener.Close()
		return nil, errors.New("host lifecycle listener path has unexpected identity")
	}
	wrapped := &hostLifecycleListener{UnixListener: listener, path: path, info: info}
	if err := unix.Fchmodat(unix.AT_FDCWD, path, 0600, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		_ = wrapped.Close()
		return nil, err
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) || !trustedHostNode(current, uid, os.ModeSocket) {
		_ = wrapped.Close()
		return nil, errors.Join(errors.New("host lifecycle listener changed identity"), err)
	}
	return wrapped, nil
}

type hostLifecycleListener struct {
	*net.UnixListener
	path string
	info os.FileInfo
}

func (l *hostLifecycleListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.AcceptUnix()
		if err != nil {
			return nil, err
		}
		peer, err := hostLifecyclePeer(conn)
		if err == nil && peer.Uid == 0 && peer.Pid > 0 {
			return conn, nil
		}
		_ = conn.Close()
	}
}

func (l *hostLifecycleListener) Close() error {
	err := l.UnixListener.Close()
	if errors.Is(err, net.ErrClosed) {
		return err
	}
	return errors.Join(err, removeExactSocket(l.path, l.info))
}

func removeExactSocket(path string, expected os.FileInfo) error {
	current, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(current, expected) {
		return errors.New("host lifecycle socket changed identity")
	}
	return os.Remove(path)
}

// DialHostLifecycle verifies the socket inode and the kernel peer credentials
// before returning the connection. The caller must pin the expected PID to an
// authoritative current runtime incarnation while using the connection.
func DialHostLifecycle(ctx context.Context, uid uint32, scenario string, pid int) (net.Conn, error) {
	if os.Geteuid() != 0 || pid <= 0 {
		return nil, errors.New("host lifecycle dial requires root and an expected owner PID")
	}
	path, err := hostLifecycleSocket(uid, scenario)
	if err != nil {
		return nil, err
	}
	return dialHostLifecycle(ctx, path, uid, pid)
}

func dialHostLifecycle(ctx context.Context, path string, uid uint32, pid int) (net.Conn, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !trustedHostNode(before, uid, os.ModeSocket) {
		return nil, errors.New("untrusted host lifecycle socket")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	peer, peerErr := hostLifecyclePeer(conn.(*net.UnixConn))
	after, statErr := os.Lstat(path)
	if peerErr != nil || statErr != nil || peer.Uid != uid || int(peer.Pid) != pid || !os.SameFile(before, after) {
		_ = conn.Close()
		return nil, errors.Join(errors.New("host lifecycle socket peer identity mismatch"), peerErr, statErr)
	}
	return conn, nil
}

func hostLifecyclePeer(conn *net.UnixConn) (*unix.Ucred, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return nil, err
	}
	var peer *unix.Ucred
	var credentialErr error
	if err := raw.Control(func(fd uintptr) {
		peer, credentialErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return nil, err
	}
	return peer, credentialErr
}
