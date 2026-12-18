package provision

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
)

type interruptedCloud struct {
	provider.Provider
	started chan struct{}
	calls   atomic.Int32
}

func (p *interruptedCloud) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	if p.calls.Add(1) == 1 {
		close(p.started)
		<-ctx.Done()
		return provider.Instance{}, provider.ErrCreateResponseLost
	}
	return p.Provider.Create(ctx, spec)
}

func TestReviewedOrdersIsolateTenantsDuringProviderInterruption(t *testing.T) {
	db, svc, base, now := newSQLiteAdmissionService(t)
	svc.Meter.Now = svc.Now
	svc.Meter.TenantCeilingMinutes = 60
	svc.PurchaseCheck = func(context.Context, string, string, string) (bool, error) { return true, nil }
	cloud := &interruptedCloud{Provider: base, started: make(chan struct{})}
	order := func(ctx context.Context, owner, key string) error {
		req := intent.Request{RequestedBy: owner, IdempotencyKey: key, Provider: cloud.Name(), Spec: provider.Spec{Region: "nbg1", Size: "cx23", Image: "ubuntu-24.04"}}
		review, err := svc.Review(ctx, req, 3600)
		if err != nil {
			return err
		}
		_, _, err = svc.CreateReviewed(ctx, req, Confirmation{Seconds: 3600, Digest: review.Digest}, cloud)
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	interrupted := make(chan error, 1)
	go func() { interrupted <- order(ctx, "alice", "order-a") }()
	select {
	case <-cloud.started:
	case err := <-interrupted:
		t.Fatalf("did not reach provider: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// While Alice waits on provider I/O, her existing reservation must count
	// against her ceiling and Bob must still be able to buy his own capacity.
	if err := order(ctx, "alice", "order-a"); err == nil {
		t.Fatal("duplicate confirmation accepted")
	}
	var ceiling *meter.CeilingError
	if err := order(ctx, "alice", "order-b"); !errors.As(err, &ceiling) {
		t.Fatalf("second order must hit the tenant ceiling: %v", err)
	}
	if err := order(ctx, "bob", "order-c"); err != nil {
		t.Fatalf("independent tenant blocked: %v", err)
	}
	cancel()
	if err := <-interrupted; !errors.Is(err, provider.ErrCreateResponseLost) {
		t.Fatal(err)
	}
	if err := order(context.Background(), "alice", "order-a"); err == nil {
		t.Fatal("lost response retried provider create")
	}
	if cloud.calls.Load() != 2 {
		t.Fatalf("provider calls %d", cloud.calls.Load())
	}
	// The lost response and Bob's fulfilled rental must both retain quota.
	svc.Now = func() time.Time { return now.Add(2 * time.Minute) }
	if err := svc.RecoverRefusedHolds(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"alice", "bob"} {
		used, err := meter.CeilingUsage(context.Background(), db, owner, now)
		if err != nil || used != 60 {
			t.Fatalf("%s held minutes %d error %v", owner, used, err)
		}
	}
}

func TestConcurrentReviewedOrdersAdmitOnlyOneAtCeiling(t *testing.T) {
	for _, sameKey := range []bool{true, false} {
		name := "different requests"
		if sameKey {
			name = "same request"
		}
		t.Run(name, func(t *testing.T) {
			db, svc, cloud, now := newSQLiteAdmissionService(t)
			svc.Meter.Now = svc.Now
			svc.Meter.TenantCeilingMinutes = 60
			svc.PurchaseCheck = func(context.Context, string, string, string) (bool, error) { return true, nil }
			ctx := context.Background()
			const count = 8
			start := make(chan struct{})
			results := make(chan error, count)
			for i := range count {
				key := "shared"
				if !sameKey {
					key = fmt.Sprintf("distinct-%d", i)
				}
				req := intent.Request{RequestedBy: "tenant", IdempotencyKey: key, Provider: cloud.Name(), Spec: provider.Spec{Region: "nbg1", Size: "cx23", Image: "ubuntu-24.04"}}
				review, err := svc.Review(ctx, req, 3600)
				if err != nil {
					t.Fatal(err)
				}
				go func() {
					<-start
					_, _, err := svc.CreateReviewed(ctx, req, Confirmation{Seconds: 3600, Digest: review.Digest}, cloud)
					results <- err
				}()
			}
			close(start)
			successes := 0
			for range count {
				err := <-results
				var ceiling *meter.CeilingError
				if err == nil {
					successes++
				} else if !sameKey && !errors.As(err, &ceiling) {
					t.Errorf("unexpected refusal: %v", err)
				}
			}
			used, err := meter.CeilingUsage(ctx, db, "tenant", now)
			if err != nil || used != 60 || successes != 1 || cloud.createCalls != 1 {
				t.Fatalf("minutes %d successes %d provider calls %d error %v", used, successes, cloud.createCalls, err)
			}
		})
	}
}
