package business

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/eventbus"
)

type Publisher interface {
	PublishDomainEvent(context.Context, eventbus.DomainEvent) error
}

// Store a stable event seed with the question. The event bus derives the
// event ID from the complete seed. Retries after an uncertain handoff or a
// binary upgrade must reproduce it, including the original occurrence time.
func queueRefund(ctx context.Context, tx *sql.Tx, id int64, q Question) error {
	due, err := time.Parse(time.RFC3339, q.Due)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("refund-%x", sha256.Sum256([]byte(fmt.Sprintf("%q/%q/%q", q.App, q.Shop, q.Key))))
	label := strings.Join(strings.Fields(q.App+" · "+q.Shop), " ")
	event := eventbus.DomainEvent{
		Source: "deployment-manager", EventType: "deployment_manager.refund.notification.v1", Occurred: time.Now().UTC(),
		Payload: map[string]any{
			"title":    "Refund question needs a reply",
			"body":     label + "\nReply by " + due.UTC().Format("2 Jan 2006, 15:04 UTC") + ". Open People to review the draft.",
			"category": "refund-questions", "urgency": "high", "sensitivity": "private",
			"scope_key": q.App, "dedupe_key": key,
			"context_url": "/?page=people&app=" + url.QueryEscape(q.App),
			"correlation": map[string]any{"due": q.Due, "question": key},
		},
	}
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO shop_refund_notices(question_id,intent) VALUES(?,?)`, id, string(data))
	return err
}

// The short claim prevents concurrent sweeps from racing on the same item.
// If the process stops before acknowledgment the same event becomes eligible
// again. Answering a question suppresses pending attempts.
func (i Inbox) dispatchRefund(ctx context.Context, p Publisher, now time.Time) (bool, error) {
	if database.IsTestMode(ctx) {
		return false, nil
	}
	var id int64
	var data string
	err := i.DB.QueryRowContext(ctx, `UPDATE shop_refund_notices SET retry_at=? WHERE question_id=(
 SELECT n.question_id FROM shop_refund_notices n JOIN shop_questions q ON q.id=n.question_id
 WHERE q.answered=0 AND n.accepted_at IS NULL AND n.retry_at<=? ORDER BY q.due,q.id LIMIT 1
 ) RETURNING question_id,intent`, now.Add(time.Minute).Unix(), now.Unix()).Scan(&id, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var event eventbus.DomainEvent
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		return false, err
	}
	if err := p.PublishDomainEvent(ctx, event); err != nil {
		return false, err
	}
	_, err = i.DB.ExecContext(ctx, `UPDATE shop_refund_notices SET accepted_at=? WHERE question_id=?`, time.Now().Unix(), id)
	return true, err
}

func (i Inbox) RunRefundNotices(ctx context.Context, p Publisher, onError func(error)) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		batch, cancel := context.WithTimeout(ctx, 10*time.Second)
		for n := 0; n < 25; n++ {
			sent, err := i.dispatchRefund(batch, p, time.Now())
			if err != nil {
				if ctx.Err() == nil {
					onError(err)
				}
				break
			}
			if !sent {
				break
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
