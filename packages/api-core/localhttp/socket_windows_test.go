//go:build windows

package localhttp

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const childNamespaceEnv = "VROOLI_TEST_OWNER_HTTP_CHILD_NAME"

func TestWindowsPrivateOwnerHTTPAcrossProcesses(t *testing.T) {
	namespace := "localhttp-windows-fixture-" + rand.Text()
	path, release, err := openSocketDirectory(namespace, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path + ".lock") })
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		_ = release()
		t.Fatalf("make stale AF_UNIX test fixture: %v", err)
	}
	stale.SetUnlinkOnClose(false)
	if err := errors.Join(stale.Close(), release()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	listener, err := Listen(namespace)
	if err != nil {
		t.Fatalf("recover stale Windows AF_UNIX socket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	second, err := Listen(namespace)
	if err == nil {
		_ = second.Close()
		t.Fatal("a second listener replaced the active Windows socket")
	}
	if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		t.Fatalf("exclusive reservation failed for an unexpected reason: %v", err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsOwner(r.Context()) || IsPersonalBrowser(r.Context()) {
			http.Error(w, "kernel owner proof missing", http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, "owner fixture")
	})}
	done := make(chan error, 1)
	go func() { done <- Serve(server, listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowsPrivateOwnerHTTPChild$")
	child.Env = append(os.Environ(), childNamespaceEnv+"="+namespace)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("separate Windows process could not use the authenticated socket: %v\n%s", err, out)
	}
}

func TestWindowsPrivateOwnerHTTPChild(t *testing.T) {
	namespace := os.Getenv(childNamespaceEnv)
	if namespace == "" {
		return
	}
	client := &http.Client{Transport: NewTransport(namespace, false), Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Get(BaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK || string(body) != "owner fixture" {
		t.Fatalf("owner fixture response: %d %q %v", response.StatusCode, body, err)
	}
}

func TestWindowsPrivateOwnerHTTPRejectsBroadAndInheritedACL(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := user.User.Sid.String()
	for _, tc := range []struct {
		name, dacl string
	}{
		{"other user write", "D:P(A;OICI;FA;;;" + sid + ")(A;OICI;FW;;;WD)"},
		{"unprotected inheritance", "D:(A;OICI;FA;;;" + sid + ")"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			descriptor, err := windows.SecurityDescriptorFromString("O:" + sid + tc.dacl)
			if err != nil {
				t.Fatal(err)
			}
			sa, err := ownerSecurityAttributes(user.User.Sid, true)
			if err != nil {
				t.Fatal(err)
			}
			sa.SecurityDescriptor = descriptor
			path := filepath.Join(t.TempDir(), "fixture")
			if err := windows.CreateDirectory(windows.StringToUTF16Ptr(path), sa); err != nil {
				t.Fatal(err)
			}
			h, err := pinDirectory(path, windows.FILE_READ_ATTRIBUTES|windows.READ_CONTROL)
			if err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(h)
			if err := validateOwnerACL(h, user.User.Sid, true); err == nil {
				t.Fatal("unsafe profile ACL was accepted")
			}
		})
	}
}
