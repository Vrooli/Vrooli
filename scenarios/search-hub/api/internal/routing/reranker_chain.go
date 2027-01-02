package routing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	aisearch "github.com/vrooli/ai-go/search"
	"github.com/vrooli/api-core/discovery"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

// SharedReranker adapts the shared ai-go/search reranker chain to Search Hub's
// local routing.Reranker seam. Search Hub owns the fusion semantics for
// provider hits; AI Gateway owns LLM role execution and resource policy.
type SharedReranker struct {
	chain aisearch.Reranker
}

var _ Reranker = (*SharedReranker)(nil)

// NewDefaultRerankerChain builds the production rerankers: TEI cross-encoder
// and Ollama LLM fallback. CPU lexical reranking is not admitted and is not
// part of the production chain.
func NewDefaultRerankerChain() *SharedReranker {
	shared := aisearch.NewRerankerChain(
		aisearch.NewCrossEncoderReranker("", ""),
		newGatewayLLMReranker(
			func(ctx context.Context) (string, error) {
				return discovery.ResolveScenarioURLDefault(ctx, "ai-gateway")
			},
			&http.Client{Timeout: 90 * time.Second},
		),
	)
	return &SharedReranker{chain: shared}
}

// NewSharedReranker adapts a shared reranker implementation. Tests inject a
// fake aisearch.Reranker; production passes *aisearch.RerankerChain.
func NewSharedReranker(chain aisearch.Reranker) *SharedReranker {
	return &SharedReranker{chain: chain}
}

type rerankPolicy struct {
	preference               string
	crossTimeout, llmTimeout time.Duration
}

// runReranker returns the leg that actually answered. Looking up the active
// model after the call can start another probe or report a different leg.
func runReranker(ctx context.Context, r Reranker, query string, candidates []*routingv1.SearchHit, policy rerankPolicy) ([]*routingv1.SearchHit, string, error) {
	if shared, ok := r.(*SharedReranker); ok {
		return shared.rank(ctx, query, candidates, policy)
	}
	hits, err := r.Rerank(ctx, query, candidates)
	return hits, "", err
}

func (r *SharedReranker) Rerank(ctx context.Context, query string, candidates []*routingv1.SearchHit) ([]*routingv1.SearchHit, error) {
	hits, _, err := r.rank(ctx, query, candidates, rerankPolicy{preference: aisearch.RerankPreferenceCrossEncoderPreferred})
	return hits, err
}

func (r *SharedReranker) rank(ctx context.Context, query string, candidates []*routingv1.SearchHit, policy rerankPolicy) ([]*routingv1.SearchHit, string, error) {
	if r == nil || r.chain == nil || strings.TrimSpace(query) == "" || len(candidates) == 0 {
		return nil, "", errors.New("reranking requires a model, query and candidates")
	}
	active := r.chain
	chain, selectable := active.(*aisearch.RerankerChain)
	if selectable {
		active = chain.ActiveWithPreference(ctx, policy.preference)
	}
	required := policy.preference == aisearch.RerankPreferenceCrossEncoderRequired
	if active == nil || (required && !strings.HasPrefix(active.Name(), "cross")) {
		return nil, "", errors.New("reranker chain unavailable")
	}
	shared := make([]aisearch.RerankCandidate, len(candidates))
	for i, h := range candidates {
		shared[i] = aisearch.RerankCandidate{ID: rerankCandidateKey(i, h.GetId()), Text: rerankCandidateText(h)}
	}
	call := func(leg aisearch.Reranker) ([]aisearch.RerankScore, error) {
		timeout := policy.crossTimeout
		if strings.HasPrefix(leg.Name(), "llm:") {
			timeout = policy.llmTimeout
		}
		callCtx := ctx
		if timeout > 0 {
			var cancel context.CancelFunc
			callCtx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		if err := callCtx.Err(); err != nil {
			return nil, err
		}
		scores, err := leg.Rerank(callCtx, query, shared)
		if callCtx.Err() != nil {
			return nil, callCtx.Err()
		}
		return scores, err
	}
	scores, err := call(active)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && !required && selectable {
		if alternate := chain.ActiveUncached(ctx); alternate != nil && alternate.Name() != active.Name() {
			active = alternate
			scores, err = call(active)
		}
	}
	if err != nil {
		return nil, "", err
	}
	if len(scores) == 0 {
		return nil, "", errors.New("reranker chain unavailable")
	}
	ranked, err := applySharedRerank(candidates, shared, scores)
	return ranked, active.Name(), err
}

// Available reports whether any shared chain leg is reachable.
func (r *SharedReranker) Available(ctx context.Context) bool {
	return r != nil && r.chain != nil && r.chain.Available(ctx)
}

// ActiveName returns the shared chain's active leg name when exposed.
func (r *SharedReranker) ActiveName(ctx context.Context) string {
	if r == nil || r.chain == nil {
		return "none"
	}
	if chain, ok := r.chain.(*aisearch.RerankerChain); ok {
		return chain.ActiveName(ctx)
	}
	if r.chain.Available(ctx) {
		return r.chain.Name()
	}
	return "none"
}

func rerankCandidateText(h *routingv1.SearchHit) string {
	var parts []string
	if typ := strings.TrimSpace(h.GetType()); typ != "" {
		parts = append(parts, "type: "+typ)
	}
	title := strings.TrimSpace(h.GetTitle())
	if title == "" {
		title = strings.TrimSpace(h.GetId())
	}
	if title != "" {
		parts = append(parts, "title: "+title)
	}
	if path := strings.TrimSpace(h.GetPath()); path != "" && path != title {
		parts = append(parts, "path: "+path)
	}
	if snippet := truncateForErr(h.GetSnippet()); snippet != "" {
		parts = append(parts, "snippet: "+snippet)
	}
	return strings.Join(parts, "\n")
}

var errInvalidRerankScores = errors.New("reranker returned duplicate, foreign or invalid scores")

// The LLM may omit candidates. Keep them after scored hits and reject malformed
// output before publishing any score into the provider groups.
func applySharedRerank(candidates []*routingv1.SearchHit, shared []aisearch.RerankCandidate, scores []aisearch.RerankScore) ([]*routingv1.SearchHit, error) {
	positions := make(map[string]int, len(shared))
	for i, candidate := range shared {
		positions[candidate.ID] = i
	}
	values := make([]float64, len(candidates))
	for _, s := range scores {
		i, ok := positions[s.ID]
		if !ok || math.IsNaN(s.Score) || s.Score < 0 || s.Score > 1 {
			return nil, errInvalidRerankScores
		}
		delete(positions, s.ID)
		values[i] = s.Score
	}
	if len(positions) == 0 {
		return applyRerank(candidates, values), nil
	}
	// A zero from the model is distinct from an omitted score.
	ranked := make([]*routingv1.SearchHit, len(candidates))
	scored, omitted := 0, len(scores)
	for i, hit := range candidates {
		hit.RerankScore = values[i]
		if _, missing := positions[shared[i].ID]; missing {
			ranked[omitted] = hit
			omitted++
		} else {
			ranked[scored] = hit
			scored++
		}
	}
	sortRerankedHits(ranked[:scored])
	sortRerankedHits(ranked[scored:])
	return ranked, nil
}

// rerankCandidateKey is intentionally positional. A provider may return
// several passages whose document id is the same, and the reranker score is a
// judgment for one candidate passage, not for the document-id string. The
// position makes the adapter's contract one-to-one without changing the
// shared ai-go/search score type or leaking provider-specific identity into
// that package.
func rerankCandidateKey(index int, id string) string {
	return fmt.Sprintf("candidate:%d:%s", index, id)
}
