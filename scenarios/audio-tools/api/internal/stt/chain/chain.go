package sttchain

import (
	"context"
	"errors"
	"fmt"
	"time"

	"audio-tools/internal/ai/chains/tiered"
	"audio-tools/internal/logx"

	"github.com/vrooli/api-core/schedule"
)

var (
	ErrUnaryModelUnconfigured = errors.New("sttchain: unary model is not configured")
	ErrUnaryModelUnavailable  = errors.New("sttchain: unary model is not serviceable")
	ErrLocalModelDisabled     = errors.New("sttchain: local model is disabled")
	ErrHostedBatchUnavailable = errors.New("sttchain: hosted transcription is unavailable")
)

// Chain composes automatic local/BYOK routing and explicit hosted batch
// routing. The embedded coordinator owns tier configuration and availability.
type Chain struct {
	*tiered.Coordinator[Request, *Result]

	local  *LocalProvider
	byok   *BYOKProvider
	vrooli *VrooliProvider

	// localEngines maps an sttengine manifest engine id to the Local-tier
	// provider that serves it on the STREAMING path. Whisper, Kyutai, and
	// sherpa-onnx are Local-tier engines; StreamCandidates resolves the right one from
	// StreamStart.EngineID. The UNARY path (Execute) always uses `local`
	// (Whisper) when no explicit batch model is requested. An empty streaming
	// engine ID falls back to `local`. The map is supplied by bootstrap (which owns both the
	// providers and the engine ids) so this package never imports sttengine
	// — that would cycle via egress.
	localEngines map[string]Provider
	batchModels  map[string]Provider
	enableLocal  bool
	localFirst   bool
}

// Options configures a chain.
type Options struct {
	Local  *LocalProvider
	BYOK   *BYOKProvider
	Vrooli *VrooliProvider

	// LocalEngines maps engine id -> Local-tier streaming provider (e.g.
	// {"whisper-local": Local, "kyutai": kyutaiProvider}). Optional; when nil
	// the streaming path uses Local for every engine id. The map values for
	// batch-only engines may point at the same *LocalProvider as Local.
	// Test-only engines may also be supplied here. They are never selectable
	// from the production manifest; the transport must independently gate the
	// request before putting their engine id into StreamStart.
	LocalEngines map[string]Provider
	// BatchModels maps explicit unary model ids to batch-capable providers.
	BatchModels map[string]Provider

	EnableLocal  bool
	EnableBYOK   bool
	EnableVrooli bool
	// LocalFirst selects Local -> BYOK for production speech
	// routing. It is explicit so test and evaluation chains can retain their
	// historical order when needed.
	LocalFirst bool

	AvailTTLByOK   time.Duration
	AvailTTLVrooli time.Duration

	Clock schedule.Clock

	// Logx, when set, receives a structured `event=tier_fallback` line
	// each time a request is served from a tier other than the first-
	// priority tier. Nil disables the chain-level log; per-request
	// callbacks attached via tiered.WithOnFallback still fire.
	Logx logx.Logger

	// Redact names the per-request credential values scrubbed from
	// fallback reasons before they are logged or returned. Nil uses the
	// chain defaults (BYOK key and LPBS token).
	Redact func(req Request) []string
}

func NewChain(opts Options) *Chain {
	if opts.Redact == nil {
		opts.Redact = func(req Request) []string {
			return tiered.RequestCredentialValues(req.BYOKKey, req.LPBSToken)
		}
	}
	c := &Chain{
		local:        opts.Local,
		byok:         opts.BYOK,
		vrooli:       opts.Vrooli,
		localEngines: opts.LocalEngines,
		batchModels:  opts.BatchModels,
		enableLocal:  opts.EnableLocal,
		localFirst:   opts.LocalFirst,
	}
	c.Coordinator = tiered.NewCredentialChain(tiered.CredentialSet[Request, *Result]{
		BYOK:    tiered.TierFor(c.byok, (*BYOKProvider).Transcribe, (*BYOKProvider).IsAvailable),
		Vrooli:  tiered.TierFor(c.vrooli, (*VrooliProvider).Transcribe, (*VrooliProvider).IsAvailable),
		Local:   tiered.TierFor(c.local, (*LocalProvider).Transcribe, (*LocalProvider).IsAvailable),
		HasBYOK: func(req Request) bool { return req.BYOKKey != "" },
		HasVrooli: func(req Request) bool {
			return req.HostedBatch && req.OperationID != "" && req.LPBSToken != ""
		},
		UnknownBYOK: ErrUnknownBYOKProvider, MissingBYOK: ErrMissingBYOKProvider,
		InsufficientCredits: ErrInsufficientCredits, AllFailed: ErrAllProvidersFailed,
		Redact: opts.Redact,
	}, tiered.ChainOptions{
		EnableBYOK:   opts.EnableBYOK,
		EnableVrooli: opts.EnableVrooli,
		EnableLocal:  opts.EnableLocal,
		LocalFirst:   opts.LocalFirst,
		TTLByOK:      opts.AvailTTLByOK,
		TTLVrooli:    opts.AvailTTLVrooli,
		Clock:        opts.Clock,
		OnFallback:   tiered.FallbackLogger("stt", opts.Logx),
	})
	return c
}

// Execute pins explicit hosted requests and local model selections.
// Automatic routing retains the existing Local/BYOK order.
func (c *Chain) Execute(ctx context.Context, req Request) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.HostedBatch {
		eligible := c.Eligible(ctx, tiered.SlotVrooli, req)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !eligible {
			return nil, ErrHostedBatchUnavailable
		}
		return c.vrooli.Transcribe(ctx, req)
	}
	if req.Model == "" {
		return c.Coordinator.Execute(ctx, req)
	}
	if !c.enableLocal {
		return nil, fmt.Errorf("%w: %q", ErrLocalModelDisabled, req.Model)
	}
	provider := c.batchProvider(req.Model)
	if provider == nil {
		return nil, fmt.Errorf("%w: %q", ErrUnaryModelUnconfigured, req.Model)
	}
	// A readiness probe can block on worker startup. Cancellation wins
	// over either outcome before we report an outage or submit audio.
	available := provider.IsAvailable(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !available {
		return nil, fmt.Errorf("%w: %q", ErrUnaryModelUnavailable, req.Model)
	}
	return provider.Transcribe(ctx, req)
}

// Whisper can restart with a different model while this chain is alive.
// Keep static adapter bindings separate from the worker's current selection.
func (c *Chain) batchProvider(id string) Provider {
	if provider := c.batchModels[id]; provider != nil {
		return provider
	}
	if c.local.acceptsModel(id) {
		return c.local
	}
	return nil
}

// SupportsLocalBatchModel checks the binding without running inference.
func (c *Chain) SupportsLocalBatchModel(id string) bool {
	return c != nil && c.enableLocal && c.batchProvider(id) != nil
}

func (c *Chain) DefaultLocalBatchModel() string {
	if c == nil || c.local == nil {
		return ""
	}
	return c.local.Model()
}
