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
func (g *Gate) ReviewClip(ctx context.Context, op string, frames func(func([]byte) error) error) (countResult int, resultErr error) {
	if !g.policy.RequiresMinorReview(op) {
		return 0, nil
	}
	reviewer := g.minor
	if scoped, ok := reviewer.(clipReviewerSession); ok {
		var closer io.Closer
		var err error
		reviewer, closer, err = scoped.OpenClip(ctx)
		if err != nil {
			return 0, fmt.Errorf("start clip reviewer: %w", err)
		}
		if reviewer == nil || closer == nil {
			if closer != nil {
				return 0, errors.Join(errors.New("clip reviewer returned no session"), closer.Close())
			}
			return 0, errors.New("clip reviewer returned no session")
		}
		defer func() { resultErr = errors.Join(resultErr, closer.Close()) }()
	}
	const batchFrames = 8
	const batchBytes = 16 << 20
	batch := make([][]byte, 0, batchFrames)
	total, count := 0, 0
	flush := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		d := g.reviewMinorWith(ctx, op, batch, reviewer)
		if err := ctx.Err(); err != nil {
			return err
		}
		if !d.Allowed {
			return errors.New(d.Reason)
		}
		count += len(batch)
		clear(batch)
		batch = batch[:0]
		total = 0
		return nil
	}
	// A producer is expected to propagate the visitor's error. Remember it
	// independently as well: an implementation that ignores a refusal or an
	// invalid frame must never turn a partial review into approval.
	var visitErr error
	producerErr := frames(func(frame []byte) error {
		if visitErr != nil {
			return visitErr
		}
		if err := ctx.Err(); err != nil {
			visitErr = err
			return visitErr
		}
		if len(frame) == 0 || len(frame) > batchBytes {
			visitErr = errors.New("invalid clip review frame size")
			return visitErr
		}
		if len(batch) == batchFrames || total+len(frame) > batchBytes {
			if err := flush(); err != nil {
				visitErr = err
				return visitErr
			}
		}
		// A streaming producer may reuse its buffer as soon as visit returns.
		// Retain an owned copy so a later frame cannot replace unreviewed bytes.
		batch = append(batch, bytes.Clone(frame))
		total += len(frame)
		return nil
	})
	if visitErr != nil {
		return count, errors.Join(visitErr, producerErr)
	}
	if producerErr != nil {
		return count, producerErr
	}
	if err := flush(); err != nil {
		return count, err
	}
	if count == 0 {
		return 0, errors.New("clip review received no frames")
	}
	return count, nil
}
