package activityedge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/packages/capacity/companion"
)

// ResidentRetryAfter is the delay advertised by the edge on temporary
// admission, drain and connection failures.
const ResidentRetryAfter = 2 * time.Second

var residentRetryHeader = strconv.Itoa(int(ResidentRetryAfter / time.Second))

// ResidentAdmissionEnv selects controller enrollment. Without it a private
// resource CLI can use its own supervised placement resolver.
const ResidentAdmissionEnv = "VROOLI_ACTIVITY_EDGE_RESIDENT"

func (h *Handlers) configureResidentAdmission(upstream, control string) error {
	resource := h.resource()
	private := RequiresResidentAdmission(resource) && strings.HasPrefix(upstream, "unix://")
	resolve := h.ResolveResident
	if controller := h.env(ResidentAdmissionEnv, ""); controller != "" {
		if controller != resource || !private || strings.TrimSpace(control) == "" {
			return fmt.Errorf("managed %s requires a matching private resident edge and placement control socket", controller)
		}
		resolve = nil // Never fall back to owner enrollment on a controller-managed edge.
	} else if resolve == nil || !private {
		return nil
	}
	ledger, ok := h.Ledger.(residentLedger)
	if !ok {
		return fmt.Errorf("managed %s requires a capacity ledger with resident admission", resource)
	}
	h.resident = &residentGate{resource: resource, ledger: ledger, resolve: resolve}
	return nil
}

// RequiresResidentAdmission identifies the private managed workers whose
// single GPU budget can be reduced to measured residency between requests.
// Other owners (e.g. Ollama) have their own per-model admission protocol.
func RequiresResidentAdmission(resource string) bool {
	switch resource {
	case "whisper", "kokoro", "reranker", "speaker-verification":
		return true
	default:
		return false
	}
}

type residentLedger interface {
	companion.Ledger
	SetResidentDemand(context.Context, string, bool) (capacity.ResidentDemandResult, error)
}

// ResidentPlacement identifies a supervised worker and its private bridge.
// CPU is true only for a verified CPU invocation. A missing claim alone can
// never prove CPU placement.
type ResidentPlacement struct {
	Resource string                 `json:"resource"`
	Edge     cliutil.ProcessBinding `json:"edge"`
	Owner    cliutil.ProcessBinding `json:"owner"`
	Bridge   cliutil.ProcessBinding `json:"bridge"`
	CPU      bool                   `json:"cpu"`
}

type residentPlacementKey struct{}

// ResidentStatus describes the current request boundary. Active includes
// the debounce after the last request. Placement is absent if its process
// generation or private socket no longer matches.
type ResidentStatus struct {
	Resource    string             `json:"resource"`
	Mode        string             `json:"mode"`
	Verified    bool               `json:"verified"`
	Placement   *ResidentPlacement `json:"placement,omitempty"`
	Inflight    int                `json:"inflight"`
	Active      bool               `json:"active"`
	PendingIdle bool               `json:"pending_idle"`
}

var errResidentUnavailable = errors.New("managed worker placement is unavailable")

func residentRequestError(resource string, err error) string {
	var refused *capacity.NoReclaimRefusal
	if errors.As(err, &refused) {
		return "GPU capacity is busy for " + resource + ". Retry shortly."
	}
	return "Could not verify worker capacity for " + resource + ". Check vrooli resource status " + resource + "."
}

// openBridge checks both ends of the connection. Verification probes close
// it without sending data. Work uses a separate checked connection after
// admission, so a replaced socket cannot inherit the previous grant.
func (g *residentGate) openBridge(ctx context.Context, p ResidentPlacement) (net.Conn, error) {
	if p.Edge.PID != os.Getpid() || p.Resource != g.resource || (p.Resource == "reranker" && p.CPU) {
		return nil, errResidentUnavailable
	}
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", g.socket)
	if err != nil {
		return nil, fmt.Errorf("%w: private bridge: %w", errResidentUnavailable, err)
	}
	if err := authorizeUnixPeer(conn, p.Bridge.PID, p.Bridge.UID); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("%w: %w", errResidentUnavailable, err)
	}
	for _, expected := range []cliutil.ProcessBinding{p.Edge, p.Owner, p.Bridge} {
		actual, err := cliutil.ObserveProcessBinding(expected.PID)
		if err != nil || actual != expected {
			_ = conn.Close()
			return nil, errResidentUnavailable
		}
	}
	return conn, nil
}

func (g *residentGate) verify(ctx context.Context, p ResidentPlacement) error {
	conn, err := g.openBridge(ctx, p)
	if err != nil {
		return err
	}
	_ = conn.Close()
	return nil
}

// ControlSocketResidentStatus observes the named edge generation without
// resolving a new placement, waking a worker or updating the ledger.
func ControlSocketResidentStatus(ctx context.Context, path string, peer cliutil.ProcessBinding) (ResidentStatus, error) {
	var status ResidentStatus
	_, err := controlSocket(ctx, path, http.MethodGet, "resident", nil, &status, &peer)
	return status, err
}

// ControlSocketReconcileResident asks the verified owner edge to enroll its
// healthy worker and retry idle sizing. The caller cannot supply a placement.
func ControlSocketReconcileResident(ctx context.Context, path string, peer cliutil.ProcessBinding) error {
	return postControlSocket(ctx, path, "reconcile", nil, nil, &peer)
}

func (h *Handlers) residentStatus(w http.ResponseWriter, r *http.Request) {
	g := h.resident
	g.mu.Lock()
	status := ResidentStatus{Resource: g.resource, Mode: "controller", PendingIdle: g.pendingIdle}
	if g.resolve != nil {
		status.Mode = "owner"
	}
	p := g.placement
	if g.verify(r.Context(), p) == nil {
		status.Verified, status.Placement = true, &p
	}
	h.tracker.mu.Lock()
	status.Inflight, status.Active = h.tracker.inflight, h.tracker.active
	h.tracker.mu.Unlock()
	g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}

// ControlSocketBindResident enrolls this exact process generation. A retained
// older edge without admission support must be replaced by a managed restart.
func ControlSocketBindResident(ctx context.Context, path string, placement ResidentPlacement) error {
	data, err := json.Marshal(placement)
	if err != nil {
		return err
	}
	return postControlSocket(ctx, path, "resident", data, nil, &placement.Edge)
}

func (h *Handlers) bindResident(w http.ResponseWriter, r *http.Request) {
	var p ResidentPlacement
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&p) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		http.Error(w, "a live matching resident placement is required", http.StatusBadRequest)
		return
	}
	g := h.resident
	g.mu.Lock()
	err := g.enrollLocked(r.Context(), p)
	g.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	// A wake can be in progress for an already tracked request. It owns the
	// next transition. Waiting for the request here would deadlock the wake.
	if err := g.idle(r.Context(), h.tracker); err != nil {
		// A failed reduction keeps the startup reservation. The request path
		// still must confirm the grant before issuing any GPU work.
		h.errorf("activity-edge startup reservation (%s): %v\n", h.resource(), err)
	}
	w.WriteHeader(http.StatusNoContent)
}

type residentGate struct {
	resource string
	socket   string
	ledger   residentLedger
	resolve  func(context.Context) (ResidentPlacement, error)

	// The lifecycle command can reenter bindResident. Never hold mu across
	// wake, and never block an in-flight wake on a drained request's wake.
	requestMu   sync.Mutex
	mu          sync.Mutex
	placement   ResidentPlacement
	pendingIdle bool
}

func (g *residentGate) enrollLocked(ctx context.Context, p ResidentPlacement) error {
	if err := g.verify(ctx, p); err != nil {
		return err
	}
	g.pendingIdle = !p.CPU || (g.placement == p && g.pendingIdle)
	g.placement = p
	return nil
}

// A stable edge may outlive its worker. Only the resource owner can supply
// fresh proof on demand. Controller mode always waits for an explicit bind.
func (g *residentGate) ensureLocked(ctx context.Context, refresh bool) error {
	if g.resolve == nil {
		return g.verify(ctx, g.placement)
	}
	if !refresh && g.verify(ctx, g.placement) == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := g.resolve(ctx)
	if err != nil {
		g.placement = ResidentPlacement{}
		return fmt.Errorf("%w: %w", errResidentUnavailable, err)
	}
	if err := g.enrollLocked(ctx, p); err != nil {
		g.placement = ResidentPlacement{}
		return err
	}
	return nil
}

func (g *residentGate) reconcile(ctx context.Context, tr *tracker) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.ensureLocked(ctx, true); err != nil {
		return err
	}
	return g.idleLocked(ctx, tr)
}

// admitResidentRequest runs before reading or forwarding a request body. It
// repairs an absent worker/claim once, only via strict lifecycle admission.
// A capacity refusal or unreadable ledger never triggers a restart or replay.
func (h *Handlers) admitResidentRequest(ctx context.Context, tr *tracker, allowWake bool) (ResidentPlacement, error) {
	g := h.resident
	g.requestMu.Lock()
	defer g.requestMu.Unlock()
	if err := ctx.Err(); err != nil {
		return ResidentPlacement{}, err
	}
	p, err := g.activate(ctx)
	if err == nil || !allowWake || h.Wake == nil || !(errors.Is(err, errResidentUnavailable) ||
		errors.Is(err, capacity.ErrNotFound) || errors.Is(err, capacity.ErrInvalidClaim)) {
		return p, err
	}
	parent, release, ok := tr.beginWake(ctx)
	if !ok {
		return ResidentPlacement{}, errEdgeDrained
	}
	defer release()
	wakeCtx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	if wakeErr := h.Wake(wakeCtx); wakeErr != nil {
		return ResidentPlacement{}, fmt.Errorf("repair %s admission after %v: %w", g.resource, err, wakeErr)
	}
	return g.activate(wakeCtx)
}

func (g *residentGate) activate(ctx context.Context) (ResidentPlacement, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.ensureLocked(ctx, false); err != nil {
		return ResidentPlacement{}, err
	}
	if g.placement.CPU {
		// CPU work does not require GPU admission. Keep an existing CPU
		// rung busy so the broker cannot plan an upshift mid-request.
		_ = g.reportCPU(ctx, capacity.ActivityActive)
		g.pendingIdle = true
		return g.placement, nil
	}
	_, err := g.ledger.SetResidentDemand(ctx, g.resource, true)
	if errors.Is(err, capacity.ErrStaleGeneration) && ctx.Err() == nil {
		// A sweep changed the reservation during sensing. Re-evaluate the
		// entire admission once, never just repeat the stale write.
		if err := g.verify(ctx, g.placement); err != nil {
			return ResidentPlacement{}, err
		}
		_, err = g.ledger.SetResidentDemand(ctx, g.resource, true)
	}
	if err == nil {
		g.pendingIdle = true
	}
	return g.placement, err
}

// idle and activate share a lock. An old debounce callback either finishes
// before admission or sees the newer active request and leaves it intact.
func (g *residentGate) idle(ctx context.Context, tr *tracker) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.idleLocked(ctx, tr)
}

func (g *residentGate) idleLocked(ctx context.Context, tr *tracker) error {
	if _, active := tr.snapshot(); active || !g.pendingIdle {
		return nil
	}
	// A renewal may have waited on the ledger. Recheck this same worker
	// before reducing its grant. Only enrollment can replace the binding.
	if err := g.verify(ctx, g.placement); err != nil {
		return err
	}
	if g.placement.CPU {
		if err := g.reportCPU(ctx, capacity.ActivityIdle); err != nil {
			return err
		}
		g.pendingIdle = false
		return nil
	}
	result, err := g.ledger.SetResidentDemand(ctx, g.resource, false)
	if err == nil {
		g.pendingIdle = result.PendingIdle
	}
	return err
}

func (g *residentGate) cpuClaim(ctx context.Context) (companion.LedgerClaim, bool) {
	c, ok := (companion.Reporter{Resource: g.resource, Ledger: g.ledger}).ActiveClaim(ctx)
	return c, ok && c.Status == capacity.StatusDegraded && c.AmountBytes == 0
}

func (g *residentGate) reportCPU(ctx context.Context, state string) error {
	if claim, ok := g.cpuClaim(ctx); ok && claim.ActivityState != state {
		// Never touch the generation awaiting the actuator's GPU-to-CPU commit.
		_, err := g.ledger.Activity(ctx, claim.ClaimID, claim.Generation, state)
		return err
	}
	return nil
}

func (g *residentGate) renew(ctx context.Context, tr *tracker) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	// A stable edge outlives an unloaded worker. It must never renew a
	// reservation solely because the proxy itself is still alive.
	if err := g.ensureLocked(ctx, false); err != nil {
		if g.resolve == nil {
			return nil
		}
		return err
	}
	if g.placement.CPU {
		// A degraded record keeps the broker's upshift path available. A
		// direct CPU launch needs no GPU claim and creates none.
		claim, ok := g.cpuClaim(ctx)
		if !ok {
			return nil
		}
		if _, err := g.ledger.Heartbeat(ctx, claim.ClaimID, claim.Generation); err != nil {
			return err
		}
		if claim.ActivityState != capacity.ActivityIdle {
			g.pendingIdle = true
		}
	} else {
		reporter := companion.Reporter{Resource: g.resource, Ledger: g.ledger}
		if err := reporter.Heartbeat(ctx); err != nil {
			return err
		}
	}
	return g.idleLocked(ctx, tr)
}
