package activityedge

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

// ledgerHeartbeat is the renewal cadence of tests that run the edge's liveness
// loop against a real ledger: every renewal is bounded by it, and a database
// call takes longer than the millisecond a fake could answer in.
const ledgerHeartbeat = 100 * time.Millisecond

// edgeLedger is a real ledger that holds the admitted claim of one resource,
// and notes what the edge did to it. Reads and writes still land on the real
// ledger, so what a test asserts is what the ledger now says.
type edgeLedger struct {
	companion.Ledger
	host  *companiontest.Host
	claim string

	mu         sync.Mutex
	states     []string
	calls      []string
	heartbeats chan struct{}
}

// newEdgeLedger admits one 1 GiB claim for resource on an otherwise empty host.
func newEdgeLedger(t *testing.T, resource string) *edgeLedger {
	t.Helper()
	host := companiontest.NewHost(t)
	claim := host.Seed(companiontest.VRAM(resource, "resource", 0, companiontest.GiB(1), companiontest.GiB(1)))
	return &edgeLedger{Ledger: host.Ledger, host: host, claim: claim.ClaimID, heartbeats: make(chan struct{}, 64)}
}

func (l *edgeLedger) note(call string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)
}

func (l *edgeLedger) Activity(ctx context.Context, id string, generation int64, state string) (companion.LedgerClaim, error) {
	l.mu.Lock()
	l.states = append(l.states, state)
	l.calls = append(l.calls, "activity:"+state)
	l.mu.Unlock()
	return l.Ledger.Activity(ctx, id, generation, state)
}

func (l *edgeLedger) Heartbeat(ctx context.Context, id string, generation int64) (companion.LedgerClaim, error) {
	l.note("heartbeat:" + id)
	select {
	case l.heartbeats <- struct{}{}:
	default:
	}
	return l.Ledger.Heartbeat(ctx, id, generation)
}

func (l *edgeLedger) Release(ctx context.Context, id string) (companion.LedgerClaim, error) {
	l.note("release:" + id)
	return l.Ledger.Release(ctx, id)
}

func (l *edgeLedger) Claim(ctx context.Context, req companion.ClaimRequest) (companion.LedgerClaim, error) {
	l.note("claim:" + req.Owner)
	return l.Ledger.Claim(ctx, req)
}

func (l *edgeLedger) activityStates() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.states...)
}

func (l *edgeLedger) recorded() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.calls...)
}

// waitRenewal blocks until the edge has renewed the claim, or the test fails.
func (l *edgeLedger) waitRenewal(t *testing.T, what string) {
	t.Helper()
	select {
	case <-l.heartbeats:
	case <-time.After(time.Second):
		t.Fatal(what)
	}
}

// Keep route and wake wiring intact. No test request may start a host service
// or report activity to the host ledger. Callers supply the effects they expect.
func fixtureHandlers(t *testing.T, resource string) *Handlers {
	t.Helper()
	h, err := ForResource(resource)
	if err != nil {
		t.Fatal(err)
	}
	h.Ledger = nil
	h.Exec = func(_ context.Context, name string, args ...string) ([]byte, error) {
		err := fmt.Errorf("unexpected lifecycle command %s %v", name, args)
		t.Error(err)
		return nil, err
	}
	return h
}
