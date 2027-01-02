//go:build image_tools_browser

package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/boottest"
	"image-tools/internal/library"
)

var browserAPI = flag.String("browser-api", "", "Absolute path to the API built by the browser suite")

// Each run has disposable model, photo and process roots. Browser requests
// travel through the same UI server and HTTP middleware as a home install.
func TestImageToolsBrowser(t *testing.T) {
	ui, err := filepath.Abs("../ui")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if bundle := os.Getenv("IMAGE_TOOLS_TEST_BUNDLE"); bundle != "" {
		if !filepath.IsAbs(bundle) {
			t.Fatal("Use an absolute path to a built UI")
		}
		if err := os.Symlink(bundle, filepath.Join(dir, "dist")); err != nil {
			t.Fatal(err)
		}
	} else {
		build := exec.CommandContext(t.Context(), "pnpm", "exec", "vite", "build", "--outDir", filepath.Join(dir, "dist"))
		build.Dir = ui
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build UI: %v\n%s", err, out)
		}
	}
	env := []string{"VROOLI_HOME=" + dir, "VROOLI_AUTH_MODE=personal_local", "VROOLI_DATA_DIR="}
	var seed func(context.Context, string, string) error
	if weights := os.Getenv("IMAGE_TOOLS_TRYOUT_ROOT"); weights != "" {
		t.Setenv("PYTHONDONTWRITEBYTECODE", "1")
		env = append(env, "IMAGE_TOOLS_CPU_THREADS=3", "UV_OFFLINE=1", "IMAGE_TOOLS_MODEL_AUTO_ACQUIRE=false",
			"HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1", "NO_PROXY=localhost,127.0.0.1")
		seed = func(ctx context.Context, root, namespace string) error {
			if names := os.Getenv("IMAGE_TOOLS_QUALIFICATION_MODELS"); names != "" {
				return seedLocalModels(t, ctx, root, namespace, weights, strings.Split(names, ","), os.Getenv("IMAGE_TOOLS_QUALIFICATION_PYTHON"))
			}
			return seedTryout(t, ctx, root, namespace, weights)
		}
	} else if os.Getenv("IMAGE_TOOLS_SCALE") == "1" {
		seed = library.SeedBrowserCatalog
	}
	boottest.Run(t, boottest.Config{
		Service: "image-tools-api", Binary: *browserAPI, Variant: fmt.Sprintf("browser%d", os.Getpid()), StartupTimeout: 30 * time.Second,
		Env:            env,
		PrepareStorage: seed,
		AfterHealthy: func(ctx context.Context, api string) error {
			u, err := url.Parse(api)
			if err != nil {
				return err
			}
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return err
			}
			addr := listener.Addr().String()
			port := listener.Addr().(*net.TCPAddr).Port
			if err := listener.Close(); err != nil {
				return err
			}
			server := exec.CommandContext(ctx, "node", filepath.Join(ui, "server.js"))
			server.Dir = dir
			server.Env = append(append(os.Environ(), env...), "API_PORT="+u.Port(), fmt.Sprintf("UI_PORT=%d", port), "VROOLI_LIFECYCLE_MANAGED=true")
			server.Stdout, server.Stderr = os.Stdout, os.Stderr
			if err := server.Start(); err != nil {
				return err
			}
			defer func() { _ = server.Process.Kill(); _ = server.Wait() }()
			script := os.Getenv("IMAGE_TOOLS_TEST_SCRIPT")
			if script == "" {
				script = "../scripts/browser/journeys.py"
			}
			check := exec.CommandContext(ctx, "python3", script, "http://"+addr)
			check.Stdout, check.Stderr = os.Stdout, os.Stderr
			return check.Run()
		},
	})
}
