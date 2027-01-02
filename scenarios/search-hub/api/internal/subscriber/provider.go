package subscriber

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

const (
	ID = "subscriber-intelligence"
	// A relay requests origin-only execution to prevent recursive proxying.
	OriginOnlyHeader = "X-Vrooli-Subscriber-Origin-Only"
	ValidUntilHeader = "X-Vrooli-Subscriber-Valid-Until"
	capacity         = 32
)

var (
	errDenied      = errors.New("subscriber access denied")
	errExpired     = errors.New("subscriber access expired")
	errUnavailable = errors.New("subscriber provider unavailable")
	errBusy        = errors.New("subscriber provider busy")
)

type Result struct {
	Hits       []*routingv1.SearchHit
	ValidUntil time.Time
	Err        error
}

type Provider struct {
	budget time.Duration
	slots  chan struct{}
	relay  bool
	query  func(context.Context, string, int32, string) Result
}

func (p *Provider) Query(ctx context.Context, query string, limit int32, header http.Header) Result {
	if p == nil || (p.relay && header.Get(OriginOnlyHeader) == "1") {
		return Result{Err: errUnavailable}
	}
	token, err := bearer(header)
	if err != nil {
		return Result{Err: err}
	}
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	default:
		return Result{Err: errBusy}
	}
	ctx, cancel := context.WithTimeout(ctx, p.budget)
	defer cancel()
	result := p.query(ctx, query, boundedLimit(limit), token)
	if err := ctx.Err(); err != nil {
		return Result{Err: err}
	}
	return result
}

func bearer(header http.Header) (string, error) {
	values := header.Values("Authorization")
	if len(values) != 1 || len(values[0]) > 64*1024 {
		return "", errDenied
	}
	scheme, token, ok := strings.Cut(strings.TrimSpace(values[0]), " ")
	token = strings.TrimSpace(token)
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " ,\t\r\n") {
		return "", errDenied
	}
	return token, nil
}

func boundedLimit(limit int32) int32 {
	if limit <= 0 {
		return 10
	}
	return min(limit, 50)
}

// Group releases only completed results within the access lifetime. Provider
// errors deliberately expose stable public details without upstream response data.
func (r Result) Group(now time.Time, elapsed time.Duration) *routingv1.ProviderResultGroup {
	group := &routingv1.ProviderResultGroup{ProviderId: ID, LatencyMs: elapsed.Milliseconds()}
	if r.Err == nil && now.Before(r.ValidUntil) {
		group.Hits = r.Hits
		group.Count = int32(len(r.Hits))
		return group
	}
	reason, note, retryable := "unavailable", "Subscriber intelligence is temporarily unavailable.", true
	switch {
	case errors.Is(r.Err, errDenied):
		reason, note, retryable = "entitlement_required", "An eligible subscriber credential is required.", false
	case r.Err == nil || errors.Is(r.Err, errExpired):
		reason, note, retryable = "entitlement_expired", "Subscriber access expired.", false
	case errors.Is(r.Err, context.DeadlineExceeded):
		reason, note = "timeout", "Subscriber intelligence exceeded its search budget."
	case errors.Is(r.Err, errBusy):
		reason, note = "busy", "Subscriber intelligence is at capacity."
	}
	group.Degraded = true
	group.Note = note
	group.Degradations = []*routingv1.ProviderDegradation{{Reason: reason, Leg: ID, Detail: note, Retryable: retryable}}
	return group
}
