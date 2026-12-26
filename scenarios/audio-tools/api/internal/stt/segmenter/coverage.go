package segmenter

import (
	"context"
	"sync"

	"audio-tools/internal/stt/chain"
)

type chunkDrain struct {
	sequence  int64
	endSample int64
	bytes     int64
}

// trackChunkDrain reports a cursor only after the entire channel reaches EOF.
// A decoder or enhancement stage can reframe audio, so its frame indexes must
// stay private to the pipeline rather than acknowledging browser chunks.
func trackChunkDrain(ctx context.Context, in <-chan sttchain.AudioChunk, reframe *transformedCoverage) (<-chan sttchain.AudioChunk, <-chan chunkDrain) {
	out := make(chan sttchain.AudioChunk)
	drained := make(chan chunkDrain, 1)
	go func() {
		defer close(out)
		state := chunkDrain{sequence: -1}
		for {
			select {
			case <-ctx.Done():
				return
			case chunk, ok := <-in:
				if !ok {
					drained <- state
					return
				}
				if reframe != nil {
					chunk.Sequence = uint64(state.sequence + 1)
					chunk.StartSample = state.bytes / 2
					chunk.EndSample = chunk.StartSample + int64(len(chunk.Audio))/2
					if chunk.ExtractionFailed {
						reframe.recordFallback(chunk.StartSample, chunk.EndSample)
					}
				}
				state.sequence = int64(chunk.Sequence)
				state.endSample = chunk.EndSample
				state.bytes += int64(len(chunk.Audio))
				select {
				case out <- chunk:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, drained
}

type transformedCoverage struct {
	mu                                  sync.Mutex
	failed                              []sampleInterval
	evictedUntil                        int64
	source, beforeEnhancement, strategy <-chan chunkDrain
	ack                                 *sttchain.AcknowledgementEvent
}

func (c *transformedCoverage) finalAcknowledgement() *sttchain.AcknowledgementEvent {
	var source, strategy chunkDrain
	select {
	case source = <-c.source:
	default:
		return nil
	}
	select {
	case strategy = <-c.strategy:
	default:
		return nil
	}
	if c.beforeEnhancement != nil {
		select {
		case before := <-c.beforeEnhancement:
			if before.bytes != strategy.bytes {
				return nil
			}
		default:
			return nil
		}
	}
	if source.sequence < 0 || strategy.bytes == 0 || c.ack == nil || c.ack.ProcessedSequence != strategy.sequence || c.ack.ProcessedEndSample != strategy.endSample {
		return nil
	}
	return &sttchain.AcknowledgementEvent{
		ReceivedSequence: source.sequence, ReceivedEndSample: source.endSample,
		ProcessedSequence: source.sequence, ProcessedEndSample: source.endSample,
	}
}

// Extraction runs ahead of recognition. Keep fallback evidence in the
// strategy's sample coordinates so a future failure cannot taint an earlier
// sentence. Overlapping segments may consult the same window more than once.
type sampleInterval struct{ start, end int64 }

func (c *transformedCoverage) recordFallback(start, end int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(c.failed)
	if n > 0 && c.failed[n-1].end == start {
		c.failed[n-1].end = end
		return
	}
	// Bound retained history even on a long stream alternating success and
	// failure. Old ranges without evidence require review.
	const maxIntervals = 64
	if n == maxIntervals {
		c.evictedUntil = c.failed[0].end
		c.failed = c.failed[1:]
	}
	c.failed = append(c.failed, sampleInterval{start, end})
}

func (c *transformedCoverage) extractionFailed(start, end int64) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if start < c.evictedUntil {
		return true
	}
	for _, span := range c.failed {
		if end > start && span.start >= end {
			return false
		}
		if span.end > start {
			return true
		}
	}
	return false
}
