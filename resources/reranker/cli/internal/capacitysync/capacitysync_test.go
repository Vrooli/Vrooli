package capacitysync

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

// Feature: the reranker reports what it holds, and nothing else
//
//	As the reranker CLI
//	I want to implement only the observation
//	So that the claim, resize, release and heartbeat logic is the same code
//	every other accelerated resource runs.

// resourceStarts records the control-plane calls the observer makes.
type resourceStarts struct{ calls []string }

func (r *resourceStarts) exec(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return []byte(`{}`), nil
}

func handlersOn(h *companiontest.Host) (*Handlers, *resourceStarts) {
	starts := &resourceStarts{}
	return &Handlers{Ledger: h.Ledger, Exec: starts.exec}, starts
}

// Scenario: the observed figure wins over the claimed one.
func TestObserveReportsTheObservedFootprint(t *testing.T) {
	// Given a claim the host has measured
	host := companiontest.NewHost(t)
	claim := host.Seed(companiontest.VRAM("reranker", "resource", 0, 1447034880, 1447034880))
	host.Measure(claim.ClaimID, 1380000000)
	h, _ := handlersOn(host)

	// When the observer looks
	footprint, err := h.Observe(context.Background())
	// Then it reports what the host measured, not what was reserved: a
	// reservation is a request, a measurement is a fact
	if err != nil {
		t.Fatalf("Observe() = %v, want nil", err)
	}
	if footprint.Bytes != 1380000000 {
		t.Fatalf("Bytes = %d, want the observed 1380000000", footprint.Bytes)
	}
}

// Scenario: with no measurement yet, the claim keeps its own size.
func TestObserveFallsBackToTheClaimedAmount(t *testing.T) {
	// Given a claim the host has not measured yet
	host := companiontest.NewHost(t)
	host.Seed(companiontest.VRAM("reranker", "resource", 0, 1447034880, 1447034880))
	h, starts := handlersOn(host)

	// When the observer looks
	footprint, err := h.Observe(context.Background())

	// Then the reservation is carried through unchanged rather than a
	// measurement being invented, and nothing is re-admitted
	if err != nil || footprint.Bytes != 1447034880 {
		t.Fatalf("Observe() = %+v, %v; want the claimed amount", footprint, err)
	}
	if len(starts.calls) != 0 {
		t.Fatalf("calls = %v, a held claim needs no re-admission", starts.calls)
	}
}

// Scenario: a missing claim re-admits through the control plane.
//
// The lifecycle admission path owns the manifest-derived reservation ladder.
// Reconstructing it here would make the companion a second source of policy.
func TestObserveReadmitsAMissingClaimThroughTheControlPlane(t *testing.T) {
	// Given no active claim
	host := companiontest.NewHost(t)
	h, starts := handlersOn(host)

	// When the observer looks
	footprint, err := h.Observe(context.Background())

	// Then it reports nothing held and asks the control plane to re-admit
	if err != nil || footprint.Bytes != 0 {
		t.Fatalf("Observe() = %+v, %v; want an empty footprint", footprint, err)
	}
	if joined := strings.Join(starts.calls, " | "); !strings.Contains(joined, "resource start reranker --json") {
		t.Fatalf("calls = %v, want control-plane re-admission", starts.calls)
	}
	if live := host.Live("reranker"); len(live) != 0 {
		t.Fatalf("observation created claims itself: %+v", live)
	}
}

// Scenario: an unreadable ledger is an error, never an empty footprint.
func TestObserveSurfacesALedgerError(t *testing.T) {
	// Given a ledger that cannot be opened
	h, starts := handlersOn(companiontest.NewHost(t))
	h.Ledger = companiontest.UnreadableLedger(t)

	// When the observer looks
	_, err := h.Observe(context.Background())

	// Then the error surfaces, so the shared loop leaves the ledger alone
	// rather than releasing a live reservation, and no start is attempted
	if err == nil {
		t.Fatal("Observe() = nil error; an unreadable ledger must not read as zero held")
	}
	if len(starts.calls) != 0 {
		t.Fatalf("calls = %v, an unreadable ledger must not trigger re-admission", starts.calls)
	}
}

// Scenario: the companion declaration names the reranker; its tier and idle policy come from resource.json.
func TestConfigDeclaresTheResource(t *testing.T) {
	h := Default()
	cfg := h.config()

	if cfg.Resource != resourceName {
		t.Fatalf("Resource = %q, want %q", cfg.Resource, resourceName)
	}
	if cfg.Observer == nil {
		t.Fatal("Observer is nil; the config must carry the reranker's own observation")
	}
	// And the interval is the reranker's, not the shared default
	if cfg.Interval != defaultInterval {
		t.Fatalf("Interval = %s, want %s", cfg.Interval, defaultInterval)
	}
	var _ companion.Observer = h
}

func TestObserveWithoutALedgerIsATypedErrorAndStartsNothing(t *testing.T) {
	starts := &resourceStarts{}
	h := &Handlers{Exec: starts.exec}
	if _, err := h.Observe(context.Background()); !errors.Is(err, companion.ErrNoLedger) {
		t.Fatalf("Observe error = %v, want companion.ErrNoLedger", err)
	}
	if len(starts.calls) != 0 {
		t.Fatalf("calls = %v, a missing ledger must not trigger re-admission", starts.calls)
	}
}
