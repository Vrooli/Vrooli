package inventory

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
	"nutrition-planner/internal/decimalx"
)

// [REQ:SYS-006]
func TestStockDraftConfirmationKeepsCurrentEvidenceAndRetriesOnce(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	reviewed := repo.(StockDraftRepository)
	now := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	original := Event{ID: "a1", LotID: "rice-lot", ItemID: "rice", Kind: Assertion, Amount: decimalx.KnownInt(2), AmountMode: AmountExact, Unit: "g", CreatedAt: now}
	if err := repo.Append(ctx, "w1", original); err != nil {
		t.Fatal(err)
	}
	newer := original
	newer.ID = "a2"
	newer.Amount = decimalx.KnownInt(7)
	newer.CreatedAt = now.Add(time.Nanosecond)
	if err := repo.Append(ctx, "w1", newer); err != nil {
		t.Fatal(err)
	}
	draft := original
	draft.ID = "draft"
	draft.Amount = decimalx.KnownInt(4)
	draft.CreatedAt = now.Add(time.Second)
	if err := reviewed.AppendStockDraft(ctx, "w1", draft, StockDraftBase{LatestEventID: original.ID}); !errors.Is(err, ErrStockDraftStale) {
		t.Fatalf("changed lot allowed a stale draft: %v", err)
	}
	newLot := draft
	newLot.ID, newLot.LotID = "additional-assertion", "additional-lot"
	if err := reviewed.AppendStockDraft(ctx, "w1", newLot, StockDraftBase{MatchingEventIDs: []string{original.ID}}); !errors.Is(err, ErrStockDraftStale) {
		t.Fatalf("changed ingredient allowed a stale new lot: %v", err)
	}
	for range 2 {
		if err := reviewed.AppendStockDraft(ctx, "w1", draft, StockDraftBase{LatestEventID: newer.ID}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := repo.List(ctx, "w1")
	if err != nil || len(events) != 3 || events[2].ID != draft.ID || events[2].Amount.String() != "4" {
		t.Fatalf("stock draft must add one event: events=%+v err=%v", events, err)
	}
}

func TestSQLiteInventoryEventsAreWorkspaceScopedAndIdempotent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	amount, _ := decimalx.Parse("500")
	event := Event{ID: "purchase-1", Kind: Purchase, ItemID: "rice", Amount: amount, Unit: "g", CreatedAt: time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)}
	if err := repo.Append(context.Background(), "w1", event); err != nil {
		t.Fatal(err)
	}
	if err := repo.Append(context.Background(), "w1", event); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.List(context.Background(), "w2"); err != nil {
		t.Fatal(err)
	}
	items, err := repo.List(context.Background(), "w1")
	if err != nil || len(items) != 1 || items[0].Amount.String() != "500" {
		t.Fatalf("items=%#v err=%v", items, err)
	}
	changed := event
	changed.Amount, _ = decimalx.Parse("600")
	if err := repo.Append(context.Background(), "w1", changed); err == nil {
		t.Fatal("expected idempotency conflict")
	}
}

func TestRawStockProjectionRebuildsFromPersistedLedgerAfterDatabaseReopen(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "stock.db")
	open := func() *sql.DB {
		t.Helper()
		db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(3000)")
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	events := []Event{
		{ID: "rice-count", LotID: "pantry-rice", Kind: Assertion, ItemID: "rice", Amount: decimalx.KnownInt(500), Unit: "g", CreatedAt: base},
		{ID: "rice-purchase", LotID: "rice-purchase-lot", Kind: Purchase, ItemID: "rice", Amount: decimalx.KnownInt(200), Unit: "g", CreatedAt: base.Add(time.Second)},
		{ID: "rice-cook", Kind: Preparation, ItemID: "rice", Amount: decimalx.KnownInt(100), Unit: "g", CreatedAt: base.Add(2 * time.Second)},
		{ID: "rice-waste", Kind: Waste, ItemID: "rice", Amount: decimalx.KnownInt(50), Unit: "g", CreatedAt: base.Add(3 * time.Second)},
	}
	for _, event := range events {
		if err := repo.Append(ctx, "home", event); err != nil {
			t.Fatal(err)
		}
	}
	before, err := repo.List(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	want := ProjectRawStock(before, map[string]bool{"rice": true}, false).Amount("rice", "g")
	if want.String() != "550" {
		t.Fatalf("pre-reopen stock=%s, want 550 g", want.String())
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	defer db.Close()
	after, err := NewSQLiteRepository(db).List(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	got := ProjectRawStock(after, map[string]bool{"rice": true}, false).Amount("rice", "g")
	if got.String() != want.String() || len(after) != len(events) {
		t.Fatalf("reopened projection=%s from %d events; want %s from %d events", got.String(), len(after), want.String(), len(events))
	}
}

func TestSQLiteInventoryPersistsStorageAndFreshnessEvidencePerWorkspace(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	event := Event{ID: "assert-1", LotID: "lot-spinach", Kind: Assertion, ItemID: "spinach", Amount: decimalx.Unknown, AmountMode: AmountUnknown, Storage: "fridge", BestBeforeDate: "2026-10-11", UseSoon: true, CreatedAt: time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)}
	if err := repo.Append(context.Background(), "w1", event); err != nil {
		t.Fatal(err)
	}
	got, err := repo.List(context.Background(), "w1")
	if err != nil || len(got) != 1 || got[0].Storage != "fridge" || got[0].BestBeforeDate != "2026-10-11" || !got[0].UseSoon || got[0].LotID != "lot-spinach" {
		t.Fatalf("workspace evidence=%#v err=%v", got, err)
	}
	other, err := repo.List(context.Background(), "w2")
	if err != nil || len(other) != 0 {
		t.Fatalf("cross-workspace evidence=%#v err=%v", other, err)
	}
	changed := event
	changed.Storage = "pantry"
	if err := repo.Append(context.Background(), "w1", changed); err == nil {
		t.Fatal("expected storage idempotency conflict")
	}
}

func TestSQLiteBatchPreparationConsumesRawOnceAndUndoIsIdempotent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db).(BatchRepository)
	yield, _ := decimalx.Parse("4")
	raw, _ := decimalx.Parse("800")
	batch, err := repo.PrepareBatch(context.Background(), "w1", "prep-1", "batch-1", "recipe-1", 3, yield, "serving", []Event{{ID: "prep-1:tofu", Kind: Preparation, ItemID: "tofu", Amount: raw, Unit: "g"}})
	if err != nil || batch.Available.String() != "4" {
		t.Fatalf("batch=%#v err=%v", batch, err)
	}
	portion, _ := decimalx.Parse("2")
	batch, err = repo.ConsumeBatchPortion(context.Background(), "w1", "eat-1", "batch-1", portion, "serving", "recipe-1", false)
	if err != nil || batch.Available.String() != "2" {
		t.Fatalf("portion=%#v err=%v", batch, err)
	}
	if _, err = repo.ConsumeBatchPortion(context.Background(), "w1", "eat-1", "batch-1", portion, "serving", "recipe-1", false); err != nil {
		t.Fatal(err)
	}
	batch, err = repo.ConsumeBatchPortion(context.Background(), "w1", "undo-eat-1", "batch-1", portion, "serving", "recipe-1", true)
	if err != nil || batch.Available.String() != "4" {
		t.Fatalf("undo=%#v err=%v", batch, err)
	}
	events, err := repo.List(context.Background(), "w1")
	if err != nil || len(events) != 3 {
		t.Fatalf("events=%#v err=%v", events, err)
	}
}

func TestSQLiteListBatchesReturnsMeasuredYieldPerWorkspace(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db).(BatchRepository)
	yield, _ := decimalx.Parse("3.5")
	if _, err = repo.PrepareBatch(context.Background(), "w1", "cook-yield-1", "cook-session-1", "recipe-1", 2, yield, "bowl", nil); err != nil {
		t.Fatal(err)
	}
	items, err := repo.ListBatches(context.Background(), "w1")
	if err != nil || len(items) != 1 || items[0].Yield.String() != "3.5" || items[0].Available.String() != "3.5" {
		t.Fatalf("batches=%#v err=%v", items, err)
	}
	other, err := repo.ListBatches(context.Background(), "w2")
	if err != nil || len(other) != 0 {
		t.Fatalf("workspace leaked batch: %#v err=%v", other, err)
	}
}

func TestSQLiteCorrectBatchYieldPreservesConsumedPortionsAndIsIdempotent(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db).(BatchRepository)
	yield, _ := decimalx.Parse("4")
	if _, err = repo.PrepareBatch(context.Background(), "w1", "prep", "b1", "r1", 1, yield, "bowl", nil); err != nil {
		t.Fatal(err)
	}
	one, _ := decimalx.Parse("1")
	if _, err = repo.ConsumeBatchPortion(context.Background(), "w1", "eat", "b1", one, "bowl", "r1", false); err != nil {
		t.Fatal(err)
	}
	correctedYield, _ := decimalx.Parse("5")
	corrected, err := repo.CorrectBatchYield(context.Background(), "w1", "correct-1", "b1", correctedYield, "bowl")
	if err != nil || corrected.Yield.String() != "5" || corrected.Available.String() != "4" {
		t.Fatalf("corrected batch=%#v err=%v", corrected, err)
	}
	retry, err := repo.CorrectBatchYield(context.Background(), "w1", "correct-1", "b1", correctedYield, "bowl")
	if err != nil || retry.Available.String() != "4" {
		t.Fatalf("retry changed availability: %#v err=%v", retry, err)
	}
	tooLow, _ := decimalx.Parse("0.5")
	if _, err = repo.CorrectBatchYield(context.Background(), "w1", "correct-2", "b1", tooLow, "bowl"); err == nil {
		t.Fatal("accepted yield below portions already consumed")
	}
	if _, err = repo.CorrectBatchYield(context.Background(), "w1", "correct-1", "b1", one, "bowl"); err == nil {
		t.Fatal("accepted changed payload under the same correction key")
	}
}

func TestSQLiteReceiptProposalsStageWithoutStockAndApplyOnce(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db).(ReceiptRepository)
	amount, _ := decimalx.Parse("2")
	proposal := ReceiptProposal{SourceID: "fixture", TransactionID: "tx-1", Description: "Organic rice", ItemID: "rice", Amount: amount, Unit: "kg", Price: "4.50"}
	first, err := repo.StageReceiptProposal(context.Background(), "w1", proposal)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := repo.StageReceiptProposal(context.Background(), "w1", proposal)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != retry.ID || first.EventID != retry.EventID || retry.Status != ReceiptProposalPending {
		t.Fatalf("first=%#v retry=%#v", first, retry)
	}
	events, err := NewSQLiteRepository(db).List(context.Background(), "w1")
	if err != nil || len(events) != 0 {
		t.Fatalf("staging changed events=%#v err=%v", events, err)
	}
	applied, err := repo.ApplyReceiptProposal(context.Background(), "w1", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if applied.Status != ReceiptProposalApplied {
		t.Fatalf("applied=%#v", applied)
	}
	if _, err = repo.ApplyReceiptProposal(context.Background(), "w1", first.ID); err != nil {
		t.Fatal(err)
	}
	events, err = NewSQLiteRepository(db).List(context.Background(), "w1")
	if err != nil || len(events) != 1 || events[0].Kind != Purchase || events[0].Amount.String() != "2" {
		t.Fatalf("events=%#v err=%v", events, err)
	}
	proposals, err := repo.ListReceiptProposals(context.Background(), "w1")
	if err != nil || len(proposals) != 1 || proposals[0].Status != ReceiptProposalApplied {
		t.Fatalf("proposals=%#v err=%v", proposals, err)
	}
}

func TestSQLiteReceiptProposalSeparatesTransactionsAndLines(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db).(ReceiptRepository)
	amount, _ := decimalx.Parse("1")
	base := ReceiptProposal{SourceID: "fixture", TransactionID: "tx-1", Description: "Rice", ItemID: "rice", Amount: amount, Unit: "kg"}
	a, err := repo.StageReceiptProposal(context.Background(), "w1", base)
	if err != nil {
		t.Fatal(err)
	}
	b := base
	b.TransactionID = "tx-2"
	bp, err := repo.StageReceiptProposal(context.Background(), "w1", b)
	if err != nil {
		t.Fatal(err)
	}
	c := base
	c.Description = "Beans"
	c.ItemID = "beans"
	cp, err := repo.StageReceiptProposal(context.Background(), "w1", c)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == bp.ID || a.ID == cp.ID || bp.ID == cp.ID {
		t.Fatalf("expected distinct proposal IDs: %q %q %q", a.ID, bp.ID, cp.ID)
	}
}

func TestSQLiteInventoryAssertionRoundTripsModeAndExpression(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	event := Event{ID: "qual-1", Kind: Assertion, ItemID: "rice", Amount: decimalx.Unknown, AmountMode: AmountQualitative, Expression: "Some left", CreatedAt: time.Now().UTC()}
	if err := repo.Append(context.Background(), "w1", event); err != nil {
		t.Fatal(err)
	}
	items, err := repo.List(context.Background(), "w1")
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%#v err=%v", items, err)
	}
	if items[0].AmountMode != AmountQualitative || items[0].Expression != "Some left" || !items[0].Amount.IsUnknown() {
		t.Fatalf("round trip=%#v", items[0])
	}
	changed := event
	changed.Expression = "A little left"
	if err := repo.Append(context.Background(), "w1", changed); err == nil {
		t.Fatal("expected expression idempotency conflict")
	}
}

func TestSQLiteInventoryEvidenceColumnsUpgradeLegacyEvents(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE inventory_events (workspace_id TEXT NOT NULL,event_id TEXT NOT NULL,kind TEXT NOT NULL,item_id TEXT NOT NULL DEFAULT '',batch_id TEXT NOT NULL DEFAULT '',amount TEXT NOT NULL,unit TEXT NOT NULL,recipe_id TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL,PRIMARY KEY(workspace_id,event_id))`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO inventory_events(workspace_id,event_id,kind,item_id,amount,unit,created_at) VALUES('w1','old-row','purchase','rice','3','bags','2026-10-08T12:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db)
	if err := repo.Append(context.Background(), "w1", Event{ID: "legacy-safe", LotID: "lot-rice", Kind: Assertion, ItemID: "rice", Amount: decimalx.Unknown, AmountMode: AmountUnknown, Storage: "pantry", BestBeforeDate: "2026-10-11", UseSoon: true, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	items, err := repo.List(context.Background(), "w1")
	if err != nil || len(items) != 2 {
		t.Fatalf("legacy rows=%#v err=%v", items, err)
	}
	if items[0].ID != "old-row" || items[0].AmountMode != AmountExact || items[0].Storage != "" || items[0].BestBeforeDate != "" || items[0].UseSoon || items[0].LotID != "" {
		t.Fatalf("legacy evidence defaults changed: %#v", items[0])
	}
	if items[1].ID != "legacy-safe" || items[1].Storage != "pantry" || items[1].BestBeforeDate != "2026-10-11" || !items[1].UseSoon || items[1].LotID != "lot-rice" {
		t.Fatalf("new evidence after migration=%#v", items[1])
	}
}

func TestPreparationRollsBackAllRawEventsWhenOneRequirementFails(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := NewSQLiteRepository(db)
	batches := repo.(BatchRepository)
	raw := []Event{
		{ItemID: "rice", Amount: decimalx.KnownInt(200), Unit: "g"},
		{ItemID: "beans", Amount: decimalx.KnownInt(100)},
	}
	if _, err := batches.PrepareBatch(ctx, "w1", "prep", "batch", "meal", 1, decimalx.KnownInt(4), "serving", raw); err == nil {
		t.Fatal("accepted an ingredient without a unit")
	}
	events, err := repo.List(ctx, "w1")
	if err != nil || len(events) != 0 {
		t.Fatalf("preparation failed but left raw-stock events: %+v, %v", events, err)
	}
	raw[1].Unit = "g"
	for range 2 {
		if _, err := batches.PrepareBatch(ctx, "w1", "prep", "batch", "meal", 1, decimalx.KnownInt(4), "serving", raw); err != nil {
			t.Fatal(err)
		}
	}
	events, err = repo.List(ctx, "w1")
	if err != nil || len(events) != 2 {
		t.Fatalf("one successful preparation should consume two ingredients exactly once: %+v, %v", events, err)
	}
}

func TestConcurrentPortionRetryAppliesStockOnce(t *testing.T) {
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/stock.db?_pragma=busy_timeout(3000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := NewSQLiteRepository(db)
	batches := repo.(BatchRepository)
	if _, err := batches.PrepareBatch(ctx, "w", "cook", "batch", "recipe", 1, decimalx.KnownInt(3), "serving", nil); err != nil {
		t.Fatal(err)
	}
	errors := make(chan error, 4)
	for range 4 {
		go func() {
			_, err := batches.ConsumeBatchPortion(ctx, "w", "planned-portion", "batch", decimalx.KnownInt(1), "serving", "recipe", false)
			errors <- err
		}()
	}
	for range 4 {
		if err := <-errors; err != nil {
			t.Fatal(err)
		}
	}
	saved, err := batches.ListBatches(ctx, "w")
	events, eventsErr := repo.List(ctx, "w")
	if err != nil || eventsErr != nil || len(saved) != 1 || saved[0].Available.String() != "2" || len(events) != 1 {
		t.Fatalf("retried portion applied more than once: batches=%+v events=%+v errors=%v %v", saved, events, err, eventsErr)
	}
}
