//go:build linux || darwin

package bundleruntime

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/platform-go/chromesandbox"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/testutil"
)

func installedUI(t *testing.T, port int, key []byte, calls *atomic.Int32) http.Handler {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<html><body>Isolated desktop fixture</body></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	env := testutil.NewMockEnvReader()
	env.SetEnv(rendererKeyEnv, hex.EncodeToString(key))
	m := &manifest.Manifest{
		App:            manifest.App{Scenario: "device-control"},
		Authentication: &manifest.AuthenticationProfile{Version: 1, Mode: "personal_local"},
	}
	s := &Supervisor{appData: t.TempDir(), envReader: env, opts: Options{Manifest: m}, portAllocator: &testutil.MockPortAllocator{Ports: map[string]map[string]int{"ui": {"ui": port}, "api": {"api": 20401}}}}
	child := map[string]string{rendererKeyEnv: "forged"}
	s.bindDeviceControl("device-control", child)
	if child[rendererKeyEnv] != "" || child["VROOLI_VARIANT"] == "" || child["VROOLI_VARIANT"] == "live" || child["VROOLI_VARIANT_DEPENDENCIES"] != "device-control" {
		t.Fatal("unsafe child environment")
	}
	if child["VROOLI_STORAGE_NAMESPACE"] != "device-control_"+child["VROOLI_VARIANT"] {
		t.Fatal("storage and renderer address use different instances")
	}
	namespace := "device-control@" + child["VROOLI_VARIANT"]
	ln, err := localhttp.Listen(namespace)
	if err != nil {
		t.Fatal(err)
	}
	owner := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !localhttp.IsPersonalBrowser(r.Context()) || localhttp.IsOwner(r.Context()) || r.Header.Get("Cookie") != "" || r.Header.Get(rendererProofHeader) != "" || r.Header.Get("X-Vrooli-Experience-Opt-Out") != "true" {
			http.Error(w, "wrong authority", http.StatusForbidden)
			return
		}
		w.Header().Set("Set-Cookie", "untrusted=value")
		w.WriteHeader(http.StatusNoContent)
	}), ReadHeaderTimeout: time.Second}
	done := make(chan struct{})
	go func() { defer close(done); _ = localhttp.Serve(owner, ln) }()
	t.Cleanup(func() { _ = owner.Close(); <-done })
	return s.buildUIHandler(manifest.Service{ID: "ui", Health: manifest.HealthCheck{PortName: "ui"}}, root)
}

func TestDeviceControlRendererProofIsBoundToOneRequest(t *testing.T) {
	var calls atomic.Int32
	key := make([]byte, 32)
	rand.Read(key)
	handler := installedUI(t, 24129, key, &calls)
	signed := func(now time.Time) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/tasks?view=one", nil)
		req.Host = "127.0.0.1:24129"
		req.Header.Set("Origin", "http://"+req.Host)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Cookie", "untrusted=value")
		stamp, nonce := now.UnixMilli(), fmt.Sprintf("%032x", rand.Text()[:16])
		mac := hmac.New(sha256.New, key)
		fmt.Fprintf(mac, "%d\n%s\nPOST\n%s\n%s", stamp, nonce, req.Host, req.URL.RequestURI())
		req.Header.Set(rendererProofHeader, fmt.Sprintf("%d.%s.%x", stamp, nonce, mac.Sum(nil)))
		return req
	}
	expect := func(req *http.Request, status int) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != status || response.Header().Get("Set-Cookie") != "" {
			t.Fatalf("HTTP %d, want %d", response.Code, status)
		}
	}
	for name, alter := range map[string]func(*http.Request){
		"missing":          func(r *http.Request) { r.Header.Del(rendererProofHeader) },
		"foreign":          func(r *http.Request) { r.Header.Set("Origin", "https://foreign.invalid") },
		"cross-site":       func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"duplicate":        func(r *http.Request) { r.Header.Add(rendererProofHeader, "second") },
		"other-host":       func(r *http.Request) { r.Host = "127.0.0.1:24130" },
		"different-path":   func(r *http.Request) { r.URL.Path = "/api/v1/browser/other" },
		"different-query":  func(r *http.Request) { r.URL.RawQuery = "view=two" },
		"different-method": func(r *http.Request) { r.Method = http.MethodGet },
		"agent":            func(r *http.Request) { r.Header.Set("X-Agent-Identity-Token", "untrusted") },
	} {
		t.Run(name, func(t *testing.T) { req := signed(time.Now()); alter(req); expect(req, http.StatusForbidden) })
	}
	expect(signed(time.Now().Add(-time.Minute)), http.StatusForbidden)
	expect(signed(time.Now().Add(time.Minute)), http.StatusForbidden)
	req := signed(time.Now())
	expect(req, http.StatusNoContent)
	expect(req, http.StatusForbidden)
	if calls.Load() != 1 {
		t.Fatalf("%d requests passed", calls.Load())
	}
}

func TestDeviceControlElectronRenderer(t *testing.T) {
	electron, compiled := os.Getenv("DEVICE_CONTROL_TEST_ELECTRON"), os.Getenv("DEVICE_CONTROL_TEST_RENDERER")
	if electron == "" || compiled == "" {
		t.Skip("requires Electron and compiled device-control-renderer.js")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	ln := server.Listener
	port := ln.Addr().(*net.TCPAddr).Port
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	var output strings.Builder
	home := t.TempDir()
	args := []string{"--disable-gpu", "--disable-background-networking", "testdata/device-control-electron.cjs"}
	// Reproduce the Linux installed layout when the development copy
	// contains an unprivileged helper. Chromium checks that path first.
	if runtime.GOOS == "linux" && chromesandbox.Helper() != "" {
		sidecar := filepath.Join(filepath.Dir(electron), "chrome-sandbox")
		if info, err := os.Stat(sidecar); err == nil && info.Mode()&os.ModeSetuid == 0 {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS(filepath.Dir(electron))); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(dir, "chrome-sandbox")); err != nil {
				t.Fatal(err)
			}
			electron = filepath.Join(dir, filepath.Base(electron))
		}
	}
	cmd := exec.CommandContext(ctx, electron, args...)
	cmd.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_CACHE_HOME=" + home, "DISPLAY=" + os.Getenv("DISPLAY"), "XAUTHORITY=" + os.Getenv("XAUTHORITY"), "FIXTURE_RENDERER=" + compiled, "FIXTURE_URL=http://" + ln.Addr().String()}
	if helper := chromesandbox.Helper(); helper != "" {
		cmd.Env = append(cmd.Env, "CHROME_DEVEL_SANDBOX="+helper)
	}
	cmd.ExtraFiles = []*os.File{writer}
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	key := make([]byte, 32)
	if _, err := io.ReadFull(reader, key); err != nil {
		cancel()
		cmd.Wait()
		t.Fatalf("%v: %s", err, output.String())
	}
	var calls atomic.Int32
	server.Config.Handler = installedUI(t, port, key, &calls)
	server.Start()
	if err := cmd.Wait(); err != nil || calls.Load() != 2 || !strings.Contains(output.String(), "verified main window and denied child frame") {
		t.Fatalf("electron=%v, private requests=%d: %s", err, calls.Load(), output.String())
	}
}
