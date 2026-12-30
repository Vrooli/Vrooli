package engine

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"bytes"
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	applyv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/apply"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	applydomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestAddingAnAppAndTakingItBack(t *testing.T) {
	server, door := fixture(t)
	plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"))
	if len(plan.Changes) != 2 || !plan.Changes[0].BroughtAlong || len(plan.Blockers) != 0 {
		t.Fatalf("plan = %v", plan)
	}
	if calls := door.Calls(); len(calls) != 0 {
		t.Fatalf("a plan did something: %v", calls)
	}
	code, id := fakecomputer.SayYes(t, server, plan, "first")
	if code != http.StatusOK {
		t.Fatalf("ApplyChange = %d", code)
	}
	change := fakecomputer.Follow(t, server, id)
	for _, step := range change.Steps {
		if step.State != libraryv1.StepState_STEP_STATE_DONE {
			t.Errorf("step = %v", step)
		}
	}
	if got := door.Calls(); !slices.Equal(got, []string{"when_needed:speller", "always_on:writer"}) {
		t.Errorf("done = %v, want the helper before the app", got)
	}
	if writer, speller := fakecomputer.ShelfOf(t, server, "writer"), fakecomputer.ShelfOf(t, server, "speller"); writer != libraryv1.Shelf_SHELF_YOURS || speller != libraryv1.Shelf_SHELF_HELPER {
		t.Errorf("writer is on %v, speller on %v", writer, speller)
	}

	back := fakecomputer.Plan(t, server, change.Undo...)
	if len(back.Blockers) != 0 {
		t.Fatalf("the way back is blocked: %v", back.Blockers)
	}
	id = fakecomputer.MustSayYes(t, server, back, "back")
	fakecomputer.Follow(t, server, id)
	// They are here and not set up, as before. Nothing refuses to start them.
	for _, id := range []string{"writer", "speller"} {
		if mode, set := door.Modes[id]; set {
			t.Errorf("%s is %q after going back", id, mode)
		}
	}
}

// Another screen may ask for the setup as a whole. It is the same engine, the same
// record and the same yes, so the library shows it like a change of its own.
func TestAChangeFromAnotherScreenIsTheSameChange(t *testing.T) {
	server, door := fixture(t)
	path, err := installation.SettingsPath()
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, path, `{"version":"1.0.0","apps":{"writer":{"mode":"always_on"}}}`)
	first := fakecomputer.Do(t, server, http.MethodPost, "/vrooli.vrooli_onboarding.v1.apply.ApplyService/StartApply", prepareApplyRequest(t, server, "same"))
	var started applyv1.StartApplyResponse
	if err := protojson.Unmarshal(first.Body.Bytes(), &started); err != nil || started.GetRun().GetRunId() == "" {
		t.Fatalf("start = %v, %s", err, first.Body)
	}
	id := started.GetRun().GetRunId()
	change := fakecomputer.Follow(t, server, id)
	at := slices.IndexFunc(change.GetSteps(), func(step *libraryv1.Step) bool { return step.GetChange().GetSubjectId() == "writer" })
	if at < 0 {
		t.Fatalf("steps = %v", change.GetSteps())
	}
	if step := change.GetSteps()[at]; step.GetState() != libraryv1.StepState_STEP_STATE_DONE || step.GetChange().GetSentence() != "Writer stays on, and starts with this computer." || step.GetChange().GetKind() != libraryv1.ChangeKind_CHANGE_KIND_SET_MODE {
		t.Errorf("step = %v", step)
	}
	if !slices.Contains(door.Calls(), "always_on:writer") {
		t.Errorf("done = %v", door.Calls())
	}
	_, listed := fakecomputer.Call(t, server, "ListChanges", &libraryv1.ListChangesRequest{Target: "local"}, &libraryv1.ListChangesResponse{})
	if len(listed.GetChanges()) != 1 || listed.GetChanges()[0].GetChangeId() != id || !listed.GetChanges()[0].GetFinished() {
		t.Errorf("listed = %v", listed)
	}
}

// A lost answer is asked for again. That must not do the change twice.
func TestTheSameYesTwiceIsOneChange(t *testing.T) {
	server, door := fixture(t)
	plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("speller"))
	first := fakecomputer.MustSayYes(t, server, plan, "same")
	fakecomputer.Follow(t, server, first)
	code, again := fakecomputer.SayYes(t, server, plan, "same")
	if code != http.StatusOK || again != first {
		t.Errorf("second yes = %d, %s, want %s", code, again, first)
	}
	if calls := door.Calls(); len(calls) != 1 {
		t.Errorf("done = %v", calls)
	}
}

func TestAYesToAnOldPlanDoesNothing(t *testing.T) {
	server, door := fixture(t)
	plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"))
	door.With(func() {
		door.Modes["speller"] = operatorstate.ModeAlwaysOn
	})
	if code, _ := fakecomputer.SayYes(t, server, plan, "late"); code != http.StatusConflict {
		t.Errorf("a plan that moved = %d, want 409", code)
	}
	other := fakecomputer.Plan(t, server, fakecomputer.AddWish("speller"))
	other.PlanDigest = plan.PlanDigest
	if code, _ := fakecomputer.SayYes(t, server, other, "mixed"); code != http.StatusConflict {
		t.Errorf("a digest of another plan = %d, want 409", code)
	}
	now := installation.Now
	t.Cleanup(func() { installation.Now = now })
	fresh := fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"))
	installation.Now = func() time.Time { return now().Add(libraryPlanTTL + time.Second) }
	if code, _ := fakecomputer.SayYes(t, server, fresh, "expired"); code != http.StatusConflict {
		t.Errorf("a plan of 15 minutes ago = %d, want 409", code)
	}
	if calls := door.Calls(); len(calls) != 0 {
		t.Errorf("done = %v", calls)
	}
}

const writerWithRecords = `{"service":{"name":"writer","displayName":"Writer"},"dependencies":{"scenarios":{"speller":{"required":true}},"resources":{"postgres":{"required":true}}}}`

// On a busy computer parts fall asleep, answer late and come back all the time.
// None of that is a reason to ask a person again.
func TestAYesSurvivesWhatMovesByItself(t *testing.T) {
	for _, after := range []controlplane.State{controlplane.StateAsleep, controlplane.StateStopped, controlplane.StateTrouble, controlplane.StateUnknown} {
		server, door := fixture(t)
		testutil.Write(t, filepath.Join(os.Getenv("VROOLI_ROOT"), "scenarios", "writer", ".vrooli", "service.json"), writerWithRecords)
		plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"))
		door.Becomes(after)
		code, id := fakecomputer.SayYes(t, server, plan, "yes")
		if code != http.StatusOK {
			t.Errorf("a part that is now %s refuses the yes with %d", after, code)
			continue
		}
		fakecomputer.Follow(t, server, id)
	}
}

// A plan is made from what is true at that moment, not from a look of just before.
func TestAPlanSeesWhatChangedAMomentAgo(t *testing.T) {
	server, door := fixture(t)
	fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"))
	door.With(func() {
		door.Modes["speller"] = operatorstate.ModeAlwaysOn
	})
	plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"))
	for _, change := range plan.GetChanges() {
		if change.GetSubjectId() == "speller" {
			t.Errorf("the plan still says %q", change.GetSentence())
		}
	}
	fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, plan, "yes"))
}

// "Records is added" is only done when it answers. What stands on it is not tried.
func TestAPartThatDoesNotStartIsNotDone(t *testing.T) {
	server, door := fixture(t)
	testutil.Write(t, filepath.Join(os.Getenv("VROOLI_ROOT"), "scenarios", "writer", ".vrooli", "service.json"), writerWithRecords)
	door.Becomes(controlplane.StateNotInstalled)
	door.FailOn = "resource:postgres"
	change := fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("writer")), "yes"))
	states := map[string]*libraryv1.Step{}
	for _, step := range change.Steps {
		states[step.Change.SubjectId] = step
	}
	if part := states["postgres"]; part.GetState() != libraryv1.StepState_STEP_STATE_FAILED || !strings.Contains(part.GetError(), "Records did not start") {
		t.Errorf("the part = %v", part)
	}
	if app := states["writer"]; app.GetState() != libraryv1.StepState_STEP_STATE_BLOCKED {
		t.Errorf("the app that needs it = %v", app)
	}
	if door.Modes["writer"] != "" {
		t.Errorf("Writer is on without what it needs: %v, %v", door.Calls(), change.Steps)
	}
}

func TestABlockedPlanCannotBeSaidYesTo(t *testing.T) {
	server, door := fixture(t)
	plan := fakecomputer.Plan(t, server, fakecomputer.ModeWish("base", libraryv1.Mode_MODE_PUT_AWAY))
	if len(plan.Blockers) != 1 {
		t.Fatalf("blockers = %v", plan.Blockers)
	}
	if code, _ := fakecomputer.SayYes(t, server, plan, "forced"); code == http.StatusOK || len(door.Calls()) != 0 {
		t.Errorf("a blocked plan = %d, done = %v", code, door.Calls())
	}
}

func TestOneFailureStaysOneFailure(t *testing.T) {
	server, door := fixture(t)
	door.FailOn = "when_needed:speller"
	plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"))
	id := fakecomputer.MustSayYes(t, server, plan, "fails")
	change := fakecomputer.Follow(t, server, id)
	if change.Steps[0].State != libraryv1.StepState_STEP_STATE_FAILED || change.Steps[0].Error != "It did not answer in time." {
		t.Errorf("first step = %v", change.Steps[0])
	}
	if change.Steps[1].State != libraryv1.StepState_STEP_STATE_BLOCKED || change.Steps[1].Error == "" {
		t.Errorf("second step = %v", change.Steps[1])
	}
	// Trying again is allowed: nothing is held back by an earlier failure.
	door.With(func() {
		door.FailOn = ""
	})
	code, id := fakecomputer.SayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("writer")), "again")
	if code != http.StatusOK {
		t.Fatalf("a second try = %d", code)
	}
	if again := fakecomputer.Follow(t, server, id); again.Steps[1].State != libraryv1.StepState_STEP_STATE_DONE {
		t.Errorf("second try = %v", again.Steps)
	}
}

// An app that does not stop keeps the part it stands on. The way back then puts
// back only what really changed, the part before the apps.
func TestAPartGoesOnlyAfterItsAppsStopped(t *testing.T) {
	server, door := fixture(t)
	testutil.Write(t, filepath.Join(os.Getenv("VROOLI_ROOT"), "scenarios", "writer", ".vrooli", "service.json"),
		writerWithRecords)
	door.Modes["writer"], door.Modes["speller"] = operatorstate.ModeAlwaysOn, operatorstate.ModeAlwaysOn
	partOff := &libraryv1.Wish{Wish: &libraryv1.Wish_SetPart{SetPart: &libraryv1.SetPart{PartId: "postgres"}}}
	wishes := []*libraryv1.Wish{partOff, fakecomputer.ModeWish("speller", libraryv1.Mode_MODE_PUT_AWAY), fakecomputer.ModeWish("writer", libraryv1.Mode_MODE_PUT_AWAY)}

	door.FailOn = "put_away:writer"
	change := fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, wishes...), "stuck"))
	if calls := door.Calls(); !slices.Equal(calls, []string{"put_away:writer"}) {
		t.Errorf("done = %v, although Writer still runs", calls)
	}
	for index, want := range []libraryv1.StepState{libraryv1.StepState_STEP_STATE_FAILED, libraryv1.StepState_STEP_STATE_BLOCKED, libraryv1.StepState_STEP_STATE_BLOCKED} {
		if change.Steps[index].State != want {
			t.Errorf("step %d = %v", index, change.Steps[index])
		}
	}
	if len(change.Undo) != 1 || !proto.Equal(change.Undo[0], fakecomputer.ModeWish("writer", libraryv1.Mode_MODE_ALWAYS_ON)) {
		t.Errorf("way back = %v", change.Undo)
	}

	door.With(func() {
		door.FailOn, door.Done = "", nil
	})
	change = fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, wishes...), "all"))
	if calls := door.Calls(); !slices.Equal(calls, []string{"put_away:writer", "put_away:speller", "resource:postgres"}) {
		t.Errorf("done = %v", calls)
	}
	partOn := &libraryv1.Wish{Wish: &libraryv1.Wish_SetPart{SetPart: &libraryv1.SetPart{PartId: "postgres", On: true}}}
	want := []*libraryv1.Wish{partOn, fakecomputer.ModeWish("speller", libraryv1.Mode_MODE_ALWAYS_ON), fakecomputer.ModeWish("writer", libraryv1.Mode_MODE_ALWAYS_ON)}
	if !slices.EqualFunc(change.Undo, want, func(a, b *libraryv1.Wish) bool { return proto.Equal(a, b) }) {
		t.Errorf("way back = %v", change.Undo)
	}
}

func TestAPlanWithoutWishesChangesNothing(t *testing.T) {
	server, _ := fixture(t)
	plan, err := ForLibrary(wiring.Library(doors.House())).PlanChange(t.Context(), nil)
	if err != nil || len(plan.Changes)+len(plan.Blockers) != 0 {
		t.Fatalf("plan = %v, %v", plan, err)
	}
	if code, _ := fakecomputer.SayYes(t, server, plan, "nothing"); code != http.StatusBadRequest {
		t.Errorf("a yes to nothing = %d", code)
	}
}

func TestOlderSettingsAreSaidBeforeTheYes(t *testing.T) {
	server, door := fixture(t)
	testutil.Write(t, testutil.SettingsFile(t, os.Getenv("VROOLI_ROOT")), `{"version":"1.3.0","core":{"seed":["base"]}}`)
	plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("speller"))
	if !slices.Contains(plan.Blockers, settingsWaitSentence) {
		t.Errorf("blockers = %v", plan.Blockers)
	}
	if code, _ := fakecomputer.SayYes(t, server, plan, "early"); code == http.StatusOK || len(door.Calls()) != 0 {
		t.Errorf("a yes before the move = %d, %v", code, door.Calls())
	}
}

func TestOneChangeAtATime(t *testing.T) {
	server, _ := fixture(t)
	plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"))
	if err := persistApplyRun(applyRun{ID: "apply-busy", Target: localTarget, Status: applyRunApplying, StartedAt: installation.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	if code, _ := fakecomputer.SayYes(t, server, plan, "too-soon"); code == http.StatusOK {
		t.Error("two changes ran at the same time")
	}
	// Its process never came up. After a while that is clear, and life goes on.
	if err := persistApplyRun(applyRun{ID: "apply-busy", Target: localTarget, Status: applyRunPending, StartedAt: installation.Now().Add(-2 * staleApplyHeartbeat).UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	code, id := fakecomputer.SayYes(t, server, plan, "now")
	if code != http.StatusOK {
		t.Fatalf("a change that never started holds up everything: %d", code)
	}
	fakecomputer.Follow(t, server, id)
}

func TestOnlyWhatChangedIsUndone(t *testing.T) {
	undo := func(outcome applyItemOutcome, final bool, id string) applyItemResult {
		wish, err := protojson.Marshal(fakecomputer.AddWish(id))
		if err != nil {
			t.Fatal(err)
		}
		return applyItemResult{Outcome: outcome, Library: &libraryStep{Undo: wish, Final: final}}
	}
	run := applyRun{Items: []applyItemResult{undo(applyItemApplied, false, "one"), undo(applyItemBlocked, false, "two"), undo(applyItemApplied, false, "three")}}
	wishes, err := undoOf(run)
	if err != nil || len(wishes) != 2 || wishes[0].GetAddApp().AppId != "three" || wishes[1].GetAddApp().AppId != "one" {
		t.Errorf("undo = %v, %v", wishes, err)
	}
	run.Items = append(run.Items, undo(applyItemApplied, true, "gone"))
	if wishes, _ := undoOf(run); wishes != nil {
		t.Errorf("undo = %v, although something is gone for good", wishes)
	}
}

func listChanges(t *testing.T, server fakecomputer.Server, request *libraryv1.ListChangesRequest) *libraryv1.ListChangesResponse {
	t.Helper()
	request.Target = "local"
	code, answer := fakecomputer.Call(t, server, "ListChanges", request, &libraryv1.ListChangesResponse{})
	if code != http.StatusOK {
		t.Fatalf("ListChanges = %d", code)
	}
	return answer
}

func TestEarlierChangesAreListedNewestFirst(t *testing.T) {
	server, door := fixture(t)
	if none := listChanges(t, server, &libraryv1.ListChangesRequest{}); len(none.Changes) != 0 || none.GetComputer().GetTarget() != "local" {
		t.Fatalf("before any change = %v", none)
	}
	added := fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("writer")), "added")
	fakecomputer.Follow(t, server, added)
	door.With(func() {
		door.FailOn = "put_away:writer"
	})
	failed := fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.ModeWish("writer", libraryv1.Mode_MODE_PUT_AWAY)), "failed")
	fakecomputer.Follow(t, server, failed)

	all := listChanges(t, server, &libraryv1.ListChangesRequest{}).Changes
	if len(all) != 2 || all[0].ChangeId != failed || all[1].ChangeId != added {
		t.Fatalf("changes = %v", all)
	}
	// The helper came along. It is not what the person asked for.
	if got := all[1]; got.Sentence != "Writer is added and stays on, and 1 more change." || !got.Finished || got.FailedCount != 0 || !got.CanUndo || got.At == nil {
		t.Errorf("adding = %v", got)
	}
	if got := all[0]; got.FailedCount != 1 || !got.Finished {
		t.Errorf("the one that failed = %v", got)
	}

	page := listChanges(t, server, &libraryv1.ListChangesRequest{PageSize: 1})
	if len(page.Changes) != 1 || page.Changes[0].ChangeId != failed || page.NextPageToken == "" {
		t.Fatalf("first page = %v", page)
	}
	page = listChanges(t, server, &libraryv1.ListChangesRequest{PageSize: 1, PageToken: page.NextPageToken})
	if len(page.Changes) != 1 || page.Changes[0].ChangeId != added || page.NextPageToken != "" {
		t.Errorf("last page = %v", page)
	}
	if code, _ := fakecomputer.Call(t, server, "ListChanges", &libraryv1.ListChangesRequest{Target: "local", PageToken: "../x"}, &libraryv1.ListChangesResponse{}); code != http.StatusBadRequest {
		t.Errorf("a made-up page = %d", code)
	}
}

// A run that found everything done is no change, and one damaged file is not worth
// the whole list.
func TestOnlyRealAndReadableChangesAreListed(t *testing.T) {
	server, _ := fixture(t)
	id := fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("speller")), "one")
	fakecomputer.Follow(t, server, id)
	if err := persistApplyRun(applyRun{ID: "apply-setup", Source: applyFromSelection, Target: localTarget, Status: applyRunAlreadySatisfied, Items: []applyItemResult{{Outcome: applyItemAlreadySatisfied}}}); err != nil {
		t.Fatal(err)
	}
	path, err := applyRunPath("apply-damaged")
	if err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, path, "{")
	if all := listChanges(t, server, &libraryv1.ListChangesRequest{}).Changes; len(all) != 1 || all[0].ChangeId != id {
		t.Errorf("changes = %v", all)
	}
	for change, want := range map[string]int{"apply-setup": http.StatusOK, "apply-nobody": http.StatusNotFound, "../x": http.StatusNotFound, "apply-damaged": http.StatusInternalServerError} {
		if code, _ := fakecomputer.Call(t, server, "GetChange", &libraryv1.GetChangeRequest{Target: "local", ChangeId: change}, &libraryv1.GetChangeResponse{}); code != want {
			t.Errorf("GetChange(%s) = %d, want %d", change, code, want)
		}
	}
}

// Its process is gone, so its last steps were never tried. That is not a success.
func TestAChangeThatStoppedHalfwaySaysSo(t *testing.T) {
	server, _ := fixture(t)
	id := fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("writer")), "halfway")
	fakecomputer.Follow(t, server, id)
	run, err := loadPersistedApplyRun(id)
	if err != nil {
		t.Fatal(err)
	}
	run.Status, run.CompletedAt, run.RunnerPID = applyRunApplying, "", 0
	run.StartedAt = installation.Now().Add(-2 * staleApplyHeartbeat).UTC().Format(time.RFC3339)
	run.Heartbeat = run.StartedAt
	run.Items[1].Outcome = applyItemPending
	if err := persistApplyRun(run); err != nil {
		t.Fatal(err)
	}
	if past := listChanges(t, server, &libraryv1.ListChangesRequest{}).Changes[0]; !past.Finished || past.FailedCount != 1 {
		t.Errorf("past = %v", past)
	}
}

// Its process ended before it began, so nobody will ever go on with it.
func TestAChangeThatNeverBeganIsOver(t *testing.T) {
	server, door := fixture(t)
	id := fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("writer")), "never")
	fakecomputer.Follow(t, server, id)
	run, err := loadPersistedApplyRun(id)
	if err != nil {
		t.Fatal(err)
	}
	run.Status, run.CompletedAt, run.Heartbeat, run.RunnerPID = applyRunPending, "", "", 0
	run.StartedAt = installation.Now().Add(-2 * time.Minute).UTC().Format(time.RFC3339)
	for index := range run.Items {
		run.Items[index].Outcome = applyItemPending
	}
	if err := persistApplyRun(run); err != nil {
		t.Fatal(err)
	}
	door.With(func() {
		delete(door.Modes, "writer")
		delete(door.Modes, "speller")
	})
	code, over := fakecomputer.Call(t, server, "GetChange", &libraryv1.GetChangeRequest{Target: "local", ChangeId: id}, &libraryv1.GetChangeResponse{})
	if code != http.StatusOK || !over.GetFinished() || len(over.GetSteps()) == 0 {
		t.Fatalf("change = %d, %v", code, over)
	}
	for _, step := range over.GetSteps() {
		if step.GetState() != libraryv1.StepState_STEP_STATE_BLOCKED || step.GetError() == "" {
			t.Errorf("step = %v, want one that says it was not tried", step)
		}
	}
	fakecomputer.Follow(t, server, fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("writer")), "again"))
}

type returningPackages struct{ appinstall.Operator }

func (returningPackages) Apply(context.Context, appinstall.Wish, string, func(appinstall.Progress)) (appinstall.Outcome, error) {
	return appinstall.Outcome{Returned: true, Sentence: "The new one did not answer, so the old one is back.", Detail: "health check: connection refused"}, nil
}

func TestAnUpdateThatCameBackIsAFailedStep(t *testing.T) {
	previous := doors.Packages
	doors.Packages = func() appinstall.Operator { return returningPackages{} }
	t.Cleanup(func() { doors.Packages = previous })
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	err := (ControlPlane{}).ChangePackage(context.Background(), appinstall.Wish{Action: appinstall.ActionUpdate, App: "demo"}, "digest")
	if err == nil || !strings.Contains(err.Error(), "the old one is back") || strings.Contains(err.Error(), "connection refused") {
		t.Errorf("err = %v, want the sentence and not the technical reason", err)
	}
	if !strings.Contains(log.String(), "code=app_failure_returned") {
		t.Errorf("the bounded diagnostic code is missing: %s", log.String())
	}
	if strings.Contains(log.String(), "connection refused") || strings.Contains(log.String(), "demo") {
		t.Errorf("the log exposed raw details: %s", log.String())
	}
}

type rememberedWish struct {
	appinstall.Operator
	wish *appinstall.Wish
}

func (r rememberedWish) Apply(_ context.Context, wish appinstall.Wish, _ string, _ func(appinstall.Progress)) (appinstall.Outcome, error) {
	*r.wish = wish
	return appinstall.Outcome{}, nil
}

// The yes was given to one wish, and the installer has to get exactly that one.
func TestTheInstallerGetsTheWishThatWasAgreed(t *testing.T) {
	var got appinstall.Wish
	previous := doors.Packages
	doors.Packages = func() appinstall.Operator { return rememberedWish{wish: &got} }
	t.Cleanup(func() { doors.Packages = previous })
	want := appinstall.Wish{Action: appinstall.ActionRemove, App: "demo", Release: "1-mine"}
	value, err := applydomain.AgreedPackage{Wish: want, Digest: "digest"}.Value()
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []applydomain.Action{applydomain.AddPackage, applydomain.UpdatePackage, applydomain.GoBackPackage, applydomain.RemovePackage} {
		got = appinstall.Wish{}
		if err := applyEffects[action].run(t.Context(), ControlPlane{}, applyItem{Action: action, Name: "demo", Value: value}); err != nil || got != want {
			t.Errorf("%s became %+v, %v", action, got, err)
		}
		if err := applyEffects[action].run(t.Context(), ControlPlane{}, applyItem{Action: action, Name: "demo", Value: "digest"}); err == nil {
			t.Errorf("%s runs without knowing what was agreed", action)
		}
	}
}

// Everything a person can read must be free of our own words.
func TestLibraryAnswersUsePlainWords(t *testing.T) {
	server, door := fixture(t)
	door.FailOn = "when_needed:speller"
	plan := fakecomputer.Plan(t, server, fakecomputer.AddWish("writer"), fakecomputer.ModeWish("base", libraryv1.Mode_MODE_PUT_AWAY))
	said := append(append([]string{}, plan.Blockers...), plan.Warnings...)
	for _, change := range plan.Changes {
		said = append(said, change.Sentence)
	}
	id := fakecomputer.MustSayYes(t, server, fakecomputer.Plan(t, server, fakecomputer.AddWish("writer")), "words")
	for _, step := range fakecomputer.Follow(t, server, id).Steps {
		said = append(said, step.Error, step.NextAction)
	}
	said = append(said, settingsWaitSentence)
	for _, err := range []error{errPlanMoved, errPlanUnknown, errPlanEmpty, errChangeBusy, errNoChange, errChangeUnreadable} {
		said = append(said, err.Error())
	}
	for _, text := range said {
		for _, word := range []string{"scenario", "resource", "manifest", "closure", "apply"} {
			if strings.Contains(strings.ToLower(text), word) {
				t.Errorf("%q says %q", text, word)
			}
		}
	}
}
