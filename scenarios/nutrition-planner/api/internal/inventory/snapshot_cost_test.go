package inventory

import (
	"context"
	"database/sql"
	"math"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"nutrition-planner/internal/decimalx"
)

func TestCheckedPreparationTotalRejectsOverflow(t *testing.T) {
	if got, err := checkedPreparationTotal(math.MaxInt32-1, 1); err != nil || got != math.MaxInt32 {
		t.Fatalf("int32 boundary = %d, %v", got, err)
	}
	if _, err := checkedPreparationTotal(math.MaxInt32, 1); err == nil {
		t.Fatal("preparation ingredient count overflow was accepted")
	}
	if _, err := checkedPreparationTotal(1, -1); err == nil {
		t.Fatal("negative unmeasured ingredient count was accepted")
	}
}

func TestSnapshotValidationRejectsIncompleteOrInconsistentEvidence(t *testing.T) {
	created := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	validEvent := Event{ID: "purchase-1", LotID: "purchase-1", ItemID: "rice", Kind: Purchase, Amount: decimalx.KnownInt(1000), Unit: "g", CreatedAt: created}
	if err := ValidateSnapshotEvent(validEvent); err != nil {
		t.Fatalf("valid stock event rejected: %v", err)
	}
	for _, event := range []Event{
		{ID: "missing-time", ItemID: "rice", Kind: Purchase, Amount: decimalx.KnownInt(1), Unit: "g"},
		{ID: "missing-item", Kind: Assertion, Amount: decimalx.KnownInt(1), Unit: "g", CreatedAt: created},
		{ID: "unknown-kind", Kind: "mystery", CreatedAt: created},
		{ID: "bad-intake", Kind: PreparedEaten, BatchID: "b", RecipeID: "r", Amount: decimalx.KnownInt(1), CreatedAt: created, Intake: &PreparedIntake{Date: "not-a-date", SlotName: "dinner", RecipeRevision: 1, MeasuredYield: decimalx.KnownInt(2)}},
	} {
		if err := ValidateSnapshotEvent(event); err == nil {
			t.Errorf("invalid event accepted: %+v", event)
		}
	}
	validBatch := Batch{ID: "batch-1", Yield: decimalx.KnownInt(4), Available: decimalx.KnownInt(2), Unit: "serving", RecipeID: "r", RecipeRevision: 2}
	if err := ValidateSnapshotBatch(validBatch); err != nil {
		t.Fatalf("valid batch rejected: %v", err)
	}
	for _, batch := range []Batch{
		{},
		{ID: "missing-recipe-revision", Yield: decimalx.KnownInt(1), Available: decimalx.KnownInt(1), Unit: "serving", RecipeID: "r"},
		{ID: "too-much", Yield: decimalx.KnownInt(1), Available: decimalx.KnownInt(2), Unit: "serving"},
		{ID: "negative", Yield: decimalx.KnownInt(1), Available: decimalx.KnownInt(-1), Unit: "serving"},
		{ID: "bad-receipt", Yield: decimalx.KnownInt(1), Available: decimalx.KnownInt(1), Unit: "serving", Preparation: &PreparationReceipt{EventID: "prep", InitialYield: decimalx.KnownInt(1), RawEventIDs: []string{"z", "a"}}},
	} {
		if err := ValidateSnapshotBatch(batch); err == nil {
			t.Errorf("invalid batch accepted: %+v", batch)
		}
	}
	proposal := ReceiptProposal{SourceID: "camera", TransactionID: "txn", LineKey: "line-1", ItemID: "rice", Amount: decimalx.KnownInt(1000), Unit: "g", Price: "4 USD", Status: ReceiptProposalPending, CreatedAt: created}
	proposal.ID = receiptProposalID(proposal.SourceID, proposal.TransactionID, proposal.LineKey)
	proposal.EventID = "receipt-purchase:" + proposal.ID
	if err := ValidateSnapshotReceipt(proposal); err != nil {
		t.Fatalf("valid pending proposal rejected: %v", err)
	}
	proposal.Status, proposal.AppliedAt = ReceiptProposalApplied, created.Add(-time.Second)
	if err := ValidateSnapshotReceipt(proposal); err == nil {
		t.Fatal("applied proposal before its creation was accepted")
	}
	proposal.AppliedAt = created
	if err := ValidateSnapshotReceipt(proposal); err != nil {
		t.Fatalf("valid applied proposal rejected: %v", err)
	}
	proposal.ID = "wrong-id"
	if err := ValidateSnapshotReceipt(proposal); err == nil {
		t.Fatal("proposal with mismatched source identity was accepted")
	}
}

func TestReplaceSnapshotReplacesOnlyTargetWorkspaceAndReadSnapshotRestoresDetails(t *testing.T) {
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
	repo := NewSQLiteRepository(db).(BatchRepository)
	if err := repo.Append(ctx, "home", Event{ID: "old-home", Kind: Purchase, ItemID: "old", Amount: decimalx.KnownInt(1), Unit: "each", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Append(ctx, "other", Event{ID: "other-workspace", Kind: Assertion, ItemID: "other", Amount: decimalx.KnownInt(2), Unit: "each", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	proposal := ReceiptProposal{SourceID: "receipt", TransactionID: "transaction", LineKey: "rice-row", ItemID: "rice", Amount: decimalx.KnownInt(1000), Unit: "g", Price: "4 USD", Status: ReceiptProposalPending, CreatedAt: created}
	proposal.ID = receiptProposalID(proposal.SourceID, proposal.TransactionID, proposal.LineKey)
	proposal.EventID = "receipt-purchase:" + proposal.ID
	snapshot := Snapshot{
		Events: []Event{{ID: "rice-buy", LotID: "rice-buy", Kind: Purchase, ItemID: "rice", Amount: decimalx.KnownInt(1000), Unit: "g", CreatedAt: created}},
		Batches: []Batch{{ID: "soup-batch", RecipeID: "soup", RecipeRevision: 2, Yield: decimalx.KnownInt(4), Available: decimalx.KnownInt(3), Unit: "serving",
			Preparation: &PreparationReceipt{EventID: "cook-1", InitialYield: decimalx.KnownInt(4), RawEventIDs: []string{"raw-rice"}}}},
		Receipts: []ReceiptProposal{proposal},
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplaceSnapshot(ctx, tx, "home", snapshot); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSnapshot(ctx, db, "home")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != 1 || got.Events[0].ID != "rice-buy" || len(got.Batches) != 1 || got.Batches[0].Preparation == nil || got.Batches[0].Preparation.EventID != "cook-1" || len(got.Receipts) != 1 || got.Receipts[0].ID != proposal.ID {
		t.Fatalf("restored snapshot=%+v", got)
	}
	other, err := repo.List(ctx, "other")
	if err != nil || len(other) != 1 || other[0].ID != "other-workspace" {
		t.Fatalf("another workspace changed during restore: events=%+v err=%v", other, err)
	}
	if _, err := ReadSnapshot(ctx, db, "empty"); err != nil {
		t.Fatalf("empty workspace snapshot: %v", err)
	}
}

func TestPreparationCostPinsReceiptBasisAndPreservesUnknownAdjustments(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	purchase := Event{ID: "rice-buy", LotID: "rice-buy", Kind: Purchase, ItemID: "rice", Amount: decimalx.KnownInt(1000), Unit: "g", CreatedAt: created}
	req := Event{ID: "raw-rice", LotID: "rice-buy", Kind: Preparation, BatchID: "soup-batch", ItemID: "rice", Amount: decimalx.KnownInt(250), Unit: "g", CreatedAt: created.Add(time.Minute)}
	prices := map[string]AcquisitionPrice{"rice-buy": {ItemID: "rice", Quantity: decimalx.KnownInt(1000), Unit: "g", Price: "4 USD"}}
	got := pinPreparationCost([]Event{req}, []Event{purchase}, prices, nil, 1)
	if got.Unmeasured != 1 || len(got.Raw) != 1 || !got.Raw[0].Covered || len(got.Raw[0].Lots) != 1 || got.Raw[0].Lots[0].Used.String() != "250" || got.Raw[0].Lots[0].Paid.String() != "4" || got.Raw[0].Lots[0].Currency != "USD" {
		t.Fatalf("priced preparation cost=%+v", got)
	}
	summary, err := got.Summary(decimalx.KnownInt(1), decimalx.KnownInt(4))
	if err != nil {
		t.Fatal(err)
	}
	if summary.KnownAmount != "0.25 USD" || summary.Priced != 1 || summary.Total != 2 {
		t.Fatalf("portion cost summary=%+v", summary)
	}
	unpriced := pinPreparationCost([]Event{req}, []Event{purchase}, nil, nil, 0)
	unpricedSummary, err := unpriced.Summary(decimalx.KnownInt(1), decimalx.KnownInt(4))
	if err != nil {
		t.Fatal(err)
	}
	if unpriced.Raw[0].Covered || unpricedSummary.KnownAmount != "" {
		t.Fatalf("missing price should not be invented: %+v", unpriced)
	}
	unknownAdjustment := Event{ID: "recount", Kind: Assertion, LotID: "rice-buy", ItemID: "rice", Amount: decimalx.Unknown, AmountMode: AmountQualitative, Unit: "g", CreatedAt: created.Add(2 * time.Minute)}
	unresolved := pinPreparationCost([]Event{req}, []Event{purchase, unknownAdjustment}, prices, nil, 0)
	if unresolved.Raw[0].Covered || len(unresolved.Raw[0].Lots) != 0 {
		t.Fatalf("unknown stock adjustment must prevent unsupported attribution: %+v", unresolved)
	}
	partial := req
	partial.Amount = decimalx.KnownInt(1200)
	partialCost := pinPreparationCost([]Event{partial}, []Event{purchase}, prices, nil, 0)
	if partialCost.Raw[0].Covered || len(partialCost.Raw[0].Lots) != 1 || partialCost.Raw[0].Lots[0].Used.String() != "1000" {
		t.Fatalf("short stock was presented as fully costed: %+v", partialCost)
	}
	waste := Event{ID: "rice-waste", Kind: Waste, ItemID: "rice", Amount: decimalx.KnownInt(100), Unit: "g", CreatedAt: created.Add(30 * time.Second)}
	withWaste := pinPreparationCost([]Event{req}, []Event{purchase, waste}, prices, nil, 0)
	if !withWaste.Raw[0].Covered || withWaste.Raw[0].Lots[0].Used.String() != "250" {
		t.Fatalf("exact unambiguous waste should reduce available stock without losing its receipt basis: %+v", withWaste)
	}
	previousUse := Event{ID: "previous-raw", Kind: Preparation, BatchID: "old-batch", ItemID: "rice", Amount: decimalx.KnownInt(100), Unit: "g", CreatedAt: created.Add(20 * time.Second)}
	previous := map[string]RawCost{"previous-raw": {EventID: "previous-raw", Lots: []LotCost{{LotID: "rice-buy", Used: decimalx.KnownInt(100), Unit: "g"}}}}
	withPreviousUse := pinPreparationCost([]Event{req}, []Event{purchase, previousUse}, prices, previous, 0)
	if !withPreviousUse.Raw[0].Covered || withPreviousUse.Raw[0].Lots[0].Used.String() != "250" {
		t.Fatalf("attributed prior use should preserve the remaining price basis: %+v", withPreviousUse)
	}
}

func TestPreparationCostValidationRequiresMatchingRawUseAndPurchaseEvidence(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	purchase := Event{ID: "rice-buy", LotID: "rice-buy", Kind: Purchase, ItemID: "rice", Amount: decimalx.KnownInt(1000), Unit: "g", CreatedAt: created}
	raw := Event{ID: "raw-rice", LotID: "rice-buy", Kind: Preparation, BatchID: "soup-batch", ItemID: "rice", Amount: decimalx.KnownInt(250), Unit: "g", CreatedAt: created.Add(time.Minute)}
	line := RawCost{EventID: raw.ID, Covered: true, Lots: []LotCost{{LotID: purchase.ID, Used: decimalx.KnownInt(250), Unit: "g", PurchaseID: purchase.ID,
		Paid: decimalx.KnownInt(4), Purchased: decimalx.KnownInt(1000), Currency: "USD"}}}
	batch := Batch{ID: "soup-batch", Preparation: &PreparationReceipt{RawEventIDs: []string{raw.ID}}, Cost: &PreparationCost{Raw: []RawCost{line}}}
	events := map[string]Event{purchase.ID: purchase, raw.ID: raw}
	if err := ValidatePreparationCosts([]Batch{batch}, events); err != nil {
		t.Fatalf("valid preparation cost evidence rejected: %v", err)
	}
	bad := batch
	bad.Cost = &PreparationCost{Raw: []RawCost{{EventID: "different-event"}}}
	if err := ValidatePreparationCosts([]Batch{bad}, events); err == nil {
		t.Fatal("cost row not linked to the pinned raw-use event was accepted")
	}
	bad.Cost = &PreparationCost{Raw: []RawCost{{EventID: raw.ID, Covered: true, Lots: []LotCost{{LotID: "other-lot", Used: decimalx.KnownInt(250), Unit: "g", PurchaseID: "other-lot",
		Paid: decimalx.KnownInt(4), Purchased: decimalx.KnownInt(1000), Currency: "USD"}}}}}
	if err := ValidatePreparationCosts([]Batch{bad}, events); err == nil {
		t.Fatal("cost allocation referencing a missing stock lot was accepted")
	}
	bad.Cost = &PreparationCost{Raw: []RawCost{{EventID: raw.ID, Covered: true, Lots: []LotCost{
		line.Lots[0], line.Lots[0],
	}}}}
	if err := ValidatePreparationCosts([]Batch{bad}, events); err == nil {
		t.Fatal("duplicate lot allocation was accepted")
	}
}
