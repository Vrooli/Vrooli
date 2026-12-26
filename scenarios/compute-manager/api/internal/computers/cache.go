package computers

import (
	"context"
	"sync"
	"time"

	"compute-manager/internal/plain"
)

// fetchLimit bounds a read that nobody waits for any more.
const fetchLimit = 10 * time.Second

// recent is how old an answer may be and still stand in, without a word, for a
// read that is only slower than a request waits.
const recent = 30 * time.Second

// unread stands in for a source's own words.
const unread = "could not be read just now"

var errSlow = plain.New("has not answered yet")

// latest keeps a source's last good answer. A request waits a short time for a
// fresh one; the read itself carries on, so a slow source is still learned.
type latest[T any] struct {
	mu     sync.Mutex
	flight chan struct{}
	value  T
	goodAt time.Time
	err    error
}

type answer[T any] struct {
	value  T
	goodAt time.Time
	// err is set when value is not fresh. goodAt is then zero if there is no
	// earlier answer either.
	err error
}

func (l *latest[T]) get(ctx context.Context, wait time.Duration, now func() time.Time, read func(context.Context) (T, error)) answer[T] {
	l.mu.Lock()
	done := l.flight
	if done == nil {
		done = make(chan struct{})
		l.flight = done
		background, cancel := context.WithTimeout(context.WithoutCancel(ctx), fetchLimit)
		go func() {
			defer cancel()
			value, err := read(background)
			l.mu.Lock()
			defer l.mu.Unlock()
			l.err, l.flight = err, nil
			if err == nil {
				l.value, l.goodAt = value, now()
			}
			close(done)
		}()
	}
	l.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	var waited error
	select {
	case <-done:
	case <-timer.C:
		waited = errSlow
	case <-ctx.Done():
		waited = ctx.Err()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if waited == nil {
		waited = l.err
	} else if waited == errSlow && l.err == nil && !l.goodAt.IsZero() && now().Sub(l.goodAt) <= recent {
		waited = nil
	}
	return answer[T]{value: l.value, goodAt: l.goodAt, err: waited}
}

// drop edits the kept answer after this process changed the source itself.
func (l *latest[T]) drop(edit func(T) T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.value = edit(l.value)
}
