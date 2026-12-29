// Package shops owns the ordered record of attempts to change a shop.
// A committed reservation survives a timeout or process exit. It must be
// reconciled by observation before any new external effect is admitted.
package shops

import (
	"context"
	"database/sql"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"fmt"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"slices"
	"strings"
	"time"
)

var ErrConflict = errors.New("this key already identifies another call")
var ErrUnresolved = fmt.Errorf("check the previous change before trying again: %w", ErrConflict)
var ErrInvalid = errors.New("an app, shop, platform, action and unique key are required")

type Ledger struct{ DB shared.RoutedDBTX }

func (l Ledger) Latest(ctx context.Context, app, shop, platform, channel, profile string) (*ramp.ShopReceipt, error) {
	var data string
	err := l.DB.QueryRowContext(ctx, "SELECT receipt FROM shop_calls WHERE app=? AND shop=? AND platform=? AND channel=? AND current_state=1 AND (?='' OR json_extract(request,'$.profile')=?) ORDER BY seq DESC LIMIT 1", app, shop, platform, channel, profile, profile).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var receipt ramp.ShopReceipt
	err = json.Unmarshal([]byte(data), &receipt)
	return &receipt, err
}

func (l Ledger) Call(ctx context.Context, q Request, adapter ramp.ShopAdapter) (ramp.ShopReceipt, error) {
	return l.CallTracked(ctx, q, func(ctx context.Context, q Request) (string, string, string, error) {
		state, message, err := adapter.Call(ctx, q)
		return state, message, "", err
	})
}

type TrackedCall func(context.Context, Request) (state, message, operationID string, err error)

// CallTracked binds the owner's durable job to this receipt. A private build
// has no public effect and must never replace a release or observation.
func (l Ledger) CallTracked(ctx context.Context, q Request, call TrackedCall) (ramp.ShopReceipt, error) {
	r := ramp.ShopReceipt{ShopRequest: q, At: time.Now().UTC(), State: "not_sure", Message: "Check the public copy before trying again."}

	if q.Action == "pack" {
		r.Message = "Build request unconfirmed. Check the build history before retrying."
	}
	reservation, err := reservationFor(q)
	if err != nil {
		return r, err
	}
	if q.Audience == "first_ten" {
		if err := l.settleUnsentTrial(ctx, q); err != nil {
			return r, err
		}
	}
	request, _ := json.Marshal(q)
	pending, _ := json.Marshal(r)

	result, err := l.DB.ExecContext(ctx, `INSERT INTO shop_calls(call_key,app,shop,platform,channel,request,receipt,effect,uncertain,current_state)
 VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, q.Key, q.App, q.Shop, q.Platform, q.Channel, string(request), string(pending), reservation != 0, reservation, reservation == 1)
	if err != nil {
		return r, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return r, err
	}
	if count == 0 {
		return l.replay(ctx, r, string(request))
	}
	return l.execute(ctx, r, reservation, call)
}

func reservationFor(q Request) (int, error) {
	if strings.TrimSpace(q.Key) == "" || q.App == "" || q.Platform == "" || q.Shop == "" || !slices.Contains(ramp.ShopActions[:], q.Action) {
		return 0, ErrInvalid
	}

	// Trials are independent of the public channel. They have their own
	// reservation and never become the public version on the street.
	if q.Audience == "first_ten" {
		if q.Action != "open" && q.Action != "halt" {
			return 0, ErrInvalid
		}
		return 2, nil
	}

	if slices.Contains([]string{"open", "halt", "withdraw", "restore"}, q.Action) {
		return 1, nil
	}
	return 0, nil
}

func (l Ledger) replay(ctx context.Context, r ramp.ShopReceipt, request string) (ramp.ShopReceipt, error) {
	var old, data string
	err := l.DB.QueryRowContext(ctx, "SELECT request,receipt FROM shop_calls WHERE call_key=?", r.Key).Scan(&old, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrUnresolved
	}
	if err != nil {
		return r, err
	}
	if old != request {
		return r, ErrConflict
	}
	err = json.Unmarshal([]byte(data), &r)
	return r, err
}

// A listing proves public visibility. A limited rollout or a full opening
// additionally claims availability. Each needs a separate observation.
func publicObservation(state string) bool {
	return state == "listed" || state == "partly_open" || state == "open"
}

func (l Ledger) execute(ctx context.Context, r ramp.ShopReceipt, reservation int, call TrackedCall) (ramp.ShopReceipt, error) {
	q := r.ShopRequest
	state, message, operationID, callErr := call(ctx, q)
	if callErr == nil && state != "" && (!publicObservation(state) || q.Action == "observe") {
		r.State = state
		r.Message = message
		r.OperationID = operationID
	}

	// Persist even if the caller disconnected after a successful response.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := l.DB.BeginTx(finish, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()

	if err := recordResponse(finish, tx, &r, reservation, state); err != nil {
		return r, err
	}
	if q.Action == "observe" {
		if err := reconcileProbe(finish, tx, r); err != nil {
			return r, err
		}
	}
	return r, tx.Commit()
}

func currentResponse(r ramp.ShopReceipt, reservation int, state string) bool {
	q := r.ShopRequest
	if reservation == 1 && r.State != "refused" || q.Action == "observe" && state != "refused" {
		return true
	}
	return slices.Contains([]string{"chrome", "vrooli"}, q.Shop) && slices.Contains([]string{"submit", "put", "pack"}, q.Action) && r.State != "refused" && r.State != "not_sure"
}

func recordResponse(finish context.Context, tx *sql.Tx, r *ramp.ShopReceipt, reservation int, state string) error {
	current := currentResponse(*r, reservation, state)
	q := r.ShopRequest
	data, _ := json.Marshal(r)

	if r.State != "not_sure" && r.State != "waiting" {
		reservation = 0
	}
	// The release worker may confirm its trial before Start returns. Never
	// overwrite that stronger answer with an earlier queued receipt.
	result, err := tx.ExecContext(finish, `UPDATE shop_calls SET receipt=?,uncertain=?,current_state=?
 WHERE call_key=? AND (uncertain!=0 OR effect=0)`, string(data), reservation, current, q.Key)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil {
		return err
	} else if changed == 0 {
		var saved string
		if err := tx.QueryRowContext(finish, "SELECT receipt FROM shop_calls WHERE call_key=?", q.Key).Scan(&saved); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(saved), r); err != nil {
			return err
		}
	}
	return nil
}

func reconcileProbe(finish context.Context, tx *sql.Tx, r ramp.ShopReceipt) error {
	q := r.ShopRequest
	if publicObservation(r.State) || r.State == "closed" {
		_, err := tx.ExecContext(finish, `UPDATE shop_calls SET uncertain=0 WHERE app=? AND shop=? AND platform=? AND channel=? AND uncertain=1 AND seq<(SELECT seq FROM shop_calls WHERE call_key=?) AND json_extract(request,'$.version')=? AND json_extract(request,'$.digest')=? AND json_extract(request,'$.profile')=? AND (shop NOT IN ('chrome','vrooli','dir') OR json_extract(request,'$.approval_id')=?)`, q.App, q.Shop, q.Platform, q.Channel, q.Key, q.Version, q.Digest, q.Profile, q.ApprovalID)
		if err != nil {
			return err
		}
	}
	// A probe for another file cannot hide an unanswered request, even if
	// that other file is available. Preserve the probe as history.

	_, err := tx.ExecContext(finish, `UPDATE shop_calls SET current_state=0 WHERE call_key=? AND EXISTS(SELECT 1 FROM shop_calls WHERE app=? AND shop=? AND platform=? AND channel=? AND uncertain=1 AND json_extract(request,'$.profile')=? AND (json_extract(request,'$.version')!=? OR json_extract(request,'$.digest')!=? OR (shop IN ('chrome','vrooli','dir') AND json_extract(request,'$.approval_id')!=?)))`, q.Key, q.App, q.Shop, q.Platform, q.Channel, q.Profile, q.Version, q.Digest, q.ApprovalID)

	return err
}

// AuthorizedOpen binds a background release to the exact human call that
// started it. A worker cannot turn a private upload into a public release.
func (l Ledger) AuthorizedOpen(ctx context.Context, key, profile, app, platform, version, digest, channel, review string) (Request, error) {
	var raw string
	err := l.DB.QueryRowContext(ctx, "SELECT request FROM shop_calls WHERE call_key=? AND effect=1 AND uncertain IN (1,2) AND app=? AND platform=? AND channel=? AND json_extract(receipt,'$.state') IN ('waiting','not_sure')", key, app, platform, channel).Scan(&raw)
	if err != nil {
		return Request{}, err
	}
	var q Request
	if err := json.Unmarshal([]byte(raw), &q); err != nil {
		return q, err
	}
	if q.Action != "open" || q.ApprovalID != review || q.Profile != profile || q.Version != version || strings.TrimPrefix(q.Digest, "sha256:") != strings.TrimPrefix(digest, "sha256:") || digest == "" {
		return q, errors.New("shop decision does not cover this file")
	}
	return q, nil
}

// RecordList refuses a signed list older than any release or observation
// already recorded for this site.
func (l Ledger) RecordList(ctx context.Context, site string, sequence uint64) error {
	r, err := l.DB.ExecContext(ctx, `INSERT INTO shop_list_sequences(site,sequence) VALUES(?,?) ON CONFLICT(site) DO UPDATE SET sequence=excluded.sequence WHERE excluded.sequence>=shop_list_sequences.sequence`, site, sequence)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return errors.New("older app list refused")
	}
	return nil
}

// LastTransfer includes publication and cancellation so an older submission
// cannot be reused while the store is still processing a later request.
// A status read alone cannot establish custody of the ZIP under review.
func (l Ledger) LastTransfer(ctx context.Context, q Request) (*ramp.ShopReceipt, error) {
	var raw string
	err := l.DB.QueryRowContext(ctx, `SELECT receipt FROM shop_calls
 WHERE app=? AND shop=? AND platform=? AND channel=?
 AND seq<(SELECT seq FROM shop_calls WHERE call_key=?)
 AND json_extract(request,'$.action') IN ('put','submit','open','halt','withdraw')
 AND json_extract(receipt,'$.state')!='refused'
 ORDER BY seq DESC LIMIT 1`, q.App, q.Shop, q.Platform, q.Channel, q.Key).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var result ramp.ShopReceipt
	err = json.Unmarshal([]byte(raw), &result)
	return &result, err
}

// LatestPrivateBuild follows one app, profile and exact OS across website
// views. Only Linux has a second view of the same direct download. A new
// reservation must never find itself during admission.
func (l Ledger) LatestPrivateBuild(ctx context.Context, app, profile, platform, before string) (*ramp.ShopReceipt, error) {
	var raw string
	err := l.DB.QueryRowContext(ctx, `SELECT receipt FROM shop_calls
WHERE app=? AND (shop='website' OR (shop='linux' AND platform='linux')) AND channel='stable' AND platform=?
AND json_extract(request,'$.action')='pack' AND json_extract(request,'$.profile')=?
AND json_extract(receipt,'$.state')!='refused'
AND (?='' OR seq < (SELECT seq FROM shop_calls WHERE call_key=?))
ORDER BY seq DESC LIMIT 1`, app, platform, profile, before, before).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var receipt ramp.ShopReceipt
	err = json.Unmarshal([]byte(raw), &receipt)
	return &receipt, err
}
