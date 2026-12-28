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
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
	"github.com/vrooli/vrooli/packages/capacity/kernel"
)

type residentAttribution string

func (a residentAttribution) Attribute(_ context.Context, pid int) capacity.Attribution {
	return capacity.Attribution{PID: pid, OwnerID: string(a)}
}

type residentSource struct{ inventory hostinventory.Snapshot }

func (s residentSource) Snapshot(ctx context.Context) (hostinventory.Snapshot, error) {
	fresh := s.inventory
	fresh.FieldProvenance = map[string]hostinventory.Provenance{"gpu_processes": {ObservedAt: time.Now().UTC()}}
	return fresh, ctx.Err()
}

func residentTestPlacement(t *testing.T, resource string, cpu bool) ResidentPlacement {
	t.Helper()
	binding, err := cliutil.ObserveProcessBinding(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	return ResidentPlacement{Resource: resource, Edge: binding, Owner: binding, Bridge: binding, CPU: cpu}
}

// Use a private Unix backend, a second private lifecycle socket and a real
// capacity ledger. The test binary owns both listeners, so its bindings can
// be checked without launching a resource or reaching a host service.
func testResidentEdge(t *testing.T, resource string, ledger residentLedger, upstream http.Handler) (*Handlers, http.Handler, string) {
	t.Helper()
	return testResidentEdgeWithResolver(t, resource, ledger, upstream, nil)
}

func testResidentEdgeWithResolver(t *testing.T, resource string, ledger residentLedger, upstream http.Handler, resolve func(context.Context) (ResidentPlacement, error)) (*Handlers, http.Handler, string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "resident-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	backendPath := filepath.Join(dir, "backend.sock")
	backend := &http.Server{Handler: upstream}
	ln, err := net.Listen("unix", backendPath)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = backend.Serve(ln) }()
	t.Cleanup(func() { _ = backend.Close() })
	h := fixtureHandlers(t, resource)
	h.Ledger, h.Stderr = ledger, io.Discard
	h.ResolveResident = resolve
	h.GetEnv = func(key string) string {
		if key == ResidentAdmissionEnv && resolve == nil {
			return resource
		}
		return ""
	}
	controlPath := filepath.Join(dir, "control.sock")
	if err := h.configureResidentAdmission("unix://"+backendPath, controlPath); err != nil {
		t.Fatal(err)
	}
	h.Wake = func(context.Context) error {
		t.Error("unexpected lifecycle wake")
		return errors.New("unexpected wake")
	}
	srv, _, err := h.serverWithTracker("127.0.0.1:0", "unix://"+backendPath, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	control, listener, err := serveControlSocket(controlPath, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = control.Serve(listener) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = h.Drain(ctx)
		_ = control.Close()
	})
	return h, srv.Handler, controlPath
}

func TestResidentEdgeReacquiresBurstBeforeForwardingAndReturnsItOnDrain(t *testing.T) {
	t.Run("controller", func(t *testing.T) { testResidentBurst(t, false) })
	t.Run("owner", func(t *testing.T) { testResidentBurst(t, true) })
}

func testResidentBurst(t *testing.T, ownerResolves bool) {
	const gib = int64(1 << 30)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "ledger.db")
	store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	owner := "kokoro"
	worker, err := store.CreateClaim(ctx, capacity.CapacityClaim{
		OwnerKind: capacity.OwnerKindResource, OwnerID: owner, ResourceKind: capacity.ResourceKindVRAM,
		Priority: capacity.PriorityService, AmountBytes: 4 * gib, PreferredBytes: 4 * gib, YieldWhenIdle: true,
		DegradeProfile: &capacity.DegradeProfile{Steps: []capacity.DegradeStep{{Label: "gpu", AmountBytes: 4 * gib}, {Label: "cpu"}}},
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	source := residentSource{hostinventory.Snapshot{
		GPUs:          []hostinventory.GPU{{Index: 0, Name: "Fixture", Source: "nvidia-smi", VRAMBytes: uint64(12 * gib), VRAMUsedBytes: uint64(4 * gib), VRAMTotalStatus: "measured", VRAMUsedStatus: "measured"}},
		GPUProcesses:  []hostinventory.GPUProcess{{PID: 12345, GPUIndex: 0, ProcessName: "kokoro", UsedBytes: uint64(gib)}},
		ProbeStatuses: map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"},
	}}
	// An incomplete startup sample must retain the working grant and keep
	// trying on the regular renewal clock, even if no more requests arrive.
	initial := source
	if ownerResolves {
		initial.inventory.ProbeStatuses = map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "unknown"}
	}
	ledger := &companion.HostLedger{DBPath: path, Source: initial, Attributor: residentAttribution(owner)}
	t.Cleanup(func() { _ = ledger.Close() })
	var calls atomic.Int32
	p := residentTestPlacement(t, owner, false)
	var resolve func(context.Context) (ResidentPlacement, error)
	if ownerResolves {
		resolve = func(context.Context) (ResidentPlacement, error) { return p, nil }
	}
	h, edge, socket := testResidentEdgeWithResolver(t, owner, ledger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := store.GetClaim(ctx, worker.ClaimID)
		if err != nil || got.AmountBytes != worker.PreferredBytes || got.ActivityState != capacity.ActivityActive {
			t.Errorf("forwarded before full admission: %+v err=%v", got, err)
		}
		calls.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}), resolve)
	if ownerResolves {
		if err := h.resident.renew(ctx, h.tracker); err != nil {
			t.Fatal(err)
		}
		status, err := ControlSocketResidentStatus(ctx, socket, p.Edge)
		if err != nil || !status.PendingIdle || !status.Verified {
			t.Fatalf("no heartbeat retry after an inconclusive sample: %+v, %v", status, err)
		}
		if got, err := store.GetClaim(ctx, worker.ClaimID); err != nil || got.AmountBytes != worker.PreferredBytes || got.ActivityState != capacity.ActivityIdle {
			t.Fatalf("incomplete reading changed the reservation: %+v, %v", got, err)
		}
		ledger.Source = source
		err = h.resident.renew(ctx, h.tracker)
	} else {
		err = ControlSocketBindResident(ctx, socket, p)
	}
	if err != nil {
		t.Fatal(err)
	}
	checkRetained := func() {
		t.Helper()
		got, err := store.GetClaim(ctx, worker.ClaimID)
		if err != nil || got.AmountBytes != kernel.WithHeadroom(capacity.DefaultSizingHeadroomPct, gib) ||
			got.PreferredBytes != worker.PreferredBytes || got.ActivityState != capacity.ActivityIdle {
			t.Fatalf("retained reservation %+v err=%v", got, err)
		}
	}
	checkRetained()
	if status, err := ControlSocketResidentStatus(ctx, socket, p.Edge); err != nil || status.PendingIdle {
		t.Fatalf("settled edge still retrying: %+v, %v", status, err)
	}
	job, err := store.CreateClaim(ctx, capacity.CapacityClaim{OwnerID: "image", OwnerKind: capacity.OwnerKindOp, ResourceKind: capacity.ResourceKindVRAM, AmountBytes: 6 * gib, PreferredBytes: 6 * gib}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	request := func(path string) int {
		rec := httptest.NewRecorder()
		edge.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader("test")))
		return rec.Code
	}
	for _, route := range []string{"/v1/audio/speech", "/alternate-model-endpoint"} {
		if code := request(route); code != http.StatusServiceUnavailable || calls.Load() != 0 {
			t.Fatalf("busy host forwarded %s: status=%d calls=%d", route, code, calls.Load())
		}
	}
	checkRetained()
	if _, err := store.ReleaseClaim(ctx, job.ClaimID); err != nil {
		t.Fatal(err)
	}
	if code := request("/v1/audio/speech"); code != http.StatusAccepted || calls.Load() != 1 {
		t.Fatalf("freed host did not admit work: status=%d calls=%d", code, calls.Load())
	}
	// Simulate an old idle callback arriving in the new activity window.
	if err := h.resident.idle(ctx, h.tracker); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetClaim(ctx, worker.ClaimID); err != nil || got.AmountBytes != worker.PreferredBytes {
		t.Fatalf("old idle callback reduced active reservation: %+v, %v", got, err)
	}
	if err := h.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	checkRetained()
}

type demandFixture struct {
	companion.Ledger
	demand func(bool) error
}

func (f demandFixture) SetResidentDemand(_ context.Context, _ string, active bool) (capacity.ResidentDemandResult, error) {
	return capacity.ResidentDemandResult{}, f.demand(active)
}

func TestResidentAdmissionRepairsOnlyMissingPlacementThenRechecks(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		failure               error
		repairs               bool
		wantWakes, wantStatus int
	}{
		{"missing", capacity.ErrNotFound, true, 1, 200},
		{"degraded", capacity.ErrInvalidClaim, true, 1, 200},
		{"missing even after wake", capacity.ErrNotFound, false, 1, 503},
		{"unreadable", errors.New("ledger unavailable"), false, 0, 503},
		{"insufficient", &capacity.NoReclaimRefusal{}, false, 0, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wakes, admissions, calls atomic.Int32
			ledger := demandFixture{demand: func(active bool) error {
				if !active {
					return nil
				}
				admissions.Add(1)
				if tc.repairs && wakes.Load() > 0 {
					return nil
				}
				return tc.failure
			}}
			h, edge, socket := testResidentEdge(t, "reranker", ledger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			placement := residentTestPlacement(t, "reranker", false)
			h.Wake = func(ctx context.Context) error {
				wakes.Add(1)
				return ControlSocketBindResident(ctx, socket, placement)
			}
			if err := ControlSocketBindResident(t.Context(), socket, placement); err != nil {
				t.Fatal(err)
			}
			rec := httptest.NewRecorder()
			edge.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rerank", nil))
			if rec.Code != tc.wantStatus || int(wakes.Load()) != tc.wantWakes ||
				int(admissions.Load()) != tc.wantWakes+1 || (calls.Load() == 1) != (rec.Code == http.StatusOK) {
				t.Fatalf("status=%d wakes=%d admissions=%d forwarded=%d", rec.Code, wakes.Load(), admissions.Load(), calls.Load())
			}
		})
	}
}

func TestResidentCPURequiresCurrentOwnerAndNoGPUAdmission(t *testing.T) {
	host := companiontest.NewHost(t)
	ledger := demandFixture{Ledger: host.Ledger, demand: func(bool) error {
		t.Error("CPU request attempted GPU admission")
		return errors.New("unexpected")
	}}
	h, edge, socket := testResidentEdge(t, "speaker-verification", ledger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	}))
	h.Wake = nil
	request := func() int {
		w := httptest.NewRecorder()
		edge.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/verify", nil))
		return w.Code
	}
	p := residentTestPlacement(t, "speaker-verification", true)
	invalid := p
	invalid.Owner.Start = "unrelated"
	if err := ControlSocketBindResident(t.Context(), socket, invalid); err == nil || request() != http.StatusServiceUnavailable {
		t.Fatal("unverified placement bypassed admission")
	}
	if err := ControlSocketBindResident(t.Context(), socket, p); err != nil {
		t.Fatal(err)
	}
	if code := request(); code != http.StatusAccepted {
		t.Fatalf("CPU request status=%d", code)
	}
	if rows := host.Live(p.Resource); len(rows) != 0 {
		t.Fatalf("CPU work created GPU claims: %+v", rows)
	}
	budget := companiontest.VRAM(p.Resource, "resource", 0, 1<<30, 0)
	budget.ProfileJSON = `{"steps":[{"label":"gpu","amount_bytes":1073741824},{"label":"cpu","amount_bytes":0}]}`
	before := host.Seed(budget)
	if code := request(); code != http.StatusAccepted || host.Stored(before.ClaimID).Generation != before.Generation {
		t.Fatalf("CPU work mutated a pending GPU callback, status=%d", code)
	}
	if _, err := host.Writer().Degrade(t.Context(), capacityapp.Ref{ClaimID: before.ClaimID, ToStep: "cpu"}); err != nil {
		t.Fatal(err)
	}
	if code := request(); code != http.StatusAccepted || host.Stored(before.ClaimID).ActivityState != capacity.ActivityActive {
		t.Fatalf("CPU work did not guard against upshift, status=%d", code)
	}
	if err := h.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.Resume()
	if idle := host.Stored(before.ClaimID); idle.AmountBytes != 0 || idle.ActivityState != capacity.ActivityIdle {
		t.Fatalf("drained CPU changed the budget or remained active: %+v", idle)
	}
	h.resident.mu.Lock()
	h.resident.placement.Bridge.Start = "replaced"
	h.resident.mu.Unlock()
	if code := request(); code != http.StatusServiceUnavailable {
		t.Fatalf("replaced bridge accepted: %d", code)
	}
}

func TestResidentDrainedRequestNeverWakesTwice(t *testing.T) {
	ledger := demandFixture{demand: func(bool) error { return capacity.ErrNotFound }}
	h, edge, _ := testResidentEdge(t, "reranker", ledger, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("unverified request reached the backend")
	}))
	if err := h.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	var wakes int
	h.Wake = func(context.Context) error {
		wakes++
		h.Resume()
		return nil // lifecycle succeeded but no verified worker was published
	}
	rec := httptest.NewRecorder()
	edge.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rerank", nil))
	if wakes != 1 || rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("wakes=%d status=%d header=%v", wakes, rec.Code, rec.Header())
	}
}

func TestResidentAdmissionRequiresAPrivateOwnerOrExplicitController(t *testing.T) {
	const socket = "/tmp/control.sock"
	const private = "unix:///tmp/worker.sock?host=localhost"
	host := companiontest.NewHost(t)
	for _, tc := range []struct {
		mode, upstream, control     string
		resolver, guarded, rejected bool
	}{
		{"", private, socket, false, false, false},
		{"", private, "", false, false, false},
		{"", "localhost:8888", socket, true, false, false},
		{"", private, socket, true, true, false},
		{"", private, "", true, true, false},
		{"reranker", private, socket, false, true, false},
		{"reranker", private, socket, true, true, false},
		{"reranker", "localhost:8888", socket, true, false, true},
		{"reranker", private, "", true, false, true},
		{"kokoro", private, socket, true, false, true},
	} {
		h := fixtureHandlers(t, "reranker")
		h.Ledger = host.Ledger
		if tc.resolver {
			h.ResolveResident = func(context.Context) (ResidentPlacement, error) {
				if tc.mode != "" {
					t.Error("controller enrollment fell back to the owner")
				}
				return ResidentPlacement{}, errors.New("not ready")
			}
		}
		h.GetEnv = func(key string) string {
			if key == ResidentAdmissionEnv {
				return tc.mode
			}
			return ""
		}
		err := h.configureResidentAdmission(tc.upstream, tc.control)
		if (err != nil) != tc.rejected || (h.resident != nil) != tc.guarded {
			t.Fatalf("mode=%q upstream=%s control=%q guard=%v err=%v", tc.mode, tc.upstream, tc.control, h.resident, err)
		}
		if tc.guarded {
			if _, err := h.resident.activate(t.Context()); !errors.Is(err, errResidentUnavailable) {
				t.Fatalf("guarded worker accepted work without binding: %v", err)
			}
		}
	}
}

func TestResidentRerankerBoundsClientWorkBeforeNativeQueue(t *testing.T) {
	for _, managed := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "managed"}[managed], func(t *testing.T) {
			entered := make(chan struct{}, 3)
			done := make(chan struct{})
			upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					w.WriteHeader(200)
					return
				}
				entered <- struct{}{}
				select {
				case <-done:
				case <-r.Context().Done():
				}
				w.WriteHeader(200)
			})
			var edge http.Handler
			if managed {
				ledger := demandFixture{demand: func(bool) error { return nil }}
				_, handler, socket := testResidentEdge(t, "reranker", ledger, upstream)
				if err := ControlSocketBindResident(t.Context(), socket, residentTestPlacement(t, "reranker", false)); err != nil {
					t.Fatal(err)
				}
				edge = handler
			} else {
				backend := httptest.NewServer(upstream)
				t.Cleanup(backend.Close)
				h := fixtureHandlers(t, "reranker")
				h.Ledger = nil
				srv, err := h.server("127.0.0.1:0", backend.URL, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = h.Drain(t.Context()) })
				edge = srv.Handler
			}
			var released atomic.Bool
			defer func() {
				if !released.Load() {
					close(done)
				}
			}()
			codes := make(chan int, 2)
			call := func(method, path string) *httptest.ResponseRecorder {
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				defer cancel()
				rec := httptest.NewRecorder()
				edge.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, nil))
				return rec
			}
			for range 2 {
				go func() { codes <- call(http.MethodPost, "/rerank").Code }()
				select {
				case <-entered:
				case <-time.After(2 * time.Second):
					t.Fatal("work refused below the budget")
				}
			}
			if rec := call(http.MethodPost, "/v1/rerank"); rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
				t.Fatalf("unbounded queue admission: %d", rec.Code)
			}
			if rec := call(http.MethodGet, "/health"); rec.Code != 200 {
				t.Fatalf("work blocked health: %d", rec.Code)
			}
			close(done)
			released.Store(true)
			for range 2 {
				if code := <-codes; code != 200 {
					t.Fatalf("admitted status %d", code)
				}
			}
			if rec := call(http.MethodPost, "/rerank"); rec.Code != 200 {
				t.Fatalf("slot not released: %d", rec.Code)
			}
		})
	}
}

func TestResidentEnrollmentAndRenewalFollowTheWorkerGeneration(t *testing.T) {
	ctx := t.Context()
	host := companiontest.NewHost(t)
	before := host.Seed(companiontest.VRAM("reranker", "resource", 0, 1<<30, 0))
	var samples, starts, forwards atomic.Int32
	ledger := demandFixture{Ledger: host.Ledger, demand: func(active bool) error {
		if !active {
			samples.Add(1)
		}
		return nil
	}}
	h, edge, path := testResidentEdge(t, "reranker", ledger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			forwards.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	p := residentTestPlacement(t, "reranker", false)
	if supported, err := ControlSocketSupportsResidentAdmission(ctx, path, p.Resource, p.Edge); err != nil || !supported {
		t.Fatalf("opted-in peer missing: %t %v", supported, err)
	}
	if supported, err := ControlSocketSupportsResidentAdmission(ctx, path, "kokoro", p.Edge); err != nil || supported {
		t.Fatalf("wrong resource accepted: %t %v", supported, err)
	}
	stale := p
	stale.Edge.Start = "previous-process"
	if err := ControlSocketBindResident(ctx, path, stale); err == nil {
		t.Fatal("stale control socket binding accepted")
	}
	if err := ControlSocketBindResident(ctx, path, p); err != nil {
		t.Fatal(err)
	}
	if s, err := ControlSocketResidentStatus(ctx, path, p.Edge); err != nil || s.Mode != "controller" || !s.Verified || s.Placement == nil || *s.Placement != p {
		t.Fatalf("controller status %+v, err=%v", s, err)
	}
	for range 2 {
		host.Advance(time.Second)
		if err := h.resident.renew(ctx, h.tracker); err != nil {
			t.Fatal(err)
		}
	}
	current := host.Stored(before.ClaimID)
	if !current.LastHeartbeatAt.Equal(host.Now()) || samples.Load() != 1 {
		t.Fatalf("idle renewal remeasured or missed heartbeat: heartbeat=%v samples=%d", current.LastHeartbeatAt, samples.Load())
	}
	h.resident.mu.Lock()
	h.resident.placement.Owner.Start = "dead-worker"
	h.resident.mu.Unlock()
	host.Advance(time.Second)
	if err := h.resident.renew(ctx, h.tracker); err != nil {
		t.Fatal(err)
	}
	if got := host.Stored(before.ClaimID); !got.LastHeartbeatAt.Equal(*current.LastHeartbeatAt) {
		t.Fatal("a surviving edge renewed a dead worker")
	}
	h.Wake = func(ctx context.Context) error {
		starts.Add(1)
		return ControlSocketBindResident(ctx, path, p)
	}
	edge.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))
	if starts.Load() != 0 {
		t.Fatal("health request woke a missing worker")
	}
	rec := httptest.NewRecorder()
	edge.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/rerank", strings.NewReader("query")))
	if rec.Code != http.StatusOK || starts.Load() != 1 || forwards.Load() != 1 {
		t.Fatalf("recovery status=%d starts=%d forwards=%d", rec.Code, starts.Load(), forwards.Load())
	}
}

func TestSpeakerVerificationWakeRoutes(t *testing.T) {
	for _, path := range []string{"/v1/verify", "/v1/verify-batch", "/v1/extract", "/v1/extract-batch", "/v1/verify-other"} {
		t.Run(path, func(t *testing.T) {
			var wakes, calls atomic.Int32
			h, edge, socket := testResidentEdge(t, "speaker-verification", companiontest.NewHost(t).Ledger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusAccepted)
			}))
			placement := residentTestPlacement(t, "speaker-verification", true)
			h.Wake = func(ctx context.Context) error {
				wakes.Add(1)
				return ControlSocketBindResident(ctx, socket, placement)
			}
			rec := httptest.NewRecorder()
			edge.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
			want, status := int32(1), http.StatusAccepted
			if path == "/v1/verify-other" {
				want, status = 0, http.StatusServiceUnavailable
			}
			if rec.Code != status || wakes.Load() != want || calls.Load() != want {
				t.Fatalf("status=%d wakes=%d forwarded=%d", rec.Code, wakes.Load(), calls.Load())
			}
		})
	}
}
