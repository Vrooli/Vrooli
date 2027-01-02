package main

import (
	"bytes"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/api-core/storage"
)

const desktopStartupHelperEnv = "PLANNER_DESKTOP_STARTUP_HELPER"

// TestPrivateDesktopFreshUserDataStartsAndStops runs the real API entry point
// with the same isolated environment as a private desktop trial: a fresh
// current-user home, a missing SCENARIO_DATA_DIR, a read-only package tree as
// cwd, a per-child token file, and a supervisor lifetime pipe. The packaged
// runtime-home snapshot is supplied explicitly so no source checkout is read.
func TestPrivateDesktopFreshUserDataStartsAndStops(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	// The supervisor creates the trial's private home before starting the app.
	require.NoError(t, storage.EnsurePrivateDirectory(home))
	// The trial's data directory deliberately does not exist yet. The API must
	// create it and its workspace through shared private storage.
	dataDir := filepath.Join(home, "data")
	require.NoDirExists(t, dataDir)

	proof := "desktop-trial-proof-0123456789abcdef"
	proofPath := filepath.Join(home, "app.proof")
	require.NoError(t, os.WriteFile(proofPath, []byte(proof), 0o600))

	app := filepath.Join(base, "app")
	require.NoError(t, os.Mkdir(app, 0o700))
	marker := filepath.Join(app, "personal-planner-api")
	require.NoError(t, os.WriteFile(marker, []byte("fixture package"), 0o444))
	require.NoError(t, os.Chmod(app, 0o555))
	t.Cleanup(func() { _ = os.Chmod(app, 0o755) })

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := listener.Addr().(*net.TCPAddr).Port
	require.NoError(t, listener.Close())

	contract, err := repocontract.LoadDefault(filepath.Join("..", "..", ".."))
	require.NoError(t, err)
	snapshot, err := contract.RuntimeHomeSnapshot()
	require.NoError(t, err)

	env := []string{
		desktopStartupHelperEnv + "=1",
		"PLANNER_RUNTIME_HOME_SNAPSHOT=" + base64.StdEncoding.EncodeToString(snapshot),
		"HOME=" + home,
		"USERPROFILE=" + home,
		"LANG=C.UTF-8",
		"GOMAXPROCS=2",
		"API_PORT=" + strconv.Itoa(port),
		"API_BIND_ADDRESS=127.0.0.1",
		"VROOLI_LIFECYCLE_MANAGED=true",
		"VROOLI_API_SKIP_STALE_CHECK=true",
		"VROOLI_DESKTOP_MODE=true",
		"VROOLI_DESKTOP_APP_TOKEN_FILE=" + proofPath,
		"SCENARIO_PATH=" + app,
		"VROOLI_SCENARIO_DIR=" + app,
		"SCENARIO_DATA_DIR=" + dataDir,
		"SCENARIO_NAME=personal-planner",
		"VROOLI_SCENARIO=personal-planner",
		"TEMP=" + home,
		"TMP=" + home,
		"APPDATA=" + home,
		"LOCALAPPDATA=" + home,
		"VROOLI_PARENT_LIFETIME=stdin-eof-v1",
	}
	if systemRoot := os.Getenv("SystemRoot"); systemRoot != "" {
		env = append(env, "SystemRoot="+systemRoot)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestPrivateDesktopTrialHelper$")
	cmd.Dir = app
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	require.NoError(t, cmd.Start())

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	finished := false
	t.Cleanup(func() {
		if finished {
			return
		}
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		<-done
	})

	client := &http.Client{Timeout: 300 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}}
	address := "http://127.0.0.1:" + strconv.Itoa(port) + "/health"
	health := func(token string) int {
		req, err := http.NewRequest(http.MethodGet, address, nil)
		if err != nil {
			return -1
		}
		if token != "" {
			req.Header.Set("X-Vrooli-Desktop-App-Token", token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	deadline := time.Now().Add(20 * time.Second)
	first := 0
	for first == 0 && time.Now().Before(deadline) {
		select {
		case err := <-done:
			finished = true
			t.Fatalf("private desktop API exited before readiness: %v\n%s", err, output.String())
		default:
		}
		first = health("")
		if first == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	require.Equal(t, http.StatusUnauthorized, first, output.String())
	require.Equal(t, http.StatusUnauthorized, health("invalid"), output.String())
	require.Equal(t, http.StatusOK, health(proof), output.String())

	workspaceRoot := filepath.Join(dataDir, "workspaces")
	requirePrivateStartupDirectory(t, workspaceRoot)
	require.FileExists(t, filepath.Join(workspaceRoot, "routing.db"))
	require.NoFileExists(t, filepath.Join(dataDir, "personal-planner.db"))
	cacheRoot := filepath.Join(home, ".vrooli", "cache", "vrooli", "personal-planner", "workspace-exports")
	requirePrivateStartupDirectory(t, cacheRoot)

	entries, err := os.ReadDir(app)
	require.NoError(t, err)
	require.Len(t, entries, 1, "startup must not write into the read-only package tree")
	require.Equal(t, "personal-planner-api", entries[0].Name())
	written, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, "fixture package", string(written))

	require.NoError(t, stdin.Close())
	select {
	case err := <-done:
		finished = true
		require.NoError(t, err, output.String())
	case <-time.After(15 * time.Second):
		t.Fatalf("private desktop API did not stop after supervisor lifetime closed\n%s", output.String())
	}
	require.Equal(t, 0, health(proof), "API must stop listening after shutdown")
}

// TestPrivateDesktopTrialHelper is the child entry point. It pins the packaged
// runtime-home authority before invoking the real main so the API runs without
// source discovery from its read-only working directory.
func TestPrivateDesktopTrialHelper(t *testing.T) {
	if os.Getenv(desktopStartupHelperEnv) != "1" {
		t.Skip("helper runs in a child process")
	}
	snapshot, err := base64.StdEncoding.Strict().DecodeString(os.Getenv("PLANNER_RUNTIME_HOME_SNAPSHOT"))
	require.NoError(t, err)
	require.NoError(t, repocontract.PinRuntimeHomeSnapshot(snapshot))
	main()
}

func requirePrivateStartupDirectory(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	require.NoError(t, err)
	require.True(t, info.IsDir())
	require.NoError(t, storage.VerifyPrivateDirectory(path, info))
	if runtime.GOOS != "windows" {
		require.Zero(t, info.Mode().Perm()&0o077)
	}
}
