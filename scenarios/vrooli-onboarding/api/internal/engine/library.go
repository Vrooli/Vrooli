package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// This file puts the library's plans through the engine: a plan becomes a run, and
// a run becomes something a person can follow.

const libraryPlanTTL = 15 * time.Minute

// libraryStep is what the library keeps with an item of its run.
type libraryStep struct {
	Change json.RawMessage `json:"change"`
	Undo   json.RawMessage `json:"undo,omitempty"`
	Final  bool            `json:"final,omitempty"`
}

// Changes plans, makes and follows changes.
type Changes struct {
	library *library.Library
	planner *library.Planner
}

var (
	errPlanMoved        = connect.NewError(connect.CodeAborted, errors.New("something changed since you were asked, so nothing was done. Look at the changes again"))
	errPlanUnknown      = connect.NewError(connect.CodeInvalidArgument, errors.New("this list of changes is not one we made. Ask for it again"))
	errPlanOtherActor   = connect.NewError(connect.CodePermissionDenied, errors.New("this review belongs to another person. Ask for a new plan"))
	errPlanEmpty        = connect.NewError(connect.CodeInvalidArgument, errors.New("there is nothing to change"))
	errChangeBusy       = connect.NewError(connect.CodeFailedPrecondition, errors.New("another change is still being made. Wait until it is done"))
	errChangeUnreadable = connect.NewError(connect.CodeDataLoss, errors.New("the record of this change is damaged, so we cannot say how it went. Look whether everything works"))
	errNoChange         = connect.NewError(connect.CodeNotFound, errors.New("there is no such change"))
)

func (c Changes) PlanChange(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	return c.planReview(ctx, wishes, "")
}

// PlanReview replans the wishes behind a short-lived local review handle on
// the same computer. It never accepts or echoes a private locator from a
// client.
func (c Changes) PlanReview(ctx context.Context, target, handle string, lifts []*libraryv1.Lift) (*libraryv1.PlanChangeResponse, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		target = localTarget
	}
	handle = strings.TrimSpace(handle)
	if target != localTarget || handle == "" {
		return nil, errPlanUnknown
	}
	record, err := loadPlanReview(handle)
	if err != nil || record.Target != target {
		return nil, errPlanUnknown
	}
	actorSource, actorSubject := planReviewActor(ctx)
	if !planReviewActorMatches(record, actorSource, actorSubject) {
		return nil, errPlanOtherActor
	}
	if err := planReviewExpiry(record, installation.Now()); err != nil {
		return nil, err
	}
	wishes, err := decodePlanWishes(record.Wishes)
	if err != nil {
		return nil, err
	}
	if len(lifts) > 0 {
		if err := applyReviewLifts(wishes, lifts); err != nil {
			return nil, err
		}
	}
	return c.planReview(ctx, wishes, handle)
}

func (c Changes) planReview(ctx context.Context, wishes []*libraryv1.Wish, existingID string) (*libraryv1.PlanChangeResponse, error) {
	plan, err := c.planner.Plan(ctx, wishes)
	if err != nil {
		return nil, err
	}
	expires := installation.Now().Add(libraryPlanTTL).UTC().Truncate(time.Second)
	id := existingID
	if len(wishes) > 0 {
		if id == "" {
			if id, err = newOpaqueID("plan"); err != nil {
				return nil, err
			}
		}
		if err := persistPlanReview(ctx, id, wishes, expires); err != nil {
			return nil, err
		}
	}
	answer := &libraryv1.PlanChangeResponse{
		Computer: c.library.ThisComputer(), PlanId: id, PlanDigest: plan.Digest, Revision: plan.Revision, ExpiresAt: timestamppb.New(expires),
		Blockers: plan.Blockers, Warnings: plan.Warnings, Lifts: plan.Lifts, Desktop: c.library.Files != nil && c.library.Files.Bundled,
		BlockedSpace: plan.BlockedSpace,
	}
	for _, step := range plan.Steps {
		answer.Changes = append(answer.Changes, step.Change)
	}
	return answer, nil
}

// PageOf is the page of the screens that shows the same wishes to a person. They
// are planned again there, so the yes is about what is true at that moment.
func (Changes) PageOf(id string) (string, bool) {
	record, err := loadPlanReview(strings.TrimSpace(id))
	if err != nil {
		return "", false
	}
	if err := planReviewExpiry(record, installation.Now()); err != nil {
		return "", false
	}
	return "/plan?review=" + url.QueryEscape(record.PlanID), true
}

// ApplyChange is the yes to one exact plan. The digest covers every sentence the
// person saw, so what is done is what was read.
func (c Changes) ApplyChange(ctx context.Context, request *libraryv1.ApplyChangeRequest) (*libraryv1.ApplyChangeResponse, error) {
	target := strings.TrimSpace(request.GetTarget())
	if target == "" {
		target = localTarget
	}
	planID := strings.TrimSpace(request.GetPlanId())
	if target != localTarget || planID == "" {
		return nil, errPlanUnknown
	}
	asked := applyAdmissionRecord{Target: target, PlanID: planID, PlanDigest: request.GetPlanDigest(), IdempotencyKey: request.GetIdempotencyKey()}
	run, err := admitRun(ctx, asked, func(actorSource, actorSubject string) (applyRun, error) {
		earlier, err := readApplyRunJournals()
		if err != nil {
			return applyRun{}, err
		}
		if _, busy := runningApply(earlier, localTarget); busy {
			return applyRun{}, errChangeBusy
		}
		record, err := loadPlanReview(planID)
		if err != nil || record.Target != target {
			return applyRun{}, errPlanUnknown
		}
		if !planReviewActorMatches(record, actorSource, actorSubject) {
			return applyRun{}, errPlanOtherActor
		}
		if err := planReviewExpiry(record, installation.Now()); err != nil {
			return applyRun{}, err
		}
		wishes, err := decodePlanWishes(record.Wishes)
		if err != nil {
			return applyRun{}, err
		}
		plan, err := c.planner.Plan(ctx, wishes)
		if err != nil {
			return applyRun{}, err
		}
		if plan.Digest != request.GetPlanDigest() {
			return applyRun{}, errPlanMoved
		}
		if len(plan.Blockers) > 0 {
			return applyRun{}, connect.NewError(connect.CodeFailedPrecondition, errors.New(strings.Join(plan.Blockers, " ")))
		}
		if err := sealPlanSources(&plan, planID); err != nil {
			return applyRun{}, err
		}
		return libraryRun(plan)
	})
	if err != nil {
		return nil, err
	}
	if run, err = launchApplyRun(ctx, run); err != nil {
		return nil, fmt.Errorf("the change could not be started: %w", err)
	}
	return &libraryv1.ApplyChangeResponse{Computer: c.library.ThisComputer(), ChangeId: run.ID}, nil
}

// libraryRun turns a plan into one change the engine can follow.
func libraryRun(plan library.Plan) (applyRun, error) {
	run := newApplyRun(applyFromLibrary, localTarget, plan.Digest)
	for _, step := range plan.Steps {
		kept := &libraryStep{Final: step.Final}
		var err error
		if kept.Change, err = protojson.Marshal(step.Change); err != nil {
			return applyRun{}, err
		}
		if step.Undo != nil {
			if kept.Undo, err = protojson.Marshal(step.Undo); err != nil {
				return applyRun{}, err
			}
		}
		run.Items = append(run.Items, applyItemResult{
			applyItem: applyItem{ID: step.Change.GetId(), Kind: "library", Name: step.Subject, Action: step.Action, Value: step.Value, Dependencies: step.Needs, Required: true, Privileged: step.Privileged},
			Library:   kept, Outcome: applyItemPending,
		})
	}
	return run, nil
}

// GetChange says how far a change is.
func (c Changes) GetChange(ctx context.Context, id string) (*libraryv1.GetChangeResponse, error) {
	if !validApplyRunID(id) {
		return nil, errNoChange
	}
	run, err := loadPersistedApplyRun(id)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errNoChange
	}
	if err != nil {
		slog.Warn("a change cannot be read", "change", id, "error", err)
		return nil, errChangeUnreadable
	}
	run = observedRun(run)
	steps, err := c.stepsOf(ctx, run)
	if err != nil {
		return nil, err
	}
	answer := &libraryv1.GetChangeResponse{Computer: c.library.ThisComputer(), Desktop: c.library.Files != nil && c.library.Files.Bundled, ChangeId: run.ID, Finished: run.Status.Terminal(), StartedAt: readTime(run.StartedAt), FinishedAt: readTime(run.CompletedAt), Steps: steps}
	if answer.Finished {
		c.library.Forget()
		if answer.Undo, err = undoOf(run); err != nil {
			return nil, err
		}
	}
	return answer, nil
}

const usualPageOfChanges = 20

// ListChanges reads back the changes a person said yes to, newest first. It opens
// only the files of its own page, so a long history costs nothing.
func (c Changes) ListChanges(ctx context.Context, request *libraryv1.ListChangesRequest) (*libraryv1.ListChangesResponse, error) {
	size := int(request.GetPageSize())
	if size == 0 {
		size = usualPageOfChanges
	}
	before := request.GetPageToken()
	if before != "" && !validApplyRunID(before) {
		return nil, library.ErrPage
	}
	ids, err := applyRunIDs()
	if err != nil {
		return nil, fmt.Errorf("the earlier changes cannot be read: %w", err)
	}
	answer := &libraryv1.ListChangesResponse{Computer: c.library.ThisComputer()}
	for _, id := range slices.Backward(ids) {
		if before != "" && id >= before {
			continue
		}
		past, err := c.pastOf(ctx, id)
		if err != nil {
			slog.Warn("an earlier change cannot be read, so it is left out", "change", id, "error", err)
			continue
		}
		if past == nil {
			continue
		}
		if len(answer.Changes) == size {
			answer.NextPageToken = answer.Changes[size-1].GetChangeId()
			break
		}
		answer.Changes = append(answer.Changes, past)
	}
	return answer, nil
}

// pastOf sums up one change. It is nil for a run that had nothing to change.
func (c Changes) pastOf(ctx context.Context, id string) (*libraryv1.Past, error) {
	run, err := loadPersistedApplyRun(id)
	if err != nil {
		return nil, err
	}
	run = observedRun(run)
	steps, err := c.stepsOf(ctx, run)
	if err != nil {
		return nil, err
	}
	if len(steps) == 0 {
		return nil, nil
	}
	past := &libraryv1.Past{ChangeId: run.ID, Sentence: sumUp(steps), At: readTime(run.StartedAt), Finished: run.Status.Terminal()}
	for _, step := range steps {
		if step.State == libraryv1.StepState_STEP_STATE_FAILED || step.State == libraryv1.StepState_STEP_STATE_BLOCKED {
			past.FailedCount++
		}
	}
	if past.Finished {
		undo, err := undoOf(run)
		if err != nil {
			return nil, err
		}
		past.CanUndo = len(undo) > 0
	}
	return past, nil
}

// sumUp says a whole change in one sentence: what was asked for first, and how
// much more there was. What came along by itself is never the headline.
func sumUp(steps []*libraryv1.Step) string {
	if len(steps) == 0 {
		return ""
	}
	first := max(0, slices.IndexFunc(steps, func(step *libraryv1.Step) bool { return !step.GetChange().GetBroughtAlong() }))
	sentence := steps[first].GetChange().GetSentence()
	switch more := len(steps) - 1; more {
	case 0:
		return sentence
	case 1:
		return strings.TrimSuffix(sentence, ".") + ", and 1 more change."
	default:
		return fmt.Sprintf("%s, and %d more changes.", strings.TrimSuffix(sentence, "."), more)
	}
}

func readTime(text string) *timestamppb.Timestamp {
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return nil
	}
	return timestamppb.New(at)
}

var stepStates = map[applyItemOutcome]libraryv1.StepState{
	applyItemPending:          libraryv1.StepState_STEP_STATE_WAITING,
	applyItemApplying:         libraryv1.StepState_STEP_STATE_WORKING,
	applyItemApplied:          libraryv1.StepState_STEP_STATE_DONE,
	applyItemAlreadySatisfied: libraryv1.StepState_STEP_STATE_DONE,
	applyItemNotApplicable:    libraryv1.StepState_STEP_STATE_DONE,
	applyItemSkippedSelf:      libraryv1.StepState_STEP_STATE_DONE,
	applyItemFailed:           libraryv1.StepState_STEP_STATE_FAILED,
	applyItemTimedOut:         libraryv1.StepState_STEP_STATE_FAILED,
	applyItemNeedsElevation:   libraryv1.StepState_STEP_STATE_FAILED,
	applyItemIndeterminate:    libraryv1.StepState_STEP_STATE_FAILED,
	applyItemBlocked:          libraryv1.StepState_STEP_STATE_BLOCKED,
}

// alreadySo are the items of a run that changed nothing.
var alreadySo = []applyItemOutcome{applyItemAlreadySatisfied, applyItemNotApplicable, applyItemSkippedSelf}

func (c Changes) stepsOf(ctx context.Context, run applyRun) ([]*libraryv1.Step, error) {
	steps := make([]*libraryv1.Step, 0, len(run.Items))
	for _, item := range run.Items {
		if run.Source == applyFromSelection {
			if slices.Contains(alreadySo, item.Outcome) {
				continue
			}
			words, err := protojson.Marshal(changeOf(item.applyItem, c.library.NameOf(ctx, item.Name)))
			if err != nil {
				return nil, err
			}
			item.Library = &libraryStep{Change: words}
		}
		step, err := stepOf(run, item)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return steps, nil
}

// changeOf puts one item of a selection run into the words of the library. Such a
// run was asked for on another screen, and is the same kind of change.
func changeOf(item applyItem, name string) *libraryv1.Change {
	change := &libraryv1.Change{Id: item.ID, SubjectId: item.Name, SubjectName: name}
	switch item.Action {
	case applydomain.SetMode:
		change.Kind, change.Sentence = libraryv1.ChangeKind_CHANGE_KIND_SET_MODE, library.SayMode(name, library.WireMode(operatorstate.Mode(item.Value)))
	case applydomain.SetEngine:
		change.Kind, change.Sentence = libraryv1.ChangeKind_CHANGE_KIND_START_PART, name+" is turned on."
	case applydomain.InstallTool:
		change.Kind, change.Sentence = libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER, name+" is installed on this computer."
	default:
		change.Kind, change.Sentence = libraryv1.ChangeKind_CHANGE_KIND_CHANGE_COMPUTER, "A setting of this computer changes: "+name+"."
	}
	return change
}

func stepOf(run applyRun, item applyItemResult) (*libraryv1.Step, error) {
	step := &libraryv1.Step{Change: &libraryv1.Change{}, State: stepStates[item.Outcome]}
	if item.Library == nil {
		return nil, fmt.Errorf("change %s has a step without its words", run.ID)
	}
	if err := protojson.Unmarshal(item.Library.Change, step.Change); err != nil {
		return nil, fmt.Errorf("read change %s: %w", run.ID, err)
	}
	switch item.Outcome {
	case applyItemPending:
		if run.Status.Terminal() {
			step.State, step.Error = libraryv1.StepState_STEP_STATE_BLOCKED, "This was not tried, because the change stopped before it."
			step.NextAction = "Ask for it again."
		}
	case applyItemBlocked:
		step.Error = "This was not tried, because something it needs did not work."
	case applyItemTimedOut:
		step.Error, step.NextAction = "It took too long.", "Look whether it works now. If not, try again."
	case applyItemIndeterminate:
		step.Error, step.NextAction = "It stopped halfway, so we cannot say whether it worked.", "Look whether it works now. If not, try again."
	case applyItemNeedsElevation:
		step.Error, step.NextAction = "This computer did not allow the change.", "Allow Vrooli to change this computer in its setup, then try again."
	case applyItemFailed:
		step.Error, step.NextAction = failure(item), "Try again."
	}
	return step, nil
}

// commandActions run a plain command, and its words are not for a person.
var commandActions = []applydomain.Action{applydomain.InstallTool, applydomain.ApplySafeguard, applydomain.RestartApp}

func failure(item applyItemResult) string {
	if slices.Contains(commandActions, item.Action) || strings.TrimSpace(item.Error) == "" {
		return "It did not work."
	}
	text := strings.TrimSpace(item.Error)
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// undoOf lists the wishes that put everything back, last change first. When one
// change is gone for good there is no way back, and a part of one is not offered
// as if it were all.
func undoOf(run applyRun) ([]*libraryv1.Wish, error) {
	var undo []*libraryv1.Wish
	for _, item := range slices.Backward(run.Items) {
		if item.Library == nil || !mayHaveChanged(item) {
			continue
		}
		if item.Library.Final {
			return nil, nil
		}
		if len(item.Library.Undo) == 0 {
			continue
		}
		wish := &libraryv1.Wish{}
		if err := protojson.Unmarshal(item.Library.Undo, wish); err != nil {
			return nil, fmt.Errorf("read change %s: %w", run.ID, err)
		}
		undo = append(undo, wish)
	}
	return undo, nil
}

// mayHaveChanged: a mode or a switch is stored before it is made so, and can stay
// stored when the rest failed. The installer takes its own failures back.
func mayHaveChanged(item applyItemResult) bool {
	switch item.Outcome {
	case applyItemApplied, applyItemIndeterminate:
		return true
	case applyItemFailed, applyItemTimedOut:
		return item.Action == applydomain.SetMode || item.Action == applydomain.SetEngine
	default:
		return false
	}
}

// hostNeeds says which tools and settings of this computer are missing.
type hostNeeds struct{}

func (hostNeeds) Missing(ctx context.Context, files []string) ([]library.HostChange, []string, error) {
	root, err := installation.Catalog()
	if err != nil {
		return nil, nil, err
	}
	state, err := installation.LoadSettings(ctx)
	if err != nil {
		return nil, nil, err
	}
	requirements, err := hostcheck.In(root, state, files)
	if err != nil {
		return nil, nil, err
	}
	var changes []library.HostChange
	var warnings []string
	add := func(item hostcheck.Item, status string, action applydomain.Action, sentence string) {
		switch {
		case status == "missing":
			changes = append(changes, library.HostChange{Action: action, Name: item.Name, Sentence: sentence, Privileged: item.Privilege == "elevated"})
		case status == hostcheck.NotKnown && item.Required:
			warnings = append(warnings, fmt.Sprintf("We could not check whether this computer has %s, and it is needed.", item.Name))
		}
	}
	for _, item := range requirements.Tools {
		add(item, hostcheck.InspectTool(item).Status, applydomain.InstallTool, item.Name+" is installed on this computer.")
	}
	for _, item := range requirements.Safeguards {
		sentence := "A setting of this computer changes: " + strings.TrimSuffix(firstNonBlank(item.Description, item.Name), ".") + "."
		add(item, hostcheck.InspectSafeguard(root, item).Status, applydomain.ApplySafeguard, sentence)
	}
	return changes, warnings, nil
}

func firstNonBlank(texts ...string) string {
	for _, text := range texts {
		if text = strings.TrimSpace(text); text != "" {
			return text
		}
	}
	return ""
}

func ForLibrary(apps *library.Library) Changes {
	planner := &library.Planner{Library: apps, Packages: doors.Packages(), Host: hostNeeds{}, Waiting: settingsWait}
	if rules := doors.OpenRules(); rules != nil {
		planner.Rules = rules
	}
	return Changes{library: apps, planner: planner}
}

const settingsWaitSentence = "Vrooli was updated and needs one step first. Until then nothing can be turned on or off here."

// settingsWait says why modes cannot be stored: settings from an older Vrooli are
// read here, and only the installed one moves them over.
func settingsWait(ctx context.Context) (string, error) {
	older, err := installation.SettingsStore().NeedsMove(ctx)
	if err != nil || !older {
		return "", err
	}
	return settingsWaitSentence, nil
}
