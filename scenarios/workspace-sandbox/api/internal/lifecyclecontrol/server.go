// Package lifecyclecontrol owns the private local control plane used by
// sandbox-contained lifecycle clients. It deliberately has no TCP listener.
package lifecyclecontrol

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"workspace-sandbox/internal/process"
)

// SocketPath is the only in-sandbox path exposed to clients. The host path is
// selected by the server and never comes from an API request.
const SocketPath = "/tmp/vrooli-lifecycle-control.sock"

type Server struct {
	path      string
	listener  *net.UnixListener
	http      *http.Server
	done      chan struct{}
	start     sync.Once
	closeOnce sync.Once
	errCh     chan error
	closeErr  error
}

// Listen creates a private Unix listener. Parent directories must already be
// private and the endpoint must not exist, so stale paths cannot be replaced.
func Listen(path string, tracker *process.Tracker, handler http.Handler) (*Server, error) {
	if !filepath.IsAbs(path) || tracker == nil || handler == nil {
		return nil, errors.New("lifecycle control requires an absolute socket path, process tracker, and handler")
	}
	info, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("inspect lifecycle socket directory: %w", err)
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("lifecycle socket directory must be private")
	}
	if _, err := os.Lstat(path); err == nil {
		return nil, errors.New("lifecycle socket path already exists")
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("listen for lifecycle control: %w", err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return nil, err
	}
	s := &Server{path: path, listener: listener, done: make(chan struct{}), errCh: make(chan error, 1)}
	s.http = &http.Server{
		Handler: handler, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 5 * time.Second, IdleTimeout: 2 * time.Second, MaxHeaderBytes: 4096,
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			principal, err := tracker.ResolveSandboxPrincipalForPeer(conn)
			if err != nil {
				return ctx
			}
			return process.WithSandboxPrincipal(ctx, principal)
		},
	}
	return s, nil
}

func (s *Server) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Server) Start() {
	if s == nil {
		return
	}
	s.start.Do(func() {
		go func() {
			err := s.http.Serve(s.listener)
			if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
				err = nil
			}
			s.errCh <- err
			close(s.done)
		}()
	})
}

func (s *Server) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.Start()
		shutdownErr := s.http.Shutdown(ctx)
		_ = s.listener.Close()
		<-s.done
		serveErr := <-s.errCh
		removeErr := os.Remove(s.path)
		if os.IsNotExist(removeErr) {
			removeErr = nil
		}
		s.closeErr = errors.Join(shutdownErr, serveErr, removeErr)
	})
	return s.closeErr
}
