package requests

import (
	"context"
	"encoding/json"
	"time"

	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/apps"
	"personal-planner/internal/calendar"
	"personal-planner/internal/placement"
	"personal-planner/internal/placement/autoplace"
	"personal-planner/internal/work"
)

// Contributor joins time requests to every placement pass: requests that
// need the owner become flexible work items, the others are placed beside
// them, and every view whose answer changed advances its revision so the
// app's next pull sees it.
type Contributor struct {
	Clock schedule.Clock
	// Reminds decides each placed request's PlannerReminds (and so its
	// revision when that answer changes).
	Reminds Reminds
}

var _ autoplace.Contributor = Contributor{}

// Sync keeps one work item per needs-me request the planner should place,
// and lets work go when its request is withdrawn, declined, turned off or
// waiting for the owner.
func (c Contributor) Sync(ctx context.Context, pass *autoplace.Pass) error {
	rows, err := loadRows(ctx, pass.Tx, `WHERE r.needs_me=1`)
	if err != nil {
		return err
	}
	policies, err := readPolicies(ctx, pass.Tx)
	if err != nil {
		return err
	}
	// Origin work commands run only in the pass's transaction.
	store := work.NewStore(nil, c.Clock, work.StoreOptions{})
	items, err := work.OriginWorkItems(ctx, pass.Tx, originRefs(rows))
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.state(policies) != stateActiveRow {
			if err := store.CloseOriginWorkTx(ctx, pass.Tx, r.originRef()); err != nil {
				return err
			}
			// A later yes or new revision starts fresh work.
			if r.syncedRevision != "" {
				if _, err := pass.Tx.ExecContext(ctx, `UPDATE time_requests SET synced_revision='' WHERE id=?`, r.id); err != nil {
					return err
				}
			}
			continue
		}
		if r.syncedRevision == r.sourceRevision {
			continue
		}
		if item, ok := items[r.originRef()]; ok && r.syncedRevision == "" && item.Status != work.StatusCancelled && item.Status != work.StatusComplete {
			// Work the owner already took in before this request existed
			// (an earlier Inbox conversion) is adopted as it is.
			if err := markSynced(ctx, pass, r); err != nil {
				return err
			}
			continue
		}
		created := r.syncedRevision == ""
		app, _ := apps.Get(r.app)
		_, err := store.SyncOriginWorkTx(ctx, pass.Tx, work.OriginWork{
			OriginRef: r.originRef(), Title: r.title, Description: r.note, SourceLabel: app.DisplayName,
			DueDate: r.due, Minutes: r.lengthMinutes(), Renew: r.syncedRevision == "",
		})
		if err != nil {
			return err
		}
		if created {
			if err := applyLegacyDecision(ctx, pass, r); err != nil {
				return err
			}
		}
		if err := markSynced(ctx, pass, r); err != nil {
			return err
		}
	}
	return nil
}

func markSynced(ctx context.Context, pass *autoplace.Pass, r row) error {
	_, err := pass.Tx.ExecContext(ctx, `UPDATE time_requests SET synced_revision=? WHERE id=?`, r.sourceRevision, r.id)
	return err
}

func originRefs(rows []row) []string {
	refs := make([]string, len(rows))
	for i, r := range rows {
		refs[i] = r.originRef()
	}
	return refs
}

// Shapes gives each request's work item its earliest day, time-of-day
// bounds and preferred windows.
func (Contributor) Shapes(ctx context.Context, pass *autoplace.Pass) (map[string]autoplace.Shape, error) {
	rows, err := loadRows(ctx, pass.Tx, `WHERE r.needs_me=1 AND r.status='open'`)
	if err != nil {
		return nil, err
	}
	items, err := work.OriginWorkItems(ctx, pass.Tx, originRefs(rows))
	if err != nil {
		return nil, err
	}
	out := map[string]autoplace.Shape{}
	for _, r := range rows {
		if item, ok := items[r.originRef()]; ok {
			out[item.ID] = r.shape()
		}
	}
	return out, nil
}

func (r row) shape() autoplace.Shape {
	shape := autoplace.Shape{Earliest: r.earliest, NotBefore: r.notBefore, NotAfter: r.notAfter}
	if r.kind == "studio_review" {
		// Keep at least half the requested review, rounded up to five minutes.
		shape.MinMinutes = max(10, (r.lengthMinutes()+9)/10*5)
	}
	for _, w := range r.preferred {
		shape.Preferred = append(shape.Preferred, w.placement())
	}
	return shape
}

// Items are the requests that do not need the owner.
func (Contributor) Items(ctx context.Context, pass *autoplace.Pass) ([]placement.Item, error) {
	rows, err := loadRows(ctx, pass.Tx, `WHERE r.needs_me=0 AND r.status='open'`)
	if err != nil {
		return nil, err
	}
	policies, err := readPolicies(ctx, pass.Tx)
	if err != nil {
		return nil, err
	}
	var out []placement.Item
	for _, r := range rows {
		if r.state(policies) != stateActiveRow {
			continue
		}
		shape := r.shape()
		item := placement.Item{ID: autoplace.ContributedID(r.id), Minutes: r.lengthMinutes(), Earliest: shape.Earliest, Due: r.due,
			NotBefore: shape.NotBefore, NotAfter: shape.NotAfter, Preferred: shape.Preferred, Order: r.created.UnixNano()}
		for _, b := range r.placed {
			item.Current = append(item.Current, placement.Block{Date: b.LocalDate, Start: b.StartMinute, Minutes: b.Minutes})
		}
		out = append(out, item)
	}
	return out, nil
}

// Settle stores where requests that do not need the owner went, then
// advances the revision of every request whose view changed.
func (c Contributor) Settle(ctx context.Context, pass *autoplace.Pass) error {
	rows, err := loadRows(ctx, pass.Tx, ``)
	if err != nil {
		return err
	}
	stamp := pass.Now.UTC().Format(time.RFC3339Nano)
	for i, r := range rows {
		if r.needsMe {
			continue
		}
		var placed []Block
		outcome := ""
		if result, ok := pass.Results[autoplace.ContributedID(r.id)]; ok {
			outcome = outcomeName(result.Outcome)
			for _, b := range result.Blocks {
				placed = append(placed, Block{LocalDate: b.Date, StartMinute: b.Start, Minutes: b.Minutes})
			}
		}
		raw, err := json.Marshal(nonNilBlocks(placed))
		if err != nil {
			return err
		}
		if _, err := pass.Tx.ExecContext(ctx, `UPDATE time_requests SET placed_json=?,outcome=? WHERE id=?`, string(raw), outcome, r.id); err != nil {
			return err
		}
		rows[i].placed, rows[i].outcome = placed, outcome
	}
	views, err := composeViews(ctx, pass.Tx, rows, pass.Now, c.Reminds)
	if err != nil {
		return err
	}
	for i, view := range views {
		next := digest(view)
		if next == rows[i].digest {
			continue
		}
		revision, err := nextRevision(ctx, pass.Tx)
		if err != nil {
			return err
		}
		if _, err := pass.Tx.ExecContext(ctx, `UPDATE time_requests SET view_digest=?,revision=?,updated_at=? WHERE id=?`, next, revision, stamp, rows[i].id); err != nil {
			return err
		}
	}
	return nil
}

func outcomeName(outcome placement.Outcome) string {
	switch outcome {
	case placement.Late:
		return calendar.FlexibleLate
	case placement.Unplaced:
		return calendar.FlexibleUnplaced
	}
	return calendar.FlexiblePlaced
}

func nonNilBlocks(blocks []Block) []Block {
	if blocks == nil {
		return []Block{}
	}
	return blocks
}
