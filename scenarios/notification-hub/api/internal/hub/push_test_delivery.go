package hub

import (
	"context"
	"errors"
	"strings"
)

var ErrPushTestRateLimited = errors.New("push test rate limit reached")
var ErrPushTestSubscriptionExpired = errors.New("push provider retired this subscription")

// SendBrowserPushTest checks the exact registered Chimesail browser route.
func (s *Service) SendBrowserPushTest(ctx context.Context, recipient, endpoint string) error {
	endpoint = strings.TrimSpace(endpoint)
	if recipient == "" || endpoint == "" {
		return ErrNotFound
	}
	sub, err := s.pushSubscription(ctx, recipient, endpoint, "")
	if err != nil {
		return err
	}
	if !s.pushBudget.allowPush("browser-test:"+recipient, s.clock.Now()) {
		return ErrPushTestRateLimited
	}
	s.mu.RLock()
	push := s.push
	s.mu.RUnlock()
	_, err = s.sendRegisteredPush(ctx, push, sub, PushMessage{
		Title: "Chimesail test notification",
		Body:  "If you can see this, push reached this device.",
		Tag:   "chimesail-push-test",
		URL:   "/settings/reach",
	})
	if isSubscriptionGone(err) {
		return ErrPushTestSubscriptionExpired
	}
	return err
}
