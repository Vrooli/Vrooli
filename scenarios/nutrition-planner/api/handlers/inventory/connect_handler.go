package inventory

import (
	"context"
	"errors"
	"log"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/inventory"
	planningv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"

	"nutrition-planner/internal/decimalx"
	internal "nutrition-planner/internal/inventory"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/workspace"
)

type connectHandler struct {
	repo   internal.Repository
	ws     workspace.Service
	logger *log.Logger
}

func NewConnectHandler(repo internal.Repository, ws workspace.Service, logger *log.Logger) *connectHandler {
	if logger == nil {
		logger = log.Default()
	}
	return &connectHandler{repo: repo, ws: ws, logger: logger}
}

func (h *connectHandler) scope(ctx context.Context, workspaceID string) error {
	ownerSubject := workspace.LocalOwnerSubject
	if workspaceID == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.ws.Get(ctx, workspaceID, ownerSubject); err != nil {
		var nf workspace.ErrNotFound
		if errors.As(err, &nf) {
			return connect.NewError(connect.CodeNotFound, err)
		}
		var forbidden workspace.ErrForbidden
		if errors.As(err, &forbidden) {
			return connect.NewError(connect.CodePermissionDenied, err)
		}
		return connect.NewError(connect.CodeInternal, err)
	}
	return nil
}

func (h *connectHandler) ListEvents(ctx context.Context, req *connect.Request[v1.ListEventsRequest]) (*connect.Response[v1.ListEventsResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	items, err := h.repo.List(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.ListEventsResponse{Events: make([]*v1.InventoryEvent, 0, len(items))}
	for _, item := range items {
		out.Events = append(out.Events, toProto(req.Msg.WorkspaceId, item))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) ListBatches(ctx context.Context, req *connect.Request[v1.ListEventsRequest]) (*connect.Response[v1.ListBatchesResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	repo, ok := h.repo.(internal.BatchRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("batch inventory is unavailable"))
	}
	items, err := repo.ListBatches(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.ListBatchesResponse{Batches: make([]*v1.Batch, 0, len(items))}
	for _, item := range items {
		converted, err := batchProto(item)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		out.Batches = append(out.Batches, converted)
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CorrectBatchYield(ctx context.Context, req *connect.Request[v1.CorrectBatchYieldRequest]) (*connect.Response[v1.BatchResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	repo, ok := h.repo.(internal.BatchRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("batch inventory is unavailable"))
	}
	yield, err := decimalx.Parse(req.Msg.YieldAmount)
	if err != nil || yield.IsUnknown() || yield.IsZero() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("corrected yield must be a known positive amount"))
	}
	zero, _ := decimalx.Parse("0")
	if comparison, _ := decimalx.Compare(yield, zero); comparison <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("corrected yield must be positive"))
	}
	batch, err := repo.CorrectBatchYield(ctx, req.Msg.WorkspaceId, req.Msg.EventId, req.Msg.BatchId, yield, req.Msg.Unit)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	converted, err := batchProto(batch)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.BatchResponse{Batch: converted}), nil
}

func (h *connectHandler) RecordEvent(ctx context.Context, req *connect.Request[v1.RecordEventRequest]) (*connect.Response[v1.RecordEventResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	if internal.EventKind(req.Msg.Kind) == internal.PurchaseReversal {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Undo or correct a recorded purchase from Groceries."))
	}
	mode := internal.AmountMode(req.Msg.AmountMode)
	if mode == "" {
		mode = internal.AmountExact
	}
	amount := decimalx.Unknown
	if mode == internal.AmountExact || mode == internal.AmountEstimated {
		var err error
		amount, err = decimalx.Parse(req.Msg.Amount)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	created := time.Now().UTC()
	if req.Msg.CreatedAt != "" {
		parsed, err := time.Parse(time.RFC3339Nano, req.Msg.CreatedAt)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("created_at must be RFC3339"))
		}
		created = parsed
	}
	lotID := req.Msg.LotId
	if lotID == "" && req.Msg.Kind == string(internal.Assertion) {
		lotID = req.Msg.Id
	}
	event := internal.Event{ID: req.Msg.Id, LotID: lotID, Kind: internal.EventKind(req.Msg.Kind), ItemID: req.Msg.ItemId, BatchID: req.Msg.BatchId, Amount: amount, AmountMode: mode, Expression: req.Msg.Expression, Storage: req.Msg.Storage, BestBeforeDate: req.Msg.BestBeforeDate, UseSoon: req.Msg.UseSoon, Unit: req.Msg.Unit, RecipeID: req.Msg.RecipeId, CreatedAt: created}
	var err error
	if base := req.Msg.StockDraftBase; base != nil {
		repo, ok := h.repo.(internal.StockDraftRepository)
		if !ok {
			return nil, connect.NewError(connect.CodeUnimplemented, errors.New("stock draft confirmation is unavailable"))
		}
		err = repo.AppendStockDraft(ctx, req.Msg.WorkspaceId, event, internal.StockDraftBase{LatestEventID: base.LatestEventId, MatchingEventIDs: base.MatchingEventIds})
	} else {
		err = h.repo.Append(ctx, req.Msg.WorkspaceId, event)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewResponse(&v1.RecordEventResponse{Event: toProto(req.Msg.WorkspaceId, event)}), nil
}

func (h *connectHandler) PrepareBatch(ctx context.Context, req *connect.Request[v1.PrepareBatchRequest]) (*connect.Response[v1.PrepareBatchResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	repo, ok := h.repo.(internal.BatchRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("batch inventory is unavailable"))
	}
	input, err := preparationInput(req.Msg)
	if err != nil {
		return nil, err
	}
	var batch internal.Batch
	if reviewed, supported := h.repo.(internal.PreparationReviewRepository); supported {
		batch, err = reviewed.ConfirmBatchPreparation(ctx, req.Msg.WorkspaceId, input, req.Msg.ReviewToken)
	} else if req.Msg.ReviewToken != "" || req.Msg.UnmeasuredRawCount != 0 {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("batch preview is unavailable"))
	} else {
		batch, err = repo.PrepareBatch(ctx, req.Msg.WorkspaceId, input.EventID, input.BatchID, input.RecipeID, input.RecipeRevision, input.Yield, input.Unit, input.Requirements)
	}
	if err != nil {
		if errors.Is(err, internal.ErrPreparationReviewStale) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	converted, err := batchProto(batch)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.PrepareBatchResponse{Batch: converted}), nil
}

func (h *connectHandler) PreviewBatchPreparation(ctx context.Context, req *connect.Request[v1.PrepareBatchRequest]) (*connect.Response[v1.PreviewBatchPreparationResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	repo, ok := h.repo.(internal.PreparationReviewRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("batch preview is unavailable"))
	}
	input, err := preparationInput(req.Msg)
	if err != nil {
		return nil, err
	}
	preview, err := repo.PreviewBatchPreparation(ctx, req.Msg.WorkspaceId, input)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	out := &v1.PreviewBatchPreparationResponse{ReviewToken: preview.ReviewToken, AlreadyRecorded: preview.AlreadyRecorded}
	if preview.Cost != nil {
		summary, err := preview.Cost.Summary(preview.Yield, preview.Yield)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		out.PreparationCost = costProto(summary)
	}
	for _, row := range preview.StockChanges {
		out.StockChanges = append(out.StockChanges, &v1.PreparationStockChange{
			ItemId: row.ItemID, Unit: row.Unit, BeforeAmount: row.Before.String(), UsedAmount: row.Used.String(), AfterAmount: row.After.String(),
		})
	}
	if group := preview.Coverage; group != nil {
		out.Coverage = preparationCoverageProto(*group, preview.RecipeName)
	}
	return connect.NewResponse(out), nil
}

func preparationInput(msg *v1.PrepareBatchRequest) (internal.PreparationInput, error) {
	yield, err := decimalx.Parse(msg.YieldAmount)
	if err != nil {
		return internal.PreparationInput{}, connect.NewError(connect.CodeInvalidArgument, err)
	}
	input := internal.PreparationInput{EventID: msg.EventId, BatchID: msg.BatchId, RecipeID: msg.RecipeId, RecipeRevision: msg.RecipeRevision, Yield: yield, Unit: msg.Unit, UnmeasuredRawCount: msg.UnmeasuredRawCount}
	for _, item := range msg.Requirements {
		amount, err := decimalx.Parse(item.GetAmount())
		if err != nil {
			return internal.PreparationInput{}, connect.NewError(connect.CodeInvalidArgument, err)
		}
		input.Requirements = append(input.Requirements, internal.Event{Kind: internal.Preparation, ItemID: item.GetItemId(), Amount: amount, Unit: item.GetUnit()})
	}
	return input, nil
}

func preparationCoverageProto(group planning.PreparedCoverage, recipeName string) *planningv1.PreparedCoverageGroup {
	out := &planningv1.PreparedCoverageGroup{
		Source:   &planningv1.PlanSlotRef{Date: group.Source.Date, SlotName: group.Source.Slot},
		RecipeId: group.Recipe.ID, RecipeName: recipeName, RecipeRevision: group.Recipe.Revision, Unit: group.Unit,
		BatchIds: group.BatchIDs, Planned: group.Planned.String(), Actual: group.Actual.String(),
		Available: group.Available.String(), Shortfall: group.Shortfall.String(),
	}
	for _, row := range group.Reservations {
		covered, _ := decimalx.Add(row.Reserved, row.Consumed)
		out.Reservations = append(out.Reservations, &planningv1.PreparedReservation{
			Meal:    &planningv1.PlanSlotRef{Date: row.Meal.Date, SlotName: row.Meal.Slot},
			Planned: row.Requested.String(), Covered: covered.String(), Taken: row.Consumed.String(),
			Shortfall: row.Shortfall.String(), State: string(row.State), Locked: row.Locked,
		})
	}
	return out
}

func (h *connectHandler) ConsumeBatchPortion(ctx context.Context, req *connect.Request[v1.ConsumeBatchPortionRequest]) (*connect.Response[v1.BatchResponse], error) {
	return h.batchPortion(ctx, req, false)
}

func (h *connectHandler) UndoBatchPortion(ctx context.Context, req *connect.Request[v1.ConsumeBatchPortionRequest]) (*connect.Response[v1.BatchResponse], error) {
	return h.batchPortion(ctx, req, true)
}

func (h *connectHandler) batchPortion(ctx context.Context, req *connect.Request[v1.ConsumeBatchPortionRequest], undo bool) (*connect.Response[v1.BatchResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	repo, ok := h.repo.(internal.BatchRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("batch inventory is unavailable"))
	}
	amount, err := decimalx.Parse(req.Msg.Amount)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	batch, err := repo.ConsumeBatchPortion(ctx, req.Msg.WorkspaceId, req.Msg.EventId, req.Msg.BatchId, amount, req.Msg.Unit, req.Msg.RecipeId, undo)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	converted, err := batchProto(batch)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&v1.BatchResponse{Batch: converted}), nil
}

func (h *connectHandler) StageReceiptProposal(ctx context.Context, req *connect.Request[v1.StageReceiptProposalRequest]) (*connect.Response[v1.ReceiptProposalResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	repo, ok := h.repo.(internal.ReceiptRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("receipt proposals are unavailable"))
	}
	amount, err := decimalx.Parse(req.Msg.Amount)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	proposal, err := repo.StageReceiptProposal(ctx, req.Msg.WorkspaceId, internal.ReceiptProposal{SourceID: req.Msg.SourceId, TransactionID: req.Msg.TransactionId, LineKey: req.Msg.LineKey, Description: req.Msg.Description, ItemID: req.Msg.ItemId, Amount: amount, Unit: req.Msg.Unit, Price: req.Msg.Price})
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewResponse(&v1.ReceiptProposalResponse{Proposal: receiptProposalProto(req.Msg.WorkspaceId, proposal)}), nil
}

func (h *connectHandler) ListReceiptProposals(ctx context.Context, req *connect.Request[v1.ListReceiptProposalsRequest]) (*connect.Response[v1.ListReceiptProposalsResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	repo, ok := h.repo.(internal.ReceiptRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("receipt proposals are unavailable"))
	}
	proposals, err := repo.ListReceiptProposals(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	out := &v1.ListReceiptProposalsResponse{Proposals: make([]*v1.ReceiptProposal, 0, len(proposals))}
	for _, proposal := range proposals {
		out.Proposals = append(out.Proposals, receiptProposalProto(req.Msg.WorkspaceId, proposal))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) ApplyReceiptProposal(ctx context.Context, req *connect.Request[v1.ApplyReceiptProposalRequest]) (*connect.Response[v1.ReceiptProposalResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	repo, ok := h.repo.(internal.ReceiptRepository)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("receipt proposals are unavailable"))
	}
	proposal, err := repo.ApplyReceiptProposal(ctx, req.Msg.WorkspaceId, req.Msg.ProposalId)
	if err != nil {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewResponse(&v1.ReceiptProposalResponse{Proposal: receiptProposalProto(req.Msg.WorkspaceId, proposal)}), nil
}

func batchProto(batch internal.Batch) (*v1.Batch, error) {
	out := &v1.Batch{Id: batch.ID, RecipeId: batch.RecipeID, RecipeRevision: batch.RecipeRevision, YieldAmount: batch.Yield.String(), AvailableAmount: batch.Available.String(), Unit: batch.Unit}
	if batch.Cost != nil {
		preparation, err := batch.Cost.Summary(batch.Yield, batch.Yield)
		if err != nil {
			return nil, err
		}
		perServing, err := batch.Cost.Summary(decimalx.KnownInt(1), batch.Yield)
		if err != nil {
			return nil, err
		}
		out.PreparationCost = costProto(preparation)
		out.CostPerServing = costProto(perServing)
	}
	return out, nil
}

func costProto(summary internal.CostSummary) *v1.PreparationCost {
	return &v1.PreparationCost{KnownAmount: summary.KnownAmount, PricedIngredients: summary.Priced,
		TotalIngredients: summary.Total, MixedCurrencies: summary.Mixed}
}

func toProto(workspaceID string, v internal.Event) *v1.InventoryEvent {
	mode := v.AmountMode
	if mode == "" {
		mode = internal.AmountExact
	}
	return &v1.InventoryEvent{Id: v.ID, WorkspaceId: workspaceID, Kind: string(v.Kind), ItemId: v.ItemID, BatchId: v.BatchID, Amount: v.Amount.String(), Unit: v.Unit, RecipeId: v.RecipeID, CreatedAt: v.CreatedAt.UTC().Format(time.RFC3339Nano), AmountMode: string(mode), Expression: v.Expression, Storage: v.Storage, BestBeforeDate: v.BestBeforeDate, UseSoon: v.UseSoon, LotId: v.LotID}
}

func receiptProposalProto(workspaceID string, v internal.ReceiptProposal) *v1.ReceiptProposal {
	out := &v1.ReceiptProposal{Id: v.ID, WorkspaceId: workspaceID, SourceId: v.SourceID, TransactionId: v.TransactionID, LineKey: v.LineKey, Description: v.Description, ItemId: v.ItemID, Amount: v.Amount.String(), Unit: v.Unit, Price: v.Price, Status: string(v.Status), EventId: v.EventID, CreatedAt: v.CreatedAt.UTC().Format(time.RFC3339Nano)}
	if !v.AppliedAt.IsZero() {
		out.AppliedAt = v.AppliedAt.UTC().Format(time.RFC3339Nano)
	}
	return out
}
