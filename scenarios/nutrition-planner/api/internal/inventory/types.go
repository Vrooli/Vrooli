// Package inventory contains pure stock and batch accounting.
package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"nutrition-planner/internal/decimalx"
)

type EventKind string

const (
	Purchase         EventKind = "purchase"
	PurchaseReversal EventKind = "purchase_reversal"
	Assertion        EventKind = "assertion"
	Correction       EventKind = "correction"
	Waste            EventKind = "waste"
	Preparation      EventKind = "preparation"
	BatchPortion     EventKind = "batch_portion"
	PortionUndo      EventKind = "batch_portion_undo"
	YieldCorrection  EventKind = "batch_yield_correction"
	PreparedEaten    EventKind = "prepared_eaten"
	PreparedUndo     EventKind = "prepared_eaten_undo"
)

type Event struct {
	ID             string           `json:"id"`
	LotID          string           `json:"lotId,omitempty"`
	Kind           EventKind        `json:"kind"`
	ItemID         string           `json:"itemId,omitempty"`
	BatchID        string           `json:"batchId,omitempty"`
	Amount         decimalx.Decimal `json:"amount"`
	AmountMode     AmountMode       `json:"amountMode,omitempty"`
	Expression     string           `json:"expression,omitempty"`
	Storage        string           `json:"storage,omitempty"`
	BestBeforeDate string           `json:"bestBeforeDate,omitempty"`
	UseSoon        bool             `json:"useSoon,omitempty"`
	Unit           string           `json:"unit,omitempty"`
	RecipeID       string           `json:"recipeId,omitempty"`
	CreatedAt      time.Time        `json:"createdAt"`
	Intake         *PreparedIntake  `json:"preparedIntake,omitempty"`
}

// StockDelta returns the signed contribution of a raw-stock event.
func (e Event) StockDelta() (decimalx.Decimal, bool) {
	switch e.Kind {
	case Purchase, Assertion, Correction:
		return e.Amount, true
	case Waste, Preparation, PurchaseReversal:
		delta, _ := decimalx.Mul(e.Amount, decimalx.KnownInt(-1))
		return delta, true
	default:
		return decimalx.Unknown, false
	}
}

// AmountMode preserves whether recorded stock is numeric or qualitative.
type AmountMode string

const (
	AmountExact       AmountMode = "exact"
	AmountEstimated   AmountMode = "estimated"
	AmountQualitative AmountMode = "qualitative"
	AmountOut         AmountMode = "out"
	AmountUnknown     AmountMode = "unknown"
)

type ReceiptProposalStatus string

const (
	ReceiptProposalPending ReceiptProposalStatus = "pending"
	ReceiptProposalApplied ReceiptProposalStatus = "applied"
)

// ReceiptProposal is a reviewable purchase candidate. Staging a proposal does
// not affect stock; ApplyReceiptProposal must be called explicitly.
type ReceiptProposal struct {
	ID            string                `json:"id"`
	SourceID      string                `json:"sourceId"`
	TransactionID string                `json:"transactionId"`
	LineKey       string                `json:"lineKey"`
	Description   string                `json:"description,omitempty"`
	ItemID        string                `json:"itemId"`
	Amount        decimalx.Decimal      `json:"amount"`
	Unit          string                `json:"unit"`
	Price         string                `json:"price,omitempty"`
	Status        ReceiptProposalStatus `json:"status"`
	EventID       string                `json:"eventId"`
	CreatedAt     time.Time             `json:"createdAt"`
	AppliedAt     time.Time             `json:"appliedAt,omitzero"`
}

type ReceiptRepository interface {
	StageReceiptProposal(context.Context, string, ReceiptProposal) (ReceiptProposal, error)
	ListReceiptProposals(context.Context, string) ([]ReceiptProposal, error)
	ApplyReceiptProposal(context.Context, string, string) (ReceiptProposal, error)
}

type Repository interface {
	Append(context.Context, string, Event) error
	List(context.Context, string) ([]Event, error)
}

type StockDraftBase struct {
	LatestEventID    string
	MatchingEventIDs []string
}

var ErrStockDraftStale = errors.New("stock evidence changed before this draft was confirmed")

type StockDraftRepository interface {
	AppendStockDraft(context.Context, string, Event, StockDraftBase) error
}

type BatchRepository interface {
	Repository
	ListBatches(context.Context, string) ([]Batch, error)
	CorrectBatchYield(context.Context, string, string, string, decimalx.Decimal, string) (Batch, error)
	PrepareBatch(context.Context, string, string, string, string, int64, decimalx.Decimal, string, []Event) (Batch, error)
	ConsumeBatchPortion(context.Context, string, string, string, decimalx.Decimal, string, string, bool) (Batch, error)
}

type Batch struct {
	ID             string              `json:"id"`
	RecipeID       string              `json:"recipeId,omitempty"`
	RecipeRevision int64               `json:"recipeRevision,omitempty"`
	Yield          decimalx.Decimal    `json:"yield"`
	Available      decimalx.Decimal    `json:"available"`
	Unit           string              `json:"unit"`
	Preparation    *PreparationReceipt `json:"preparation,omitempty"`
	Cost           *PreparationCost    `json:"cost,omitempty"`
}

// PreparationReceipt links the immutable measurements to their raw ledger entries.
type PreparationReceipt struct {
	EventID      string           `json:"eventId"`
	InitialYield decimalx.Decimal `json:"initialYield"`
	RawEventIDs  []string         `json:"rawEventIds,omitempty"`
}

type State struct {
	OnHand  map[string]decimalx.Decimal
	Batches map[string]Batch
	Events  []Event
}

func NewState() State {
	return State{OnHand: map[string]decimalx.Decimal{}, Batches: map[string]Batch{}}
}

// Apply is idempotent by event ID. Reusing an ID with different content is a
// conflict, because silently applying the second payload would corrupt stock.
func Apply(state State, event Event) (State, error) {
	if event.Storage != "" && event.Storage != "fridge" && event.Storage != "freezer" && event.Storage != "pantry" {
		return state, errors.New("unsupported inventory storage")
	}
	if event.BestBeforeDate != "" {
		parsed, err := time.Parse("2006-01-02", event.BestBeforeDate)
		if err != nil || parsed.Format("2006-01-02") != event.BestBeforeDate {
			return state, errors.New("best-before date must be YYYY-MM-DD")
		}
	}
	if event.AmountMode == "" {
		event.AmountMode = AmountExact
	}
	if event.ID == "" {
		return state, errors.New("inventory event requires id")
	}
	if event.AmountMode == AmountQualitative || event.AmountMode == AmountOut || event.AmountMode == AmountUnknown {
		if event.Kind != Assertion {
			return state, errors.New("non-numeric amount modes are only valid for stock assertions")
		}
		if event.ItemID == "" {
			return state, errors.New("stock assertion requires item")
		}
		if event.AmountMode == AmountQualitative && event.Expression == "" {
			return state, errors.New("qualitative amount requires its original expression")
		}
		if !event.Amount.IsUnknown() {
			return state, errors.New("non-numeric amount cannot carry a numeric quantity")
		}
		next := clone(state)
		next.Events = append(next.Events, event)
		return next, nil
	}
	if event.Amount.IsUnknown() || event.Amount.IsZero() || event.Unit == "" {
		return state, errors.New("inventory event requires id, known non-zero amount, and unit")
	}
	if event.AmountMode != AmountExact && event.AmountMode != AmountEstimated {
		return state, fmt.Errorf("unsupported inventory amount mode %q", event.AmountMode)
	}
	for _, existing := range state.Events {
		if existing.ID == event.ID {
			if existing.Kind != event.Kind || existing.ItemID != event.ItemID || existing.BatchID != event.BatchID || existing.Amount.String() != event.Amount.String() || modeOrExact(existing.AmountMode) != modeOrExact(event.AmountMode) || existing.Expression != event.Expression || existing.Storage != event.Storage || existing.BestBeforeDate != event.BestBeforeDate || existing.UseSoon != event.UseSoon || existing.LotID != event.LotID || existing.Unit != event.Unit {
				return state, fmt.Errorf("idempotency key %q reused with different payload", event.ID)
			}
			return state, nil
		}
	}
	next := clone(state)
	sign := decimalx.KnownInt(1)
	switch event.Kind {
	case Purchase, Assertion, Correction:
		if event.ItemID == "" {
			return state, errors.New("stock event requires item")
		}
		current, ok := next.OnHand[event.ItemID]
		if !ok {
			current = decimalx.KnownInt(0)
		}
		next.OnHand[event.ItemID], _ = decimalx.Add(current, event.Amount)
	case Waste, Preparation, PurchaseReversal:
		if event.ItemID == "" {
			return state, errors.New("consumption event requires item")
		}
		sign = decimalx.KnownInt(-1)
		decrement, _ := decimalx.Mul(event.Amount, sign)
		current, ok := next.OnHand[event.ItemID]
		if !ok {
			current = decimalx.KnownInt(0)
		}
		next.OnHand[event.ItemID], _ = decimalx.Add(current, decrement)
	case BatchPortion:
		batch, ok := next.Batches[event.BatchID]
		if !ok {
			return state, fmt.Errorf("batch %q not found", event.BatchID)
		}
		if batch.Available.IsUnknown() {
			return state, errors.New("batch availability is unknown")
		}
		if comparison, _ := decimalx.Compare(event.Amount, batch.Available); comparison > 0 {
			return state, errors.New("batch portion exceeds available yield")
		}
		batch.Available, _ = decimalx.Sub(batch.Available, event.Amount)
		next.Batches[event.BatchID] = batch
	case PortionUndo:
		batch, ok := next.Batches[event.BatchID]
		if !ok {
			return state, fmt.Errorf("batch %q not found", event.BatchID)
		}
		batch.Available, _ = decimalx.Add(batch.Available, event.Amount)
		next.Batches[event.BatchID] = batch
	case YieldCorrection:
		batch, ok := next.Batches[event.BatchID]
		if !ok {
			return state, fmt.Errorf("batch %q not found", event.BatchID)
		}
		consumed, _ := decimalx.Sub(batch.Yield, batch.Available)
		if comparison, _ := decimalx.Compare(event.Amount, consumed); comparison < 0 {
			return state, errors.New("corrected yield is below portions already consumed")
		}
		batch.Yield = event.Amount
		batch.Available, _ = decimalx.Sub(event.Amount, consumed)
		next.Batches[event.BatchID] = batch
	default:
		return state, fmt.Errorf("unsupported inventory event kind %q", event.Kind)
	}
	next.Events = append(next.Events, event)
	return next, nil
}

// Prepare consumes raw requirements once and creates a pinned batch. Later
// serving events operate on the batch and never consume raw stock again.
func Prepare(state State, eventID, batchID, recipeID string, revision int64, requirements []Event, yield decimalx.Decimal, unit string) (State, error) {
	if eventID == "" || batchID == "" || yield.IsUnknown() || yield.IsZero() || unit == "" {
		return state, errors.New("preparation requires event, batch, known yield, and unit")
	}
	if _, exists := state.Batches[batchID]; exists {
		return state, nil
	}
	next := state
	for _, requirement := range requirements {
		if requirement.Kind == "" {
			requirement.Kind = Preparation
		}
		if requirement.ID == "" {
			requirement.ID = eventID + ":" + requirement.ItemID
		}
		var err error
		next, err = Apply(next, requirement)
		if err != nil {
			return state, err
		}
	}
	next.Batches[batchID] = Batch{ID: batchID, RecipeID: recipeID, RecipeRevision: revision, Yield: yield, Available: yield, Unit: unit}
	return next, nil
}

func clone(state State) State {
	next := NewState()
	for key, value := range state.OnHand {
		next.OnHand[key] = value
	}
	for key, value := range state.Batches {
		next.Batches[key] = value
	}
	next.Events = append([]Event(nil), state.Events...)
	return next
}
