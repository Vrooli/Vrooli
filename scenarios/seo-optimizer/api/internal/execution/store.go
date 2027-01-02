package execution

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"seo-optimizer-api/internal/workspace"
	"slices"
	"time"
)

func Active(ctx context.Context, tx *sql.Tx, p workspace.Project) (bool, error) {
	var ok bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM seo_batches WHERE workspace_id=$1 AND project_id=$2 AND state IN ('queued','running','stopping','reconciling'))`, p.WorkspaceID, p.ID).Scan(&ok)
	return ok, err
}

// Scope is valid only for the lifetime of a locked workspace transaction.
type Scope struct {
	Tx      *sql.Tx
	Project workspace.Project
	Actor   string
}

func (s Scope) SaveReview(ctx context.Context, r Review) error {
	data, e := json.Marshal(r)
	if e != nil {
		return e
	}
	_, e = s.Tx.ExecContext(ctx, `INSERT INTO seo_reviews(workspace_id,project_id,actor,id,revision,expires_at,brief) VALUES($1,$2,$3,$4,$5,$6,$7)`, s.Project.WorkspaceID, s.Project.ID, s.Actor, r.ReviewID, r.Revision, r.ExpiresAt, data)
	return e
}

type Lease struct {
	Batch
	Review  Review
	Attempt int64
	Busy    bool
	count   int
}

func (s Scope) Load(ctx context.Context, id string) (Lease, error) {
	var receipt, brief []byte
	var l Lease
	if id != "latest" && uuid.Validate(id) != nil {
		return l, sql.ErrNoRows
	}
	e := s.Tx.QueryRowContext(ctx, `SELECT b.receipt,r.brief,b.attempt,COALESCE(b.leased_until>now(),false)
 FROM seo_batches b JOIN seo_reviews r ON (b.workspace_id,b.project_id,b.actor,b.review_id)=(r.workspace_id,r.project_id,r.actor,r.id)
 WHERE b.workspace_id=$1 AND b.project_id=$2 AND b.actor=$3 AND ($4='latest' OR b.id::text=$4)
 ORDER BY b.created_at DESC LIMIT 1 FOR UPDATE OF b`, s.Project.WorkspaceID, s.Project.ID, s.Actor, id).Scan(&receipt, &brief, &l.Attempt, &l.Busy)
	if e == nil {
		e = json.Unmarshal(receipt, &l.Batch)
	}
	if e == nil {
		e = json.Unmarshal(brief, &l.Review)
	}
	l.count = len(l.Events)
	return l, e
}
func (s Scope) Reserve(ctx context.Context, start Start) (Lease, bool, error) {
	var l Lease
	if uuid.Validate(start.ReviewID) != nil || len(start.RequestID) < 1 || len(start.RequestID) > 128 {
		return l, false, ErrConflict
	}
	slices.Sort(start.Effects)
	input, _ := json.Marshal(start)
	digest := Digest(input)
	var id, prior string
	e := s.Tx.QueryRowContext(ctx, `SELECT id,request_digest FROM seo_batches WHERE workspace_id=$1 AND project_id=$2 AND actor=$3 AND request_key=$4`, s.Project.WorkspaceID, s.Project.ID, s.Actor, start.RequestID).Scan(&id, &prior)
	if e == nil {
		if digest != prior {
			return l, false, ErrConflict
		}
		l, e = s.Load(ctx, id)
		return l, false, e
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return l, false, e
	}
	if active, e := Active(ctx, s.Tx, s.Project); e != nil {
		return l, false, e
	} else if active {
		return l, false, workspace.ErrActive
	}
	// workspace.Begin already owns the project lock. Reviews are immutable.
	// The unique review constraint on batches fences a duplicate reservation.
	var data []byte
	e = s.Tx.QueryRowContext(ctx, `SELECT r.brief FROM seo_reviews r WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.actor=$3 AND r.id=$4 AND r.expires_at>now()
 AND NOT EXISTS (SELECT FROM seo_batches b WHERE b.workspace_id=$1 AND b.project_id=$2 AND b.actor=$3 AND b.review_id=$4)`, s.Project.WorkspaceID, s.Project.ID, s.Actor, start.ReviewID).Scan(&data)
	if errors.Is(e, sql.ErrNoRows) {
		return l, false, ErrConflict
	}
	if e != nil {
		return l, false, e
	}
	if e = json.Unmarshal(data, &l.Review); e != nil {
		return l, false, e
	}
	if e = start.Validate(l.Review, s.Project.Revision); e != nil {
		return l, false, e
	}
	l.Batch = Batch{BatchID: uuid.NewString(), ProjectID: s.Project.ID, State: "queued", Effects: start.Effects, ExpiresAt: time.Now().UTC().Add(10 * time.Minute)}
	for _, t := range l.Review.Tasks {
		l.Items = append(l.Items, Item{ID: t.ID, Title: t.Title, State: "queued", Detail: "Waiting to start."})
	}
	if l.Has("patch") {
		l.Candidate = l.Review.Candidate
	}
	l.Record("queued", "", "Review accepted. Live changes and spending are disabled.")
	if l.Has("agent") {
		l.OwnerState = "dispatching"
		l.Record("queued", "", "Requesting protected investigation.")
	}
	_, e = s.Tx.ExecContext(ctx, `INSERT INTO seo_batches(workspace_id,project_id,actor,id,review_id,request_key,request_digest,state,receipt)
 VALUES($1,$2,$3,$4,$5,$6,$7,'queued','{}')`, s.Project.WorkspaceID, s.Project.ID, s.Actor, l.BatchID, start.ReviewID, start.RequestID, digest)
	if e == nil {
		e = s.Save(ctx, &l, true)
	}
	return l, true, e
}

// A claim and all its new events commit together. An expired worker can
// never overwrite a later claim or a stop.
func (s Scope) Save(ctx context.Context, l *Lease, claim bool) error {
	receipt, e := json.Marshal(l.Batch)
	if e != nil {
		return e
	}
	e = s.Tx.QueryRowContext(ctx, `UPDATE seo_batches SET receipt=$5,state=$6,attempt=attempt+1,leased_until=CASE WHEN $7 THEN now()+interval '60 seconds' ELSE NULL END
 WHERE workspace_id=$1 AND project_id=$2 AND actor=$3 AND id=$4 AND attempt=$8 RETURNING attempt`, s.Project.WorkspaceID, s.Project.ID, s.Actor, l.BatchID, receipt, l.State, claim, l.Attempt).Scan(&l.Attempt)
	if e != nil {
		return e
	}
	for _, ev := range l.Events[l.count:] {
		_, e = s.Tx.ExecContext(ctx, `INSERT INTO seo_batch_events(workspace_id,project_id,actor,batch_id,sequence,state,item_id,message,observed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, s.Project.WorkspaceID, s.Project.ID, s.Actor, l.BatchID, ev.Sequence, ev.State, ev.ItemID, ev.Message, ev.At)
		if e != nil {
			return e
		}
	}
	l.count = len(l.Events)
	return nil
}

// Recent reads completed and active receipts without reclaiming a worker or
// contacting an external owner. Older receipts stay in the project history.
func (s Scope) Recent(ctx context.Context) ([]Batch, error) {
	rows, err := s.Tx.QueryContext(ctx, `SELECT receipt FROM seo_batches
 WHERE workspace_id=$1 AND project_id=$2 AND actor=$3 ORDER BY created_at DESC,id DESC LIMIT 20`, s.Project.WorkspaceID, s.Project.ID, s.Actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Batch{}
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var batch Batch
		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, err
		}
		result = append(result, batch)
	}
	return result, rows.Err()
}
