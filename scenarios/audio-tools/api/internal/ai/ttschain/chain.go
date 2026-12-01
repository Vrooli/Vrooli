package ttschain

import (
	"context"
	"fmt"
	"strings"

	"audio-tools/internal/ai/chains/tiered"
	"audio-tools/internal/tts"
)

// Chain composes automatic Local/BYOK and explicit hosted batch synthesis.
// Streaming remains
// capability-specific in stream.go and uses the embedded typed providers.
type Chain struct {
	*tiered.CredentialProviderChain[Request, *Result, LocalProvider, BYOKProvider, VrooliProvider]
	localFirst bool
}

type Options = tiered.CredentialOptions[Request, LocalProvider, BYOKProvider, VrooliProvider]

// LocalCacheBackends returns cache backend keys in local provider preference
// order, including any configured local failover provider.
func (c *Chain) LocalCacheBackends() []string {
	if c == nil || c.CredentialProviderChain == nil || c.Local == nil {
		return nil
	}
	return c.Local.CacheBackends()
}

// LocalProviderID returns the preferred local provider's runtime identity.
// The configured chain order is the same declaration-backed order synthesis
// uses, so status can describe Kale or another future local provider without
// hardcoding a model-specific name.
func (c *Chain) LocalProviderID() string {
	if c == nil || c.CredentialProviderChain == nil || c.Local == nil {
		return ""
	}
	return c.Local.ProviderID()
}

// BYOKAdapterConfigured reports adapter registration independently of the
// routing toggle and of request-scoped credential availability.
func (c *Chain) BYOKAdapterConfigured() bool {
	return c != nil && c.CredentialProviderChain != nil && c.BYOK != nil && c.BYOK.AdapterConfigured()
}

func NewChain(opts Options) *Chain {
	if opts.Redact == nil {
		opts.Redact = func(req Request) []string {
			return tiered.RequestCredentialValues(req.BYOKKey, req.LPBSToken)
		}
	}
	return &Chain{CredentialProviderChain: tiered.NewCredentialProviderChain(opts,
		(*LocalProvider).Synthesize, (*LocalProvider).IsAvailable,
		(*BYOKProvider).Synthesize, (*BYOKProvider).IsAvailable,
		(*VrooliProvider).Synthesize, (*VrooliProvider).IsAvailable,
		func(req Request) bool { return req.BYOKKey != "" }, func(req Request) bool { return req.HostedBatch && req.OperationID != "" && req.LPBSToken != "" },
		ErrUnknownBYOKProvider, ErrMissingBYOKProvider, ErrInsufficientCredits, ErrAllProvidersFailed, "tts"), localFirst: opts.LocalFirst}
}

func (c *Chain) Execute(ctx context.Context, req Request) (*Result, error) {
	if req.LocalOnly || strings.HasPrefix(req.Voice, tts.LocalPresetPrefix) {
		if req.HostedBatch {
			return nil, ErrUnknownCanonicalVoice
		}
		if c == nil || c.CredentialProviderChain == nil || c.Coordinator == nil || !c.Enabled(tiered.SlotLocal) {
			return nil, fmt.Errorf("%w: local speech is disabled", tts.ErrUnavailable)
		}
		return c.Local.Synthesize(ctx, req)
	}
	if req.HostedBatch {
		if !c.Eligible(ctx, tiered.SlotVrooli, req) {
			return nil, ErrHostedBatchUnavailable
		}
		return c.Vrooli.Synthesize(ctx, req)
	}
	return c.Coordinator.Execute(ctx, req)
}

// LocalPresetVoices exposes the configured owner state without starting a
// resource merely because a picker was opened.
func (c *Chain) LocalPresetVoices(ctx context.Context) []tts.Voice {
	if c == nil || c.CredentialProviderChain == nil || c.Coordinator == nil || !c.Enabled(tiered.SlotLocal) {
		return nil
	}
	var voices []tts.Voice
	for _, preset := range tts.LocalPresets() {
		owner := c.Local.presetOwner(preset)
		if owner == nil {
			continue
		}
		name := preset.Name
		switch {
		case localBackendReady(ctx, owner):
			if !owner.listsPreset(ctx, preset.BackendVoice) {
				continue
			}
		case owner.canAttemptStart():
			name += " · on demand"
		default:
			continue
		}
		voices = append(voices, tts.Voice{ID: preset.ID, Name: name})
	}
	return voices
}
