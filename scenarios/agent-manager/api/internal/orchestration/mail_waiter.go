// This file adapts mail reply status into orchestration wait behavior.
package orchestration

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const ProducerMailReply = "vrooli-mail-reply"

type MailReplyStatus struct {
	Count     int64
	ExpiresAt time.Time
}
type MailReplyReader interface {
	StatusForRun(context.Context, uuid.UUID, string) (MailReplyStatus, error)
}

type mailReplyWaiter struct {
	reader   MailReplyReader
	interval time.Duration
}

func NewMailReplyWaiter(reader MailReplyReader, interval time.Duration) Waiter {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	return &mailReplyWaiter{reader: reader, interval: interval}
}
func (*mailReplyWaiter) Producer() string { return ProducerMailReply }
func (*mailReplyWaiter) Wait(context.Context, string) (string, error) {
	return "", errors.New("mail reply wait requires the parked run identity")
}
func (w *mailReplyWaiter) WaitForRun(ctx context.Context, run uuid.UUID, handle string) (string, error) {
	if w.reader == nil || run == uuid.Nil {
		return "", errors.New("mail reply wait unavailable")
	}
	// Registry handles normally provide a deadline. Keep a hard backstop even
	// for direct callers and legacy persisted handles without one.
	waitCtx, cancel := context.WithTimeout(ctx, 24*time.Hour)
	defer cancel()
	var expiry time.Time
	for {
		status, err := w.reader.StatusForRun(waitCtx, run, handle)
		if err == nil {
			if status.Count < 0 || status.ExpiresAt.IsZero() || (!expiry.IsZero() && !expiry.Equal(status.ExpiresAt)) {
				return "", errors.New("mail reply wait returned invalid status")
			}
			expiry = status.ExpiresAt
			if status.Count > 0 {
				return fmt.Sprintf("Mail captured %d possible reply/replies. Header matches are unverified; inspect the thread and approved follow-up plan.", status.Count), nil
			}
		}
		interval := w.interval
		if !expiry.IsZero() {
			remaining := time.Until(expiry)
			if remaining <= 0 {
				return "The Mail reply wait expired. Reply status and capture coverage are unknown; inspect the follow-up plan.", nil
			}
			if remaining < interval {
				interval = remaining
			}
		}
		timer := time.NewTimer(interval)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "The Mail reply wait reached its time limit. Reply status and capture coverage are unknown; inspect the follow-up plan.", nil
		case <-timer.C:
		}
		if !expiry.IsZero() && !time.Now().Before(expiry) {
			return "The Mail reply wait expired. Reply status and capture coverage are unknown; inspect the follow-up plan.", nil
		}
	}
}
