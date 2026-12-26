package mailbox

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"vrooli-mail/internal/mailtext"
)

var ErrSemanticUnavailable = errors.New("semantic mail search unavailable")

// SemanticEmbedder must process a batch in order with a single model and must
// not retain the inputs. Its production adapter enforces local-only inference.
type SemanticEmbedder interface {
	Embed(context.Context, []string) ([][]float64, error)
}
type SemanticHit struct {
	Message CapturedMessage
	Score   float64
}
type SemanticPage struct {
	Hits []SemanticHit
	Next *MessageCursor
}
type SemanticSearch struct {
	Messages ReadService
	Embedder SemanticEmbedder
}

// Search ranks one bounded, account-authorized page. It never presents a page
// ranking as a complete mailbox search. A cursor advances through capture order,
// so scores are comparable only within each returned page.
func (s SemanticSearch) Search(ctx context.Context, account, query string, limit int, cursor *MessageCursor) (SemanticPage, error) {
	if s.Embedder == nil || strings.TrimSpace(query) == "" || len(query) > 2048 || !utf8.ValidString(query) || limit < 1 || limit > 20 {
		return SemanticPage{}, ErrSemanticUnavailable
	}
	principal, err := s.Messages.authorize(ctx, account)
	if err != nil {
		return SemanticPage{}, ErrMessageDenied
	}
	page, err := s.Messages.List(ctx, account, limit, cursor)
	if err != nil {
		return SemanticPage{}, err
	}
	texts := []string{query}
	candidates := make([]CapturedMessage, 0, len(page.Messages))
	for _, item := range page.Messages {
		text := semanticText(item)
		if text == "" {
			continue
		}
		candidates = append(candidates, item)
		texts = append(texts, text)
	}
	if len(candidates) == 0 {
		if err = s.Messages.recheck(ctx, principal, account); err != nil {
			return SemanticPage{}, err
		}
		return SemanticPage{Next: page.Next}, nil
	}
	if err = s.Messages.recheck(ctx, principal, account); err != nil {
		return SemanticPage{}, err
	}
	vectors, err := s.Embedder.Embed(ctx, texts)
	if err != nil || len(vectors) != len(texts) {
		return SemanticPage{}, ErrSemanticUnavailable
	}
	if err = s.Messages.recheck(ctx, principal, account); err != nil {
		return SemanticPage{}, err
	}
	hits := make([]SemanticHit, 0, len(candidates))
	for i, item := range candidates {
		score, ok := cosine(vectors[0], vectors[i+1])
		if !ok {
			return SemanticPage{}, ErrSemanticUnavailable
		}
		hits = append(hits, SemanticHit{Message: item, Score: score})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	return SemanticPage{Hits: hits, Next: page.Next}, nil
}

// semanticText is a bounded, untrusted retrieval projection. Attachments and
// HTML are not interpreted; no derived content is written back to the mailbox.
func semanticText(item CapturedMessage) string {
	m := item.Message
	parts := make([]string, 0, 4)
	if m.Payload != nil {
		seen := map[string]bool{}
		for _, h := range m.Payload.Headers {
			name := strings.ToLower(h.Name)
			if (name == "subject" || name == "from") && !seen[name] {
				seen[name] = true
				text := h.Value
				if decoded, ok := mailtext.DecodeHeader(text); ok {
					text = decoded
				}
				if utf8.ValidString(text) && len(text) <= 4096 {
					parts = append(parts, text)
				}
			}
		}
		if body, ok := PlainText(m.Payload); ok && utf8.ValidString(body) {
			parts = append(parts, boundedUTF8(body, 4096))
		}
	}
	if len(parts) == 0 && utf8.ValidString(m.Snippet) {
		parts = append(parts, boundedUTF8(m.Snippet, 1024))
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}
func boundedUTF8(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}
func cosine(a, b []float64) (float64, bool) {
	if len(a) == 0 || len(a) != len(b) || len(a) > 65536 {
		return 0, false
	}
	var dot, aa, bb float64
	for i, x := range a {
		y := b[i]
		if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
			return 0, false
		}
		dot += x * y
		aa += x * x
		bb += y * y
	}
	if aa == 0 || bb == 0 || math.IsInf(aa, 0) || math.IsInf(bb, 0) || math.IsInf(dot, 0) {
		return 0, false
	}
	score := dot / (math.Sqrt(aa) * math.Sqrt(bb))
	if math.IsNaN(score) || math.IsInf(score, 0) {
		return 0, false
	}
	return score, true
}
