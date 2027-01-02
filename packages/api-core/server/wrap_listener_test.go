package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type trackedListener struct {
	net.Listener
	closed atomic.Bool
}

func (l *trackedListener) Close() error {
	l.closed.Store(true)
	return l.Listener.Close()
}

func TestRun_WrapListenerWrapsStandardIngressAtConfiguredAddress(t *testing.T) {
	t.Parallel()

	port := findFreePort(t)
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)

	var mu sync.Mutex
	var wrappedAddr string
	var wrapped *trackedListener
	var calls atomic.Int32

	stopped := false
	go func() {
		done <- Run(Config{
			Port:       port,
			Handler:    http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "wrapped") }),
			signalChan: signals,
			Logger:     func(string, ...interface{}) {},
			WrapListener: func(listener net.Listener) net.Listener {
				calls.Add(1)
				mu.Lock()
				wrappedAddr = listener.Addr().String()
				wrapped = &trackedListener{Listener: listener}
				mu.Unlock()
				return wrapped
			},
		})
	}()
	t.Cleanup(func() {
		if stopped {
			return
		}
		signals <- syscall.SIGTERM
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("server did not stop during cleanup")
		}
	})

	waitForServer(t, port)
	response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%s/", port))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "wrapped" {
		t.Fatalf("body = %q, want wrapped", body)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("WrapListener calls = %d, want 1", got)
	}
	mu.Lock()
	gotAddr := wrappedAddr
	tracked := wrapped
	mu.Unlock()
	if gotAddr != net.JoinHostPort("127.0.0.1", port) {
		t.Fatalf("wrapped listener address = %q, want configured loopback address", gotAddr)
	}

	signals <- syscall.SIGTERM
	select {
	case err := <-done:
		stopped = true
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
	if !tracked.closed.Load() {
		t.Fatal("wrapped listener was not closed")
	}
}

func TestRun_WrapListenerPreservesServerTimeouts(t *testing.T) {
	t.Parallel()

	port := findFreePort(t)
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)
	stopped := false
	go func() {
		done <- Run(Config{
			Port:        port,
			ReadTimeout: 50 * time.Millisecond,
			Handler:     http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
			signalChan:  signals,
			Logger:      func(string, ...interface{}) {},
			WrapListener: func(listener net.Listener) net.Listener {
				return &trackedListener{Listener: listener}
			},
		})
	}()
	t.Cleanup(func() {
		if stopped {
			return
		}
		signals <- syscall.SIGTERM
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("server did not stop during cleanup")
		}
	})

	waitForServer(t, port)
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	started := time.Now()
	if _, err := conn.Write([]byte("GET / HTTP/1.1\r\nHost: localhost\r\n")); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1)
	_, readErr := conn.Read(buf)
	if readErr == nil {
		t.Fatal("partial request unexpectedly completed")
	}
	var netErr net.Error
	if errors.As(readErr, &netErr) && netErr.Timeout() {
		t.Fatalf("connection stayed open past configured read timeout: %v", readErr)
	}
	if elapsed := time.Since(started); elapsed > 1500*time.Millisecond {
		t.Fatalf("read timeout took %s, want configured 50ms timeout", elapsed)
	}

	signals <- syscall.SIGTERM
	select {
	case err := <-done:
		stopped = true
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
}

func TestRun_WrapListenerNilResultFailsStartupAndReleasesListener(t *testing.T) {
	t.Parallel()

	port := findFreePort(t)
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(Config{
			Port:       port,
			Handler:    http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }),
			signalChan: signals,
			Logger:     func(string, ...interface{}) {},
			WrapListener: func(net.Listener) net.Listener {
				return nil
			},
		})
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected error when WrapListener returns nil")
		}
		if !strings.Contains(err.Error(), "failed to start") || !strings.Contains(err.Error(), "WrapListener returned nil listener") {
			t.Fatalf("unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for startup error")
	}

	probe, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Fatalf("listener was not released after WrapListener failure: %v", err)
	}
	_ = probe.Close()
}

func TestRun_WrapListenerIgnoredForCustomServer(t *testing.T) {
	t.Parallel()

	port := findFreePort(t)
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)
	var srv *http.Server
	var srvMu sync.Mutex
	var calls atomic.Int32

	stopped := false
	go func() {
		done <- Run(Config{
			Port:       port,
			signalChan: signals,
			Logger:     func(string, ...interface{}) {},
			StartServer: func(addr string) error {
				listener, err := net.Listen("tcp", addr)
				if err != nil {
					return err
				}
				custom := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_, _ = io.WriteString(w, "custom")
				})}
				srvMu.Lock()
				srv = custom
				srvMu.Unlock()
				return custom.Serve(listener)
			},
			ShutdownServer: func(ctx context.Context) error {
				srvMu.Lock()
				custom := srv
				srvMu.Unlock()
				if custom == nil {
					return nil
				}
				return custom.Shutdown(ctx)
			},
			WrapListener: func(listener net.Listener) net.Listener {
				calls.Add(1)
				return listener
			},
		})
	}()
	t.Cleanup(func() {
		if stopped {
			return
		}
		signals <- syscall.SIGTERM
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("custom server did not stop during cleanup")
		}
	})

	waitForServer(t, port)
	response, err := http.Get(fmt.Sprintf("http://127.0.0.1:%s/", port))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "custom" {
		t.Fatalf("body = %q, want custom", body)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("WrapListener calls for custom server = %d, want 0", got)
	}

	signals <- syscall.SIGTERM
	select {
	case err := <-done:
		stopped = true
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for custom server shutdown")
	}
}
