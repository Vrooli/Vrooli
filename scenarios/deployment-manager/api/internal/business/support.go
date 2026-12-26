package business

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strings"

	"deployment-manager/shared"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

type WalkReader func(context.Context, string, string, []string) ([]shared.SupportWalk, error)

type Inbox struct {
	DB    shared.RoutedDBTX
	walks WalkReader
	shops map[string]string
}

// Accept exact catalog names and IDs, never a guess from the complaint.
func NewInbox(db shared.RoutedDBTX, catalog []ramp.Shop, walks WalkReader) Inbox {
	names := map[string]string{}
	for _, shop := range catalog {
		for _, name := range []string{shop.ID, shop.Name} {
			key := strings.ToLower(strings.TrimSpace(name))
			if id, ok := names[key]; ok && id != shop.ID {
				names[key] = ""
			} else {
				names[key] = shop.ID
			}
		}
	}
	return Inbox{DB: db, walks: walks, shops: names}
}

var InvalidLink = errors.New("choose a failed shopper check for the original app and shop on a review or request")
var errWalkReader = errors.New("shopper checks are unavailable")

func (i Inbox) shopID(name string) string {
	return i.shops[strings.ToLower(strings.TrimSpace(name))]
}

func (i Inbox) RepairChoices(ctx context.Context, app, shop string) ([]shared.SupportWalk, error) {
	app = strings.TrimSpace(app)
	id := i.shopID(shop)
	if app == "" || app == "all" || len(app) > 160 || id == "" {
		return nil, InvalidLink
	}
	if i.walks == nil {
		return nil, errWalkReader
	}
	return i.walks(ctx, app, id, nil)
}

// Read before taking a write transaction. The revision guard in Save
// ensures this is still the same pending message when the link is written.
func (i Inbox) validateLink(ctx context.Context, q Question) error {
	if q.Repair != nil || q.RepairWalkID != "" {
		return InvalidLink
	}
	if q.LinkWalkID == nil {
		return nil
	}
	var shop, kind string
	err := i.DB.QueryRowContext(ctx, `SELECT shop,kind FROM shop_questions WHERE id=? AND app=? AND revision=? AND answered=0`, q.ID, q.App, q.Revision).Scan(&shop, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return Conflict
	}
	if err != nil {
		return err
	}
	if kind != "Review" && kind != "Request" {
		return InvalidLink
	}
	id := *q.LinkWalkID
	if id == "" {
		return nil
	}
	return i.verifyFailure(ctx, q.App, i.shopID(shop), id)
}

func (i Inbox) verifyFailure(ctx context.Context, app, shop, id string) error {
	if shop == "" || len(id) > 256 || strings.TrimSpace(id) != id {
		return InvalidLink
	}
	if i.walks == nil {
		return errWalkReader
	}
	walks, err := i.walks(ctx, app, shop, []string{id})
	if err != nil {
		return err
	}
	if len(walks) != 1 || walks[0].WalkID != id || walks[0].Shop != shop {
		return InvalidLink
	}
	return nil
}

func storeLink(ctx context.Context, tx *sql.Tx, q Question) error {
	if q.LinkWalkID == nil {
		return nil
	}
	if *q.LinkWalkID == "" {
		_, err := tx.ExecContext(ctx, "DELETE FROM shop_question_walks WHERE question_id=?", q.ID)
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO shop_question_walks(question_id,walk_id) VALUES(?,?)
 ON CONFLICT(question_id) DO UPDATE SET walk_id=excluded.walk_id`, q.ID, *q.LinkWalkID)
	return err
}

// Load each original once per destination. An unreadable proof leaves
// the link visible without a verdict and cannot hide a refund deadline.
func (i Inbox) enrich(ctx context.Context, questions []Question) {
	if i.walks == nil {
		return
	}
	for key, index := range i.linkedMessages(questions) {
		ids := slices.Collect(maps.Keys(index))
		walks, err := i.walks(ctx, key.app, key.shop, ids)
		if err != nil {
			continue
		}
		for n := range walks {
			w := &walks[n]
			if w.Shop != key.shop {
				continue
			}
			for _, pos := range index[w.WalkID] {
				questions[pos].Repair = w
			}
		}
	}
}

type destination struct{ app, shop string }

func (i Inbox) linkedMessages(questions []Question) map[destination]map[string][]int {
	groups := map[destination]map[string][]int{}
	for n, q := range questions {
		if q.RepairWalkID == "" {
			continue
		}
		key := destination{q.App, i.shopID(q.Shop)}
		if key.shop == "" {
			continue
		}
		if groups[key] == nil {
			groups[key] = map[string][]int{}
		}
		groups[key][q.RepairWalkID] = append(groups[key][q.RepairWalkID], n)
	}
	return groups
}
