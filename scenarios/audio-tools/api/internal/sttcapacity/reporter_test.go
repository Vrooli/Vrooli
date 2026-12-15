package sttcapacity

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

// Scenario: a streaming session brackets the backing resource's own claim.
func TestActiveMarksTheResourceClaimActiveAndIdleReleasesIt(t *testing.T) {
	host := companiontest.NewHost(t)
	claim := host.Seed(companiontest.VRAM("kyutai-stt", "resource", 0, companiontest.GiB(2), companiontest.GiB(2)))
	r := &LedgerReporter{Ledger: host.Ledger}

	claimID := r.Active(context.Background(), "kyutai-stt")

	if claimID != claim.ClaimID {
		t.Fatalf("claimID = %q, want %q", claimID, claim.ClaimID)
	}
	if got := host.Stored(claimID).ActivityState; got != "active" {
		t.Fatalf("activity state during the session = %q, want active", got)
	}

	r.Idle(context.Background(), claimID)
	if got := host.Stored(claimID); got.ActivityState != "idle" || got.Status != "granted" || got.AmountBytes != claim.AmountBytes {
		t.Fatalf("claim after the session = %+v, want idle with the grant untouched", got)
	}
}

// whisper is reported at its resource edge, NOT caller-side: the reporter must
// refuse to touch a whisper claim (single source of truth per the activity
// contract). The same holds for any resource that is not whitelisted.
func TestActiveLeavesUnlistedResourceClaimsAlone(t *testing.T) {
	for _, resource := range []string{"whisper", "reranker"} {
		t.Run(resource, func(t *testing.T) {
			host := companiontest.NewHost(t)
			claim := host.Seed(companiontest.VRAM(resource, "resource", 0, companiontest.GiB(1), companiontest.GiB(1)))
			before := host.Stored(claim.ClaimID)

			if id := (&LedgerReporter{Ledger: host.Ledger}).Active(context.Background(), resource); id != "" {
				t.Fatalf("Active(%s) = %q, want empty", resource, id)
			}
			if after := host.Stored(claim.ClaimID); after.ActivityState != before.ActivityState || after.Generation != before.Generation {
				t.Fatalf("claim touched: %+v -> %+v", before, after)
			}
		})
	}
}

func TestActiveNoClaimReturnsEmptyAndCreatesNone(t *testing.T) {
	host := companiontest.NewHost(t)
	if id := (&LedgerReporter{Ledger: host.Ledger}).Active(context.Background(), "kyutai-stt"); id != "" {
		t.Errorf("Active with no claim = %q, want empty", id)
	}
	if live := host.Live("kyutai-stt"); len(live) != 0 {
		t.Errorf("reporting created claims: %+v", live)
	}
}

// Scenario: an unavailable ledger never affects the transcription.
func TestUnavailableLedgerNoOps(t *testing.T) {
	for name, r := range map[string]*LedgerReporter{
		"no ledger":         {},
		"unreadable ledger": {Ledger: companiontest.UnreadableLedger(t)},
	} {
		t.Run(name, func(t *testing.T) {
			if id := r.Active(context.Background(), "kyutai-stt"); id != "" {
				t.Errorf("Active = %q, want empty", id)
			}
			r.Idle(context.Background(), "clm-k") // must not panic
		})
	}
}
