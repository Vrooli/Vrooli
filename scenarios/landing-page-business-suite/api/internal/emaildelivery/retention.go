package emaildelivery

import "context"

// PurgeAuthPayloads removes rendered credentials once no worker can send them.
// Unknown handoffs reconcile by provider and attempt identifiers. Keep those,
// the dedupe key and the challenge reference for late delivery events.
func PurgeAuthPayloads(ctx context.Context, db ExecStore) (int64, error) {
	result, err := db.ExecContext(ctx, `UPDATE email_outbox
 SET subject='', text_body='', html_body='', updated_at=NOW()
 WHERE purpose IN ('signin','magic_link')
 AND status IN ('accepted','failed','expired','suppressed','unknown')
 AND (subject<>'' OR text_body<>'' OR html_body<>'')`)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
