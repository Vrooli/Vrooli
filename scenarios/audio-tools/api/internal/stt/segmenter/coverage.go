package segmenter

import (
	"context"

	"audio-tools/internal/ai/sttchain"
)

type chunkDrain struct {
	sequence  int64
	endSample int64
	bytes     int64
}

// trackChunkDrain reports a cursor only after the entire channel reaches EOF.
// A decoder or enhancement stage can reframe audio, so its frame indexes must
// stay private to the pipeline rather than acknowledging browser chunks.
func trackChunkDrain(ctx context.Context, in <-chan sttchain.AudioChunk, reframe bool) (<-chan sttchain.AudioChunk, <-chan chunkDrain) {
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
				if reframe {
					chunk.Sequence = uint64(state.sequence + 1)
					chunk.StartSample = state.bytes / 2
					chunk.EndSample = chunk.StartSample + int64(len(chunk.Audio))/2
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
