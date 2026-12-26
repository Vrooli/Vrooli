// Package sttcapacity reports STT transcription activity to the platform
// capacity broker (plan §7 Phase 7 audio-tools adopter).
//
// audio-tools holds NO VRAM capacity claim of its own — the backing STT
// resource (kyutai-stt) declares and holds the claim, so audio-tools never
// double-reserves. What audio-tools uniquely knows is *when a transcription
// session is in flight*, which the model-server cannot report for itself. This
// package bridges that: at the start of a streaming session on a local-resource
// engine it marks the resource's claim activity=active (which protects it from
// idle reclaim per plan §8.3), and at session end marks it idle again.
//
// SCOPE (activity-source contract, internal/capacity/doc.go): this reporter
// covers kyutai-stt ONLY. kyutai-stt is a websocket streaming server, so the
// CALLER (audio-tools) is the right place to bracket a whole session — the edge
// can't see session boundaries. whisper is request/response HTTP and is reported
// at its RESOURCE EDGE (a host-side proxy bracketing each /asr) so it covers the
// host dictation tool and browser clients audio-tools never sees. There is
// exactly ONE reporter per resource; whisper is deliberately NOT in scope here.
//
// It is strictly advisory and best-effort: an unavailable ledger, a resource
// with no live claim, or any ledger error is swallowed. Capacity reporting NEVER
// affects transcription.
package sttcapacity

import (
	"context"

	"github.com/vrooli/vrooli/packages/capacity/companion"
)

// allowedResources is the whitelist of backing STT resources whose capacity
// claim this reporter will ever touch. Defence-in-depth: the engine registry
// already constrains engine.Resource, this is a second guard. whisper is
// intentionally absent — it is reported at its resource edge, not caller-side
// (see the package doc and internal/capacity/doc.go activity-source contract).
var allowedResources = map[string]struct{}{
	"kyutai-stt": {},
}

// Reporter marks a backing STT resource's capacity claim active during a
// transcription session and idle afterwards. The zero/nil reporter is a no-op.
type Reporter interface {
	// Active marks the resource's active capacity claim as activity=active and
	// returns the claim id to later pass to Idle. Returns "" when there is no
	// applicable claim or anything failed (best-effort).
	Active(ctx context.Context, resource string) string
	// Idle marks the given claim activity=idle. No-op on an empty id.
	Idle(ctx context.Context, claimID string)
}

// LedgerReporter is the production Reporter. It reads and updates the resource's
// claim in the host capacity ledger in this process, through the shared
// companion's exact-claim selection, so audio-tools never shells out and never
// couples to the broker's storage internals.
type LedgerReporter struct {
	// Ledger is the host capacity ledger. nil makes every method a no-op.
	Ledger companion.Ledger
}

// NewLedgerReporter reports through the host ledger, opened on first use. A
// ledger that is unavailable makes every method a no-op.
func NewLedgerReporter() *LedgerReporter {
	return &LedgerReporter{Ledger: &companion.HostLedger{}}
}

// Active resolves the resource's active capacity claim and marks it
// activity=active, returning the claim id (or "" if none/failed).
func (r *LedgerReporter) Active(ctx context.Context, resource string) string {
	if r.Ledger == nil || resource == "" {
		return ""
	}
	if _, ok := allowedResources[resource]; !ok {
		return ""
	}
	claim, ok := companion.Reporter{Resource: resource, Ledger: r.Ledger}.ActiveClaim(ctx)
	if !ok {
		return ""
	}
	// Generation zero is the current one: the caller is the truth source for
	// its own session, so the last writer wins.
	if _, err := r.Ledger.Activity(ctx, claim.ClaimID, 0, "active"); err != nil {
		return ""
	}
	return claim.ClaimID
}

// Idle marks the given claim activity=idle (best-effort).
func (r *LedgerReporter) Idle(ctx context.Context, claimID string) {
	if r.Ledger == nil || claimID == "" {
		return
	}
	_, _ = r.Ledger.Activity(ctx, claimID, 0, "idle")
}
