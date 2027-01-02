package androidadb

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidinput"
)

type closingWriter struct{ closed chan struct{} }

func (w closingWriter) Write(p []byte) (int, error) { return len(p), nil }
func (w closingWriter) Close() error                { close(w.closed); return nil }

func TestWorkspaceInputWireDrainsBeforeReleasingFence(t *testing.T) {
	stdinClosed := make(chan struct{})
	done := make(chan struct{})
	canceled := make(chan struct{})
	wire := &workspaceInputWire{stdin: closingWriter{stdinClosed}, stdout: io.NopCloser(strings.NewReader("")), done: done, cancel: func() { close(canceled) }}
	returned := make(chan struct{})
	go func() { _ = wire.Close(); close(returned) }()
	<-stdinClosed
	select {
	case <-returned:
		t.Fatal("close returned before helper exited")
	default:
	}
	close(done)
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("close did not drain")
	}
	select {
	case <-canceled:
	default:
		t.Fatal("process context not released")
	}
}

type fakeWorkspaceBridge struct {
	mu       sync.Mutex
	calls    int
	closed   int
	err      error
	closedCh chan struct{}
}

type cancelWorkspaceBridge struct {
	started chan struct{}
	closed  chan struct{}
}

func (f *cancelWorkspaceBridge) Execute(ctx context.Context, _ androidinput.Command) error {
	close(f.started)
	<-ctx.Done()
	return androidinput.ErrUncertainDelivery
}
func (f *cancelWorkspaceBridge) Close() error { close(f.closed); return nil }

func (f *fakeWorkspaceBridge) Execute(_ context.Context, _ androidinput.Command) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.err
}
func (f *fakeWorkspaceBridge) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	if f.closed == 1 && f.closedCh != nil {
		close(f.closedCh)
	}
	return nil
}

func fixtureWorkspaceBridge() (*Adapter, *fakeWorkspaceBridge) {
	a := newAdapter(commandRunner{}, "serial")
	f := &fakeWorkspaceBridge{closedCh: make(chan struct{})}
	a.workspaceInput.bridge, a.workspaceInput.selector = f, "serial"
	return a, f
}

func closeFixtureWorkspaceBridge(a *Adapter) {
	state := a.workspaceInput
	<-state.gate
	if state.idle != nil {
		state.idle.Stop()
	}
	if state.bridge != nil {
		_ = state.bridge.Close()
		state.bridge = nil
	}
	state.gate <- struct{}{}
}

func TestWorkspaceInputFenceSerializesAndHonorsCancellation(t *testing.T) {
	a, bridge := fixtureWorkspaceBridge()
	defer closeFixtureWorkspaceBridge(a)
	ctx, cancel := context.WithCancel(context.Background())
	send, release, err := a.AcquireWorkspaceInput(ctx)
	if err != nil || send == nil {
		t.Fatalf("acquire: %v", err)
	}
	waitCtx, stop := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer stop()
	if _, _, err := a.ForDevice("serial").(*Adapter).AcquireWorkspaceInput(waitCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second acquire: %v", err)
	}
	cancel()
	if err := send(androidinput.Command{Kind: "key", Key: "KEYCODE_SPACE"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled input: %v", err)
	}
	release()
	bridge.mu.Lock()
	calls := bridge.calls
	bridge.mu.Unlock()
	if calls != 0 {
		t.Fatalf("sent %d canceled inputs", calls)
	}
}

func TestWorkspaceInputUncertainDeliveryClosesWithoutRetry(t *testing.T) {
	a, bridge := fixtureWorkspaceBridge()
	bridge.err = androidinput.ErrUncertainDelivery
	send, release, err := a.AcquireWorkspaceInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := send(androidinput.Command{Kind: "key", Key: "KEYCODE_SPACE"}); !errors.Is(err, androidinput.ErrUncertainDelivery) {
		t.Fatalf("got %v", err)
	}
	if err := send(androidinput.Command{Kind: "key", Key: "KEYCODE_SPACE"}); err == nil {
		t.Fatal("same fence sent a second input")
	}
	release()
	bridge.mu.Lock()
	calls, closes := bridge.calls, bridge.closed
	bridge.mu.Unlock()
	if calls != 1 || closes != 1 {
		t.Fatalf("calls=%d closes=%d", calls, closes)
	}
	if a.workspaceInput.bridge != nil {
		t.Fatal("broken bridge retained")
	}
}

func TestWorkspaceInputCancellationClosesInFlightBridge(t *testing.T) {
	a := newAdapter(commandRunner{}, "serial")
	bridge := &cancelWorkspaceBridge{started: make(chan struct{}), closed: make(chan struct{})}
	a.workspaceInput.bridge, a.workspaceInput.selector = bridge, "serial"
	ctx, cancel := context.WithCancel(context.Background())
	send, release, err := a.AcquireWorkspaceInput(ctx)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- send(androidinput.Command{Kind: "key", Key: "KEYCODE_SPACE"}) }()
	<-bridge.started
	cancel()
	if err := <-result; !errors.Is(err, androidinput.ErrUncertainDelivery) {
		t.Fatalf("got %v", err)
	}
	select {
	case <-bridge.closed:
	case <-time.After(time.Second):
		t.Fatal("bridge not closed")
	}
	release()
}

func TestWorkspaceInputIdleClosesBridge(t *testing.T) {
	a, bridge := fixtureWorkspaceBridge()
	_, release, err := a.AcquireWorkspaceInput(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
	state := a.workspaceInput
	<-state.gate
	state.idle.Reset(10 * time.Millisecond)
	state.gate <- struct{}{}
	select {
	case <-bridge.closedCh:
	case <-time.After(time.Second):
		t.Fatal("idle bridge not closed")
	}
	closeFixtureWorkspaceBridge(a)
}

func TestWorkspaceInputWithoutStreamingRunnerUsesOrdinaryRoute(t *testing.T) {
	a := NewWithRunner(&scriptedRunner{}, "serial")
	send, release, err := a.AcquireWorkspaceInput(context.Background())
	if err != nil || send != nil || release == nil {
		t.Fatalf("fallback: send=%v err=%v", send != nil, err)
	}
	release()
}
