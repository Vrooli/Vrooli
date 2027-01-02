package planning

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	"google.golang.org/protobuf/encoding/protojson"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrition"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/workspace"
)

const preparedAvailabilityImpact = "prepared-availability-impact"

type preparedState struct {
	Revision int64
	Draft    internal.Draft
	Batches  []internal.PreparedBatch
	Portions []internal.PreparedPortionEvent
	Recorded map[internal.MealSlotKey]bool
}

func readPreparedInputs(ctx context.Context, db database.SQLExecutor, workspaceID string) ([]internal.PreparedBatch, []internal.PreparedPortionEvent, error) {
	repo := inventory.NewSQLiteRepository(swapReadDB{readOnlyGuardExecutor{db}})
	batches, err := repo.(inventory.BatchRepository).ListBatches(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	events, err := repo.List(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	measured, portions := inventory.PreparedPlanningInputs(batches, events)
	return measured, portions, nil
}

func (h *connectHandler) loadPreparedState(ctx context.Context, workspaceID string) (preparedState, error) {
	db, ok := h.planFacts.(database.SQLTxExecutor)
	if !ok {
		return preparedState{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("measured batches are unavailable"))
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return preparedState{}, err
	}
	defer tx.Rollback()
	revision, raw, err := internal.ReadPlanTx(ctx, tx, workspaceID)
	if err != nil || raw == "" {
		return preparedState{Revision: revision}, err
	}
	state := preparedState{Revision: revision}
	if err := json.Unmarshal([]byte(raw), &state.Draft); err != nil {
		return preparedState{}, err
	}
	state.Batches, state.Portions, err = readPreparedInputs(ctx, tx, workspaceID)
	if err != nil {
		return preparedState{}, err
	}
	if h.coverage != nil && len(state.Draft.Occurrences) > 0 {
		first, last := state.Draft.Occurrences[0].Date, state.Draft.Occurrences[len(state.Draft.Occurrences)-1].Date
		logged, err := nutrition.NewMealIntakeRepository(tx).List(ctx, workspaceID, first, last)
		if err != nil {
			return preparedState{}, err
		}
		state.Recorded = make(map[internal.MealSlotKey]bool, len(logged))
		for _, item := range logged {
			state.Recorded[(internal.Occurrence{Date: item.Date, SlotName: item.SlotName}).Key()] = true
		}
	}
	return state, nil
}

func asPlanSlot(ref *v1.PlanSlotRef) (internal.MealSlotKey, error) {
	if ref == nil || strings.TrimSpace(ref.SlotName) == "" {
		return internal.MealSlotKey{}, errors.New("a meal date and slot are required")
	}
	if _, err := parseLocalDate(ref.Date); err != nil {
		return internal.MealSlotKey{}, err
	}
	return internal.MealSlotKey{Date: ref.Date, Slot: ref.SlotName}, nil
}

func planSlotMessage(key internal.MealSlotKey) *v1.PlanSlotRef {
	return &v1.PlanSlotRef{Date: key.Date, SlotName: key.Slot}
}

func (h *connectHandler) preparedMessage(group internal.PreparedCoverage, draft internal.Draft, recorded map[internal.MealSlotKey]bool) *v1.PreparedCoverageGroup {
	result := &v1.PreparedCoverageGroup{Source: planSlotMessage(group.Source), RecipeId: group.Recipe.ID, RecipeRevision: group.Recipe.Revision,
		Unit: group.Unit, BatchIds: group.BatchIDs, Planned: group.Planned.String(), Actual: group.Actual.String(),
		Available: group.Available.String(), Shortfall: group.Shortfall.String()}
	for _, meal := range draft.Occurrences {
		if meal.Key() == group.Source {
			result.RecipeName = meal.RecipeName
			break
		}
	}
	today := h.planningLocalDate()
	for _, row := range group.Reservations {
		covered, _ := decimalx.Add(row.Reserved, row.Consumed)
		result.Reservations = append(result.Reservations, &v1.PreparedReservation{Meal: planSlotMessage(row.Meal),
			Planned: row.Requested.String(), Covered: covered.String(), Taken: row.Consumed.String(), Shortfall: row.Shortfall.String(),
			State: string(row.State), Locked: row.Locked,
			CanRepair: row.Meal != group.Source && row.Meal.Date >= today && !recorded[row.Meal] && !row.Locked && !row.Recorded &&
				(row.State == internal.PreparedPartial || row.State == internal.PreparedShortfall)})
	}
	return result
}

func getPreparedGroup(groups []internal.PreparedCoverage, source internal.MealSlotKey) (internal.PreparedCoverage, bool) {
	for _, group := range groups {
		if group.Source == source {
			return group, true
		}
	}
	return internal.PreparedCoverage{}, false
}

func (h *connectHandler) GetPreparedCoverage(ctx context.Context, request *connect.Request[v1.GetPreparedCoverageRequest]) (*connect.Response[v1.GetPreparedCoverageResponse], error) {
	req := request.Msg
	if req.WorkspaceId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	from, fromErr := parseLocalDate(req.FromDate)
	to, toErr := parseLocalDate(req.ToDate)
	if fromErr != nil || toErr != nil || from.After(to) || to.Sub(from) > 31*24*time.Hour {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a local date range up to 32 days is required"))
	}
	if _, err := h.workspaces.Get(ctx, req.WorkspaceId, workspace.LocalOwnerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	state, err := h.loadPreparedState(ctx, req.WorkspaceId)
	if err != nil {
		return nil, scopeEvidenceError(err)
	}
	response := &v1.GetPreparedCoverageResponse{Revision: state.Revision}
	for _, group := range internal.ProjectPreparedCoverage(state.Draft.Occurrences, state.Batches, state.Portions) {
		for _, row := range group.Reservations {
			if row.Meal.Date >= req.FromDate && row.Meal.Date <= req.ToDate {
				response.Groups = append(response.Groups, h.preparedMessage(group, state.Draft, state.Recorded))
				break
			}
		}
	}
	return connect.NewResponse(response), nil
}

func availabilityReference(group internal.PreparedCoverage) (string, error) {
	scope := base64.RawURLEncoding.EncodeToString([]byte(group.Source.Date + "\x00" + group.Source.Slot))
	return jsonImpactReference(preparedAvailabilityImpact+":"+scope, group)
}

func (h *connectHandler) validatePreparedReference(ctx context.Context, workspaceID string, before internal.Draft, reference string) error {
	stale := staleReviewInputError{kind: "measured portions", expected: reference, actual: "unavailable"}
	ref, _ := strings.CutPrefix(reference, preparedAvailabilityImpact+":")
	encoded, _, ok := strings.Cut(ref, ":")
	if !ok {
		return stale
	}
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return stale
	}
	date, slot, ok := strings.Cut(string(decoded), "\x00")
	if !ok || slot == "" || h.planFacts == nil {
		return stale
	}
	batches, portions, err := readPreparedInputs(ctx, h.planFacts, workspaceID)
	if err != nil {
		return err
	}
	group, ok := getPreparedGroup(internal.ProjectPreparedCoverage(before.Occurrences, batches, portions), internal.MealSlotKey{Date: date, Slot: slot})
	if !ok {
		return stale
	}
	actual, err := availabilityReference(group)
	if err != nil {
		return err
	}
	if actual != reference {
		return staleReviewInputError{kind: "measured portions", expected: reference, actual: actual}
	}
	return nil
}

func (h *connectHandler) PreviewPreparedRepair(ctx context.Context, request *connect.Request[v1.PreviewPreparedRepairRequest]) (*connect.Response[v1.PreviewPreparedRepairResponse], error) {
	req := request.Msg
	source, sourceErr := asPlanSlot(req.Source)
	target, targetErr := asPlanSlot(req.Meal)
	if req.WorkspaceId == "" || sourceErr != nil || targetErr != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("workspace, source slot and affected meal are required"))
	}
	if _, err := h.workspaces.Get(ctx, req.WorkspaceId, workspace.LocalOwnerSubject); err != nil {
		return nil, planningWorkspaceError(err)
	}
	state, err := h.loadPreparedState(ctx, req.WorkspaceId)
	if err != nil {
		return nil, scopeEvidenceError(err)
	}
	if state.Revision != req.ExpectedRevision {
		return nil, connect.NewError(connect.CodeAborted, internal.ErrStaleInputs{WorkspaceID: req.WorkspaceId, Expected: req.ExpectedRevision, Actual: state.Revision})
	}
	if state.Recorded[target] || target.Date < h.planningLocalDate() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("a past meal or recorded intake cannot be repaired"))
	}
	before, ok := getPreparedGroup(internal.ProjectPreparedCoverage(state.Draft.Occurrences, state.Batches, state.Portions), source)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the selected prepared batch is no longer linked to this plan"))
	}
	choice := internal.PreparedRepairChoice{Meal: target, Action: internal.PreparedRepairAction(req.Action)}
	active, err := h.activeSwapProfile(ctx, req.WorkspaceId)
	if err != nil {
		return nil, err
	}
	if choice.Action == internal.PreparedRepairReplace {
		preferences, err := h.preferenceState(ctx, req.WorkspaceId)
		if err != nil {
			return nil, scopeEvidenceError(err)
		}
		items, err := h.resolveDependentChoices(ctx, req.WorkspaceId, []*v1.DependentSwapChoice{{
			Date: target.Date, SlotName: target.Slot, ReplacementRecipeId: req.ReplacementRecipeId, ReplacementRecipeRevision: req.ReplacementRecipeRevision,
		}}, active, preferences)
		if err != nil {
			return nil, err
		}
		choice.Replacement = internal.RecipeVersion{ID: items[0].ReplacementID, Revision: items[0].ReplacementRevision}
		choice.ReplacementName = items[0].ReplacementName
	} else if req.ReplacementRecipeId != "" || req.ReplacementRecipeRevision != 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a replacement belongs only to the replace decision"))
	}
	proposed, err := internal.PreviewPreparedRepair(state.Draft, before, choice)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	// Bind the current scoped rules and pinned replacement. Historical plan
	// input references may represent an unrelated generated week.
	proposed.InputReferences = []string{"workspace:" + req.WorkspaceId, fmt.Sprintf("profile:%d", active.Revision)}
	if choice.Replacement.ID != "" {
		appendPlanInputReference(&proposed, fmt.Sprintf("recipe:%s:%d", choice.Replacement.ID, choice.Replacement.Revision))
	}
	ref, err := availabilityReference(before)
	if err != nil {
		return nil, scopeEvidenceError(err)
	}
	appendPlanInputReference(&proposed, ref)
	impacts, err := h.reviewPlanTransition(ctx, req.WorkspaceId, state.Revision, state.Draft, &proposed, true)
	if err != nil {
		return nil, err
	}
	marshalGroup := protojson.MarshalOptions{EmitUnpopulated: true}
	beforeJSON, err := marshalGroup.Marshal(h.preparedMessage(before, state.Draft, state.Recorded))
	if err != nil {
		return nil, scopeEvidenceError(err)
	}
	var afterJSON json.RawMessage
	if after, ok := getPreparedGroup(internal.ProjectPreparedCoverage(proposed.Occurrences, state.Batches, state.Portions), source); ok {
		afterJSON, err = marshalGroup.Marshal(h.preparedMessage(after, proposed, state.Recorded))
		if err != nil {
			return nil, scopeEvidenceError(err)
		}
	}
	encoded, err := json.Marshal(struct {
		Draft  internal.Draft  `json:"draft"`
		Before json.RawMessage `json:"before"`
		After  json.RawMessage `json:"after,omitempty"`
		planTransitionImpacts
	}{proposed, beforeJSON, afterJSON, impacts})
	if err != nil {
		return nil, scopeEvidenceError(err)
	}
	return connect.NewResponse(&v1.PreviewPreparedRepairResponse{Revision: state.Revision, PreviewJson: string(encoded)}), nil
}
