package safety

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
)

// ReviewClip applies the deployment's image reviewer to bounded batches of
// frames. The producer must visit every displayed frame and report decode
// failures; an incomplete producer run can never yield approval.
func (g *Gate) ReviewClip(ctx context.Context, op string, frames func(func([]byte) error) error) (int, error) {
	return g.ReviewClipProgress(ctx, op, frames, nil)
}

// ReviewClipProgress reports only successfully checked batches. Publication
// still depends on the entire decode, review and session close succeeding.
func (g *Gate) ReviewClipProgress(ctx context.Context, op string, frames func(func([]byte) error) error, progress func(int)) (countResult int, resultErr error) {
	if !g.policy.RequiresMinorReview(op) {
		return 0, nil
	}
	reviewer, closer, err := openClip(ctx, g.minor)
	if err != nil {
		return 0, fmt.Errorf("start clip reviewer: %w", err)
	}
	defer func() { resultErr = errors.Join(resultErr, closer.Close()) }()
	checked := 0
	return checkFrames(ctx, frames, func(batch [][]byte) error {
		d := g.reviewMinorWith(ctx, batch, reviewer)
		if err := ctx.Err(); err != nil {
			return err
		}
		if !d.Allowed {
			return errors.New(d.Reason)
		}
		checked += len(batch)
		if progress != nil {
			progress(checked)
		}
		return nil
	})
}

// A scoped reviewer owns one session for the clip. Callers must see
// session close errors, including a process failure after its final frame.
func openClip(ctx context.Context, r MinorReviewer) (MinorReviewer, io.Closer, error) {
	session, ok := r.(clipReviewerSession)
	if !ok {
		return r, io.NopCloser(bytes.NewReader(nil)), nil
	}
	reviewer, closer, err := session.OpenClip(ctx)
	if err != nil {
		return nil, nil, err
	}
	if reviewer == nil || closer == nil {
		err = errors.New("clip reviewer returned no session")
		if closer != nil {
			err = errors.Join(err, closer.Close())
		}
		return nil, nil, err
	}
	return reviewer, closer, nil
}

type frameBatch struct {
	frames         [][]byte
	bytes, checked int
	review         func([][]byte) error
}

func (b *frameBatch) flush() error {
	if len(b.frames) == 0 {
		return nil
	}
	if err := b.review(b.frames); err != nil {
		return err
	}
	b.checked += len(b.frames)
	clear(b.frames)
	b.frames, b.bytes = b.frames[:0], 0
	return nil
}

func (b *frameBatch) add(frame []byte) error {
	const batchBytes = 16 << 20
	if len(frame) == 0 || len(frame) > batchBytes {
		return errors.New("invalid clip review frame size")
	}
	if len(b.frames) == 8 || b.bytes+len(frame) > batchBytes {
		if err := b.flush(); err != nil {
			return err
		}
	}
	// A streaming producer may reuse the buffer as soon as visit returns.
	b.frames = append(b.frames, bytes.Clone(frame))
	b.bytes += len(frame)
	return nil
}

// A producer may forget to propagate a visitor error. Keep the first
// failure even if that producer continues delivering frames.
func checkFrames(ctx context.Context, frames func(func([]byte) error) error, review func([][]byte) error) (int, error) {
	batch := frameBatch{review: review}
	var visitErr error
	producerErr := frames(func(frame []byte) error {
		if visitErr == nil {
			visitErr = ctx.Err()
		}
		if visitErr == nil {
			visitErr = batch.add(frame)
		}
		return visitErr
	})
	if err := errors.Join(visitErr, producerErr, ctx.Err()); err != nil {
		return batch.checked, err
	}
	if err := batch.flush(); err != nil {
		return batch.checked, err
	}
	if batch.checked == 0 {
		return 0, errors.New("clip review received no frames")
	}
	return batch.checked, nil
}
