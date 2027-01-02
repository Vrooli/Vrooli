//go:build linux

package sourcebuild

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// startIsolatedWorkspaceSandbox builds the current Workspace Sandbox
// production API and launcher from source, starts them with isolated HOME,
// TMPDIR and storage on an ephemeral loopback port, and tears down only that
// process. No shared service, port, database or runtime home is touched.
func startIsolatedWorkspaceSandbox(t *testing.T) string {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	wsAPI := filepath.Join(repoRoot, "scenarios", "workspace-sandbox", "api")
	tempBase := os.TempDir()
	if len(tempBase) > 40 {
		tempBase = "/tmp"
	}
	temp, err := os.MkdirTemp(tempBase, "vrooli-ws-isolated-")
	if err != nil {
		t.Fatalf("create short isolated workspace-sandbox root: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(temp) })
	home := filepath.Join(temp, "home")
	tmp := filepath.Join(temp, "tmp")
	storage := filepath.Join(temp, "storage")
	project := filepath.Join(temp, "project")
	for _, dir := range []string{home, tmp, storage, project, filepath.Join(temp, "bin")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	apiBin := filepath.Join(temp, "bin", "workspace-sandbox-api")
	launcherBin := filepath.Join(temp, "bin", "workspace-sandbox-launcher")
	build := func(output, pkg string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", output, pkg)
		cmd.Dir = wsAPI
		cmd.Env = append(os.Environ(), "GOMAXPROCS=2", "GOWORK=off", "GOPROXY=off")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build workspace-sandbox %s: %v\n%s", pkg, err, out)
		}
	}
	build(apiBin, ".")
	build(launcherBin, "./cmd/workspace-sandbox-launcher")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()

	logPath := filepath.Join(temp, "workspace-sandbox.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(launcherBin, apiBin)
	cmd.Dir = temp
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = []string{
		"HOME=" + home,
		"TMPDIR=" + tmp,
		"VROOLI_STORAGE_ROOT=" + storage,
		"API_PORT=" + fmt.Sprint(port),
		"PROJECT_ROOT=" + project,
		"WORKSPACE_SANDBOX_STANDALONE=1",
		"VROOLI_ROOT=" + repoRoot,
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LC_ALL=C",
		"LANG=C",
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start isolated workspace-sandbox: %v", err)
	}
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-exited
		}
		_ = logFile.Close()
	})
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-exited:
			_ = logFile.Close()
			raw, _ := os.ReadFile(logPath)
			t.Fatalf("isolated workspace-sandbox exited during startup: %v\n%s", waitErr, raw)
		default:
		}
		response, requestErr := client.Get(url + "/health")
		if requestErr == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return url
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	_ = logFile.Close()
	raw, _ := os.ReadFile(logPath)
	t.Fatalf("isolated workspace-sandbox did not become healthy at %s\n%s", url, raw)
	return ""
}
