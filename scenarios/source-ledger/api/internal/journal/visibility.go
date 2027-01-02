package journal

import "context"

type visibleEvidenceKey struct{}

// WithVisibleEvidence restricts journal reads to evidence eligible for
// ordinary use. Authorized audit callers can read the immutable originals.
func WithVisibleEvidence(ctx context.Context) context.Context {
	return context.WithValue(ctx, visibleEvidenceKey{}, true)
}

func visibleEvidence(ctx context.Context) bool {
	visible, _ := ctx.Value(visibleEvidenceKey{}).(bool)
	return visible
}
