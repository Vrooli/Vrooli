package execution

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing/routing_v1connect"
	"workflow-health/internal/execution/seeds"
)

type nativeRoutingFixture struct {
	routingconnect.UnimplementedRoutingServiceHandler
	mu     sync.Mutex
	active string
	clears int
}

func (f *nativeRoutingFixture) InstallTestPool(_ context.Context, r *connect.Request[routingv1.InstallTestPoolRequest]) (*connect.Response[routingv1.InstallTestPoolResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active != "" && f.active != r.Msg.GetLeaseId() {
		return nil, connect.NewError(connect.CodeAlreadyExists, fmt.Errorf("busy"))
	}
	f.active = r.Msg.GetLeaseId()
	return connect.NewResponse(&routingv1.InstallTestPoolResponse{ActiveLeaseId: f.active, FileRootsInstalled: true}), nil
}
func (f *nativeRoutingFixture) ClearTestPool(_ context.Context, r *connect.Request[routingv1.ClearTestPoolRequest]) (*connect.Response[routingv1.ClearTestPoolResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active != "" && f.active != r.Msg.GetLeaseId() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("lease mismatch"))
	}
	if f.active != "" {
		f.clears++
	}
	f.active = ""
	return connect.NewResponse(&routingv1.ClearTestPoolResponse{Stats: &routingv1.LeaseStats{TestPoolRequests: 1}}), nil
}
func (f *nativeRoutingFixture) HeartbeatTestPool(_ context.Context, r *connect.Request[routingv1.HeartbeatTestPoolRequest]) (*connect.Response[routingv1.HeartbeatTestPoolResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return connect.NewResponse(&routingv1.HeartbeatTestPoolResponse{ExpiresAtUnixMs: 1}), nil
}

func TestNativeSeedApplyClearAndRestartRecovery(t *testing.T) {
	root := t.TempDir()
	owner, err := seeds.OpenOwner(t.Context(), filepath.Join(root, "owner"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, owner.Close(context.Background())) })
	fixture := &nativeRoutingFixture{}
	path, handler := routingconnect.NewRoutingServiceHandler(fixture)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	target := httptest.NewServer(mux)
	defer target.Close()
	targetDir := filepath.Join(root, "sample")
	seedDir := filepath.Join(targetDir, "bas", "seeds")
	require.NoError(t, os.MkdirAll(seedDir, 0700))
	for _, key := range []string{"DATABASE_URL", "PLAYBOOKS_SQLITE_DSN", "PLAYBOOKS_SQLITE_PATH", "PLAYBOOKS_SEED_STATE_DIR", "TEST_GENIE_ROUTING_LEASE_ID", "WORKFLOW_HEALTH_SYNTHETIC_TOKEN", "BASH_ENV"} {
		t.Setenv(key, "ambient-value-must-not-reach-the-seed")
	}
	script := strings.Join([]string{
		"#!/bin/sh", "set -eu",
		"test -z \"${WORKFLOW_HEALTH_SYNTHETIC_TOKEN-}\"",
		"test -z \"${BASH_ENV-}\"",
		"test \"$DATABASE_URL\" = \"$PLAYBOOKS_SQLITE_DSN\"",
		"test \"$PLAYBOOKS_SQLITE_PATH\" = \"$VROOLI_STORAGE_ROOT/target.db\"",
		"test \"test-genie-playbooks-$TEST_GENIE_ROUTING_LEASE_ID\" = \"$(basename \"$(dirname \"$PLAYBOOKS_SQLITE_PATH\")\")\"",
		"test \"$PLAYBOOKS_SEED_STATE_DIR\" = \"$VROOLI_STORAGE_ROOT\"",
		"mkdir -p \"$PLAYBOOKS_SEED_STATE_DIR\"",
		"printf '{\"project\":\"%s/project\"}' \"$VROOLI_STORAGE_ROOT\" > \"$PLAYBOOKS_SEED_STATE_DIR/seed-state.json\"",
	}, "\n")

	require.NoError(t, os.WriteFile(filepath.Join(seedDir, "seed.sh"), []byte(script), 0700))
	coordinator := NewNativeSeedCoordinator(owner, root)
	coordinator.Isolation.ResolveTarget = func(context.Context, string) (string, error) { return target.URL, nil }
	coordinator.Isolation.NewClient = func(string) routingClient { return fixture }
	coordinator.Isolation.RequiresFileRoots = func(context.Context, string) (bool, error) { return false, nil }

	shared := filepath.Join(targetDir, "coverage", "runtime", "seed-state.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(shared), 0700))
	require.NoError(t, os.WriteFile(shared, []byte("unrelated existing application state"), 0600))
	private := func(leaseID string) string {
		return filepath.Join(seedStorageRoot(filepath.Join(owner.SessionRoot(), "backing", leaseID), leaseID), "seed-state.json")
	}
	leaseID := uuid.NewString()
	lease, err := coordinator.AcquireSeed(t.Context(), "sample", targetDir, leaseID)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(owner.SessionRoot(), "backing", leaseID, "test-genie-playbooks-"+leaseID, "project"), lease.InitialParams()["project"])
	require.FileExists(t, private(leaseID))
	journal := filepath.Join(owner.SessionRoot(), leaseID+".json")
	require.FileExists(t, journal)
	_, err = coordinator.AcquireSeed(t.Context(), "sample", targetDir, leaseID)
	require.ErrorContains(t, err, "reserve private seed storage")
	require.FileExists(t, private(leaseID))
	require.Empty(t, lease.Close(t.Context()).ClearError)
	require.NoFileExists(t, journal)
	require.NoFileExists(t, private(leaseID))
	require.NoDirExists(t, filepath.Join(owner.SessionRoot(), "backing", leaseID))

	leaseID = uuid.NewString()
	lease, err = coordinator.AcquireSeed(t.Context(), "sample", targetDir, leaseID)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(owner.SessionRoot(), "backing", leaseID, "test-genie-playbooks-"+leaseID, "project"), lease.InitialParams()["project"])
	require.FileExists(t, private(leaseID))
	journal = filepath.Join(owner.SessionRoot(), leaseID+".json")
	require.FileExists(t, journal)

	// A replacement owner first stops worker operations, then clears the exact
	// target lease and retires its private seed state and backing directory.
	old := lease.(*nativeSeedLease)
	old.IsolationLease.(*routingLease).cancel()
	require.NoError(t, owner.Close(t.Context()))
	replacementOwner, err := seeds.OpenOwner(t.Context(), filepath.Join(root, "owner"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, replacementOwner.Close(context.Background())) })
	replacement := NewNativeSeedCoordinator(replacementOwner, root)
	replacement.Isolation.ResolveTarget = coordinator.Isolation.ResolveTarget
	require.NoError(t, replacement.Recover(t.Context()))
	require.NoFileExists(t, journal)
	require.NoFileExists(t, private(leaseID))
	require.NoDirExists(t, filepath.Join(owner.SessionRoot(), "backing", leaseID))
	untouched, err := os.ReadFile(shared)
	require.NoError(t, err)
	require.Equal(t, "unrelated existing application state", string(untouched))
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	require.Empty(t, fixture.active)
	require.Equal(t, 2, fixture.clears)
}

func TestNativeSeedDatabaseOnlyMayOmitOutputsButCannotPublishInvalidParameters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "seed-state.json")
	values, err := readSeedState(path)
	require.NoError(t, err)
	require.Empty(t, values)
	for _, invalid := range []string{"null", "not json", "[]", "{} {}"} {
		require.NoError(t, os.WriteFile(path, []byte(invalid), 0600))
		_, err = readSeedState(path)
		require.Error(t, err)
	}
}
