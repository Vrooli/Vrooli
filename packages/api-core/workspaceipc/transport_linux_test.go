//go:build linux

package workspaceipc

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestWorkspaceTransportChecksTheKernelPeerAndRegisteredProcess(t *testing.T) {
	if os.Getenv("WORKSPACE_IPC_TEST_CHILD") == "1" {
		runTransportTest(t)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkspaceTransportChecksTheKernelPeerAndRegisteredProcess$")
	cmd.Env = append(os.Environ(), "WORKSPACE_IPC_TEST_CHILD=1", "VROOLI_RUNTIME_INSTANCE_ID=inst-workspace-test")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("workspace transport test child failed: %v\n%s", err, output)
	}
}

func runTransportTest(t *testing.T) {
	runtimeDir, err := os.MkdirTemp("", "workspace-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runtimeDir) })
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	t.Setenv("VROOLI_VARIANT", "")
	t.Setenv("TEST_WORKSPACE_VARIANT", "live")
	t.Setenv("PATH", runtimeDir+":"+os.Getenv("PATH"))
	t.Setenv("VROOLI_BIN", filepath.Join(runtimeDir, "vrooli"))
	api, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()

	// The test launcher supplies one observed lifecycle reference. The socket,
	// port ownership and peer PID are all resolved from the actual kernel.
	t.Setenv("TEST_WORKSPACE_PID", strconv.Itoa(os.Getpid()))
	t.Setenv("TEST_WORKSPACE_PORT", strconv.Itoa(api.Addr().(*net.TCPAddr).Port))
	cli := `#!/bin/sh
case "$1" in
  scenario)
    printf '{"success":true,"port":%s}\n' "$TEST_WORKSPACE_PORT"
    ;;
  runtime)
    printf '{"instance_id":"inst-workspace-test","scenario":"provider","variant":"%s","status":"running","process_ref_observation_complete":true,"process_refs":[{"pid":%s,"recorded_status":"running","process_state":"present"}]}\n' "${TEST_WORKSPACE_VARIANT:-live}" "$TEST_WORKSPACE_PID"
    ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(runtimeDir, "vrooli"), []byte(cli), 0700); err != nil {
		t.Fatal(err)
	}
	open := func(caller string) func() {
		stop, err := Serve(context.Background(), "provider", caller, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, "owner data")
		}))
		if err != nil {
			t.Fatal(err)
		}
		return stop
	}
	status := func(want int) {
		t.Helper()
		client := NewClient("provider", 5*time.Second)
		defer client.CloseIdleConnections()
		result, err := client.Get(BaseURL + "/lookup")
		if err != nil {
			t.Fatal(err)
		}
		defer result.Body.Close()
		if result.StatusCode != want {
			data, _ := io.ReadAll(result.Body)
			t.Fatalf("status = %d, want %d: %s", result.StatusCode, want, data)
		}
	}
	stop := open("different-scenario")
	status(http.StatusForbidden)
	stop()
	stop = open("provider")
	t.Cleanup(stop)
	status(http.StatusOK)
	testPairIsolation(t)
}

// Keep the original provider socket open while testing both caller sockets.
func testPairIsolation(t *testing.T) {
	ctx := context.Background()
	for _, caller := range []string{"provider", "different-scenario"} {
		stop, err := servePair(ctx, "provider", caller, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(stop)
	}
	for caller, want := range map[string]int{"provider": http.StatusNoContent, "different-scenario": http.StatusForbidden} {
		client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialPair(ctx, "provider", caller)
		}}}
		res, err := client.Get(BaseURL)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		client.CloseIdleConnections()
		if res.StatusCode != want {
			t.Fatalf("caller %s got %d, want %d", caller, res.StatusCode, want)
		}
	}

	stop, err := servePair(ctx, "different-provider", "provider", http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	if conn, err := dialPair(ctx, "different-provider", "provider"); err == nil {
		conn.Close()
		t.Fatal("accepted provider with mismatched registration")
	}

	t.Setenv("TEST_WORKSPACE_VARIANT", "preview")
	if conn, err := dialPair(ctx, "provider", "provider"); err == nil {
		conn.Close()
		t.Fatal("accepted provider registered in another variant")
	}
}
