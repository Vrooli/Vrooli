package ai

import (
	"context"
	"errors"
	"slices"
	"testing"

	"image-tools/internal/safety"
)

type decisionChecker struct {
	result safety.MinorVerdict
	err    error
}

func (c decisionChecker) Review(context.Context, [][]byte) (safety.MinorVerdict, error) {
	return c.result, c.err
}

func TestHoldReviewUsesOnlyProfileIDsAndReleasesOnFailure(t *testing.T) {
	engine := &Engine{}
	engine.deps.ReviewModels = []string{"precise", "recall"}
	engine.deps.ReviewEscalationModels = []string{"faces", "age"}
	var acquired, released []string
	held := map[string]bool{}
	engine.deps.ModelInstalled = func(id string) bool { return held[id] }
	engine.deps.AcquireModel = func(ctx context.Context, id, job string, emit func(int, string)) error {
		if job != "check" {
			t.Fatalf("wrong request %q", job)
		}
		acquired = append(acquired, id)
		emit(0, "ready")
		held[id] = true
		return nil
	}
	engine.deps.AcquireModelUse = func(id string) (func(), error) {
		if id == "age" {
			return nil, context.Canceled
		}
		return func() { released = append(released, id) }, nil
	}
	release, err := engine.HoldReview(t.Context(), "check", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.HoldReview(t.Context(), "check", true); err == nil {
		t.Fatal("escalation failure ignored")
	}
	release()
	if !slices.Equal(acquired, []string{"precise", "recall", "faces", "age"}) || !slices.Equal(released, []string{"faces", "recall", "precise"}) {
		t.Fatalf("acquired %v released %v", acquired, released)
	}
}

func TestBatchReviewerNeverQuarantinesDiscardedOrUnmeasuredContent(t *testing.T) {
	for _, tier := range []safety.Tier{safety.TierLocal, safety.TierPublic} {
		gate := safety.NewGate(tier)
		d := &safety.Decisions{Gate: gate}
		c, err := d.BeginJob(t.Context(), "variants", "text_to_image", nil)
		if err != nil {
			t.Fatal(err)
		}
		gate.SetMinorReviewer(decisionChecker{result: safety.MinorVerdict{Images: []safety.MinorImageFinding{
			{Action: safety.ActionAllow},
			{Action: safety.ActionRefuse, Sexual: true, MinorFace: true, Refuse: true},
			{Action: safety.ActionFlag, Sexual: true},
		}}})
		scan := BatchReviewer(d)
		batch, err := scan(c, [][]byte{{1}, {2}, {3}})
		if err != nil || len(batch.Verdicts) != 3 {
			t.Fatalf("review %v %v", batch, err)
		}
		clean, refused, flagged := batch.Verdicts[0], batch.Verdicts[1], batch.Verdicts[2]
		if clean.HardRefusal != "" || refused.HardRefusal == "" || refused.Hold || refused.DropVariation != (tier == safety.TierLocal) || !flagged.NSFW {
			t.Fatalf("wrong duties %+v", batch.Verdicts)
		}
		gate.SetMinorReviewer(decisionChecker{err: &safety.MissingWeightsError{IDs: []string{"age"}}})
		var missing *ReviewWeightsMissing
		if _, err := scan(c, [][]byte{{4}}); !errors.As(err, &missing) {
			t.Fatalf("missing weights: %v", err)
		}
		gate.SetMinorReviewer(decisionChecker{err: context.DeadlineExceeded})
		if _, err := scan(c, [][]byte{{5}}); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("unexpected technical result: %v", err)
		}
	}
}
