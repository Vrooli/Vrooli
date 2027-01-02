package benchmarks

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

type fakeManagedTargets struct {
	mu        sync.Mutex
	byRequest map[string]uuid.UUID
	targets   map[uuid.UUID]*fakeManagedTarget
}

type fakeManagedTarget struct {
	claimed  bool
	lease    string
	removed  bool
	released bool
}

func newFakeManagedTargets() *fakeManagedTargets {
	return &fakeManagedTargets{byRequest: map[string]uuid.UUID{}, targets: map[uuid.UUID]*fakeManagedTarget{}}
}

func (f *fakeManagedTargets) Create(_ context.Context, _, _, requestID string) (browsertargets.Target, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id, ok := f.byRequest[requestID]; ok {
		return browsertargets.Target{ID: id, Availability: "ready"}, nil
	}
	id := uuid.New()
	f.byRequest[requestID] = id
	f.targets[id] = &fakeManagedTarget{}
	return browsertargets.Target{ID: id, Availability: "ready"}, nil
}

func (f *fakeManagedTargets) Claim(_ context.Context, _ string, id uuid.UUID, token string) (browsertargets.Target, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	target := f.targets[id]
	if target == nil || target.removed {
		return browsertargets.Target{}, browsertargets.ErrOffline
	}
	if target.claimed && target.lease != token {
		return browsertargets.Target{}, browsertargets.ErrClaimed
	}
	if !target.claimed {
		target.claimed = true
		target.lease = uuid.NewString()
	}
	return browsertargets.Target{ID: id, LeaseID: target.lease, Availability: "ready"}, nil
}

func (f *fakeManagedTargets) UpdateViewport(_ context.Context, _ string, _ uuid.UUID, _ string, size browsertargets.ViewportSize) (browsertargets.ViewportSize, error) {
	return size, nil
}

func (f *fakeManagedTargets) Release(_ context.Context, _ string, id uuid.UUID, token string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	target := f.targets[id]
	if target == nil || target.removed || !target.claimed || target.lease != token {
		return browsertargets.ErrLease
	}
	target.claimed = false
	target.lease = ""
	target.released = true
	return nil
}

func (f *fakeManagedTargets) Remove(_ context.Context, _ string, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	target := f.targets[id]
	if target == nil || target.removed {
		return browsertargets.ErrNotFound
	}
	if target.claimed {
		return browsertargets.ErrClaimed
	}
	target.removed = true
	return nil
}

func (f *fakeManagedTargets) Navigate(context.Context, string, uuid.UUID, string, string) (string, error) {
	return "", nil
}

func (f *fakeManagedTargets) Input(context.Context, string, uuid.UUID, string, browsertargets.InputEvent) (*driver.ForwardInputResponse, error) {
	return &driver.ForwardInputResponse{}, nil
}

func (f *fakeManagedTargets) Frame(context.Context, string, uuid.UUID) (*driver.GetFrameResponse, error) {
	return &driver.GetFrameResponse{}, nil
}

func TestManagedBrowserFactoryOpensParallelTargetsAndRetiresOnClose(t *testing.T) {
	ctx := context.Background()
	targets := newFakeManagedTargets()
	factory := &ManagedBrowserFactory{Targets: targets}

	const workers = 4
	sessions := make([]ScriptedSession, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			sessions[index], errs[index] = factory.Open(ctx, "owner")
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		require.NoError(t, errs[i])
	}
	ids := map[uuid.UUID]bool{}
	for _, session := range sessions {
		managed := session.(*managedBrowserSession)
		require.False(t, ids[managed.id], "every worker must own a distinct target")
		ids[managed.id] = true
	}
	require.Len(t, ids, workers)
	for _, session := range sessions {
		require.NoError(t, session.Close(ctx))
	}
	targets.mu.Lock()
	defer targets.mu.Unlock()
	for id := range ids {
		require.True(t, targets.targets[id].removed)
		require.True(t, targets.targets[id].released)
	}
}

func TestManagedBrowserFactoryRetiresTargetWhenClaimFails(t *testing.T) {
	targets := newFakeManagedTargets()
	// Claim every created target unconditionally to trigger the failure path.
	factory := &ManagedBrowserFactory{Targets: &failingClaimTargets{fakeManagedTargets: targets}}
	_, err := factory.Open(context.Background(), "owner")
	require.ErrorIs(t, err, browsertargets.ErrOffline)
	targets.mu.Lock()
	defer targets.mu.Unlock()
	require.Len(t, targets.targets, 1)
	for _, target := range targets.targets {
		require.True(t, target.removed)
	}
}

type failingClaimTargets struct{ *fakeManagedTargets }

func (f *failingClaimTargets) Claim(context.Context, string, uuid.UUID, string) (browsertargets.Target, error) {
	return browsertargets.Target{}, browsertargets.ErrOffline
}
