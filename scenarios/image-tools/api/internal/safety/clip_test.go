package safety

import (
	"context"
	"errors"
	"testing"
)

type lastFrameReviewer struct{}

func (lastFrameReviewer) Review(_ context.Context, images [][]byte) (MinorVerdict, error) {
	for _, img := range images {
		if string(img) == "refuse" {
			return MinorVerdict{Action: ActionRefuse}, nil
		}
	}
	return MinorVerdict{Action: ActionAllow}, nil
}

func TestReviewClipRefusesLastFrameAndIncompleteDecode(t *testing.T) {
	gate := NewGate(TierPublic)
	gate.SetMinorReviewer(lastFrameReviewer{})
	var progress []int
	count, err := gate.ReviewClipProgress(context.Background(), "video_edit", func(visit func([]byte) error) error {
		for range 16 {
			if err := visit([]byte("allow")); err != nil {
				return err
			}
		}
		return visit([]byte("refuse"))
	}, func(n int) { progress = append(progress, n) })
	if len(progress) != 2 || progress[0] != 8 || progress[1] != 16 {
		t.Fatalf("review progress %v", progress)
	}
	if count != 16 || err == nil {
		t.Fatalf("last-frame refusal: reviewed %d, error %v", count, err)
	}
	decodeErr := errors.New("decode stopped before end")
	_, err = gate.ReviewClip(context.Background(), "video_edit", func(visit func([]byte) error) error {
		if err := visit([]byte("allow")); err != nil {
			return err
		}
		return decodeErr
	})
	if !errors.Is(err, decodeErr) {
		t.Fatalf("decoder failure lost: %v", err)
	}
}

func TestReviewClipFailsClosedWhenProducerIgnoresVisitorErrors(t *testing.T) {
	gate := NewGate(TierPublic)
	gate.SetMinorReviewer(lastFrameReviewer{})
	t.Run("invalid frame", func(t *testing.T) {
		count, err := gate.ReviewClip(context.Background(), "video_edit", func(visit func([]byte) error) error {
			_ = visit([]byte("allow"))
			_ = visit(nil)
			_ = visit([]byte("allow"))
			return nil
		})
		if err == nil || count != 0 {
			t.Fatalf("ignored invalid frame: count=%d err=%v", count, err)
		}
	})
	t.Run("review refusal", func(t *testing.T) {
		count, err := gate.ReviewClip(context.Background(), "video_edit", func(visit func([]byte) error) error {
			_ = visit([]byte("refuse"))
			for range 10 {
				_ = visit([]byte("allow"))
			}
			return nil
		})
		if err == nil || count != 0 {
			t.Fatalf("ignored review refusal: count=%d err=%v", count, err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		count, err := gate.ReviewClip(ctx, "video_edit", func(visit func([]byte) error) error {
			_ = visit([]byte("allow"))
			cancel()
			return nil
		})
		if !errors.Is(err, context.Canceled) || count != 0 {
			t.Fatalf("cancelled review: count=%d err=%v", count, err)
		}
	})
}

type cancelDuringReview struct{ cancel context.CancelFunc }

func (r cancelDuringReview) Review(context.Context, [][]byte) (MinorVerdict, error) {
	r.cancel()
	return MinorVerdict{Action: ActionAllow}, nil
}

func TestReviewClipDoesNotApproveWhenReviewerCompletesAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gate := NewGate(TierPublic)
	gate.SetMinorReviewer(cancelDuringReview{cancel: cancel})
	count, err := gate.ReviewClip(ctx, "video_edit", func(visit func([]byte) error) error { return visit([]byte("frame")) })
	if !errors.Is(err, context.Canceled) || count != 0 {
		t.Fatalf("review=%d err=%v", count, err)
	}
}

func TestReviewClipKeepsFrameBytesWhenProducerReusesBuffer(t *testing.T) {
	gate := NewGate(TierPublic)
	gate.SetMinorReviewer(lastFrameReviewer{})
	count, err := gate.ReviewClip(context.Background(), "video_edit", func(visit func([]byte) error) error {
		frame := []byte("refuse")
		if err := visit(frame); err != nil {
			return err
		}
		copy(frame, []byte("allow!"))
		return visit(frame)
	})
	if err == nil || count != 0 {
		t.Fatalf("mutated frame escaped review: count=%d err=%v", count, err)
	}
}
