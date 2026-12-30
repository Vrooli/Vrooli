package channel

import (
	"context"
	"io"
	"log"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vrooli-bridge/agent/internal/config"
	"vrooli-bridge/agent/internal/cpverify"
	"vrooli-bridge/agent/internal/nodecred"
)

const (
	loopbackControlURL = "BRIDGE_LOOPBACK_CONTROL_URL"
	loopbackStateDir   = "BRIDGE_LOOPBACK_STATE_DIR"
	loopbackNodeID     = "BRIDGE_LOOPBACK_NODE_ID"
	loopbackWorkDir    = "BRIDGE_LOOPBACK_WORK_DIR"
	loopbackVrooliBin  = "BRIDGE_LOOPBACK_VROOLI_BIN"
)

// TestManagedInventoryLoopbackAgent is the agent process used by the API
// package's joined loopback test. It runs the real channel client in the
// managed inventory mode, which the normal flag parser only admits on Windows.
// It skips unless launched by that test with an ephemeral loopback controller.
func TestManagedInventoryLoopbackAgent(t *testing.T) {
	controlURL := os.Getenv(loopbackControlURL)
	if controlURL == "" {
		t.Skip("only runs as the agent process of the loopback integration test")
	}
	controller, err := url.Parse(controlURL)
	require.NoError(t, err)
	address, err := netip.ParseAddr(controller.Hostname())
	require.NoError(t, err)
	require.True(t, controller.Scheme == "http" && address.IsLoopback() && controller.Port() != "" && controller.User == nil, "expected a temporary loopback controller")
	stateDir, nodeID := os.Getenv(loopbackStateDir), os.Getenv(loopbackNodeID)
	workDir, vrooliBin := os.Getenv(loopbackWorkDir), os.Getenv(loopbackVrooliBin)
	require.NotEmpty(t, stateDir)
	require.NotEmpty(t, nodeID)
	require.True(t, filepath.IsAbs(workDir), "expected an isolated fixture work directory")
	require.True(t, filepath.IsAbs(vrooliBin), "expected an isolated fixture inventory program")

	cfg, err := config.Load([]string{
		"--control-plane-url", controlURL,
		"--node-id", nodeID,
		"--state-dir", stateDir,
		"--discover=false",
		"--heartbeat-interval", "500ms",
		"--vrooli-bin", vrooliBin,
		"--work-dir", workDir,
	})
	require.NoError(t, err)
	cfg.ManagedConnection = true

	cred, err := nodecred.LoadOrCreate(cfg.CredentialPath)
	require.NoError(t, err)
	verifier, err := cpverify.Load(cfg.ControlPlaneKeyPath)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		cancel()
	}()

	client := NewClient(cfg,
		WithCredential(cred),
		WithCPVerifier(verifier),
		WithLogger(log.New(os.Stderr, "agent-loopback: ", 0)),
		WithBackoff(50*time.Millisecond, 200*time.Millisecond),
	)
	require.NoError(t, client.Dial(ctx))
}
