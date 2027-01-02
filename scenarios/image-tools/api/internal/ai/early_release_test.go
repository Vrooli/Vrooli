package ai

import (
	"context"
	"errors"
	"testing"
)

func TestReviewReleaseLeavesOnlyDiskForManager(t *testing.T) {
	g := newLeaseGroup(context.Background())
	var claims, workers, stops, disk int
	g.releases = []func(context.Context) error{func(context.Context) error { claims++; return nil }}
	g.finish = []func(context.Context) error{func(context.Context) error { workers++; return nil }}
	g.stops = []func(){func() { stops++ }}
	g.diskRelease = func(context.Context) error { disk++; return nil }
	p := preparedExecution{finishInference: g.releaseInference}
	if err := p.releaseModel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if claims != 1 || workers != 1 || stops != 1 || disk != 0 {
		t.Fatalf("release before review: claims=%d workers=%d stops=%d disk=%d", claims, workers, stops, disk)
	}
	if err := g.release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if claims != 1 || workers != 1 || stops != 1 || disk != 1 {
		t.Fatalf("manager release: claims=%d workers=%d stops=%d disk=%d", claims, workers, stops, disk)
	}
}

func TestReviewReleaseFailureRetriedOnceByManager(t *testing.T) {
	denied := errors.New("broker unavailable")
	g := newLeaseGroup(context.Background())
	var successes, retries int
	g.releases = []func(context.Context) error{
		func(context.Context) error { successes++; return nil },
		func(context.Context) error {
			retries++
			if retries == 1 {
				return denied
			}
			return nil
		},
	}
	p := preparedExecution{finishInference: g.releaseInference}
	if err := p.releaseModel(context.Background()); !errors.Is(err, denied) {
		t.Fatalf("expected retryable broker failure, got %v", err)
	}
	if err := g.release(context.Background()); err != nil {
		t.Fatal(err)
	}
	if successes != 1 || retries != 2 {
		t.Fatalf("successes=%d retries=%d", successes, retries)
	}
}
