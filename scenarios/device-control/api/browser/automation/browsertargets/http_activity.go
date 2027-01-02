package browsertargets

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/surfaceactivity"
)

// ServeActivity follows a single agent lease. Do not extend the lease,
// retain a page, attach an agent, or acquire control on behalf of a viewer.
func (s *Service) ServeActivity(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
	var sub *surfaceactivity.Subscription
	var remaining time.Duration
	err := s.withReady(req.Context(), owner, id, func(target *runtimeTarget) error {
		claim := target.claim
		now := s.now()
		if !claim.active(now) || claim.run == nil {
			return ErrLease
		}
		remaining = claim.expires.Sub(now)
		sub = claim.activity.Subscribe()
		if sub == nil {
			return ErrUnavailable
		}
		return nil
	})
	if err != nil {
		writeError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), remaining)
	defer cancel()
	sub.ServeHTTP(w, req.WithContext(ctx))
}
