package main

import (
	"context"
	"errors"
	"io"
	"log"
	"testing"

	"vrooli-bridge/agent/internal/config"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
)

func TestAgentServiceLogEnabledOnlyForWindowsAgentModes(t *testing.T) {
	base := config.Config{StateDir: t.TempDir()}
	require.True(t, agentServiceLogEnabled("windows", base))
	require.False(t, agentServiceLogEnabled("linux", base))
	require.False(t, agentServiceLogEnabled("darwin", base))
	require.False(t, agentServiceLogEnabled("windows", config.Config{}))
	for _, disabled := range []config.Config{
		{StateDir: base.StateDir, ProvisionHelper: true},
		{StateDir: base.StateDir, PrintPublicKey: true},
		{StateDir: base.StateDir, PrintServiceUnit: true},
		{StateDir: base.StateDir, CleanupStdin: true},
	} {
		require.False(t, agentServiceLogEnabled("windows", disabled), "unexpected log for %+v", disabled)
	}
}

func TestTransientControlPlaneErrorClassification(t *testing.T) {
	require.True(t, transientControlPlaneError(connect.NewError(connect.CodeUnavailable, errors.New("connection refused"))))
	require.True(t, transientControlPlaneError(connect.NewError(connect.CodeDeadlineExceeded, errors.New("timeout"))))
	require.False(t, transientControlPlaneError(connect.NewError(connect.CodeUnauthenticated, errors.New("revoked"))))
	require.False(t, transientControlPlaneError(connect.NewError(connect.CodeInvalidArgument, errors.New("bad key"))))
	require.False(t, transientControlPlaneError(context.Canceled))
	require.True(t, transientControlPlaneError(io.EOF))
}

func TestRetryControlPlaneStopsWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	called := 0
	err := retryControlPlane(ctx, log.New(io.Discard, "", 0), "test", func() error {
		called++
		cancel()
		return connect.NewError(connect.CodeUnavailable, errors.New("temporarily unavailable"))
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, called)
}

// [REQ:BRG-P0-007] The `service` verbs pull --json out of the arg stream before
// handing the remainder to config.Load (which owns every other flag), so
// --json can appear anywhere without colliding with the config flag set.
func TestExtractJSONFlag(t *testing.T) {
	rest, asJSON := extractJSONFlag([]string{"--control-plane-url", "https://cp", "--json", "--node-id", "n1"})
	require.True(t, asJSON)
	require.Equal(t, []string{"--control-plane-url", "https://cp", "--node-id", "n1"}, rest)

	rest, asJSON = extractJSONFlag([]string{"--node-id", "n1"})
	require.False(t, asJSON)
	require.Equal(t, []string{"--node-id", "n1"}, rest)

	_, asJSON = extractJSONFlag([]string{"-json"})
	require.True(t, asJSON)
}

// [REQ:BRG-P0-007] serviceDefinition embeds the same control-plane URL / node id
// / state dir the agent dials with, so the installed service reconnects exactly
// as the foreground process would.
func TestServiceDefinition_EmbedsDialArgs(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{
		ControlPlaneURL: "https://cp.example",
		NodeID:          "n1",
		StateDir:        dir,
		VrooliBin:       "/Users/test/.vrooli/bin/vrooli",
		Capabilities:    []string{"scenario status*", "scenario test*"},
		PresenceOnly:    false,
	}
	def, err := serviceDefinition(cfg)
	require.NoError(t, err)
	require.Equal(t, "vrooli-bridge-agent", def.Name)
	require.NotEmpty(t, def.ExecPath) // the running test binary's path
	require.Equal(t, []string{
		"--control-plane-url", "https://cp.example",
		"--node-id", "n1",
		"--state-dir", dir,
		"--vrooli-bin", "/Users/test/.vrooli/bin/vrooli",
		"--capabilities", "scenario status*,scenario test*",
		"--presence-only=false",
	}, def.Args)
}

func TestServiceDefinition_ProvisionerIsDistinctService(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Config{
		StateDir:            dir,
		WorkDir:             "/srv/vrooli",
		VrooliBin:           "/opt/vrooli/bin/vrooli",
		ServiceUser:         "vrooli-provisioner",
		ProvisionHelper:     true,
		ProvisionSocket:     "/run/vrooli-bridge/provision.sock",
		ProvisionClientUID:  1000,
		ProvisionClientHome: "/home/vrooli",
	}
	def, err := serviceDefinition(cfg)
	require.NoError(t, err)
	require.Equal(t, "vrooli-bridge-provisioner", def.Name)
	require.Equal(t, "vrooli-provisioner", def.User)
	require.Equal(t, []string{
		"--state-dir", dir,
		"--provision-helper", "--provision-socket", "/run/vrooli-bridge/provision.sock",
		"--provision-client-uid", "1000",
		"--provision-client-home", "/home/vrooli",
		"--work-dir", "/srv/vrooli",
		"--vrooli-bin", "/opt/vrooli/bin/vrooli",
	}, def.Args)
}

func TestServiceDefinition_ProvisionerCarriesWindowsClientPrincipal(t *testing.T) {
	cfg := config.Config{
		StateDir:                 t.TempDir(),
		ServiceUser:              `NT SERVICE\VrooliProvisioner`,
		ProvisionHelper:          true,
		ProvisionSocket:          `\\.\pipe\vrooli-bridge-provisioner`,
		ProvisionClientUID:       -1,
		ProvisionClientPrincipal: `MYHOST\vrooli-agent`,
	}
	def, err := serviceDefinition(cfg)
	require.NoError(t, err)
	require.Contains(t, def.Args, "--provision-client-user")
	require.Contains(t, def.Args, `MYHOST\vrooli-agent`)
	require.NotContains(t, def.Args, "--provision-client-uid")
}

func TestDesktopOptInSurvivesServiceInstallWithoutJobAccess(t *testing.T) {
	cfg := config.Config{NodeID: "fixture", ControlPlaneURL: "https://cp.example", StateDir: t.TempDir(), PresenceOnly: true}
	service, err := serviceDefinition(cfg)
	require.NoError(t, err)
	require.NotContains(t, service.Args, "--desktop-companion")
	cfg.DesktopCompanion = true
	service, err = serviceDefinition(cfg)
	require.NoError(t, err)
	require.Contains(t, service.Args, "--desktop-companion")
	require.Contains(t, service.Args, "--presence-only=true")
}
