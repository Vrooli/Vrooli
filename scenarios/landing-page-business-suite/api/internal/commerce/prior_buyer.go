package commerce

import (
	"context"
	"time"
)

// SubscribedBefore checks the same bundle and subscription across the
// withdrawal cutoff. The ordinary entitlement decision still runs afterward.
func (s *Service) SubscribedBefore(ctx context.Context, user, bundle string, cutoff time.Time) (bool, error) {
	var eligible bool
	source, args := s.effectiveSubscriptions(s.normalizeEmail(user), bundle, cutoff.UTC())
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(
	SELECT 1 FROM `+source+` WHERE (customer_email=$1 OR customer_id=$1)
	AND bundle_key=$2 AND created_at < $3 AND status IN ('active','trialing')
	AND (receipt_expires_ms IS NULL OR receipt_expires_ms > EXTRACT(EPOCH FROM NOW())*1000)
 )`, args...).Scan(&eligible)
	return eligible, err
}
