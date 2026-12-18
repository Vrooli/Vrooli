package websocket

import (
	"slices"
	"sync"
)

// outboundQueue holds one viewer's text messages. Each pending item has a
// ready token so the writer can also select on binary frames. Only the writer
// consumes tokens. Replacement changes neither the count nor the wakeup.
type outboundQueue struct {
	mu           sync.Mutex
	pending      []any
	ready        chan struct{}
	closed       bool
	previewBytes int // Includes the active socket write.
}

func newOutboundQueue(limit int) outboundQueue {
	return outboundQueue{pending: make([]any, 0, limit), ready: make(chan struct{}, limit)}
}

func (q *outboundQueue) trySend(message any) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}

	size := 0
	if frame, ok := message.(queuedExecutionFrame); ok {
		size = len(frame.payload)
		if size == 0 || size > MaxClientExecutionFrameMessageBytes {
			return false
		}
		for i, item := range q.pending {
			old, ok := item.(queuedExecutionFrame)
			if !ok || old.executionID != frame.executionID {
				continue
			}
			total := q.previewBytes - len(old.payload) + size
			if total > MaxClientExecutionFrameQueueBytes {
				return false
			}
			// Keep all intervening controls and other streams in arrival order.
			q.pending = append(slices.Delete(q.pending, i, i+1), message)
			q.previewBytes = total
			return true
		}
	}

	if len(q.pending) == cap(q.pending) || q.previewBytes+size > MaxClientExecutionFrameQueueBytes {
		return false
	}
	q.pending = append(q.pending, message)
	q.previewBytes += size
	// This cannot block: ready has the same capacity as pending, and the
	// writer must take a token before removing its message.
	q.ready <- struct{}{}
	return true
}

// pop follows a successful receive from ready. The lock is never held for I/O.
func (q *outboundQueue) pop() any {
	q.mu.Lock()
	defer q.mu.Unlock()
	message := q.pending[0]
	q.pending = slices.Delete(q.pending, 0, 1)
	return message
}

func (q *outboundQueue) release(frame queuedExecutionFrame) {
	q.mu.Lock()
	q.previewBytes -= len(frame.payload)
	q.mu.Unlock()
}

func (q *outboundQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		close(q.ready)
	}
}
