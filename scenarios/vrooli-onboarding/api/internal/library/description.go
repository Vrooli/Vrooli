package library

import (
	"context"
	"errors"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/proto"
)

type descriptionKey struct {
	id, digest string
	sequence   uint64
}

type description struct {
	ready chan struct{}
	data  []byte
	err   error
}

// inspect a single requested app. A page of 500 offers must not trigger
// 500 network requests or alter a shared inventory while it is being read.
func (l *Library) inspected(ctx context.Context, now *look, app *libraryv1.App) *libraryv1.App {
	if app.GetEligibility().GetState() != libraryv1.Availability_AVAILABILITY_NEEDS_CHECK || l.Describe == nil {
		return app
	}
	result := proto.CloneOf(app)
	offer := now.offers[app.Id]
	data, err := l.description(ctx, descriptionKey{app.Id, offer.OfferDigest, now.site.Sequence})
	if err != nil || offer.Offered == nil {
		result.Eligibility = &libraryv1.Eligibility{RequiresDesktopWindow: true, State: libraryv1.Availability_AVAILABILITY_UNVERIFIED, Reason: "This app’s signed requirements could not be verified. Check for a newer version and try again."}
		return result
	}
	release := *offer.Offered
	release.Qualified = true
	offer.Offered = &release
	offer.DesktopManifest = data
	result.Eligibility = l.desktopEligibility(ctx, now, result, offer)
	return result
}

// The setup, detail and review screens often request the same release at
// once. Coalesce those reads, retaining only verified metadata while this
// process is alive. Installation always checks the signed entry separately.
func (l *Library) description(ctx context.Context, key descriptionKey) ([]byte, error) {
	const limit = 12
	l.mu.Lock()
	if item := l.descriptions[key]; item != nil {
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-item.ready:
			return item.data, item.err
		}
	}
	if len(l.descriptions) >= limit {
		for k, item := range l.descriptions {
			select {
			case <-item.ready:
				delete(l.descriptions, k)
			default:
			}
		}
		if len(l.descriptions) >= limit {
			l.mu.Unlock()
			return nil, errors.New("app checks are busy")
		}
	}
	if l.descriptions == nil {
		l.descriptions = make(map[descriptionKey]*description)
	}
	item := &description{ready: make(chan struct{})}
	l.descriptions[key] = item
	l.mu.Unlock()
	item.data, item.err = l.Describe(ctx, key.id, key.digest, key.sequence)
	l.mu.Lock()
	if item.err != nil || len(item.data) == 0 {
		delete(l.descriptions, key)
	}
	close(item.ready)
	l.mu.Unlock()
	return item.data, item.err
}
