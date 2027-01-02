package audio

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
)

// ErrOutputLimit means the transform could not produce a complete result
// within its output allowance.
var ErrOutputLimit = errors.New("audio: transform output exceeds its byte limit")

type outputBudgetKey struct{}

type outputBudget struct {
	maxBytes  int
	remaining atomic.Int64
}

func newOutputBudget(maxBytes int) *outputBudget {
	b := &outputBudget{maxBytes: maxBytes}
	b.remaining.Store(int64(maxBytes))
	return b
}

// WithOutputLimit caps audio bytes across the request, including all Split
// chunks. A batched Split can share it across its output readers.
func WithOutputLimit(ctx context.Context, maxBytes int) context.Context {
	return context.WithValue(ctx, outputBudgetKey{}, newOutputBudget(maxBytes))
}

func budgetFromContext(ctx context.Context) *outputBudget {
	budget, _ := ctx.Value(outputBudgetKey{}).(*outputBudget)
	return budget
}

func (b *outputBudget) use(n int) error {
	for {
		available := b.remaining.Load()
		if int64(n) > available {
			return fmt.Errorf("%w of %d bytes", ErrOutputLimit, b.maxBytes)
		}
		if b.remaining.CompareAndSwap(available, available-int64(n)) {
			return nil
		}
	}
}

type cappedOutput struct {
	buffer []byte
	budget *outputBudget
	stop   context.CancelFunc
	err    error
}

func (w *cappedOutput) Write(p []byte) (int, error) {
	if w.budget != nil {
		if err := w.budget.use(len(p)); err != nil {
			w.err = err
			w.stop()
			return 0, err
		}
		required := len(w.buffer) + len(p)
		if required > cap(w.buffer) {
			// FFmpeg writes arbitrary chunk sizes. Keep geometric growth
			// within the renderer's allowance, even on its last append.
			capacity := max(required, min(2*cap(w.buffer), w.budget.maxBytes))
			w.buffer = append(make([]byte, 0, capacity), w.buffer...)
		}
	}
	w.buffer = append(w.buffer, p...)
	return len(p), nil
}
