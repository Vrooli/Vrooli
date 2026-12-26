package cooking

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	internal "nutrition-planner/internal/cooking"
	"nutrition-planner/internal/profile"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/workspace"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	cookingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/cooking"
	_ "modernc.org/sqlite"
)

type testWorkspaceService struct{ workspace.Service }

func (testWorkspaceService) Get(_ context.Context, id, owner string) (workspace.Workspace, error) {
	if id != "w1" {
		return workspace.Workspace{}, workspace.ErrNotFound{ID: id}
	}
	if owner != workspace.LocalOwnerSubject {
		return workspace.Workspace{}, workspace.ErrForbidden{ID: id}
	}
	return workspace.Workspace{ID: "w1", OwnerSubject: workspace.LocalOwnerSubject}, nil
}

type testRecipeService struct{ revision recipe.Recipe }

func (s testRecipeService) Create(context.Context, recipe.CreateInput) (recipe.Recipe, error) {
	return recipe.Recipe{}, nil
}
func (s testRecipeService) List(context.Context, string) ([]recipe.Recipe, error) { return nil, nil }
func (s testRecipeService) Get(context.Context, string, string) (recipe.Recipe, error) {
	return recipe.Recipe{}, nil
}
func (s testRecipeService) GetRevision(_ context.Context, id, workspaceID string, revision int64) (recipe.Recipe, error) {
	if id != s.revision.ID || workspaceID != s.revision.WorkspaceID || revision != s.revision.Revision {
		return recipe.Recipe{}, recipe.ErrNotFound{ID: id}
	}
	return s.revision, nil
}
func (s testRecipeService) Update(context.Context, recipe.UpdateInput) (recipe.Recipe, error) {
	return recipe.Recipe{}, nil
}

// [REQ:COOK-001]
func TestCookingConnectHandlerPinsWorkspaceRevisionAndRetriesFinish(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{internal.Schema(), profile.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	method := recipe.Method{ID: "stove", Name: "Stovetop", PreparationMode: "cooking", RequiredAppliances: []string{"stove"}, RequiredCookware: []string{"skillet"}, MaxBatchServings: "4", Steps: []recipe.MethodStep{{ID: "prep", Instruction: "Chop"}, {ID: "simmer", Instruction: "Simmer"}}}
	pinned := recipe.Recipe{ID: "r1", WorkspaceID: "w1", Revision: 3, Name: "Soup", CanonicalYield: "2", Methods: []recipe.Method{method}}
	profiles := profile.NewService(profile.NewSQLiteRepository(db, schedule.System()))
	h := NewConnectHandler(internal.NewSQLiteRepository(db), testRecipeService{revision: pinned}, testWorkspaceService{}, nil)
	h.profiles = profiles
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Subject: "owner", Verified: true})
	kitchen := profile.ApplyInput{WorkspaceID: "w1", Appliances: []string{"stove"}, Cookware: []string{"skillet"}}
	if _, err := profiles.Apply(ctx, kitchen); err != nil {
		t.Fatal(err)
	}
	start := &cookingv1.StartSessionRequest{WorkspaceId: "w1", SessionId: "s1", RecipeId: "r1", RecipeRevision: 3, MethodId: "stove", Scale: "4"}
	started, err := h.StartSession(ctx, connect.NewRequest(start))
	if err != nil {
		t.Fatal(err)
	}
	if started.Msg.Session.RecipeRevision != 3 || started.Msg.Session.MethodId != "stove" || started.Msg.Session.Scale != "4" {
		t.Fatalf("session pin changed: %#v", started.Msg.Session)
	}
	_, err = h.StartSession(ctx, connect.NewRequest(&cookingv1.StartSessionRequest{WorkspaceId: "w1", SessionId: "over", RecipeId: "r1", RecipeRevision: 3, MethodId: "stove", Scale: "4.1"}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("start above the reviewed capacity: %v", err)
	}
	kitchen.Cookware = nil
	if _, err := profiles.Apply(ctx, kitchen); err != nil {
		t.Fatal(err)
	}
	_, err = h.StartSession(ctx, connect.NewRequest(&cookingv1.StartSessionRequest{WorkspaceId: "w1", SessionId: "new", RecipeId: "r1", RecipeRevision: 3, MethodId: "stove", Scale: "4"}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("start without the required cookware: %v", err)
	}
	retried, err := h.StartSession(ctx, connect.NewRequest(start))
	if err != nil || retried.Msg.Session.Id != started.Msg.Session.Id {
		t.Fatalf("retry changed the existing session after kitchen changed: %v, %v", retried, err)
	}
	badMethod, err := h.StartSession(ctx, connect.NewRequest(&cookingv1.StartSessionRequest{WorkspaceId: "w1", SessionId: "s2", RecipeId: "r1", RecipeRevision: 3, MethodId: "microwave", Scale: "4"}))
	if err == nil || badMethod != nil {
		t.Fatal("started a method absent from the pinned revision")
	}
	actor := identity.WithPrincipal(context.Background(), identity.Principal{Subject: "other", Verified: true})
	if got, err := h.GetSession(actor, connect.NewRequest(&cookingv1.GetSessionRequest{WorkspaceId: "w1", SessionId: "s1"})); err != nil || got.Msg.Session.Id != "s1" {
		t.Fatalf("local cooking session should be readable without identity: response=%v err=%v", got, err)
	}
	timer := &cookingv1.Timer{Id: "timer-1", StepId: "simmer", DurationSeconds: 600, StartedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	progressReq := &cookingv1.SaveSessionRequest{WorkspaceId: "w1", SessionId: "s1", EventId: "progress-1", ExpectedVersion: 1, CurrentStepIndex: 1, CompletedSteps: []string{"prep"}, Timers: []*cookingv1.Timer{timer}}
	progress, err := h.SaveSession(ctx, connect.NewRequest(progressReq))
	if err != nil {
		t.Fatal(err)
	}
	if progress.Msg.Session.CurrentStepIndex != 1 || len(progress.Msg.Session.CompletedSteps) != 1 || len(progress.Msg.Session.Timers) != 1 {
		t.Fatalf("progress not saved: %#v", progress.Msg.Session)
	}
	// Resume remains available for methods without an explicit batch ceiling.
	method.MaxBatchServings = ""
	pinned.Methods[0] = method
	h.recipes = testRecipeService{revision: pinned}
	paused, err := h.SaveSession(ctx, connect.NewRequest(&cookingv1.SaveSessionRequest{
		WorkspaceId: "w1", SessionId: "s1", EventId: "pause-1", ExpectedVersion: progress.Msg.Session.Version,
		CurrentStepIndex: 1, CompletedSteps: []string{"prep"}, Timers: []*cookingv1.Timer{timer}, Status: "paused",
	}))
	if err != nil || paused.Msg.Session.Status != "paused" || paused.Msg.Session.Timers[0].Id != timer.Id {
		t.Fatalf("pause did not preserve the session and running timer: response=%v err=%v", paused, err)
	}
	if _, err := h.SaveSession(ctx, connect.NewRequest(&cookingv1.SaveSessionRequest{
		WorkspaceId: "w1", SessionId: "s1", EventId: "edit-paused", ExpectedVersion: paused.Msg.Session.Version,
		CurrentStepIndex: 0, CompletedSteps: []string{}, Timers: []*cookingv1.Timer{timer},
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("paused session accepted progress without resume: %v", err)
	}
	resumed, err := h.StartSession(ctx, connect.NewRequest(start))
	if err != nil || resumed.Msg.Session.Status != "active" || resumed.Msg.Session.CurrentStepIndex != 1 || len(resumed.Msg.Session.CompletedSteps) != 1 || resumed.Msg.Session.Timers[0].Id != timer.Id {
		t.Fatalf("resume did not restore durable session state: response=%v err=%v", resumed, err)
	}
	finishReq := &cookingv1.SaveSessionRequest{WorkspaceId: "w1", SessionId: "s1", EventId: "finish-1", ExpectedVersion: progress.Msg.Session.Version, CurrentStepIndex: 1, CompletedSteps: []string{"prep"}, Timers: []*cookingv1.Timer{timer}, Finish: true, ActualYield: "3.5", YieldUnit: "bowl"}
	finishReq.ExpectedVersion = resumed.Msg.Session.Version
	finished, err := h.SaveSession(ctx, connect.NewRequest(finishReq))
	if err != nil {
		t.Fatal(err)
	}
	retry, err := h.SaveSession(ctx, connect.NewRequest(finishReq))
	if err != nil {
		t.Fatal(err)
	}
	if finished.Msg.Session.Status != "finished" || finished.Msg.Session.ActualYield != "3.5" || retry.Msg.Session.Version != finished.Msg.Session.Version {
		t.Fatalf("finish=%#v retry=%#v", finished.Msg.Session, retry.Msg.Session)
	}

	abandonStart := &cookingv1.StartSessionRequest{WorkspaceId: "w1", SessionId: "abandon-1", RecipeId: "r1", RecipeRevision: 3, MethodId: "stove", Scale: "2"}
	abandonStarted, err := h.StartSession(ctx, connect.NewRequest(abandonStart))
	if err != nil {
		t.Fatal(err)
	}
	running := &cookingv1.Timer{Id: "running", StepId: "simmer", DurationSeconds: 600, StartedAt: time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)}
	abandoned, err := h.SaveSession(ctx, connect.NewRequest(&cookingv1.SaveSessionRequest{
		WorkspaceId: "w1", SessionId: abandonStarted.Msg.Session.Id, EventId: "abandon-session", ExpectedVersion: abandonStarted.Msg.Session.Version,
		CurrentStepIndex: 1, CompletedSteps: []string{"prep"}, Timers: []*cookingv1.Timer{running}, Status: "abandoned",
	}))
	if err != nil || abandoned.Msg.Session.Status != "abandoned" || len(abandoned.Msg.Session.CompletedSteps) != 1 || abandoned.Msg.Session.Timers[0].PausedAt == "" {
		t.Fatalf("abandon did not retain progress and pause the running timer: response=%v err=%v", abandoned, err)
	}
	if _, err := h.StartSession(ctx, connect.NewRequest(abandonStart)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("abandoned session was silently resumed: %v", err)
	}
}

// [REQ:COOK-003]
func TestCookingTimerRetainsOriginalDurationAcrossExtensionAndReset(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(internal.Schema()); err != nil {
		t.Fatal(err)
	}
	method := recipe.Method{ID: "stove", Steps: []recipe.MethodStep{{ID: "prep"}, {ID: "simmer"}}}
	pinned := recipe.Recipe{ID: "r1", WorkspaceID: "w1", Revision: 3, Methods: []recipe.Method{method}}
	h := NewConnectHandler(internal.NewSQLiteRepository(db), testRecipeService{revision: pinned}, testWorkspaceService{}, nil)
	start := &cookingv1.StartSessionRequest{WorkspaceId: "w1", SessionId: "s1", RecipeId: "r1", RecipeRevision: 3, MethodId: "stove", Scale: "4"}
	started, err := h.StartSession(ctx, connect.NewRequest(start))
	if err != nil {
		t.Fatal(err)
	}
	save := func(state *cookingv1.CookingSession, eventID string, timers ...*cookingv1.Timer) (*connect.Response[cookingv1.SessionResponse], error) {
		t.Helper()
		return h.SaveSession(ctx, connect.NewRequest(&cookingv1.SaveSessionRequest{
			WorkspaceId: "w1", SessionId: state.Id, EventId: eventID, ExpectedVersion: state.Version,
			CurrentStepIndex: 1, CompletedSteps: []string{"prep"}, Timers: timers,
		}))
	}
	first := &cookingv1.Timer{Id: "tofu", StepId: "simmer", DurationSeconds: 300, StartedAt: "2026-10-03T10:00:00Z"}
	other := &cookingv1.Timer{Id: "rice", StepId: "prep", DurationSeconds: 600, StartedAt: "2026-10-03T10:01:00Z"}
	created, err := save(started.Msg.Session, "start-timers", first, other)
	if err != nil {
		t.Fatal(err)
	}
	if timer := created.Msg.Session.Timers[0]; timer.OriginalDurationSeconds != 300 {
		t.Fatalf("starting a timer did not persist the original duration: %v", timer)
	}
	first.DurationSeconds = 360 // A legacy client only sends the current duration.
	extended, err := save(created.Msg.Session, "extend-one", first, other)
	if err != nil {
		t.Fatal(err)
	}
	if timer := extended.Msg.Session.Timers[0]; timer.OriginalDurationSeconds != 300 || timer.DurationSeconds != 360 {
		t.Fatalf("extending changed the original duration: %v", timer)
	}
	first.OriginalDurationSeconds = 360
	if _, err := save(extended.Msg.Session, "invalid-original", first, other); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("rewriting the original duration returned %v", err)
	}
	first.OriginalDurationSeconds, first.DurationSeconds = 300, 300
	first.StartedAt = "2026-10-03T10:06:00Z"
	reset, err := save(extended.Msg.Session, "reset-one", first, other)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := h.GetSession(ctx, connect.NewRequest(&cookingv1.GetSessionRequest{WorkspaceId: "w1", SessionId: "s1"}))
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Msg.Session
	if got.Version != reset.Msg.Session.Version || got.CurrentStepIndex != 1 || len(got.CompletedSteps) != 1 || got.CompletedSteps[0] != "prep" || len(got.Timers) != 2 {
		t.Fatalf("reset changed cooking progress: %v", got)
	}
	timer, unaffected := got.Timers[0], got.Timers[1]
	if timer.Id != first.Id || timer.DurationSeconds != 300 || timer.OriginalDurationSeconds != 300 || timer.StartedAt != first.StartedAt || timer.ElapsedSeconds != 0 || timer.PausedAt != "" {
		t.Fatalf("unexpected reset state: %v", timer)
	}
	if unaffected.Id != other.Id || unaffected.StartedAt != other.StartedAt || unaffected.DurationSeconds != 600 || unaffected.OriginalDurationSeconds != 600 {
		t.Fatalf("reset touched a separate timer: %v", unaffected)
	}
}

// [REQ:COOK-003] Uses the scenario clock for the persisted deadline and server-time sample.
// [REQ:COOK-004] Concurrent sync requests persist and announce one expiry event.
func TestSyncTimersRecordsOneAuthoritativeExpiry(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(internal.Schema()); err != nil {
		t.Fatal(err)
	}
	clock := schedule.NewFake(time.Date(2026, time.December, 8, 15, 0, 0, 0, time.UTC))
	repo := internal.NewSQLiteRepository(db)
	method := recipe.Method{ID: "stove", Steps: []recipe.MethodStep{{ID: "prep"}, {ID: "simmer"}}}
	pinned := recipe.Recipe{ID: "r1", WorkspaceID: "w1", Revision: 3, Methods: []recipe.Method{method}}
	h := NewConnectHandler(repo, testRecipeService{revision: pinned}, testWorkspaceService{}, nil, clock)
	started, err := h.StartSession(ctx, connect.NewRequest(&cookingv1.StartSessionRequest{
		WorkspaceId: "w1", SessionId: "s1", RecipeId: "r1", RecipeRevision: 3, MethodId: "stove", Scale: "4",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if started.Msg.Session.StartedAt != clock.Now().Format(time.RFC3339Nano) {
		t.Fatalf("session start ignored the scenario clock: got %q want %q", started.Msg.Session.StartedAt, clock.Now().Format(time.RFC3339Nano))
	}
	startTime := clock.Now().Add(-time.Minute)
	due := &cookingv1.Timer{Id: "due", StepId: "prep", DurationSeconds: 15, StartedAt: startTime.Format(time.RFC3339Nano)}
	running := &cookingv1.Timer{Id: "running", StepId: "simmer", DurationSeconds: 600, StartedAt: due.StartedAt}
	paused := &cookingv1.Timer{Id: "paused", StepId: "prep", DurationSeconds: 15, StartedAt: due.StartedAt, PausedAt: due.StartedAt}
	state := &cookingv1.SaveSessionRequest{
		WorkspaceId: "w1", SessionId: "s1", EventId: "timers", ExpectedVersion: started.Msg.Session.Version,
		CurrentStepIndex: 1, CompletedSteps: []string{"prep"}, Timers: []*cookingv1.Timer{due, running, paused},
	}
	before, err := h.SaveSession(ctx, connect.NewRequest(state))
	if err != nil {
		t.Fatal(err)
	}

	call := func() error {
		got, err := h.SyncTimers(ctx, connect.NewRequest(&cookingv1.GetSessionRequest{WorkspaceId: "w1", SessionId: "s1"}))
		if err != nil {
			return err
		}
		s := got.Msg.Session
		wantExpiry := startTime.Add(15 * time.Second).Format(time.RFC3339Nano)
		if s.Version != before.Msg.Session.Version+1 || s.CurrentStepIndex != 1 || len(s.CompletedSteps) != 1 ||
			s.Status != "active" || s.ActualYield != "" || s.Timers[0].ExpiredAt != wantExpiry ||
			s.Timers[1].ExpiredAt != "" || s.Timers[2].ExpiredAt != "" || got.Msg.ServerNow != clock.Now().Format(time.RFC3339Nano) {
			return fmt.Errorf("unexpected expiry response: %v", got.Msg)
		}
		return nil
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- call() }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var events int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cooking_session_events WHERE event_id LIKE 'timer-expiry:%'`).Scan(&events); err != nil || events != 1 {
		t.Fatalf("wanted one durable expiry event, got %d (%v)", events, err)
	}

	state.ExpectedVersion = before.Msg.Session.Version + 1
	state.EventId = "legacy-progress"
	state.CurrentStepIndex = 0
	got, err := h.SaveSession(ctx, connect.NewRequest(state))
	if err != nil || got.Msg.Session.Timers[0].ExpiredAt == "" {
		t.Fatalf("legacy client progress erased expiry: %v (%v)", got, err)
	}

	state.ExpectedVersion = got.Msg.Session.Version
	state.EventId = "reset"
	clock.Advance(time.Minute)
	due.StartedAt = clock.Now().Format(time.RFC3339Nano)
	reset, err := h.SaveSession(ctx, connect.NewRequest(state))
	if err != nil || reset.Msg.Session.Timers[0].ExpiredAt != "" {
		t.Fatalf("reset did not start a new run: %v (%v)", reset, err)
	}
}
