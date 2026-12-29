package wiring

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	houseH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keys"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/neighbours"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
	"google.golang.org/protobuf/proto"
)

// This file joins the person's computers to what really holds each answer.

// Carrier is how the control plane copies what an app keeps.
type Carrier interface {
	HandOver(ctx context.Context, app, key string, done bool) (controlplane.Parcel, error)
	TakeIn(ctx context.Context, app string, parcel controlplane.Parcel, key string) error
	KeptBytes(ctx context.Context, ids ...string) (map[string]uint64, error)
	ArrivedDir() (string, error)
}

// These are variables so that a test can put a small computer here.
var (
	OpenCarrier = func() Carrier { return doors.Whole() }
	OpenBridge  = func(reach *nodereach.Client) computers.Bridge {
		return neighbours.Bridge{Reach: reach, Asks: asksElsewhere(), JoinRelease: installation.JoinRelease, Arrives: func() (string, error) { return OpenCarrier().ArrivedDir() }}
	}
)

// asksElsewhere is what another computer has to allow before this app can ask it
// anything: to be read, and that Vrooli Bridge carries the question.
func asksElsewhere() []string {
	mine := installation.ScenarioName + ":read"
	way, _ := scopecatalog.TransportScope(mine)
	return []string{mine, way}
}

// changesHere plans and makes the changes of this computer, as its library does.
type changesHere interface {
	PlanChange(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error)
	ApplyChange(ctx context.Context, request *libraryv1.ApplyChangeRequest) (*libraryv1.ApplyChangeResponse, error)
	GetChange(ctx context.Context, id string) (*libraryv1.GetChangeResponse, error)
}

type localChanges struct{ changesHere }

func (l localChanges) Plan(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	return l.PlanChange(ctx, wishes)
}

func (l localChanges) Apply(ctx context.Context, plan, digest, key string) (string, error) {
	answer, err := l.ApplyChange(ctx, &libraryv1.ApplyChangeRequest{PlanId: plan, PlanDigest: digest, IdempotencyKey: key})
	return answer.GetChangeId(), err
}

func (l localChanges) Change(ctx context.Context, id string) (*libraryv1.GetChangeResponse, error) {
	return l.GetChange(ctx, id)
}

func Computers(reach *nodereach.Client, auth func() authn.Config, rooms *house.Store, apps *library.Library, changes changesHere, keys keysHere) *computers.Service {
	here := homeHouse{rooms: rooms, apps: apps, keys: keys}
	there := func(target string) computers.There {
		return computers.There{Target: target, TooOld: targetproxy.TooOld, Ask: func(ctx context.Context, target, procedure string, request, answer proto.Message) error {
			return targetproxy.Call(ctx, reach, target, procedure, request, answer)
		}}
	}
	bridge := OpenBridge(reach)
	config := computers.Config{
		Bridge: bridge,
		Join: &neighbours.Joiner{
			StateDir: installation.AgentStateDir, Dir: installation.StateDir, Release: installation.JoinRelease,
			Reconnect: reconnectApprovedJoin,
		},
		Rentals: neighbours.Rentals{App: neighbour(computers.RentingApp()), Auth: auth, SetUp: func(ctx context.Context, id string) bool {
			app, err := doors.Whole().App(ctx, id)
			return err == nil && app.State != controlplane.StateNotInstalled
		}},
		Phones: neighbours.Phones{App: neighbour(setup.WordsFor("quiet").Owner), Auth: auth}.List,
		House: func(target string) computers.House {
			if target == computers.Here {
				return here
			}
			return there(target)
		},
		Changes: func(target string) computers.Changes {
			if target == computers.Here {
				return localChanges{changes}
			}
			return there(target)
		},
		KeysIn: putKeys,
		Contents: func(ctx context.Context, target string) (computers.Contents, error) {
			if target == computers.Here {
				return here.contents(ctx)
			}
			return there(target).Contents(ctx)
		},
		Questions: func(ctx context.Context, target string) ([]library.Question, error) {
			return there(target).Questions(ctx)
		},
		Me: thisComputer, Dir: installation.StateDir, Now: installation.Now,
	}
	config.NameOf = func(ctx context.Context, target, app string) string {
		if found, err := config.House(target).App(ctx, app); err == nil && found.Name != "" {
			return found.Name
		}
		return app
	}
	if carrier, ok := bridge.(computers.Carrier); ok {
		config.Carrier = carrier
	}
	return computers.New(config)
}

// keysHere lists the keys of this computer, never their values.
type keysHere interface {
	List(ctx context.Context, logicalID, field string) (*keysv1.ListKeysResponse, error)
}

// homeHouse answers for this computer, as another one does for itself.
type homeHouse struct {
	rooms *house.Store
	apps  *library.Library
	keys  keysHere
}

func (h homeHouse) contents(ctx context.Context) (computers.Contents, error) {
	var found computers.Contents
	for token := ""; ; {
		page, err := h.apps.Apps(ctx, &libraryv1.ListAppsRequest{Shelves: computers.EveryShelf, PageSize: computers.PageSize, PageToken: token})
		if err != nil {
			return computers.Contents{}, err
		}
		found.Apps = append(found.Apps, page.GetApps()...)
		if token = page.GetNextPageToken(); token == "" {
			return found, nil
		}
	}
}

func (h homeHouse) World(ctx context.Context) (*housev1.World, error) {
	view, err := h.rooms.Get(ctx)
	if err != nil {
		return nil, err
	}
	return houseH.WireWorld(&view.World), nil
}

func (h homeHouse) AppCount(ctx context.Context) (int32, error) {
	answer, err := h.apps.Apps(ctx, &libraryv1.ListAppsRequest{Shelves: computers.InHouse, PageSize: 1})
	return answer.GetTotal(), err
}

func (h homeHouse) App(ctx context.Context, id string) (computers.App, error) {
	detail, err := h.apps.App(ctx, id)
	if err != nil {
		return computers.App{}, refusal(err)
	}
	parts, err := h.apps.Parts(ctx)
	if err != nil {
		return computers.App{}, err
	}
	return computers.ReadApp(detail.GetDetail(), parts.GetParts())
}

func (h homeHouse) Keys(ctx context.Context, app string) ([]computers.Key, error) {
	keys, err := h.keys.List(ctx, "", "")
	if err != nil {
		return nil, err
	}
	return computers.ReadKeys(keys, app)
}

func (h homeHouse) HasKey(ctx context.Context, key computers.Key) (bool, error) {
	found, err := h.keys.List(ctx, key.LogicalID, key.Field)
	if errors.Is(err, keys.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return computers.ReadHasKey(found)
}

// SetMode goes to the control plane, which returns when it is so.
func (h homeHouse) SetMode(ctx context.Context, app string, mode libraryv1.Mode) error {
	defer h.apps.Forget()
	modes := []operatorstate.Mode{operatorstate.ModeAlwaysOn, operatorstate.ModeWhenNeeded, operatorstate.ModePutAway}
	at := slices.IndexFunc(modes, func(one operatorstate.Mode) bool { return library.WireMode(one) == mode })
	if at < 0 {
		return errors.New("an app cannot be left without a way to run")
	}
	return refusal(doors.Engine().SetMode(ctx, app, modes[at]))
}

func (h homeHouse) Wake(ctx context.Context, app string) error {
	defer h.apps.Forget()
	_, err := doors.Engine().Wake(ctx, app)
	return refusal(err)
}

func (h homeHouse) HandOver(ctx context.Context, app, key string, done bool) (computers.Parcel, error) {
	parcel, err := OpenCarrier().HandOver(ctx, app, key, done)
	return computers.Parcel(parcel), refusal(err)
}

func (h homeHouse) TakeIn(ctx context.Context, app string, parcel computers.Parcel, key string) error {
	return refusal(OpenCarrier().TakeIn(ctx, app, controlplane.Parcel(parcel), key))
}

// PackKeys locks some of this computer's keys for the one that brings its apps.
func (h homeHouse) PackKeys(ctx context.Context, keys []string, words string) ([]byte, error) {
	if !setup.ValidWords(words) {
		return nil, &computers.Refusal{Kind: computers.NotPossible, Say: setup.ErrWords.Error()}
	}
	file, err := packKeys(ctx, keys, words)
	if err != nil {
		slog.WarnContext(ctx, "keys were not packed", "error", err)
		if errors.Is(err, setup.ErrOldVrooli) {
			return nil, &computers.Refusal{Kind: computers.NotNow, Say: "Bringing keys comes with the next Vrooli update on that computer."}
		}
		return nil, &computers.Refusal{Kind: computers.NotNow, Say: "The keys could not be locked into a file."}
	}
	return file, nil
}

// KeptSizes is how much each of these apps keeps here.
func (h homeHouse) KeptSizes(ctx context.Context, apps []string) (map[string]uint64, error) {
	return OpenCarrier().KeptBytes(ctx, apps...)
}

// refusal tells apart what the control plane refuses from what broke. Its
// sentences are written for a person.
func refusal(err error) error {
	kind := computers.NotNow
	var carry controlplane.CarryRefusal
	switch {
	case err == nil:
		return nil
	case errors.Is(err, controlplane.ErrNotFound), errors.Is(err, library.ErrNotFound), connect.CodeOf(err) == connect.CodeNotFound:
		kind = computers.NotFound
	case errors.Is(err, controlplane.ErrAppBusy):
		// It is worth asking again, as for a computer that does not answer.
		kind = computers.Silent
	case errors.As(err, &carry), errors.Is(err, controlplane.ErrLocked), errors.Is(err, controlplane.ErrPutAway):
	default:
		return err
	}
	return &computers.Refusal{Kind: kind, Say: computers.Sentence(err.Error())}
}
