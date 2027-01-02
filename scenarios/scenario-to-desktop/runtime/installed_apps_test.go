package bundleruntime

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/server"
	"github.com/vrooli/vrooli/internal/applist"
	"github.com/vrooli/vrooli/internal/config"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/api"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/infra"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

func TestInstalledAppIngress(t *testing.T) {
	for _, tc := range []struct {
		name           string
		unknown, known int
		want           bool
	}{
		{"accessible only with scoped proof", 401, 200, true},
		{"open port", 200, 200, false},
		{"rejects proof", 401, 401, false},
		{"redirect", 401, 302, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token := rand.Text()
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/health" {
					t.Errorf("checked %s", r.URL.Path)
				}
				if r.Header.Get(server.DesktopAppTokenHeader) == token {
					w.WriteHeader(tc.known)
				} else {
					w.WriteHeader(tc.unknown)
				}
			}))
			defer target.Close()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			err := checkAppIngress(ctx, nil, target.Client().Transport, target.Listener.Addr().String(), "/health", token)
			if (err == nil) != tc.want {
				t.Errorf("accepted=%v, error=%v", err == nil, err)
			}
		})
	}
}

func TestInstalledAppControlToken(t *testing.T) {
	s := Supervisor{fs: infra.RealFileSystem{}, appCatalog: &applist.DesktopCatalog{}}
	path := filepath.Join(t.TempDir(), "control", "auth-token")
	first, err := s.loadOrCreateToken(path)
	if err != nil || len(first) < 32 {
		t.Fatalf("create token: %v", err)
	}
	info, err := os.Lstat(path)
	if err != nil || config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}) != nil {
		t.Fatal("control token is not private")
	}
	if next, err := s.loadOrCreateToken(path); err != nil || next != first {
		t.Fatal("valid token was lost")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := s.loadOrCreateToken(path); err == nil {
			t.Fatal("accepted readable control token")
		}
	}
}

type appProbeRunner struct{}

func (appProbeRunner) Start(ctx context.Context, cmd string, args, env []string, dir string, stdout, stderr io.Writer) (infra.Process, error) {
	if len(args) != 0 {
		return nil, errors.New("unexpected launch arguments")
	}
	return (infra.RealProcessRunner{}).Start(ctx, cmd, []string{"-test.run=^TestInstalledAppProbe$", "-test.timeout=20s"}, append(env, "VROOLI_TEST_APP_PROBE=1"), dir, stdout, stderr)
}

// Isolated process fixture for the supervisor's real listener, lifecycle
// and proof handoff. Nothing in the child can read the supervisor bearer.
func TestInstalledAppProbe(t *testing.T) {
	if os.Getenv("VROOLI_TEST_APP_PROBE") != "1" {
		return
	}
	if os.Getenv("VROOLI_AUTH_LOCAL_TOKEN_FILE") != "" || os.Getenv(rendererKeyEnv) != "" || os.Getenv("VROOLI_RUNTIME_URL") != "" {
		t.Fatal("inherited parent authority")
	}
	token, err := os.ReadFile(os.Getenv(server.DesktopAppTokenFile))
	if err != nil || len(token) < 24 {
		t.Fatal("missing private app proof")
	}
	srv := http.Server{Addr: os.Getenv("API_BIND_ADDRESS") + ":" + os.Getenv("API_PORT"), ReadHeaderTimeout: time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get(server.DesktopAppTokenHeader) != string(token) {
				w.WriteHeader(401)
				return
			}
			if r.Header.Get("Cookie") != "" || r.Header.Get(rendererProofHeader) != "" {
				w.WriteHeader(403)
				return
			}
			if r.URL.Path == "/health" {
				w.WriteHeader(200)
				return
			}
			if r.URL.Path == "/fixture.v1.App/Save" && r.Method == "POST" {
				w.Header().Set("Set-Cookie", "private")
				w.Header().Set(server.DesktopAppTokenHeader, string(token))
				_, _ = w.Write([]byte("saved"))
				return
			}
			w.WriteHeader(404)
		}),
	}
	t.Fatal(srv.ListenAndServe())
}

func signAppRequest(r *http.Request, key []byte, app, instance string) {
	instanceMAC := hmac.New(sha256.New, key)
	fmt.Fprintf(instanceMAC, "installed-app\n%s\n%s", app, instance)
	stamp, nonce := time.Now().UnixMilli(), fmt.Sprintf("%032x", rand.Text()[:16])
	requestMAC := hmac.New(sha256.New, instanceMAC.Sum(nil))
	fmt.Fprintf(requestMAC, "%d\n%s\n%s\n%s\n%s", stamp, nonce, r.Method, r.Host, r.URL.RequestURI())
	r.Header.Set(rendererProofHeader, fmt.Sprintf("%d.%s.%x", stamp, nonce, requestMAC.Sum(nil)))
	r.Header.Set("Origin", "http://"+r.Host)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
}

func TestInstalledAppProcess(t *testing.T) {
	t.Setenv(rendererKeyEnv, "not-inherited")
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", "not-inherited")
	t.Setenv("VROOLI_RUNTIME_URL", "not-inherited")
	home := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	spec := component.DesktopApp{
		Path: filepath.Join(home, "release"), Binary: binary, UI: filepath.Join(home, "release", "dist"),
		Health: "/health", DataDir: filepath.Join(home, "data"),
	}
	if err := os.MkdirAll(spec.UI, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spec.UI, "index.html"), []byte("<html>fixture UI</html>"), 0600); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	const app = "test-app"
	lifetime, stop := context.WithCancel(t.Context())
	a := &installedApp{ready: make(chan error, 1), cancel: stop, done: make(chan struct{})}
	s := Supervisor{
		opts:       Options{Manifest: &manifest.Manifest{Authentication: &manifest.AuthenticationProfile{Mode: "personal_local"}}},
		appCatalog: &applist.DesktopCatalog{}, started: true, runtimeCtx: t.Context(),
		procRunner: appProbeRunner{}, envReader: infra.RealEnvReader{}, dialer: infra.RealNetworkDialer{},
		installedApps: map[string]*installedApp{app: a},
	}
	startup, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	go func() {
		err := s.runInstalledApp(startup, lifetime, app, home, key, spec, a)
		if err != nil {
			a.ready <- err
		}
		close(a.done)
	}()
	defer func() {
		stop()
		select {
		case <-a.done:
		case <-time.After(6 * time.Second):
			t.Error("child leaked")
		}
	}()
	if err := <-a.ready; err != nil {
		t.Fatal(err)
	}
	cancel()
	status, err := s.InstalledApp(t.Context(), "window", api.AppRequest{App: app})
	if err != nil || !status.Running || status.Instance == "" {
		t.Fatalf("launch failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".runtime", "proof")); !os.IsNotExist(err) {
		t.Fatal("reusable secret on disk")
	}
	if _, err := s.InstalledApp(t.Context(), "start", api.AppRequest{App: app, Path: home}); err == nil {
		t.Fatal("adopted different release")
	}
	if _, err := s.InstalledApp(t.Context(), "stop", api.AppRequest{App: app, Instance: "old"}); err != nil {
		t.Fatal(err)
	}
	origin := fmt.Sprintf("http://127.0.0.1:%d", status.Port)
	client := http.Client{Transport: &http.Transport{}, Timeout: time.Second}
	defer client.CloseIdleConnections()
	check := func(req *http.Request, code int, content string) {
		t.Helper()
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != code || !strings.Contains(string(body), content) {
			t.Errorf("unexpected response %d %q", resp.StatusCode, body)
		}
		for _, header := range []string{"Set-Cookie", rendererProofHeader, server.DesktopAppTokenHeader} {
			if resp.Header.Get(header) != "" {
				t.Errorf("leaked %s", header)
			}
		}
	}
	page, _ := http.NewRequest("GET", origin+"/", nil)
	check(page, 403, "")
	signAppRequest(page, key, app, "old")
	check(page, 403, "")
	signAppRequest(page, key, app, status.Instance)
	check(page, 200, "fixture UI")
	check(page, 403, "")
	post, _ := http.NewRequest("POST", origin+"/fixture.v1.App/Save?request=1", nil)
	post.Header.Set("Cookie", "untrusted")
	signAppRequest(post, key, app, status.Instance)
	check(post, 200, "saved")
	if _, err := s.InstalledApp(t.Context(), "stop", api.AppRequest{App: app, Instance: status.Instance}); err != nil {
		t.Fatal(err)
	}
	if resp, err := client.Get(origin); err == nil {
		resp.Body.Close()
		t.Fatal("private UI survived stop")
	}
}
