package shops

import (
	"context"
	"errors"
)

// BindTrial records the uploaded artifact before contacting the website.
// A later website read can then settle a lost response by exact identity.
func (l Ledger) BindTrial(ctx context.Context, key string, artifactID int64) error {
	result, err := l.DB.ExecContext(ctx, `INSERT INTO shop_trial_uploads(call_key,artifact_id)
 SELECT call_key,? FROM shop_calls WHERE call_key=? AND uncertain=2
 AND json_extract(request,'$.action')='open' AND json_extract(request,'$.audience')='first_ten'`, artifactID, key)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("trial has no matching operator decision")
	}
	return nil
}

// ConfirmTrial is called only with a validated owner reply. Repeated reads
// preserve the original receipt. A trial never marks the public shop open.
func (l Ledger) ConfirmTrial(ctx context.Context, app, profile, version string, revision, artifactID int64, state string) error {
	if state == "none" {
		return nil
	}
	if app == "" || profile == "" || version == "" || revision <= 0 || artifactID <= 0 {
		return ErrInvalid
	}
	message := "The website accepted this private trial."
	result := "small_test"
	switch state {
	case "testing", "ready":
	case "stopped":
		message = "The website stopped this private trial."
		result = "halted"
	default:
		return ErrInvalid
	}
	_, err := l.DB.ExecContext(ctx, `UPDATE shop_calls SET uncertain=0,current_state=0,
 receipt=json_set(receipt,'$.state',?,'$.message',?)
 WHERE app=? AND channel='stable' AND platform='linux' AND uncertain=2
 AND json_extract(request,'$.profile')=? AND json_extract(request,'$.audience')='first_ten'
 AND json_extract(request,'$.predecessor')=?
 AND (
 (json_extract(request,'$.action')='open' AND json_extract(request,'$.version')=?
 AND call_key IN(SELECT call_key FROM shop_trial_uploads WHERE artifact_id=?))
 OR (json_extract(request,'$.action')='halt' AND json_extract(request,'$.trial_artifact')=? AND ?='stopped'))`,
		result, message, app, profile, revision, version, artifactID, artifactID, state)
	return err
}

// HasTrial selects profiles worth asking the website about. Local history
// alone cannot establish how many installations received a limited build.
func (l Ledger) HasTrial(ctx context.Context, app, profile string) (bool, error) {
	var tracked bool
	err := l.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM shop_calls c
 JOIN shop_trial_uploads u USING(call_key)
 WHERE c.app=? AND c.shop IN ('linux','website') AND c.platform='linux' AND c.channel='stable'
 AND json_extract(c.request,'$.profile')=?)`, app, profile).Scan(&tracked)
	return tracked, err
}

// settleUnsentTrial and BindTrial compete for the same pending decision.
// The worker must bind the artifact before contacting the website. After a
// bind only an owner observation can resolve an uncertain handoff.
func (l Ledger) settleUnsentTrial(ctx context.Context, q Request) error {
	_, err := l.DB.ExecContext(ctx, `UPDATE shop_calls AS c SET uncertain=0,current_state=0,
 receipt=json_set(receipt,'$.state','refused','$.message','The release failed before the website received the trial. Check the release and try again.')
 WHERE c.uncertain=2 AND c.app=? AND c.channel=? AND json_extract(c.request,'$.profile')=?
 AND json_extract(c.request,'$.action')='open'
 AND NOT EXISTS(SELECT 1 FROM shop_trial_uploads u WHERE u.call_key=c.call_key)
 AND EXISTS(SELECT 1 FROM release_operations o JOIN releases r ON r.id=o.release_id
 WHERE o.profile_id=? AND o.idempotency_key=c.call_key AND o.status='failed'
 AND r.status='failed' AND r.profile_id=o.profile_id AND r.idempotency_key=c.call_key
 AND r.channel=c.channel AND r.release_version=json_extract(c.request,'$.version')
 AND r.readiness_review_key=json_extract(c.request,'$.approval_id'))`, q.App, q.Channel, q.Profile, q.Profile)
	return err
}
