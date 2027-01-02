package computers

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

// desk makes changes on another computer, once for each key.
type desk struct {
	made     []string
	planned  int
	keys     map[string]string
	blockers []string
	warnings []string
	fails    string
	silent   bool
	// cut loses the answer to the next yes.
	cut bool
}

func (d *desk) Plan(_ context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	if d.silent {
		return nil, no(Silent, "No answer.")
	}
	d.planned++
	app := wishes[0].GetSetMode().GetAppId()
	return &libraryv1.PlanChangeResponse{PlanId: app, PlanDigest: app, Blockers: d.blockers, Warnings: d.warnings, Changes: []*libraryv1.Change{{Id: app}}}, nil
}

func (d *desk) Apply(_ context.Context, plan, _, key string) (string, error) {
	if d.silent {
		return "", no(Silent, "No answer.")
	}
	if d.keys == nil {
		d.keys = map[string]string{}
	}
	if _, again := d.keys[key]; !again {
		d.keys[key] = plan
		d.made = append(d.made, plan)
	}
	if d.cut {
		d.cut, d.silent = false, true
		return "", no(Silent, "No answer.")
	}
	return key, nil
}

func (d *desk) Change(context.Context, string) (*libraryv1.GetChangeResponse, error) {
	if d.silent {
		return nil, no(Silent, "No answer.")
	}
	answer := &libraryv1.GetChangeResponse{Finished: true, Steps: []*libraryv1.Step{{State: libraryv1.StepState_STEP_STATE_DONE}}}
	if d.fails != "" {
		answer.Steps[0].State, answer.Steps[0].Error = libraryv1.StepState_STEP_STATE_FAILED, d.fails
	}
	return answer, nil
}

// worker is a change on another computer that finishes one step at each look, and
// stops for good after some of them.
type worker struct {
	desk
	steps, stops, looks int
}

func (w *worker) Change(context.Context, string) (*libraryv1.GetChangeResponse, error) {
	if w.looks++; w.looks > w.stops {
		w.looks = w.stops
	}
	answer := &libraryv1.GetChangeResponse{Finished: w.looks > w.steps}
	for at := range w.steps {
		state := libraryv1.StepState_STEP_STATE_WAITING
		if at < w.looks {
			state = libraryv1.StepState_STEP_STATE_DONE
		}
		answer.Steps = append(answer.Steps, &libraryv1.Step{State: state})
	}
	return answer, nil
}

// The worker of a change can die on the other computer, and an old Vrooli there
// says "waiting" about it for ever.
func TestAChangeThatStandsStillIsGivenUpAndASlowOneIsNot(t *testing.T) {
	const patience = 60 * time.Millisecond
	began := time.Now()
	if err := follow(t.Context(), &worker{steps: 20, stops: 99}, "c", patience/6, patience); err != nil || time.Since(began) < 2*patience {
		t.Fatalf("a slow change ends with %v after %s", err, time.Since(began))
	}
	for _, stops := range []int{0, 3} {
		if err := follow(t.Context(), &worker{steps: 20, stops: stops}, "c", time.Millisecond, patience); !IsKind(err, NotNow) {
			t.Fatalf("a change that stands still after %d steps ends with %v", stops, err)
		}
	}
}

func asleep(t *testing.T, dir string, there *desk) (*street, func() *Service) {
	t.Helper()
	two := newStreet(awake("node-1", "attic", anything))
	two.joined[0].Online = false
	return two, func() *Service {
		service := two.service(t, dir)
		service.Changes = func(string) Changes { return there }
		return service
	}
}

func queue(t *testing.T, s *Service, apps ...string) {
	t.Helper()
	for _, app := range apps {
		if _, err := s.Queue(t.Context(), "node-1", putAway(app), "key-"+app); err != nil {
			t.Fatal(err)
		}
	}
}

func left(t *testing.T, s *Service) (names []string) {
	t.Helper()
	all, err := s.Waiting(t.Context(), "node-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range all {
		names = append(names, one.GetSentence())
	}
	return names
}

func TestChangesWaitInOrderAndAreMadeWhenTheComputerWakes(t *testing.T) {
	there := &desk{}
	two, again := asleep(t, t.TempDir(), there)
	service := again()
	queue(t, service, "notes", "music", "photos", "notes")
	service.Once(t.Context())
	if got := left(t, service); len(got) != 3 || got[0] != "Notes is put away." || len(there.made) != 0 {
		t.Fatalf("waiting = %v, made = %v", got, there.made)
	}
	if _, cards := list(t, service); cards["node-1"].GetWaitingCount() != 3 {
		t.Fatalf("card = %v", cards["node-1"])
	}
	two.joined[0].Online = true
	again().Once(t.Context())
	if !slices.Equal(there.made, []string{"notes", "music", "photos"}) || len(left(t, service)) != 0 {
		t.Fatalf("made = %v, left = %v", there.made, left(t, service))
	}
}

func TestALostAnswerDoesNotMakeAChangeTwice(t *testing.T) {
	there := &desk{cut: true}
	two, again := asleep(t, t.TempDir(), there)
	queue(t, again(), "notes", "music")
	two.joined[0].Online = true
	again().Once(t.Context())
	if got := left(t, again()); len(got) != 2 {
		t.Fatalf("a change without an answer is gone: %v", got)
	}
	there.silent = false
	again().Once(t.Context())
	if !slices.Equal(there.made, []string{"notes", "music"}) || len(left(t, again())) != 0 {
		t.Fatalf("made = %v, left = %v", there.made, left(t, again()))
	}
}

func TestWhatNobodyReadIsNotDone(t *testing.T) {
	for name, there := range map[string]*desk{
		"in the way":       {blockers: []string{"Mail needs it."}},
		"a loss":           {warnings: []string{"Your way in from the phone is lost."}},
		"it does not work": {fails: "The disk is full"},
	} {
		t.Run(name, func(t *testing.T) {
			two, again := asleep(t, t.TempDir(), there)
			service := again()
			queue(t, service, "notes", "music")
			two.joined[0].Online = true
			service.Once(t.Context())
			all, err := service.Waiting(t.Context(), "node-1")
			if err != nil || len(all) != 2 || all[0].GetTrouble() == "" || all[1].GetTrouble() != "" || slices.Contains(there.made, "music") {
				t.Fatalf("waiting = %v, made = %v, %v", all, there.made, err)
			}
			made := len(there.made)
			service.Once(t.Context())
			if len(there.made) != made {
				t.Fatal("tried again at once")
			}
			there.blockers, there.warnings, there.fails = nil, nil, ""
			two.now = two.now.Add(tryAgain)
			service.Once(t.Context())
			if len(left(t, service)) != 0 {
				t.Fatalf("still waiting: %v", left(t, service))
			}
		})
	}
}

func TestAfterSevenDaysAChangeIsDroppedWithAMessage(t *testing.T) {
	there := &desk{}
	two, again := asleep(t, t.TempDir(), there)
	service := again()
	queue(t, service, "notes")
	two.now = christmas.Add(waitsFor - time.Second)
	service.Once(t.Context())
	if all, _ := service.Waiting(t.Context(), ""); all[0].GetDropped() {
		t.Fatal("dropped too early")
	}
	two.now, two.joined[0].Online = christmas.Add(waitsFor), true
	service.Once(t.Context())
	all, _ := service.Waiting(t.Context(), "")
	if len(there.made) != 0 || len(all) != 1 || !all[0].GetDropped() || !strings.Contains(all[0].GetTrouble(), "7 days") {
		t.Fatalf("made = %v, waiting = %v", there.made, all)
	}
	if _, cards := list(t, service); cards["node-1"].GetWaitingCount() != 0 {
		t.Error("a dropped change still counts")
	}
	if err := service.Cancel(t.Context(), all[0].GetId()); err != nil || len(left(t, service)) != 0 {
		t.Fatalf("the message cannot be taken away: %v", err)
	}
}

func TestNothingWaitsForAComputerThatWouldRefuse(t *testing.T) {
	two := newStreet(awake("node-1", "attic", look), awake("node-2", "barn", jobs))
	service := two.service(t, t.TempDir())
	for _, target := range []string{Here, "node-1", "node-2", "node-9"} {
		if _, err := service.Queue(t.Context(), target, putAway("notes"), "k"); err == nil {
			t.Errorf("a change waits for %s", target)
		}
	}
	if len(left(t, service)) != 0 {
		t.Error("something waits")
	}
}

func TestRevokedWorkIsDroppedAndDoesNotReturn(t *testing.T) {
	there := &desk{}
	two, again := asleep(t, t.TempDir(), there)
	service := again()
	queue(t, service, "notes")
	// The computer leaves Bridge, as a revocation does.
	two.joined = nil
	service.Once(t.Context())
	all, err := service.Waiting(t.Context(), "node-1")
	if err != nil || len(all) != 1 || !all[0].GetDropped() || !strings.Contains(all[0].GetTrouble(), "no longer connected") {
		t.Fatalf("waiting = %v, %v", all, err)
	}
	if there.planned != 0 || len(there.made) != 0 {
		t.Fatalf("revoked work was planned %d times and made %v", there.planned, there.made)
	}
	// Seeing the node id again does not revive the denied work.
	two.joined = []Joined{awake("node-1", "attic", anything)}
	two.now = christmas.Add(time.Hour)
	again().Once(t.Context())
	if there.planned != 0 || len(there.made) != 0 {
		t.Fatalf("revoked work returned: planned %d, made %v", there.planned, there.made)
	}
}

func TestReducedRightsHoldQueuedWorkUntilRightsReturn(t *testing.T) {
	there := &desk{}
	two, again := asleep(t, t.TempDir(), there)
	service := again()
	queue(t, service, "notes")
	two.joined[0].Online, two.joined[0].Level = true, jobs
	service.Once(t.Context())
	all, err := service.Waiting(t.Context(), "")
	if err != nil || len(all) != 1 || all[0].GetDropped() || !strings.Contains(all[0].GetTrouble(), "does not let you change anything") {
		t.Fatalf("waiting = %v, %v", all, err)
	}
	if there.planned != 0 || len(there.made) != 0 {
		t.Fatalf("reduced rights still planned %d times and made %v", there.planned, there.made)
	}
	two.joined[0].Level = anything
	two.now = two.now.Add(tryAgain)
	again().Once(t.Context())
	if !slices.Equal(there.made, []string{"notes"}) || len(left(t, again())) != 0 {
		t.Fatalf("after rights return: made %v, left %v", there.made, left(t, again()))
	}
}
