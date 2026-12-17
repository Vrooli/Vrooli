// Package drivertest supplies an opt-in, disposable Chromium driver to
// integration tests in the browser engine and the Device Control API.
package drivertest

import (
	"bytes"
	"context"
	"crypto/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"

	"github.com/vrooli/platform-go/chromesandbox"
)

// Isolated builds the local driver in a temporary home and starts it on a
// private channel. It never connects to a running user's driver, downloads a
// browser, or inherits account, proxy or cloud-provider credentials.
func Isolated(t *testing.T, opts ...driver.ClientOption) *driver.Client {
	t.Helper()
	return IsolatedForOwner(t, nil, opts...)
}

// IsolatedForOwner links a private test API to its own driver. Only this
// listener receives callbacks. No installed command channel is used.
func IsolatedForOwner(t *testing.T, owner *httptest.Server, opts ...driver.ClientOption) *driver.Client {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	source := os.Getenv("DEVICE_CONTROL_TEST_DRIVER_ROOT")
	if source == "" {
		t.Skip("set DEVICE_CONTROL_TEST_DRIVER_ROOT to the playwright-driver source directory")
	}
	root, err := filepath.Abs(source)
	check(err)
	home := t.TempDir()
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "NODE_PATH=" + filepath.Join(root, "node_modules")}
	build := exec.CommandContext(t.Context(), "node", "scripts/build.mjs", "--output-dir", home)
	build.Dir, build.Env = root, env
	output, err := build.CombinedOutput()
	if err != nil {
		t.Fatalf("build isolated driver: %v\n%s", err, output)
	}

	cache := os.Getenv("PLAYWRIGHT_BROWSERS_PATH")
	if cache == "" {
		userCache, err := os.UserCacheDir()
		check(err)
		cache = filepath.Join(userCache, "ms-playwright")
	}
	withAPI := owner != nil
	if !withAPI {
		owner = httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(owner.Close)
	}
	addressOwner := owner.Listener.Addr().(*net.TCPAddr)
	if !addressOwner.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatal("driver owner must be on IPv4 loopback")
	}
	_, ownerPort, err := net.SplitHostPort(addressOwner.String())
	check(err)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	check(err)
	address := l.Addr().String()
	_, port, err := net.SplitHostPort(address)
	check(err)
	check(l.Close())
	key, callback := rand.Text(), rand.Text()
	base := "http://" + address
	if withAPI {
		t.Setenv("PLAYWRIGHT_DRIVER_URL", base)
		t.Setenv("DEVICE_CONTROL_DRIVER_KEY", key)
		t.Setenv("DEVICE_CONTROL_CALLBACK_KEY", callback)
		t.Setenv("API_HOST", "127.0.0.1")
		t.Setenv("API_PORT", ownerPort)
		// A navigation challenge must pause before inference. The owner
		// listener rejects every request to this local-only destination.
		env = append(env, "AI_GATEWAY_URL=http://127.0.0.1:"+ownerPort)
	}
	server := exec.Command("node", filepath.Join(home, "server.js"))
	server.Dir = home
	server.Env = append(env, "PLAYWRIGHT_DRIVER_HOST=127.0.0.1", "PLAYWRIGHT_DRIVER_PORT="+port, "PLAYWRIGHT_BROWSERS_PATH="+cache,
		"DEVICE_CONTROL_OWNER_PORT="+ownerPort, "DEVICE_CONTROL_DRIVER_KEY="+key, "DEVICE_CONTROL_CALLBACK_KEY="+callback, "DEVICE_CONTROL_OWNER_PIPE=1",
		"METRICS_ENABLED=false", "LOG_LEVEL=warn", "SCREENSHOT_MAX_SIZE=8388608")
	if helper := chromesandbox.Helper(); helper != "" {
		server.Env = append(server.Env, "CHROME_DEVEL_SANDBOX="+helper)
	}
	if binary := os.Getenv("DEVICE_CONTROL_TEST_BROWSER_EXECUTABLE_PATH"); binary != "" {
		if !filepath.IsAbs(binary) {
			t.Fatal("browser fixture requires an absolute executable path")
		}
		server.Env = append(server.Env, "BROWSER_EXECUTABLE_PATH="+binary)
	}
	var log bytes.Buffer
	server.Stdout, server.Stderr = &log, &log
	ownerPipe, err := server.StdinPipe()
	check(err)
	check(server.Start())
	done := make(chan struct{})
	go func() { _ = server.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = ownerPipe.Close()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			_ = server.Process.Kill()
			<-done
			t.Error("isolated driver did not exit gracefully")
		}
		if t.Failed() {
			t.Log(log.String())
		}
	})
	client, err := driver.NewClientWithURL(base, append(opts, driver.WithTransportKey(key))...)
	check(err)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	for client.Health(ctx) != nil {
		select {
		case <-done:
			t.Fatal("isolated driver exited at startup")
		case <-ctx.Done():
			t.Fatal("isolated driver health check timed out")
		case <-time.After(100 * time.Millisecond):
		}
	}
	plain := &http.Client{Transport: &http.Transport{}, Timeout: time.Second}
	defer plain.CloseIdleConnections()
	res, err := plain.Get(base + "/session")
	check(err)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated isolated driver returned status %d", res.StatusCode)
	}
	return client
}
