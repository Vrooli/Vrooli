package hub

import (
	"context"
	"errors"
)

type registeredPushSubscription struct {
	PushSubscription
	updatedAt string
	app       string
}

func (s *Service) pushSubscription(ctx context.Context, recipient, endpoint, app string) (registeredPushSubscription, error) {
	sub := registeredPushSubscription{app: app}
	err := s.db.QueryRowContext(ctx, `SELECT id, endpoint, p256dh, auth, origin, updated_at FROM push_subscriptions
		WHERE recipient_id=(SELECT id FROM recipients WHERE subject=?) AND endpoint=? AND app_scenario=?`, recipient, endpoint, app).
		Scan(&sub.ID, &sub.Endpoint, &sub.P256DH, &sub.Auth, &sub.Origin, &sub.updatedAt)
	return sub, err
}

func isSubscriptionGone(err error) bool {
	var gone SubscriptionGone
	return errors.As(err, &gone) && gone.Gone()
}

func (s *Service) sendRegisteredPush(ctx context.Context, sender PushSender, sub registeredPushSubscription, message PushMessage) (string, error) {
	provider, err := sender.Send(ctx, sub.PushSubscription, message)
	if !isSubscriptionGone(err) {
		return provider, err
	}
	// A retirement describes only the registration the provider received.
	deleted, cleanupErr := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE id=? AND updated_at=? AND app_scenario=?`, sub.ID, sub.updatedAt, sub.app)
	if cleanupErr != nil {
		return "", cleanupErr
	}
	affected, cleanupErr := deleted.RowsAffected()
	if cleanupErr != nil {
		return "", cleanupErr
	}
	if affected == 0 {
		return "", errors.New("push registration changed during delivery")
	}
	return provider, err
}
