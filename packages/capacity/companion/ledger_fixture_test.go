package companion_test

import (
	"context"
	"sync"
	"testing"

	"github.com/vrooli/vrooli/packages/capacity/companion"
	"github.com/vrooli/vrooli/packages/capacity/companion/companiontest"
)

func gib(n int64) int64 { return companiontest.GiB(n) }

// host is a real ledger in a temporary directory: everything the companion
// does to it goes through the code `vrooli capacity` runs.
type host struct {
	*companiontest.Host
	t *testing.T
}

func newHost(t *testing.T) *host { return &host{Host: companiontest.NewHost(t), t: t} }

func observed(bytes int64) companion.Observer {
	return companion.ObserverFunc(func(context.Context) (companion.Footprint, error) {
		return companion.Footprint{Bytes: bytes}, nil
	})
}

// runner builds a companion for resource over the host's ledger. Preferred and
// floor default to a 4 GiB ladder; the caller adjusts what the case is about.
func (h *host) runner(resource string, observer companion.Observer, adjust ...func(*companion.Config)) *companion.Runner {
	h.t.Helper()
	cfg := companion.Config{Resource: resource, Observer: observer, Ledger: h.Ledger, PreferredBytes: gib(4), FloorBytes: gib(4)}
	for _, a := range adjust {
		a(&cfg)
	}
	r, err := companion.New(cfg)
	if err != nil {
		h.t.Fatalf("New: %v", err)
	}
	return r
}

// spy wraps a ledger to count and shape what the companion does to it. Reads
// and writes still land on the wrapped ledger.
type spy struct {
	companion.Ledger
	mu sync.Mutex

	lists, claims, heartbeats, releases, activities int
	heartbeatGenerations                            []int64
	lastActivity                                    string

	// beforeLists runs before the next n list calls return; the claim a list
	// answers with is read after it, so a writer there moves it underneath the
	// companion's earlier read.
	listErr error
	// afterList runs once per list, after the listing is read.
	afterList func(claims []companion.LedgerClaim)
	// heartbeatErr, when set, replaces every heartbeat.
	heartbeatErr error
	claimErr     error
	// blank makes mutations answer with an empty claim, as an unreadable reply would.
	blank bool
	// lockHeld, when set, must report true on every call.
	lockHeld func() bool
	t        *testing.T
}

func (s *spy) assertLocked(what string) {
	if s.lockHeld != nil && !s.lockHeld() {
		s.t.Errorf("%s ran outside the reservation handoff lock", what)
	}
}

func (s *spy) ActiveClaims(ctx context.Context, owner string) ([]companion.LedgerClaim, error) {
	s.assertLocked("list")
	s.mu.Lock()
	s.lists++
	s.mu.Unlock()
	if s.listErr != nil {
		return nil, s.listErr
	}
	claims, err := s.Ledger.ActiveClaims(ctx, owner)
	if err == nil && s.afterList != nil {
		s.afterList(claims)
	}
	return claims, err
}

func (s *spy) Claim(ctx context.Context, req companion.ClaimRequest) (companion.LedgerClaim, error) {
	s.assertLocked("claim")
	s.mu.Lock()
	s.claims++
	s.mu.Unlock()
	if s.claimErr != nil {
		return companion.LedgerClaim{}, s.claimErr
	}
	claim, err := s.Ledger.Claim(ctx, req)
	if s.blank {
		return companion.LedgerClaim{}, err
	}
	return claim, err
}

func (s *spy) Heartbeat(ctx context.Context, id string, generation int64) (companion.LedgerClaim, error) {
	s.assertLocked("heartbeat")
	s.mu.Lock()
	s.heartbeats++
	s.heartbeatGenerations = append(s.heartbeatGenerations, generation)
	s.mu.Unlock()
	if s.heartbeatErr != nil {
		return companion.LedgerClaim{}, s.heartbeatErr
	}
	claim, err := s.Ledger.Heartbeat(ctx, id, generation)
	if s.blank {
		return companion.LedgerClaim{}, err
	}
	return claim, err
}

func (s *spy) Release(ctx context.Context, id string) (companion.LedgerClaim, error) {
	s.assertLocked("release")
	s.mu.Lock()
	s.releases++
	s.mu.Unlock()
	claim, err := s.Ledger.Release(ctx, id)
	if s.blank {
		return companion.LedgerClaim{}, err
	}
	return claim, err
}

func (s *spy) Activity(ctx context.Context, id string, generation int64, state string) (companion.LedgerClaim, error) {
	s.assertLocked("activity")
	s.mu.Lock()
	s.activities++
	s.lastActivity = state
	s.mu.Unlock()
	return s.Ledger.Activity(ctx, id, generation, state)
}

func (h *host) spy(opts ...func(*spy)) *spy {
	s := &spy{Ledger: h.Ledger, t: h.t}
	for _, o := range opts {
		o(s)
	}
	return s
}

// activityFlip is a writer that moves a claim's generation between the
// companion's read and its write, the way the activity edge does while the
// resource is in use. Each call alternates the state so the move is real.
func (h *host) activityFlip(n int) func(claims []companion.LedgerClaim) {
	left := n
	state := "active"
	return func(claims []companion.LedgerClaim) {
		if left <= 0 || len(claims) == 0 {
			return
		}
		left--
		if _, err := h.Ledger.Activity(context.Background(), claims[0].ClaimID, 0, state); err != nil {
			h.t.Fatalf("flip activity: %v", err)
		}
		if state == "active" {
			state = "idle"
		} else {
			state = "active"
		}
	}
}
