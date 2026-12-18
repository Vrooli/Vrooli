package browsertargets

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
)

func fixtureJPEG(t *testing.T) []byte {
	t.Helper()
	var frame bytes.Buffer
	require.NoError(t, jpeg.Encode(&frame, image.NewGray(image.Rect(0, 0, 32, 32)), nil))
	return frame.Bytes()
}

func TestManagedHistoryRetainsBoundedProtectedFramesOffline(t *testing.T) {
	root := t.TempDir()
	svc, _ := newTestService(t, root)
	target, err := svc.OpenDefault(t.Context(), ownerA)
	require.NoError(t, err)
	frame := fixtureJPEG(t)
	entries := make([]HistoryCheckpoint, checkpointCountLimit+3)
	for i := range entries {
		entries[i] = HistoryCheckpoint{
			ID: uuid.New(), AgentRunID: uuid.New(), ControlID: uuid.NewString(),
			CapturedAt: time.Unix(int64(i), 0).UTC(), Width: 32, Height: 32,
			Action: "click", Availability: checkpointAvailable,
		}
		require.NoError(t, svc.history.save(t.Context(), ownerA, target.ID, entries[i], frame))
	}
	last := entries[len(entries)-1]
	directory := svc.history.directory(ownerA, target.ID)
	lastPath := historyImagePath(directory, last.ID)
	sealed, err := os.ReadFile(lastPath)
	require.NoError(t, err)
	require.False(t, bytes.Contains(sealed, frame))
	require.NotContains(t, string(sealed), base64.StdEncoding.EncodeToString(frame))
	meta, err := os.Stat(lastPath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), meta.Mode().Perm())
	_, err = os.Stat(historyImagePath(directory, entries[2].ID))
	require.ErrorIs(t, err, os.ErrNotExist)

	restarted, _ := newTestService(t, root)
	require.Nil(t, restarted.lookup(ownerA, target.ID))
	history, err := restarted.History(ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, entries[3:], history)
	raw, err := restarted.HistoryImage(ownerA, target.ID, last.ID)
	require.NoError(t, err)
	require.Equal(t, frame, raw)
	_, err = restarted.HistoryImage(ownerA, target.ID, entries[2].ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = restarted.HistoryImage(ownerB, target.ID, last.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = restarted.History(ownerB, target.ID)
	require.ErrorIs(t, err, ErrNotFound)
	other, err := svc.Create(t.Context(), ownerA, "second", "")
	require.NoError(t, err)
	_, err = restarted.HistoryImage(ownerA, other.ID, last.ID)
	require.ErrorIs(t, err, ErrNotFound)

	// Swapping two encrypted frames must not substitute pixels at a different
	// address despite an identical owner and underlying encryption key.
	previous := entries[len(entries)-2]
	require.NoError(t, os.WriteFile(historyImagePath(directory, previous.ID), sealed, 0o600))
	_, err = restarted.HistoryImage(ownerA, target.ID, previous.ID)
	require.Error(t, err)
}

func TestManagedHistoryRetentionCountsEncryptedBytes(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	target, err := svc.OpenDefault(t.Context(), ownerA)
	require.NoError(t, err)
	frame := bytes.Repeat([]byte{1}, checkpointFrameLimit)
	for i := 0; i < checkpointCountLimit; i++ {
		entry := HistoryCheckpoint{ID: uuid.New(), CapturedAt: time.Unix(int64(i), 0).UTC(), Availability: checkpointAvailable}
		require.NoError(t, svc.history.save(t.Context(), ownerA, target.ID, entry, frame))
	}
	directory := svc.history.directory(ownerA, target.ID)
	entries, err := svc.history.readIndex(directory)
	require.NoError(t, err)
	require.Less(t, len(entries), checkpointCountLimit)
	children, err := os.ReadDir(directory)
	require.NoError(t, err)
	var total int64
	for _, child := range children {
		if filepath.Ext(child.Name()) == ".protected" {
			info, err := child.Info()
			require.NoError(t, err)
			total += info.Size()
		}
	}
	require.LessOrEqual(t, total, int64(checkpointBytesLimit))
	require.Equal(t, time.Unix(checkpointCountLimit-1, 0).UTC(), entries[len(entries)-1].CapturedAt)
}

type delayedScreenshotBrowser struct {
	*simulatedBrowser
	started  chan struct{}
	provider chan *driver.CaptureScreenshotResponse
}

func (b *delayedScreenshotBrowser) SetWorkspaceScope(context.Context, uint64, *driver.WorkspaceScope) error {
	return nil
}

func (b *delayedScreenshotBrowser) CaptureObservation(context.Context, string) (*driver.NavigationStateResponse, *driver.CaptureScreenshotResponse, error) {
	return nil, nil, errors.New("scripted test only captures history")
}

func (b *delayedScreenshotBrowser) ObserveAccessibilityTree(context.Context, string) (*driver.AccessibilityTreeResponse, error) {
	return nil, errors.New("scripted test only captures history")
}

func (b *delayedScreenshotBrowser) Run(context.Context, contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	return contracts.StepOutcome{Success: true}, nil
}

func (b *delayedScreenshotBrowser) CaptureScreenshotWithOptions(ctx context.Context, req *driver.CaptureScreenshotRequest) (*driver.CaptureScreenshotResponse, error) {
	if !req.HistoryRedaction || req.Format != "jpeg" {
		return nil, errors.New("history must request redacted JPEG")
	}
	b.started <- struct{}{}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-b.provider:
		return result, nil
	}
}

func TestAgentHistoryDoesNotDelayInputAndRejectsLateFrames(t *testing.T) {
	root := t.TempDir()
	svc, _ := newTestService(t, root)
	svc.agentBudgetPath = filepath.Join(root, "agent-grants.json")
	start := svc.start
	sim := &delayedScreenshotBrowser{
		started: make(chan struct{}, 4), provider: make(chan *driver.CaptureScreenshotResponse, 4),
	}
	svc.start = func(ctx context.Context, spec session.Spec) (browser, error) {
		b, err := start(ctx, spec)
		if err != nil {
			return nil, err
		}
		sim.simulatedBrowser = b.(*simulatedBrowser)
		return sim, nil
	}
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	policy := AgentPolicy{
		RunBinding: testRunBinding(target.ID, time.Now().Add(time.Minute)),
		View:       true, AllowedOrigins: []string{"https://example.test"},
		MaxActions: 10, MaxBytes: 10 << 10,
	}
	turn, err := svc.Share(ctx, policy.RunBinding, "", target.ControlID)
	require.NoError(t, err)
	active := func(context.Context) (bool, error) { return false, nil }
	first, err := svc.AttachAgent(ctx, policy, active)
	require.NoError(t, err)
	require.Equal(t, turn.ControlID, first)
	select {
	case <-sim.started:
	case <-time.After(time.Second):
		t.Fatal("checkpoint capture did not start")
	}

	instruction := contracts.CompiledInstruction{
		Action: &actions.ActionDefinition{
			Type:   actions.ActionType_ACTION_TYPE_SCROLL,
			Params: &actions.ActionDefinition_Scroll{Scroll: &actions.ScrollParams{}},
		},
	}
	actionDone := make(chan error, 1)
	go func() {
		_, err := svc.RunAgent(ctx, policy, first, instruction)
		actionDone <- err
	}()
	select {
	case err := <-actionDone:
		require.NoError(t, err)
	case <-time.After(500 * time.Millisecond):
		t.Fatal("agent action waited for a blocked screenshot")
	}

	human, err := svc.TakeControl(ctx, ownerA, target.ID, first)
	require.NoError(t, err)
	stale := &driver.CaptureScreenshotResponse{Data: base64.StdEncoding.EncodeToString(fixtureJPEG(t)), MediaType: "image/jpeg", HistoryRedacted: true}
	sim.provider <- stale
	_, err = svc.RunAgent(ctx, policy, first, instruction)
	require.ErrorIs(t, err, ErrLease)
	state := svc.lookup(ownerA, target.ID)
	require.Eventually(t, func() bool {
		state.mu.Lock()
		defer state.mu.Unlock()
		return !state.historyCapture.running
	}, 2*time.Second, 20*time.Millisecond)
	history, err := svc.History(ownerA, target.ID)
	require.NoError(t, err)
	require.Empty(t, history)

	turn, err = svc.ReturnToAgent(ctx, policy.RunBinding, human.LeaseID, human.ControlID)
	require.NoError(t, err)
	second, err := svc.AttachAgent(ctx, policy, active)
	require.NoError(t, err)
	require.Equal(t, turn.ControlID, second)
	sim.provider <- &driver.CaptureScreenshotResponse{Data: stale.Data, MediaType: stale.MediaType}
	require.Eventually(t, func() bool {
		history, err = svc.History(ownerA, target.ID)
		return err == nil && len(history) == 1
	}, 2*time.Second, 30*time.Millisecond)
	require.Equal(t, checkpointWithheld, history[0].Availability)
	require.Equal(t, second, history[0].ControlID)
	_, err = svc.HistoryImage(ownerA, target.ID, history[0].ID)
	require.ErrorIs(t, err, ErrNotFound)

	_, err = svc.RunAgent(ctx, policy, second, instruction)
	require.NoError(t, err)
	sim.provider <- &driver.CaptureScreenshotResponse{Data: "invalid JPEG", MediaType: "image/jpeg", HistoryRedacted: true}
	require.Eventually(t, func() bool {
		history, err = svc.History(ownerA, target.ID)
		return err == nil && len(history) == 2
	}, 2*time.Second, 30*time.Millisecond)
	require.Equal(t, checkpointUnavailable, history[1].Availability)

	revoked := make(chan struct{}, 1)
	_, err = svc.AttachAgent(ctx, policy, func(context.Context) (bool, error) {
		revoked <- struct{}{}
		return true, nil
	})
	require.NoError(t, err)
	_, err = svc.RunAgent(ctx, policy, second, instruction)
	require.NoError(t, err)
	sim.provider <- stale
	select {
	case <-revoked:
	case <-time.After(2 * time.Second):
		t.Fatal("capture did not revalidate Agent Manager authority")
	}
	require.Eventually(t, func() bool {
		state.mu.Lock()
		defer state.mu.Unlock()
		return !state.historyCapture.running
	}, 2*time.Second, 20*time.Millisecond)
	history, err = svc.History(ownerA, target.ID)
	require.NoError(t, err)
	require.Len(t, history, 2)
}

func TestOwnerShutdownJoinsBlockedHistoryWithoutClosingRetainedPage(t *testing.T) {
	root := t.TempDir()
	svc, _ := newTestService(t, root)
	svc.agentBudgetPath = filepath.Join(root, "grants.json")
	start := svc.start
	blocked := &delayedScreenshotBrowser{started: make(chan struct{}, 1), provider: make(chan *driver.CaptureScreenshotResponse)}
	svc.start = func(ctx context.Context, spec session.Spec) (browser, error) {
		b, err := start(ctx, spec)
		if err != nil {
			return nil, err
		}
		blocked.simulatedBrowser = b.(*simulatedBrowser)
		return blocked, nil
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); svc.Run(ctx) }()
	defer stop()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	policy := AgentPolicy{
		RunBinding: testRunBinding(target.ID, time.Now().Add(time.Minute)),
		View:       true, AllowedOrigins: []string{"https://example.test"}, MaxActions: 3, MaxBytes: 1024,
	}
	_, err = svc.Share(ctx, policy.RunBinding, "", target.ControlID)
	require.NoError(t, err)
	_, err = svc.AttachAgent(ctx, policy, func(context.Context) (bool, error) { return false, nil })
	require.NoError(t, err)
	select {
	case <-blocked.started:
	case <-time.After(time.Second):
		t.Fatal("missing capture")
	}
	stop()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("owner did not cancel history promptly")
	}
	state := svc.lookup(ownerA, target.ID)
	state.mu.Lock()
	defer state.mu.Unlock()
	require.False(t, state.historyCapture.running)
	require.Nil(t, state.historyCapture.pending)
	require.NotNil(t, state.browser)
	history, err := svc.History(ownerA, target.ID)
	require.NoError(t, err)
	require.Empty(t, history)
}
