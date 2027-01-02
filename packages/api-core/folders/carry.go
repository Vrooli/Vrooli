package folders

import (
	"context"
	"errors"
	"time"
)

// Patience says how long to keep trying when the other side does not answer.
type Patience struct {
	First, Most time.Duration
	// GiveUp ends the attempt after this long without any answer. Zero never
	// gives up: the caller's context decides.
	GiveUp time.Duration
}

// DefaultPatience suits a home connection that comes and goes.
var DefaultPatience = Patience{First: 500 * time.Millisecond, Most: 30 * time.Second}

// ErrNotAnswering means Patience ran out.
var ErrNotAnswering = &Refusal{Reason: ReasonNotAnswering, Detail: "the other computer does not answer"}

// Persist repeats step until it succeeds, is refused for good, or patience
// runs out.
func Persist(ctx context.Context, patience Patience, step func() error) error {
	return persist(ctx, patience, step)
}

// persist repeats step until it succeeds, is refused for good, or patience
// runs out.
func persist(ctx context.Context, patience Patience, step func() error) error {
	wait := patience.First
	since := time.Now()
	for {
		err := step()
		if err == nil || Final(err) {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if ReasonOf(err) != "" {
			since = time.Now() // It answered, even if only to ask again.
		} else if patience.GiveUp > 0 && time.Since(since) > patience.GiveUp {
			return ErrNotAnswering
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = min(wait*2, patience.Most)
	}
}

// Pull collects a folder from the other side and places it here. It asks only
// for what is not already on disk.
func (c *Client) Pull(ctx context.Context, id string, into *Receiver, patience Patience, moved func(done int64)) error {
	for {
		part, want := into.Wanted(askFor)
		if len(want) == 0 {
			err := into.Finish(ctx)
			if ReasonOf(err) == ReasonNotReady {
				continue
			}
			return err
		}
		work := newPool(ctx, lanes)
		for _, block := range want {
			work.run(func(ctx context.Context) error {
				return persist(ctx, patience, func() error {
					data, err := c.get(ctx, id, part, block)
					if err != nil {
						return err
					}
					if err := into.Put(part, block, data); err != nil {
						return err
					}
					if moved != nil {
						_, done := into.Stage()
						moved(done)
					}
					return nil
				})
			})
		}
		if err := work.wait(); err != nil && ReasonOf(err) != ReasonCorrupt {
			return err
		}
	}
}

// Push offers a folder to the other side, sends what it still lacks, and
// returns once it has been read back and placed there.
func (c *Client) Push(ctx context.Context, id string, from *Source, offer Offer, patience Patience, moved func(done int64)) error {
	ask := func(step func(context.Context) (Progress, error)) (progress Progress, err error) {
		err = persist(ctx, patience, func() error {
			progress, err = step(ctx)
			return err
		})
		return progress, err
	}
	progress, err := ask(func(ctx context.Context) (Progress, error) { return c.offer(ctx, id, offer) })
	for err == nil {
		if moved != nil {
			moved(progress.Done)
		}
		switch {
		case progress.Stage == StagePlaced:
			return nil
		case progress.Stage == StageChecking:
			// Reading back a large folder takes longer than one request may.
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		case len(progress.Want) == 0:
			if _, err := ask(func(ctx context.Context) (Progress, error) { return c.finish(ctx, id) }); err != nil {
				return err
			}
		default:
			if err := c.pushBlocks(ctx, id, from, progress, patience); err != nil {
				return err
			}
		}
		progress, err = ask(func(ctx context.Context) (Progress, error) { return c.progress(ctx, id) })
	}
	return err
}

func (c *Client) pushBlocks(ctx context.Context, id string, from *Source, progress Progress, patience Patience) error {
	work := newPool(ctx, lanes)
	for _, block := range progress.Want {
		work.run(func(ctx context.Context) error {
			data, err := from.Read(progress.Part, block)
			if err != nil {
				return err
			}
			err = persist(ctx, patience, func() error {
				err := c.put(ctx, id, progress.Part, block, data)
				if ReasonOf(err) == ReasonNotReady {
					return nil // The receiver restarted. Its next answer says what it needs.
				}
				return err
			})
			if errors.Is(err, context.Canceled) && ctx.Err() != nil {
				return context.Cause(ctx)
			}
			return err
		})
	}
	return work.wait()
}
