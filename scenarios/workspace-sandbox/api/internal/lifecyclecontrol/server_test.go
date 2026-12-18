package lifecyclecontrol

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
	"workspace-sandbox/internal/process"
)

func TestPrivateUnixServerDerivesPrincipalAndHasNoTCPListener(t *testing.T) {
	for _, tc := range []struct {
		name  string
		owner string
		want  int
	}{
		{name: "tracked peer", owner: "live", want: http.StatusNoContent},
		{name: "untracked peer", owner: "none", want: http.StatusUnauthorized},
		{name: "stale peer", owner: "stale", want: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "ctl-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			tracker := process.NewTracker(schedule.System())
			if tc.owner != "none" {
				id := uuid.New()
				proc, err := tracker.Track(id, os.Getpid(), "test-owner", "")
				if err != nil {
					t.Fatal(err)
				}
				if tc.owner == "stale" {
					tracker.RecordExit(id, proc.PID, process.ExitInfo{ExitCode: 0})
				}
			}
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, ok := process.SandboxPrincipalFromContext(r.Context()); !ok {
					http.Error(w, "unauthenticated", http.StatusUnauthorized)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			})
			srv, err := Listen(filepath.Join(dir, "control.sock"), tracker, handler)
			if err != nil {
				t.Fatal(err)
			}
			srv.Start()
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				if err := srv.Close(ctx); err != nil {
					t.Error(err)
				}
			}()
			transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", srv.Path())
			}}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: time.Second}
			resp, err := client.Get("http://lifecycle.test/private")
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("UDS status=%d want=%d", resp.StatusCode, tc.want)
			}
			if srv.listener.Addr().Network() != "unix" {
				t.Fatalf("private listener network=%q, want unix", srv.listener.Addr().Network())
			}
		})
	}
}

func TestPrivateSocketRequiresPrivateDirectoryAndFreshPath(t *testing.T) {
	tracker := process.NewTracker(schedule.System())
	nonprivate, err := os.MkdirTemp("/tmp", "ctl-public-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(nonprivate, 0755); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(nonprivate)
	if _, err := Listen(filepath.Join(nonprivate, "socket"), tracker, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err == nil {
		t.Fatal("accepted non-private socket directory")
	}
	dir, err := os.MkdirTemp("/tmp", "ctl-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "control.sock")
	if err := os.WriteFile(path, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(path, tracker, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})); err == nil {
		t.Fatal("replaced stale socket path")
	}
}

func TestCloseUnlinksSocketForExactPathRetry(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ctl-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "control.sock")
	tracker := process.NewTracker(schedule.System())
	if _, err := tracker.Track(uuid.New(), os.Getpid(), "test-owner", ""); err != nil {
		t.Fatal(err)
	}
	handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	first, err := Listen(path, tracker, handler)
	if err != nil {
		t.Fatal(err)
	}
	first.Start()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	if err := first.Close(ctx); err != nil {
		cancel()
		t.Fatal(err)
	}
	cancel()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("socket still present after teardown: %v", err)
	}
	second, err := Listen(path, tracker, handler)
	if err != nil {
		t.Fatalf("retry could not bind exact socket path: %v", err)
	}
	second.Start()
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := second.Close(ctx); err != nil {
		t.Fatal(err)
	}
}
