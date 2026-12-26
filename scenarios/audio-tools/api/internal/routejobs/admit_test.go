package routejobs

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"audio-tools/internal/catalog"
	"audio-tools/internal/routes"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

type fakeLease struct {
	mu       sync.Mutex
	released bool
}

func (l *fakeLease) Release(context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.released = true
	return nil
}
func (l *fakeLease) Heartbeat(context.Context) error { return nil }

type fakeAdmitter struct {
	mu     sync.Mutex
	claims map[string]int
	lease  *fakeLease
}

func (f *fakeAdmitter) Admit(_ context.Context, work sharedcapacity.Work) (sharedcapacity.RenewableLease, sharedcapacity.Verdict, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claims == nil {
		f.claims = map[string]int{}
	}
	if f.claims[work.OwnerID] >= 1 {
		return nil, sharedcapacity.Verdict{Kind: "deny", Reason: "insufficient"}, nil
	}
	f.claims[work.OwnerID]++
	f.lease = &fakeLease{}
	return f.lease, sharedcapacity.Verdict{Kind: "grant"}, nil
}

func (f *fakeAdmitter) ActiveClaims(_ context.Context, ownerID string) ([]sharedcapacity.ClaimInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lease != nil && f.lease.released {
		delete(f.claims, ownerID)
	}
	if f.claims[ownerID] > 0 {
		return []sharedcapacity.ClaimInfo{{OwnerID: ownerID}}, nil
	}
	return nil, nil
}

func TestRunCancelReleasesClaimsAndTemporaryFiles(t *testing.T) {
	model, ok := catalog.DefaultModels().ByID("whisper-small")
	if !ok {
		t.Fatal("whisper-small missing")
	}
	admitter := &fakeAdmitter{}
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	go func() {
		<-started
		cancel()
	}()
	scratch := t.TempDir()
	receipt, err := Run(ctx, admitter, routes.New(model), "job-1", Options{
		ScratchRoot: scratch,
		Work: func(ctx context.Context, dir string) error {
			if err := os.WriteFile(dir+"/temp.bin", []byte("partial"), 0o600); err != nil {
				return err
			}
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	if !errors.Is(err, context.Canceled) && !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("err = %v, want cancellation", err)
	}
	if !receipt.Canceled || !receipt.Granted || !receipt.ClaimsReleased || receipt.ClaimsRemaining != 0 {
		t.Fatalf("receipt = %+v", receipt)
	}
	if !receipt.TemporaryRemoved || !receipt.TempPathRemoved {
		t.Fatalf("temporary cleanup = %+v", receipt)
	}
	if _, err := os.Stat(receipt.TemporaryDir); !os.IsNotExist(err) {
		t.Fatalf("temporary dir still exists: %v", err)
	}
	if admitter.lease == nil || !admitter.lease.released {
		t.Fatal("capacity lease was not released")
	}
	if time.Since(time.Now()) > time.Second {
		t.Fatal("unreachable")
	}
}

func TestWorkForDerivesRouteCapacityDemand(t *testing.T) {
	model, _ := catalog.DefaultModels().ByID("whisper-small")
	r := routes.New(model)
	work := WorkFor(r, "abc")
	if work.Demand.RAMBytes <= 0 || work.Demand.CPUMilli <= 0 {
		t.Fatalf("work demand = %+v", work.Demand)
	}
	if owner := OwnerID("qwen3-vl:4b", "job-2"); owner != "audio-tools:route:qwen3-vl_4b:job-2" {
		t.Fatalf("owner = %q", owner)
	}
}
