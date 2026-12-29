package sttchain

import (
	"context"
	"errors"
	"fmt"
	"time"

	"audio-tools/internal/ai/chains/tiered"
)

// StreamCandidates returns precedence-ordered available providers. Observation
// uses read-only local probes. A selected attested model with a mismatched
// attachment fails closed before the selector can substitute another tier.
func (c *Chain) StreamCandidates(ctx context.Context, start StreamStart, observe bool) ([]Provider, error) {
	out := make([]Provider, 0, 3)
	req := Request{BYOKKey: start.BYOKKey}
	local := c.resolveLocalEngine(start.EngineID)
	for _, slot := range tiered.Order(c.localFirst) {
		switch slot {
		case tiered.SlotLocal:
			// Resolve the engine-specific provider (Whisper vs Kyutai), then
			// use that provider's availability; the coordinator knows only
			// the unary Whisper provider.
			if native, ok := local.(*KyutaiProvider); ok && c.enableLocal && native.compositionSHA256 != "" {
				err := native.streamReadiness(ctx)
				var mismatch *StreamCompositionError
				if errors.As(err, &mismatch) {
					if len(out) == 0 {
						return nil, err
					}
					continue
				}
				if err == nil {
					out = append(out, local)
				}
				continue
			}
			if c.localEngineAvailable(ctx, local, observe) {
				if p, ok := local.(*LocalProvider); ok {
					if identity := p.whisper.svc.LiveWhisperIdentity(); identity != nil {
						local = managedWhisperTurn{Provider: local, identity: *identity}
					}
				}
				out = append(out, local)
			}
		case tiered.SlotBYOK:
			if !start.LocalOnly && c.byok != nil && c.Eligible(ctx, slot, req) {
				out = append(out, c.byok)
			}
		}
	}
	return out, nil
}

// LocalEngineAvailable reports whether the Local-tier engine with the given
// manifest id can serve right now (its backing resource is reachable). It backs
// the admin engine picker's per-engine availability without the handler having
// to know which resource an engine maps to — the chain owns the providers.
func (c *Chain) LocalEngineAvailable(ctx context.Context, engineID string) bool {
	return c.localEngineAvailable(ctx, c.resolveLocalEngine(engineID), false)
}

func (c *Chain) localEngineAvailable(ctx context.Context, provider Provider, observe bool) bool {
	if provider == nil || !c.enableLocal {
		return false
	}
	if observe {
		observer, ok := provider.(serviceabilityObserver)
		return ok && observer.IsServiceable(ctx)
	}
	return provider.IsAvailable(ctx)
}

// resolveLocalEngine returns the Local-tier provider that serves the given
// engine id on the streaming path. A configured engine map resolves explicit
// IDs exactly. Chains without a map expose only the default Local provider.
func (c *Chain) resolveLocalEngine(engineID string) Provider {
	if engineID != "" && len(c.localEngines) > 0 {
		return c.localEngines[engineID]
	}
	if c.local == nil {
		return nil
	}
	return c.local
}

// Stream runs a streaming transcription session through the chain.
// Tier negotiation mirrors Execute()'s precedence, filtered by
// Traits().Stream=true. When no streaming-capable tier accepts, falls
// back to buffered mode (drain chunks, run Execute on concatenated
// audio, emit synthetic Segment+Done) unless RequireStreaming is set.
// RequireStreaming is the production fail-closed boundary: native provider
// failure must be visible immediately rather than becoming an unbounded
// whole-turn buffer.
//
// The returned channel is closed after the final Done. Caller must drain.
func (c *Chain) Stream(ctx context.Context, start StreamStart, chunks <-chan AudioChunk) (<-chan StreamEvent, error) {
	req := Request{BYOKKey: start.BYOKKey}

	// attemptLocal runs the Local tier once. It returns (out, nil) on
	// success, (nil, nil) when negotiation should continue, and
	// (nil, err) when the fail-closed boundary requires an immediate
	// return. Both precedence positions share this implementation.
	attemptLocal := func() (<-chan StreamEvent, error) {
		local := c.resolveLocalEngine(start.EngineID)
		if local == nil || !c.enableLocal || !local.IsAvailable(ctx) || !local.Traits().Stream {
			return nil, nil
		}
		out, err := local.TranscribeStreaming(ctx, start, chunks)
		if err != nil {
			if start.RequireStreaming {
				return nil, fmt.Errorf("%w: local: %v", ErrStreamingUnavailable, err)
			}
			return nil, nil
		}
		if out != nil {
			return out, nil
		}
		if start.RequireStreaming {
			return nil, fmt.Errorf("%w: local returned no event channel", ErrStreamingUnavailable)
		}
		return nil, nil
	}

	for _, slot := range tiered.Order(c.localFirst) {
		var out <-chan StreamEvent
		var err error
		switch slot {
		case tiered.SlotLocal:
			out, err = attemptLocal()
		case tiered.SlotBYOK:
			if c.byok != nil {
				out, err = c.attemptRemoteStream(ctx, slot, c.byok, req, start, chunks)
			}
		}
		if out != nil || err != nil {
			return out, err
		}
	}

	if start.RequireStreaming {
		return nil, ErrStreamingUnavailable
	}

	return c.bufferedFallback(ctx, start, chunks), nil
}

// attemptRemoteStream negotiates one remote tier. It returns (out, nil) when
// the tier accepted the stream, (nil, nil) when negotiation should continue to
// the next tier, and (nil, err) when the fail-closed boundary or a terminal
// provider error requires an immediate return.
func (c *Chain) attemptRemoteStream(ctx context.Context, slot tiered.Slot, provider Provider, req Request, start StreamStart, chunks <-chan AudioChunk) (<-chan StreamEvent, error) {
	if !c.Eligible(ctx, slot, req) || !provider.Traits().Stream {
		return nil, nil
	}
	out, err := provider.TranscribeStreaming(ctx, start, chunks)
	switch {
	case err != nil:
		if start.RequireStreaming {
			return nil, fmt.Errorf("%w: %s: %v", ErrStreamingUnavailable, slot.String(), err)
		}
		// Credit exhaustion is terminal at every tier: falling through
		// would mask a billing failure as a capability failure.
		if tiered.StreamingTerminal(slot, err, ErrUnknownBYOKProvider, ErrMissingBYOKProvider, ErrInsufficientCredits) {
			return nil, err
		}
	case out != nil:
		return out, nil
	case start.RequireStreaming:
		return nil, fmt.Errorf("%w: %s returned no event channel", ErrStreamingUnavailable, slot.String())
	}
	return nil, nil
}

// bufferedFallback consumes the chunks channel, runs the unary chain on
// the concatenated audio, and emits a single Segment + Done event
// stamped FellBackToUnary=true.
func (c *Chain) bufferedFallback(ctx context.Context, start StreamStart, chunks <-chan AudioChunk) <-chan StreamEvent {
	out := make(chan StreamEvent, 4)
	go func() {
		defer close(out)
		var buf []byte
		for {
			// Prefer cancellation over queued audio. The select below handles
			// cancellation that races with a receive; this pre-check prevents a
			// ready producer from delaying cancellation across multiple chunks.
			if err := ctx.Err(); err != nil {
				out <- StreamEvent{Kind: StreamEventError, Error: err}
				out <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{
					FellBackToUnary: true,
					TerminalReason:  "canceled",
				}}
				return
			}
			select {
			case <-ctx.Done():
				out <- StreamEvent{Kind: StreamEventError, Error: ctx.Err()}
				out <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{
					FellBackToUnary: true,
					TerminalReason:  "canceled",
				}}
				return
			case ch, ok := <-chunks:
				if !ok {
					goto run
				}
				buf = append(buf, ch.Audio...)
			}
		}
	run:
		req := Request{
			Audio:                   buf,
			Language:                start.Language,
			InitialPrompt:           start.InitialPrompt,
			SkipSpeakerVerification: start.SkipSpeakerVerification,
			BYOKProvider:            start.BYOKProvider,
			BYOKKey:                 start.BYOKKey,
			UserIdentity:            start.UserIdentity,
		}
		res, err := c.Execute(ctx, req)
		if err != nil {
			out <- StreamEvent{Kind: StreamEventError, Error: err}
			out <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{FellBackToUnary: true}}
			return
		}
		out <- StreamEvent{Kind: StreamEventSegment, Segment: &SegmentEvent{
			Text:             res.Text,
			Words:            append([]TimedWord(nil), res.Words...),
			DetectedLanguage: res.DetectedLanguage,
			ProviderTier:     res.Tier,
			ProviderID:       res.ProviderID,
			ModelID:          res.ModelID,
			LatencyMs:        float64(res.Latency) / float64(time.Millisecond),
		}}
		out <- StreamEvent{Kind: StreamEventDone, Done: &DoneEvent{
			FinalText:       res.Text,
			LockedTier:      res.Tier,
			ProviderID:      res.ProviderID,
			ModelID:         res.ModelID,
			LatencyMs:       float64(res.Latency) / float64(time.Millisecond),
			FellBackToUnary: true,
		}}
	}()
	return out
}
