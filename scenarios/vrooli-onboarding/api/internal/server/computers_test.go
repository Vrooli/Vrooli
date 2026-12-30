package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/neighbours"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	computersService = "/vrooli.vrooli_onboarding.v1.computers.ComputersService/"
	movingService    = "/vrooli.vrooli_onboarding.v1.computers.MovingService/"
)

// quietBridge knows one computer that sleeps. What the real one cannot do yet it
// refuses in the same way.
type quietBridge struct {
	neighbours.Bridge
	level       computersv1.Level
	forgotten   []string
	watchAfter  string
	watchCursor string
	watchCalls  int
}

func (b *quietBridge) WatchRoster(_ context.Context, after string) (string, error) {
	b.watchCalls++
	b.watchAfter = after
	return b.watchCursor, nil
}

func (b quietBridge) Joined(context.Context) ([]computers.Joined, error) {
	return []computers.Joined{{ID: "node-1", Name: "attic", System: "macos", Level: b.level, MayAsk: true, LastHeard: time.Date(2026, 12, 24, 23, 10, 0, 0, time.UTC)}}, nil
}

func (quietBridge) Invite(context.Context, string) (*computersv1.CreateInviteResponse, error) {
	return &computersv1.CreateInviteResponse{Command: "one line", WindowsCommand: "another line"}, nil
}

func (b *quietBridge) Forget(_ context.Context, id string) error {
	b.forgotten = append(b.forgotten, id)
	return nil
}

type fakeCarry struct {
	asked  []string
	refuse error
}

func (c *fakeCarry) HandOver(_ context.Context, app, key string, done bool) (controlplane.Parcel, error) {
	c.asked = append(c.asked, "hand over "+app+" "+key)
	return controlplane.Parcel{Folder: "/parcel", Digest: "d", Bytes: 7}, c.refuse
}

func (c *fakeCarry) KeptBytes(context.Context, ...string) (map[string]uint64, error) {
	return nil, nil
}

func (c *fakeCarry) TakeIn(_ context.Context, app string, parcel controlplane.Parcel, _ string) error {
	c.asked = append(c.asked, "take in "+app+" "+parcel.Folder+" "+parcel.Digest)
	return c.refuse
}

func (c *fakeCarry) ArrivedDir() (string, error) { return "/arrived", nil }

func computersFixture(t *testing.T) (*Server, *fakecomputer.Door, *quietBridge, *fakeCarry) {
	t.Helper()
	bridge, carry := &quietBridge{level: computersv1.Level_LEVEL_ANYTHING}, &fakeCarry{}
	previousBridge, previousCarry, previousAddress := wiring.OpenBridge, wiring.OpenCarrier, wiring.NeighbourAddress
	wiring.OpenBridge = func(*nodereach.Client) computers.Bridge { return bridge }
	wiring.OpenCarrier = func() wiring.Carrier { return carry }
	wiring.NeighbourAddress = func(context.Context, string) (string, error) { return "", errors.New("it does not run") }
	t.Cleanup(func() {
		wiring.OpenBridge, wiring.OpenCarrier, wiring.NeighbourAddress = previousBridge, previousCarry, previousAddress
	})
	server, door := libraryFixture(t)
	return server, door, bridge, carry
}

func askComputers[T proto.Message](t *testing.T, server *Server, procedure string, request proto.Message, answer T) (int, T, string) {
	t.Helper()
	body, err := protojson.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	w := fakecomputer.Do(t, server, http.MethodPost, procedure, string(body))
	if w.Code == http.StatusOK {
		if err := protojson.Unmarshal(w.Body.Bytes(), answer); err != nil {
			t.Fatal(err)
		}
	}
	return w.Code, answer, w.Body.String()
}

func TestYourComputersWithOneThatSleeps(t *testing.T) {
	server, _, _, _ := computersFixture(t)
	code, answer, said := askComputers(t, server, computersService+"ListComputers", &computersv1.ListComputersRequest{}, &computersv1.ListComputersResponse{})
	if code != http.StatusOK || len(answer.GetComputers()) != 2 || answer.GetUnavailable() != "" {
		t.Fatalf("%d %s", code, said)
	}
	here, attic := answer.GetComputers()[0], answer.GetComputers()[1]
	if here.GetTarget() != "local" || here.GetPresence() != computersv1.Presence_PRESENCE_HERE || here.GetWorld() == nil || here.GetAppCount() == 0 {
		t.Errorf("here = %v", here)
	}
	if attic.GetTarget() != "node-1" || attic.GetPresence() != computersv1.Presence_PRESENCE_ASLEEP || attic.GetLastHeardAt() == nil || attic.GetHasHouse() {
		t.Errorf("attic = %v", attic)
	}
}

// Nobody who is not a person at this computer adds, forgets or gives back.
func TestOnlyAPersonChangesTheSetOfComputers(t *testing.T) {
	server, _, bridge, carry := computersFixture(t)
	for procedure, body := range map[string]string{
		computersService + "CreateInvite":    `{}`,
		computersService + "AnswerKnock":     `{"id":"a","yes":true,"level":"LEVEL_ANYTHING"}`,
		computersService + "ForgetComputer":  `{"target":"node-1","confirmName":"attic"}`,
		computersService + "RestartComputer": `{"target":"node-1","confirmName":"attic"}`,
		computersService + "GiveBack":        `{"target":"node-1","confirmName":"attic"}`,
		computersService + "StartMove":       `{"planId":"a","planDigest":"b","idempotencyKey":"c"}`,
		computersService + "QueueChange":     `{"target":"node-1","wishes":[{"restartApp":{"appId":"speller"}}],"idempotencyKey":"c"}`,
		computersService + "CancelWaiting":   `{"id":"a"}`,
		computersService + "SetLevel":        `{"target":"node-1","level":"LEVEL_LOOK_ONLY"}`,
		computersService + "AskForMore":      `{"target":"node-1","level":"LEVEL_ANYTHING"}`,
		computersService + "AskToJoin":       `{"nearbyId":"x","use":"JOIN_USE_OWN_HOUSE"}`,
		computersService + "StartJoin":       `{"invitation":{"controlPlaneUrl":"https://desk.example.test"}}`,
		computersService + "CancelJoin":      `{"joinId":"join-1"}`,
		movingService + "HandOver":           `{"appId":"speller","idempotencyKey":"k"}`,
		movingService + "TakeIn":             `{"appId":"speller","folder":"/f","digest":"d","idempotencyKey":"k"}`,
	} {
		request := httptest.NewRequest(http.MethodPost, procedure, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, request)
		if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
			t.Errorf("%s answers a stranger with %d %s", procedure, w.Code, w.Body)
		}
	}
	if len(bridge.forgotten)+len(carry.asked) != 0 {
		t.Errorf("a stranger did %q and %q", bridge.forgotten, carry.asked)
	}
}

// The roster watch is the shared generated Connect procedure, forwarded once to
// the local Bridge owner. A caller without credentials gets no local snapshot.
func TestTheRosterWatchForwardsAndRefusesUnknownCallers(t *testing.T) {
	server, _, bridge, _ := computersFixture(t)
	bridge.watchCursor = "lc1:next"
	w := fakecomputer.Do(t, server, http.MethodPost, livechangev1connect.ChangeFeedServiceWatchChangesProcedure, `{"after":"lc1:before"}`)
	if w.Code != http.StatusOK || bridge.watchCalls != 1 || bridge.watchAfter != "lc1:before" {
		t.Fatalf("watch = %d %s, calls = %d, after = %q", w.Code, w.Body, bridge.watchCalls, bridge.watchAfter)
	}
	var answer livechangev1.WatchChangesResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &answer); err != nil || answer.GetCursor() != "lc1:next" {
		t.Fatalf("watch cursor = %q, %v", answer.GetCursor(), err)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	unknown := httptest.NewRequest(http.MethodPost, livechangev1connect.ChangeFeedServiceWatchChangesProcedure, strings.NewReader(`{}`))
	unknown.Header.Set("Content-Type", "application/json")
	refused := httptest.NewRecorder()
	server.Handler().ServeHTTP(refused, unknown)
	if refused.Code != http.StatusUnauthorized || bridge.watchCalls != 1 {
		t.Fatalf("unknown caller = %d %s, calls = %d", refused.Code, refused.Body, bridge.watchCalls)
	}
}

func TestAComputerIsForgottenByItsName(t *testing.T) {
	server, _, bridge, _ := computersFixture(t)
	forget := func(name string) (int, string) {
		code, _, said := askComputers(t, server, computersService+"ForgetComputer", &computersv1.ForgetComputerRequest{Target: "node-1", ConfirmName: name}, &computersv1.ForgetComputerResponse{})
		return code, said
	}
	if code, said := forget("cellar"); code != http.StatusBadRequest || len(bridge.forgotten) != 0 {
		t.Fatalf("another name: %d %s, forgot %q", code, said, bridge.forgotten)
	}
	if code, said := forget("attic"); code != http.StatusOK || !slices.Equal(bridge.forgotten, []string{"node-1"}) {
		t.Fatalf("its name: %d %s, forgot %q", code, said, bridge.forgotten)
	}
}

// Under a limit nothing is promised for another computer, and the reason is a
// sentence. Without one the same is done, and nobody there is asked.
func TestALimitedComputerIsPromisedNothing(t *testing.T) {
	server, _, bridge, _ := computersFixture(t)
	plan := func() []string {
		code, plan, said := askComputers(t, server, computersService+"PlanMove", &computersv1.PlanMoveRequest{AppId: "speller", From: "local", To: "node-1"}, &computersv1.PlanMoveResponse{})
		if code != http.StatusOK {
			t.Fatalf("plan: %d %s", code, said)
		}
		return plan.GetBlockers()
	}
	queue := func() (int, string) {
		code, _, said := askComputers(t, server, computersService+"QueueChange", &computersv1.QueueChangeRequest{
			Target: "node-1", IdempotencyKey: "k", Wishes: []*libraryv1.Wish{{Wish: &libraryv1.Wish_RestartApp{RestartApp: &libraryv1.RestartApp{AppId: "speller"}}}},
		}, &computersv1.QueueChangeResponse{})
		return code, said
	}
	const no = "does not let you change anything"
	refuses := func(why string) bool { return strings.Contains(why, no) }
	bridge.level = computersv1.Level_LEVEL_RUN_JOBS
	if blockers := plan(); !slices.ContainsFunc(blockers, refuses) {
		t.Errorf("under a limit the plan says %q", blockers)
	}
	if code, said := queue(); code != http.StatusBadRequest || !strings.Contains(said, no) {
		t.Errorf("under a limit a change waits: %d %s", code, said)
	}
	bridge.level = computersv1.Level_LEVEL_ANYTHING
	if blockers := plan(); slices.ContainsFunc(blockers, refuses) {
		t.Errorf("without a limit the plan says %q", blockers)
	}
	if code, said := queue(); code != http.StatusOK {
		t.Errorf("without a limit nothing waits: %d %s", code, said)
	}
}

func TestThisComputersSideOfAMove(t *testing.T) {
	server, _, _, carry := computersFixture(t)
	code, parcel, said := askComputers(t, server, movingService+"HandOver", &computersv1.HandOverRequest{AppId: "speller", IdempotencyKey: "k"}, &computersv1.HandOverResponse{})
	if code != http.StatusOK || parcel.GetFolder() != "/parcel" || parcel.GetBytes() != 7 || parcel.GetComputer().GetTarget() != "local" {
		t.Fatalf("hand over: %d %s", code, said)
	}
	code, _, said = askComputers(t, server, movingService+"TakeIn", &computersv1.TakeInRequest{AppId: "speller", Folder: "/f", Digest: "d", IdempotencyKey: "k"}, &computersv1.TakeInResponse{})
	if code != http.StatusOK || !slices.Equal(carry.asked, []string{"hand over speller k", "take in speller /f d"}) {
		t.Fatalf("take in: %d %s, asked %q", code, said, carry.asked)
	}
	for refuse, want := range map[error]int{
		controlplane.CarryRefusal("The copy did not arrive whole."): http.StatusBadRequest,
		controlplane.ErrLocked:    http.StatusBadRequest,
		controlplane.ErrNotFound:  http.StatusNotFound,
		controlplane.ErrAppBusy:   http.StatusServiceUnavailable,
		errors.New("disk is mad"): http.StatusInternalServerError,
	} {
		carry.refuse = refuse
		if code, _, said := askComputers(t, server, movingService+"HandOver", &computersv1.HandOverRequest{AppId: "speller", IdempotencyKey: "k"}, &computersv1.HandOverResponse{}); code != want {
			t.Errorf("%v: %d %s", refuse, code, said)
		}
	}
}

// The house of this computer answers a move from the same places as the library.
func TestThisComputerAnswersAboutItsApps(t *testing.T) {
	server, door, _, _ := computersFixture(t)
	door.Modes["speller"] = operatorstate.ModeAlwaysOn
	here := server.computers.House(computers.Here)
	app, err := here.App(t.Context(), "speller")
	if err != nil || app.Name != "Speller" || app.Mode != libraryv1.Mode_MODE_ALWAYS_ON || app.State != libraryv1.AppState_APP_STATE_ON || app.Locked {
		t.Fatalf("app = %+v, %v", app, err)
	}
	if core, err := here.App(t.Context(), "base"); err != nil || !core.Locked {
		t.Fatalf("base = %+v, %v", core, err)
	}
	if _, err := here.App(t.Context(), "nothing"); !computers.IsKind(err, computers.NotFound) {
		t.Fatalf("an app that is not here: %v", err)
	}
	if err := here.SetMode(t.Context(), "speller", libraryv1.Mode_MODE_PUT_AWAY); err != nil || door.Modes["speller"] != operatorstate.ModePutAway {
		t.Fatalf("put away: %v, %v", door.Modes, err)
	}
	if app, err := here.App(t.Context(), "speller"); err != nil || app.State == libraryv1.AppState_APP_STATE_ON {
		t.Fatalf("after that: %+v, %v", app, err)
	}
	if err := here.SetMode(t.Context(), "speller", libraryv1.Mode_MODE_UNSPECIFIED); err == nil {
		t.Error("a mode that does not exist was set")
	}
	if dir, err := installation.StateDir(t.Context()); err != nil || !filepath.IsAbs(dir) {
		t.Fatalf("its records would go to %q, %v", dir, err)
	}
}
