//go:build linux

package activityedge

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

func TestResidentOwnerEnrollsOnHeartbeatAndRetriesPendingIdle(t *testing.T) {
	ctx := t.Context()
	p := residentTestPlacement(t, "kokoro", false)
	ledger := newEdgeLedger(t, p.Resource)
	var proofs, samples atomic.Int32
	demand := demandFixture{Ledger: ledger, demand: func(active bool) error {
		if active {
			t.Error("maintenance activated a GPU reservation")
		}
		if samples.Add(1) == 1 {
			return errors.New("governor unavailable")
		}
		return nil
	}}
	h, _, path := testResidentEdgeWithResolver(t, p.Resource, demand, http.NotFoundHandler(), func(context.Context) (ResidentPlacement, error) {
		if proofs.Add(1) == 1 {
			return ResidentPlacement{}, errors.New("bridge pending")
		}
		return p, nil
	})
	status := func() ResidentStatus {
		t.Helper()
		s, err := ControlSocketResidentStatus(ctx, path, p.Edge)
		if err != nil || s.Mode != "owner" || s.Resource != p.Resource {
			t.Fatalf("owner status %+v, %v", s, err)
		}
		return s
	}
	if s := status(); s.Verified || s.Placement != nil || s.Active || s.PendingIdle {
		t.Fatalf("premature enrollment %+v", s)
	}
	if enabled, err := ControlSocketSupportsResidentAdmission(ctx, path, p.Resource, p.Edge); err != nil || enabled {
		t.Fatalf("owner edge advertised the controller handshake: %t, %v", enabled, err)
	}
	if err := ControlSocketBindResident(ctx, path, p); err == nil {
		t.Fatal("owner accepted externally supplied placement")
	}
	stale := p.Edge
	stale.Start = "previous"
	if _, err := ControlSocketResidentStatus(ctx, path, stale); err == nil {
		t.Fatal("status accepted a reused edge PID")
	}
	if err := ControlSocketReconcileResident(ctx, path, stale); err == nil {
		t.Fatal("reconcile accepted a reused edge PID")
	}
	if proofs.Load() != 0 || len(ledger.recorded()) != 0 || samples.Load() != 0 {
		t.Fatal("status, negotiation or a rejected request enrolled the worker")
	}
	if err := h.resident.renew(ctx, h.tracker); err == nil || status().Verified || len(ledger.recorded()) != 0 || samples.Load() != 0 {
		t.Fatal("renewed a worker before its bridge was ready")
	}
	if err := h.resident.renew(ctx, h.tracker); err == nil {
		t.Fatal("first idle error was lost")
	}
	if s := status(); !s.Verified || s.Placement == nil || *s.Placement != p || !s.PendingIdle {
		t.Fatalf("lost idle retry or verified placement %+v", s)
	}
	for range 3 {
		if err := h.resident.renew(ctx, h.tracker); err != nil {
			t.Fatal(err)
		}
	}
	if status().PendingIdle || samples.Load() != 2 || proofs.Load() != 2 || len(ledger.recorded()) != 4 {
		t.Fatalf("heartbeat sampling=%d proofs=%d calls=%v", samples.Load(), proofs.Load(), ledger.recorded())
	}
	if err := ControlSocketReconcileResident(ctx, path, p.Edge); err != nil {
		t.Fatal(err)
	}
	if samples.Load() != 3 || proofs.Load() != 3 || h.tracker.isDraining() {
		t.Fatal("explicit reconciliation did not retry a settled idle sample with fresh proof")
	}
}

func TestResidentOwnerRejectsUnverifiedPlacementWithoutMutatingOrForwarding(t *testing.T) {
	p := residentTestPlacement(t, "reranker", false)
	for name, change := range map[string]func(*ResidentPlacement){
		"wrong resource":  func(p *ResidentPlacement) { p.Resource = "kokoro" },
		"unsupported CPU": func(p *ResidentPlacement) { p.CPU = true },
		"stale edge":      func(p *ResidentPlacement) { p.Edge.Start = "prior" },
		"stale owner":     func(p *ResidentPlacement) { p.Owner.Start = "prior" },
		"stale bridge":    func(p *ResidentPlacement) { p.Bridge.Start = "prior" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := p
			change(&bad)
			ledger := newEdgeLedger(t, p.Resource)
			demand := demandFixture{Ledger: ledger, demand: func(bool) error {
				t.Error("unverified worker touched reservation")
				return nil
			}}
			h, edge, path := testResidentEdgeWithResolver(t, p.Resource, demand, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("unverified worker received work")
			}), func(context.Context) (ResidentPlacement, error) { return bad, nil })
			ctx := t.Context()
			if err := ControlSocketReconcileResident(ctx, path, p.Edge); err == nil {
				t.Fatal("invalid proof accepted on reconcile")
			}
			if err := h.resident.renew(ctx, h.tracker); err == nil {
				t.Fatal("invalid proof accepted on renewal")
			}
			for _, method := range []string{http.MethodPost, http.MethodPut} {
				rec := httptest.NewRecorder()
				edge.ServeHTTP(rec, httptest.NewRequest(method, "/alternate-work", nil))
				if rec.Code != http.StatusServiceUnavailable {
					t.Errorf("work returned %d", rec.Code)
				}
			}
			if s, err := ControlSocketResidentStatus(ctx, path, p.Edge); err != nil || s.Verified || s.Placement != nil || len(ledger.recorded()) != 0 {
				t.Fatalf("unverified placement %+v, err=%v calls=%v", s, err, ledger.recorded())
			}
		})
	}
}

func TestResidentOwnerParentPIDOnlyRunsInitialIdle(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "resident-parent-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	bridge := filepath.Join(dir, "bridge.sock")
	ln, err := net.Listen("unix", bridge)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	p := residentTestPlacement(t, "speaker-verification", false)
	signals := make(chan os.Signal, 1)
	idle := make(chan bool, 1)
	h := fixtureHandlers(t, p.Resource)
	h.GetEnv, h.Stdout, h.Stderr, h.SignalCh = nil, io.Discard, io.Discard, signals
	h.ResolveResident = func(context.Context) (ResidentPlacement, error) { return p, nil }
	h.Ledger = demandFixture{Ledger: newEdgeLedger(t, p.Resource), demand: func(active bool) error {
		idle <- active
		return nil
	}}
	done := make(chan error, 1)
	go func() {
		done <- h.Run([]string{"--listen", "127.0.0.1:0", "--upstream", "unix://" + bridge, "--parent-pid", strconv.Itoa(os.Getpid())})
	}()
	defer func() {
		signals <- os.Interrupt
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	select {
	case active := <-idle:
		if active {
			t.Error("startup reported work")
		}
	case <-time.After(3 * time.Second):
		t.Error("parent-owned edge missed initial idle enrollment")
	}
}

// The child is a second real Unix peer. Its 202 response distinguishes it
// from the previous process even when the path and owner UID stay the same.
func TestResidentOwnerBridgeReplacement(t *testing.T) {
	const childEnv = "TEST_ACTIVITY_EDGE_RESIDENT_BRIDGE"
	if path := os.Getenv(childEnv); path != "" {
		ln, err := net.Listen("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		_, _ = os.Stdout.Write([]byte{1})
		t.Fatal(http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
		})))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p := residentTestPlacement(t, "reranker", false)
	var current atomic.Pointer[ResidentPlacement]
	current.Store(&p)
	var bridge string
	var active, idle, wakes atomic.Int32
	ledger := newEdgeLedger(t, p.Resource)
	demand := demandFixture{Ledger: ledger, demand: func(busy bool) error {
		if !busy {
			idle.Add(1)
		} else if active.Add(1) == 2 {
			// Change the socket after process verification but before sending
			// any bytes on this request.
			return os.Rename(bridge+".next", bridge)
		}
		return nil
	}}
	h, edge, path := testResidentEdgeWithResolver(t, p.Resource, demand, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), func(context.Context) (ResidentPlacement, error) { return *current.Load(), nil })
	bridge = h.resident.socket
	request := func(want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		edge.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodPost, "/rerank", nil))
		if rec.Code != want {
			t.Fatalf("request status %d, want %d", rec.Code, want)
		}
	}
	request(http.StatusOK)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestResidentOwnerBridgeReplacement$")
	cmd.Env = append(os.Environ(), childEnv+"="+bridge+".next")
	ready, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	var b [1]byte
	if _, err := io.ReadFull(ready, b[:]); err != nil || b[0] != 1 {
		t.Fatalf("test bridge failed to start: %v", err)
	}
	replacement := p
	replacement.Bridge, err = cliutil.ObserveProcessBinding(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	replacement.Owner = replacement.Bridge
	request(http.StatusServiceUnavailable)
	if err := h.resident.renew(ctx, h.tracker); err == nil || len(ledger.recorded()) != 0 {
		t.Fatalf("old peer retained the grant: %v %v", err, ledger.recorded())
	}
	if s, err := ControlSocketResidentStatus(ctx, path, p.Edge); err != nil || s.Verified || s.Placement != nil {
		t.Fatalf("status trusted old socket %+v, err=%v", s, err)
	}
	h.Wake = func(ctx context.Context) error {
		wakes.Add(1)
		current.Store(&replacement)
		if err := ControlSocketReconcileResident(ctx, path, p.Edge); err != nil {
			return err
		}
		if s, err := ControlSocketResidentStatus(ctx, path, p.Edge); err != nil || !s.Verified || s.Placement == nil || *s.Placement != replacement ||
			!s.Active || s.Inflight != 1 || !s.PendingIdle || idle.Load() != 0 {
			t.Errorf("reentrant wake status %+v, err=%v", s, err)
		}
		return nil
	}
	request(http.StatusAccepted)
	if err := h.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if active.Load() != 3 || idle.Load() != 1 || wakes.Load() != 1 {
		t.Fatalf("admissions=%d idle=%d wakes=%d", active.Load(), idle.Load(), wakes.Load())
	}
}
