package appruntime_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/appinstall/appruntime"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// starter is a lifecycle whose starts do what the test says.
type starter struct {
	appruntime.Runner
	start func() error
}

func (s starter) StartContext(context.Context, string, lifecycle.StartOptions) (lifecycle.Result, error) {
	return lifecycle.Result{}, s.start()
}

// What a failed start left is thrown away only when nobody can have used it, so
// a port that was open for a moment counts, and so does not knowing.
func TestAFailedStartSaysWhetherAnybodyCanHaveUsedIt(t *testing.T) {
	failed := errors.New("it stopped answering")
	for _, test := range []struct {
		name string
		// app is whose port it is.
		app              string
		listens, damaged bool
		// page is a second port, of the part that serves the screens.
		page   bool
		silent bool
	}{
		{name: "it never listened", app: "tide-notes", silent: true},
		{name: "it listened for a moment", app: "tide-notes", listens: true},
		{name: "its engine is dead and its page still listens", app: "tide-notes", page: true},
		{name: "another app listened", app: "another-app", listens: true, silent: true},
		{name: "nobody can tell", app: "tide-notes", damaged: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := t.TempDir()
			start := func() error {
				listener, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					return err
				}
				port := listener.Addr().(*net.TCPAddr).Port
				if !test.listens {
					listener.Close()
				}
				ports := map[string]int{"api": port}
				if test.page {
					listener.Close()
					page, err := net.Listen("tcp", "127.0.0.1:0")
					if err != nil {
						return err
					}
					defer page.Close()
					ports["ui"] = page.Addr().(*net.TCPAddr).Port
				}
				if err := claim(t.Context(), home, test.app, ports); err != nil {
					return err
				}
				// Long enough for a person, and over well before the start gives up.
				time.Sleep(time.Second)
				listener.Close()
				time.Sleep(300 * time.Millisecond)
				return failed
			}
			if test.damaged {
				path, err := scenarioruntime.DefaultDBPath(home)
				if err := errors.Join(err, os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte("this is no database at all, and never was one"), 0o600)); err != nil {
					t.Fatal(err)
				}
				start = func() error { return failed }
			}
			err := appruntime.New(t.TempDir(), home, starter{start: start}).Start(t.Context(), "tide-notes", "")
			if !errors.Is(err, failed) {
				t.Fatalf("err = %v", err)
			}
			if silent := errors.As(err, new(*appinstall.SilentError)); silent != test.silent {
				t.Fatalf("silent = %v", silent)
			}
		})
	}
	if err := appruntime.New(t.TempDir(), t.TempDir(), starter{start: func() error { return nil }}).Start(t.Context(), "tide-notes", ""); err != nil {
		t.Fatalf("a good start: %v", err)
	}
}

func TestWorkServedOnlyOnIPv6IsKept(t *testing.T) {
	home := t.TempDir()
	listener, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback is unavailable: %v", err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	// The registry recorded the IPv4 loopback. The app listened on IPv6.
	if err := claim(t.Context(), home, "tide-notes", map[string]int{"api": port}); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("it did not become healthy")
	runtime := appruntime.New(t.TempDir(), home, starter{start: func() error { return failed }})
	err = runtime.Start(t.Context(), "tide-notes", "")
	if !errors.Is(err, failed) || errors.As(err, new(*appinstall.SilentError)) {
		t.Fatalf("work from a listening app would be discarded: %v", err)
	}
}

func claim(ctx context.Context, home, app string, ports map[string]int) error {
	store, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		return err
	}
	defer store.Close()
	instance, err := store.CreateInstance(ctx, scenarioruntime.Instance{Scenario: app, Status: scenarioruntime.StatusStarting})
	if err != nil {
		return err
	}
	for name, port := range ports {
		if _, err := store.AcquirePortClaim(ctx, scenarioruntime.PortClaim{InstanceID: instance.InstanceID, Scenario: app, PortName: name, Port: port, BindHost: "127.0.0.1"}); err != nil {
			return err
		}
	}
	return nil
}
