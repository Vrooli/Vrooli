package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/vrooli/api-core/database"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/units"
)

// AcquisitionPrice must describe the exact raw-stock event created by a receipt.
type AcquisitionPrice struct {
	ItemID   string
	Quantity decimalx.Decimal
	Unit     string
	Price    string
}

type AcquisitionPrices func(context.Context, database.SQLExecutor, string) (map[string]AcquisitionPrice, error)

// PreparationCost preserves original quantities and prices. Allocations are
// calculated with exact arithmetic until the amount is presented.
type PreparationCost struct {
	Unmeasured int32     `json:"unmeasured,omitempty"`
	Raw        []RawCost `json:"raw,omitempty"`
}

type RawCost struct {
	EventID string    `json:"eventId"`
	Lots    []LotCost `json:"lots,omitempty"`
	Covered bool      `json:"covered,omitempty"`
}

type LotCost struct {
	LotID      string           `json:"lotId"`
	Used       decimalx.Decimal `json:"used"`
	Unit       string           `json:"unit"`
	PurchaseID string           `json:"purchaseId,omitempty"`
	Paid       decimalx.Decimal `json:"paid,omitempty"`
	Purchased  decimalx.Decimal `json:"purchased,omitempty"`
	Currency   string           `json:"currency,omitempty"`
}

type CostSummary struct {
	KnownAmount   string
	Priced, Total int32
	Mixed         bool
}

func (s *PreparationCost) Summary(quantity, yield decimalx.Decimal) (CostSummary, error) {
	if s == nil {
		return CostSummary{}, nil
	}
	totalCount, err := checkedPreparationTotal(len(s.Raw), s.Unmeasured)
	if err != nil {
		return CostSummary{}, err
	}
	summary := CostSummary{Total: totalCount}
	total := decimalx.KnownInt(0)
	currency := ""
	for _, raw := range s.Raw {
		if raw.Covered {
			summary.Priced++
		}
		for _, lot := range raw.Lots {
			if lot.Currency == "" {
				continue
			}
			if currency != "" && currency != lot.Currency {
				summary.Mixed = true
			}
			currency = lot.Currency
			ratio, _ := decimalx.Div(lot.Used, lot.Purchased)
			amount, _ := decimalx.Mul(ratio, lot.Paid)
			total, _ = decimalx.Add(total, amount)
		}
	}
	if currency != "" && !summary.Mixed {
		ratio, _ := decimalx.Div(quantity, yield)
		amount, _ := decimalx.Mul(total, ratio)
		if !amount.IsUnknown() {
			summary.KnownAmount = amount.RoundedString(6) + " " + currency
		}
	}
	return summary, nil
}

func checkedPreparationTotal(rawCount int, unmeasured int32) (int32, error) {
	if rawCount < 0 || unmeasured < 0 || rawCount > math.MaxInt32-int(unmeasured) {
		return 0, errors.New("preparation ingredient count is outside the int32 range")
	}
	return int32(rawCount + int(unmeasured)), nil // #nosec G115 -- the combined count is range checked above.
}

func (r *sqliteRepository) preparationCost(ctx context.Context, workspaceID string, raw, stockEvents []Event, unmeasured int32) (*PreparationCost, error) {
	prices := map[string]AcquisitionPrice{}
	if r.prices != nil && len(stockEvents) != 0 {
		var err error
		prices, err = r.prices(ctx, r.db, workspaceID)
		if err != nil {
			return nil, err
		}
	}
	proposals, err := r.ListReceiptProposals(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, receipt := range proposals {
		if receipt.Status == ReceiptProposalApplied {
			prices[receipt.EventID] = AcquisitionPrice{receipt.ItemID, receipt.Amount, receipt.Unit, receipt.Price}
		}
	}
	previous, err := r.previousRawCosts(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return pinPreparationCost(raw, stockEvents, prices, previous, unmeasured), nil
}

func (r *sqliteRepository) previousRawCosts(ctx context.Context, workspaceID string) (map[string]RawCost, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT snapshot FROM inventory_preparation_costs WHERE workspace_id=?`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byEvent := map[string]RawCost{}
	for rows.Next() {
		var snapshot string
		var cost PreparationCost
		if err := rows.Scan(&snapshot); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(snapshot), &cost); err != nil {
			return nil, err
		}
		for _, raw := range cost.Raw {
			byEvent[raw.EventID] = raw
		}
	}
	return byEvent, rows.Err()
}

type costLot struct {
	key     stockLot
	first   Event
	latest  Event
	source  Event
	balance decimalx.Decimal
}

func pinPreparationCost(raw, events []Event, prices map[string]AcquisitionPrice, previous map[string]RawCost, unmeasured int32) *PreparationCost {
	lots := map[stockLot]*costLot{}
	for _, event := range events {
		key, ok := preparationEvidenceLot(event)
		if !ok {
			continue
		}
		lot := lots[key]
		if lot == nil {
			lot = &costLot{key: key}
			lots[key] = lot
		}
		if lot.first.ID == "" || event.CreatedAt.Before(lot.first.CreatedAt) ||
			(event.CreatedAt.Equal(lot.first.CreatedAt) && event.ID < lot.first.ID) {
			lot.first = event
		}
		if lot.latest.ID == "" || stockEvidenceFollows(event, lot.latest) {
			lot.latest = event
		}
		if event.Kind == Purchase && event.ID == key.lot {
			lot.source = event
		}
	}
	byItem := map[string][]*costLot{}
	for _, lot := range lots {
		latest := lot.latest
		switch {
		case latest.Kind == PurchaseReversal || latest.AmountMode == AmountOut:
			lot.balance = decimalx.KnownInt(0)
		case modeOrExact(latest.AmountMode) == AmountExact:
			lot.balance = latest.Amount
		}
		byItem[lot.key.item] = append(byItem[lot.key.item], lot)
	}
	for _, item := range byItem {
		slices.SortFunc(item, compareCostLots)
	}
	unresolved := map[string]bool{}
	type movementKey struct{ item, lot, unit string }
	movements := map[movementKey]Event{}
	for _, event := range events {
		if _, lot := preparationEvidenceLot(event); lot {
			continue
		}
		delta, contributes := event.StockDelta()
		if !contributes {
			continue
		}
		attributed := previous[event.ID]
		for _, used := range attributed.Lots {
			lot := lots[stockLot{event.ItemID, used.LotID}]
			if lot == nil {
				unresolved[event.ItemID] = true
				continue
			}
			usedAmount := units.ConvertDecimal(used.Used, used.Unit, lot.latest.Unit)
			lot.balance, _ = decimalx.Sub(lot.balance, usedAmount)
			delta, _ = decimalx.Add(delta, units.ConvertDecimal(used.Used, used.Unit, event.Unit))
		}
		if delta.IsUnknown() || modeOrExact(event.AmountMode) != AmountExact {
			unresolved[event.ItemID] = true
			continue
		}
		if delta.IsZero() {
			continue
		}
		// Exact adjustments with the same basis net out before testing
		// whether the remaining movement can be assigned to a lot.
		key := movementKey{event.ItemID, event.LotID, event.Unit}
		movement, found := movements[key]
		if !found {
			movement, movement.Amount = event, decimalx.KnownInt(0)
		}
		movement.Amount, _ = decimalx.Add(movement.Amount, delta)
		if event.CreatedAt.Before(movement.CreatedAt) {
			movement.CreatedAt = event.CreatedAt
		}
		movements[key] = movement
	}
	for _, movement := range movements {
		if !movement.Amount.IsZero() {
			applyUnattributedCostMovement(movement, movement.Amount, byItem[movement.ItemID], unresolved)
		}
	}
	for _, lot := range lots {
		if order, err := decimalx.Compare(lot.balance, decimalx.KnownInt(0)); err == nil && order < 0 {
			unresolved[lot.key.item] = true
		}
	}
	snapshot := &PreparationCost{Unmeasured: unmeasured}
	for _, req := range raw {
		line := RawCost{EventID: req.ID}
		if !unresolved[req.ItemID] && modeOrExact(req.AmountMode) == AmountExact {
			line = allocateRawCost(req, byItem[req.ItemID], prices)
		}
		snapshot.Raw = append(snapshot.Raw, line)
	}
	return snapshot
}

func compareCostLots(a, b *costLot) int {
	first, second := a.latest.BestBeforeDate, b.latest.BestBeforeDate
	if (first == "") != (second == "") {
		if first == "" {
			return 1
		}
		return -1
	}
	if order := strings.Compare(first, second); order != 0 {
		return order
	}
	if order := a.first.CreatedAt.Compare(b.first.CreatedAt); order != 0 {
		return order
	}
	return strings.Compare(a.key.lot, b.key.lot)
}

func applyUnattributedCostMovement(event Event, delta decimalx.Decimal, candidates []*costLot, unresolved map[string]bool) {
	var compatible *costLot
	for _, lot := range candidates {
		if event.LotID != "" && lot.key.lot != event.LotID {
			continue
		}
		if units.ConvertDecimal(delta, event.Unit, lot.latest.Unit).IsUnknown() {
			continue
		}
		// A legacy debit with several possible lots cannot prove which price
		// basis remained. A newer purchase cannot absorb an earlier debit.
		if compatible != nil || lot.latest.Kind == PurchaseReversal || event.CreatedAt.Before(lot.latest.CreatedAt) {
			unresolved[event.ItemID] = true
			return
		}
		compatible = lot
	}
	if compatible == nil || modeOrExact(event.AmountMode) != AmountExact {
		unresolved[event.ItemID] = true
		return
	}
	converted := units.ConvertDecimal(delta, event.Unit, compatible.latest.Unit)
	compatible.balance, _ = decimalx.Add(compatible.balance, converted)
	// A stock adjustment can add an unknown acquisition to a priced lot.
	if isPositive(converted) {
		compatible.source = Event{}
	}
}

func allocateRawCost(req Event, lots []*costLot, prices map[string]AcquisitionPrice) RawCost {
	line := RawCost{EventID: req.ID}
	remaining := req.Amount
	complete := true
	for _, lot := range lots {
		if req.LotID != "" && req.LotID != lot.key.lot {
			continue
		}
		available := units.ConvertDecimal(lot.balance, lot.latest.Unit, req.Unit)
		if lot.balance.IsUnknown() || (available.IsUnknown() && !lot.balance.IsZero()) {
			// An unknown or incompatible lot prevents reliable attribution
			// at its position in the allocation order.
			break
		}
		if !isPositive(available) {
			continue
		}
		use := remaining
		if order, _ := decimalx.Compare(available, use); order < 0 {
			use = available
		}
		used := units.ConvertDecimal(use, req.Unit, lot.latest.Unit)
		allocation := LotCost{LotID: lot.key.lot, Used: used, Unit: lot.latest.Unit}
		price := prices[lot.source.ID]
		paid, currency := cost.ParseReceiptPrice(price.Price)
		purchased := units.ConvertDecimal(lot.source.Amount, lot.source.Unit, lot.latest.Unit)
		sameQuantity, err := decimalx.Compare(price.Quantity, lot.source.Amount)
		enough, _ := decimalx.Compare(purchased, lot.latest.Amount)
		if !paid.IsUnknown() && price.ItemID == req.ItemID && price.Unit == lot.source.Unit &&
			err == nil && sameQuantity == 0 && isPositive(purchased) && enough >= 0 {
			allocation.PurchaseID, allocation.Paid, allocation.Purchased, allocation.Currency = lot.source.ID, paid, purchased, currency
		} else {
			complete = false
		}
		line.Lots = append(line.Lots, allocation)
		lot.balance, _ = decimalx.Sub(lot.balance, used)
		remaining, _ = decimalx.Sub(remaining, use)
		if remaining.IsZero() {
			break
		}
	}
	line.Covered = complete && remaining.IsZero()
	return line
}

// ValidatePreparationCosts links native cost snapshots to raw and purchase events.
func ValidatePreparationCosts(batches []Batch, events map[string]Event) error {
	stockLots := make(map[stockLot]bool)
	for _, event := range events {
		if key, valid := preparationEvidenceLot(event); valid && event.Kind != PurchaseReversal {
			stockLots[key] = true
		}
	}
	for _, batch := range batches {
		if batch.Cost != nil {
			if err := batch.Cost.validate(batch, events, stockLots); err != nil {
				return fmt.Errorf("batch %q: %w", batch.ID, err)
			}
		}
	}
	return nil
}

func (s *PreparationCost) validate(batch Batch, events map[string]Event, stockLots map[stockLot]bool) error {
	if batch.Preparation == nil || s.Unmeasured < 0 || s.Unmeasured > 10000 || len(s.Raw) != len(batch.Preparation.RawEventIDs) {
		return errors.New("invalid preparation cost coverage")
	}
	for i, line := range s.Raw {
		raw := events[line.EventID]
		if line.EventID != batch.Preparation.RawEventIDs[i] || raw.Kind != Preparation || raw.BatchID != batch.ID {
			return fmt.Errorf("preparation cost references an invalid raw-use event %q", line.EventID)
		}
		total := decimalx.KnownInt(0)
		priced := true
		seen := map[string]bool{}
		for _, lot := range line.Lots {
			quantity := units.ConvertDecimal(lot.Used, lot.Unit, raw.Unit)
			if lot.LotID == "" || !stockLots[stockLot{raw.ItemID, lot.LotID}] || seen[lot.LotID] ||
				!isPositive(quantity) || (raw.LotID != "" && lot.LotID != raw.LotID) {
				return fmt.Errorf("invalid lot allocation for %q", line.EventID)
			}
			seen[lot.LotID] = true
			total, _ = decimalx.Add(total, quantity)
			if lot.Currency == "" {
				if lot.PurchaseID != "" || !lot.Paid.IsUnknown() || !lot.Purchased.IsUnknown() {
					return fmt.Errorf("unpriced lot allocation carries a purchase basis for %q", line.EventID)
				}
				priced = false
				continue
			}
			purchase := events[lot.PurchaseID]
			expected := units.ConvertDecimal(purchase.Amount, purchase.Unit, lot.Unit)
			same, compareErr := decimalx.Compare(lot.Purchased, expected)
			used, _ := decimalx.Compare(lot.Used, lot.Purchased)
			paid, _ := cost.ParseReceiptPrice(lot.Paid.String() + " " + lot.Currency)
			if lot.PurchaseID != lot.LotID || purchase.Kind != Purchase || purchase.ItemID != raw.ItemID ||
				paid.IsUnknown() || !isPositive(lot.Purchased) || compareErr != nil || same != 0 || used > 0 {
				return fmt.Errorf("invalid purchase basis for %q", line.EventID)
			}
		}
		covered, _ := decimalx.Compare(total, raw.Amount)
		if covered > 0 || line.Covered != (covered == 0 && priced) {
			return fmt.Errorf("invalid cost coverage for %q", line.EventID)
		}
	}
	return nil
}
