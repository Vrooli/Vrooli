package activityedge

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestControlSocketDrainsAndResumesLiveTracker(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ae-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "edge.sock")
	h := &Handlers{}
	srv, listener, err := serveControlSocket(path, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = srv.Close()
		_ = listener.Close()
		_ = os.Remove(path)
	}()
	tr := &tracker{drained: make(chan struct{})}
	close(tr.drained)
	h.tracker = tr
	go func() { _ = srv.Serve(listener) }()
	if err := ControlSocketReady(context.Background(), path); err != nil {
		t.Fatalf("control socket readiness: %v", err)
	}

	if err := ControlSocketRequest(context.Background(), path, "drain"); err != nil {
		t.Fatalf("drain through lifecycle socket: %v", err)
	}
	if tr.begin() {
		t.Fatal("request entered after lifecycle drain")
	}
	reconciled := make(chan struct{}, 1)
	h.startupUpstream = Upstream{BaseURL: "http://upstream", Client: http.DefaultClient}
	h.StartupReconcile = func(_ context.Context, upstream Upstream) error {
		reconciled <- struct{}{}
		if !tr.isDraining() {
			t.Error("reconciliation ran while public requests were admitted")
		}
		if upstream.Client == nil {
			t.Error("reconciliation did not receive the private upstream client")
		}
		return nil
	}
	if err := ControlSocketRequest(context.Background(), path, "reconcile"); err != nil {
		t.Fatalf("reconcile through lifecycle socket: %v", err)
	}
	select {
	case <-reconciled:
	default:
		t.Fatal("lifecycle reconciliation callback did not run")
	}
	if err := ControlSocketRequest(context.Background(), path, "resume"); err != nil {
		t.Fatalf("resume through lifecycle socket: %v", err)
	}
	if !tr.begin() {
		t.Fatal("request remained blocked after lifecycle resume")
	}
	tr.end()
}

func TestControlReconcileSkipsBusyEdgeWithoutDeadlockingWake(t *testing.T) {
	// A unix socket path is limited to about 100 bytes, which a per-test
	// TempDir under a deep TMPDIR exceeds.
	dir, err := os.MkdirTemp("/tmp", "ae-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "edge.sock")
	h := &Handlers{}
	srv, listener, err := serveControlSocket(path, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = srv.Close()
		_ = listener.Close()
	}()
	tr := &tracker{drained: make(chan struct{})}
	close(tr.drained)
	h.tracker = tr
	called := make(chan struct{}, 1)
	h.StartupReconcile = func(context.Context, Upstream) error {
		called <- struct{}{}
		return nil
	}
	go func() { _ = srv.Serve(listener) }()
	if !tr.begin() {
		t.Fatal("could not enter request before wake lifecycle")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := ControlSocketRequest(ctx, path, "reconcile"); err != nil {
		t.Fatalf("busy-edge reconcile should skip without waiting: %v", err)
	}
	select {
	case <-called:
		t.Fatal("reconciliation ran while a request was in flight")
	default:
	}
	if tr.isDraining() {
		t.Fatal("busy-edge reconcile left the request boundary drained")
	}
	tr.end()
}

func TestDrainWaitsForSequencedIdleReport(t *testing.T) {
	reported := make(chan string, 2)
	tr := &tracker{drained: make(chan struct{}), markActive: func() { reported <- activityActive }, markIdle: func() { reported <- activityIdle }}
	close(tr.drained)
	if !tr.begin() {
		t.Fatal("initial request was rejected")
	}
	tr.end()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := tr.drain(ctx); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if first, second := <-reported, <-reported; first != activityActive || second != activityIdle {
		t.Fatalf("reports = %q then %q, want active then idle", first, second)
	}
	_, active := tr.snapshot()
	if active {
		t.Fatal("tracker remained active after drain")
	}
}

func TestDrainWaitsForIdleReportAlreadyQueuedByDebounce(t *testing.T) {
	idleStarted := make(chan struct{})
	releaseIdle := make(chan struct{})
	drainDone := make(chan error, 1)
	tr := &tracker{
		debounce:   time.Millisecond,
		markActive: func() {},
		markIdle: func() {
			close(idleStarted)
			<-releaseIdle
		},
	}
	if !tr.begin() {
		t.Fatal("initial work was rejected")
	}
	tr.end()
	select {
	case <-idleStarted:
	case <-time.After(time.Second):
		t.Fatal("debounce did not start the idle report")
	}

	go func() { drainDone <- tr.drain(context.Background()) }()
	select {
	case err := <-drainDone:
		t.Fatalf("drain returned before the queued idle report completed: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	if tr.gateState() != gateDraining {
		t.Error("wake gate opened before the pending idle report completed")
	}
	close(releaseIdle)
	select {
	case err := <-drainDone:
		if err != nil {
			t.Fatalf("drain after idle report completion: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("drain did not finish after idle report completion")
	}
	if tr.gateState() != gateDrained {
		t.Error("settled worker unavailable for governed wake")
	}
}

func TestControlSocketRefusesRegularFile(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ae-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "edge.sock")
	if err := os.WriteFile(path, []byte("operator file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := serveControlSocket(path, &Handlers{}, nil); err == nil {
		t.Fatal("regular file at control path was accepted")
	}
}

func TestControlSocketRequestHonorsCancellationWhileReadingResponse(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ae-cancel-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "edge.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan struct{})
	release := make(chan struct{})
	serverDone := make(chan struct{})
	defer close(release)
	go func() {
		defer close(serverDone)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = http.ReadRequest(bufio.NewReader(conn))
		close(accepted)
		// Simulate a stalled owner response; the client context must still bound it.
		<-release
	}()
	ctx, cancel := context.WithCancel(context.Background())
	requestDone := make(chan error, 1)
	go func() { requestDone <- ControlSocketRequest(ctx, path, "drain") }()
	select {
	case <-accepted:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("control request was not accepted")
	}
	started := time.Now()
	cancel()
	select {
	case err := <-requestDone:
		if err == nil {
			t.Fatal("canceled control request succeeded")
		}
		if time.Since(started) > 500*time.Millisecond {
			t.Fatalf("canceled control request took too long: %s", time.Since(started))
		}
	case <-time.After(time.Second):
		t.Fatal("control request ignored context cancellation")
	}
}

func TestControlSocketUnloadUsesPrivateUpstream(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ae-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "edge.sock")
	h := &Handlers{
		startupUpstream: Upstream{BaseURL: "http://only-private", Client: http.DefaultClient},
		UnloadIdleModel: func(_ context.Context, upstream Upstream, name string) (ModelUnloadResult, error) {
			if upstream.BaseURL != "http://only-private" || name != "nomic-embed-text:latest" {
				t.Errorf("unexpected upstream or model: %v %s", upstream, name)
			}
			return ModelUnloadResult{Model: name, Unloaded: true}, nil
		},
	}
	srv, listener, err := serveControlSocket(path, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	go func() { _ = srv.Serve(listener) }()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	result, err := ControlSocketUnloadIdle(ctx, path, "nomic-embed-text:latest")
	if err != nil || !result.Unloaded || result.Resident {
		t.Fatalf("private idle unload = %+v, %v", result, err)
	}
	if err := ControlSocketRequest(ctx, path, "unload-idle"); err == nil {
		t.Fatal("unload accepted without an explicit model")
	}
}
