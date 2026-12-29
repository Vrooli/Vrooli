package computers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers/computersv1connect"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	houseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house/housev1connect"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	keysconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys/keysv1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"google.golang.org/protobuf/proto"
)

// App is what a move has to know about an app on one computer.
type App struct {
	Name    string
	Version string
	Mode    libraryv1.Mode
	State   libraryv1.AppState
	Locked  bool
	Trouble string
	// Stores are shared parts that hold things for the app, outside its folders.
	Stores []string
}

// Parcel is one whole copy of what an app keeps.
type Parcel struct {
	Folder string `json:"folder"`
	Digest string `json:"digest"`
	Bytes  uint64 `json:"bytes"`
}

// House is the Vrooli of one computer. Everything that changes something can be
// asked twice and happens once.
type House interface {
	World(ctx context.Context) (*housev1.World, error)
	AppCount(ctx context.Context) (int32, error)
	// App answers NotFound for an app that is not on that computer.
	App(ctx context.Context, id string) (App, error)
	// Keys are the keys that an app in use there cannot work without, and HasKey
	// says whether one is there, wanted or not. No value is ever asked for.
	Keys(ctx context.Context, app string) ([]Key, error)
	HasKey(ctx context.Context, key Key) (bool, error)
	// SetMode returns when it is so.
	SetMode(ctx context.Context, app string, mode libraryv1.Mode) error
	Wake(ctx context.Context, app string) error
	// HandOver copies what the app keeps. The same key gives the same parcel, or
	// no folder when something was saved since. With done the move is over: the
	// answer has only the digest of now, and the copy is deleted.
	HandOver(ctx context.Context, app, key string, done bool) (Parcel, error)
	TakeIn(ctx context.Context, app string, parcel Parcel, key string) error
	// PackKeys locks some of its keys with words, for the computer that brings
	// its apps over.
	PackKeys(ctx context.Context, keys []string, words string) ([]byte, error)
	// KeptSizes is how much each of these apps keeps. One that could not be read
	// is left out.
	KeptSizes(ctx context.Context, apps []string) (map[string]uint64, error)
}

// Key is one key that an app needs.
type Key struct {
	LogicalID string `json:"logical_id"`
	Field     string `json:"field"`
	Name      string `json:"name"`
}

// Ask puts one question to the Vrooli of another computer. It refuses an answer
// that did not come from there.
type Ask func(ctx context.Context, target, procedure string, request, answer proto.Message) error

// There is the Vrooli of another computer.
type There struct {
	Target string
	Ask    Ask
	// TooOld recognizes the error of a computer that does not know the question.
	TooOld func(error) bool
	// Every is how often a change over there is looked at, and Patience how long it
	// may stand still.
	Every, Patience time.Duration
}

func (t There) ask(ctx context.Context, procedure string, request, answer proto.Message) error {
	err := t.Ask(ctx, t.Target, procedure, request, answer)
	if err == nil {
		return nil
	}
	say := err.Error()
	var wire *connect.Error
	if errors.As(err, &wire) {
		say = wire.Message()
	}
	say = Sentence(say)
	switch code := connect.CodeOf(err); {
	case t.TooOld != nil && t.TooOld(err):
		return no(NotPossible, say)
	case code == connect.CodeUnavailable || code == connect.CodeDeadlineExceeded || errors.Is(err, context.DeadlineExceeded):
		return no(Silent, say)
	case code == connect.CodeNotFound:
		return no(NotFound, say)
	default:
		return no(NotNow, say)
	}
}

// Sentence gives a message its capital and its full stop.
func Sentence(text string) string {
	if text = strings.TrimSpace(text); text == "" {
		return ""
	}
	first := strings.ToUpper(text[:1])
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return first + text[1:]
}

// World asks how the house there looks.
func (t There) World(ctx context.Context) (*housev1.World, error) {
	answer := &housev1.GetHouseResponse{}
	err := t.ask(ctx, houseconnect.HouseServiceGetHouseProcedure, &housev1.GetHouseRequest{}, answer)
	return answer.GetWorld(), err
}

// AppCount asks for one short page, which says how many there are.
func (t There) AppCount(ctx context.Context) (int32, error) {
	answer := &libraryv1.ListAppsResponse{}
	err := t.ask(ctx, libraryconnect.LibraryServiceListAppsProcedure, &libraryv1.ListAppsRequest{Shelves: InHouse, PageSize: 1}, answer)
	return answer.GetTotal(), err
}

// InHouse are the shelves whose apps have a room.
var InHouse = []libraryv1.Shelf{libraryv1.Shelf_SHELF_YOURS, libraryv1.Shelf_SHELF_HELPER, libraryv1.Shelf_SHELF_CORE}

// App asks about one app there.
func (t There) App(ctx context.Context, id string) (App, error) {
	detail, parts := &libraryv1.GetAppResponse{}, &libraryv1.ListPartsResponse{}
	if err := t.ask(ctx, libraryconnect.LibraryServiceGetAppProcedure, &libraryv1.GetAppRequest{AppId: id}, detail); err != nil {
		return App{}, err
	}
	if err := t.ask(ctx, libraryconnect.LibraryServiceListPartsProcedure, &libraryv1.ListPartsRequest{}, parts); err != nil {
		return App{}, err
	}
	return ReadApp(detail.GetDetail(), parts.GetParts())
}

const storeJob = "store"

// ReadApp picks what a move needs from what a library says.
func ReadApp(detail *libraryv1.AppDetail, parts []*libraryv1.Part) (App, error) {
	app := detail.GetApp()
	// The library also names apps offered for download and removed apps
	// with data left behind. A move needs the app's files on both disks.
	switch app.GetOrigin() {
	case libraryv1.Origin_ORIGIN_BUNDLED, libraryv1.Origin_ORIGIN_PACKAGE, libraryv1.Origin_ORIGIN_OWN:
	default:
		return App{}, no(NotFound, "This app is not on that computer.")
	}
	found := App{Name: app.GetName(), Version: detail.GetVersion(), Mode: app.GetMode(), State: app.GetState(), Locked: app.GetLock() != nil, Trouble: app.GetTrouble()}
	for _, link := range detail.GetUsesParts() {
		at := slices.IndexFunc(parts, func(part *libraryv1.Part) bool { return part.GetId() == link.GetId() })
		if at >= 0 && parts[at].GetJob() == storeJob {
			found.Stores = append(found.Stores, parts[at].GetProduct())
		}
	}
	return found, nil
}

// Keys asks which keys the app needs there. No value is ever asked for.
func (t There) Keys(ctx context.Context, app string) ([]Key, error) {
	answer := &keysv1.ListKeysResponse{}
	if err := t.ask(ctx, keysconnect.KeysServiceListKeysProcedure, &keysv1.ListKeysRequest{}, answer); err != nil {
		return nil, err
	}
	return ReadKeys(answer, app)
}

// ReadKeys picks the keys that an app cannot work without.
func ReadKeys(keys *keysv1.ListKeysResponse, app string) ([]Key, error) {
	if keys.GetTrouble() != "" {
		return nil, no(Silent, keys.GetTrouble())
	}
	var needed []Key
	for _, key := range keys.GetKeys() {
		needs := slices.ContainsFunc(key.GetWantedBy(), func(link *libraryv1.Link) bool { return link.GetId() == app && link.GetRequired() })
		if needs {
			needed = append(needed, Key{LogicalID: key.GetLogicalId(), Field: key.GetField(), Name: key.GetName()})
		}
	}
	return needed, nil
}

// HasKey asks about one key by its address: a computer lists by itself only what
// its apps in use want, and an app that is about to arrive is put away.
func (t There) HasKey(ctx context.Context, key Key) (bool, error) {
	answer := &keysv1.ListKeysResponse{}
	err := t.ask(ctx, keysconnect.KeysServiceListKeysProcedure, &keysv1.ListKeysRequest{LogicalId: key.LogicalID, Field: key.Field}, answer)
	if IsKind(err, NotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return ReadHasKey(answer)
}

// ReadHasKey reads the answer about one key.
func ReadHasKey(keys *keysv1.ListKeysResponse) (bool, error) {
	if keys.GetTrouble() != "" {
		return false, no(Silent, keys.GetTrouble())
	}
	return slices.ContainsFunc(keys.GetKeys(), func(key *keysv1.Key) bool {
		return key.GetState() == keysv1.KeyState_KEY_STATE_STORED || key.GetState() == keysv1.KeyState_KEY_STATE_REFUSED
	}), nil
}

// Plan asks what wishes would change there.
func (t There) Plan(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	answer := &libraryv1.PlanChangeResponse{}
	return answer, t.ask(ctx, libraryconnect.LibraryServicePlanChangeProcedure, &libraryv1.PlanChangeRequest{Wishes: wishes}, answer)
}

// Apply says yes to one exact plan there.
func (t There) Apply(ctx context.Context, plan, digest, key string) (string, error) {
	answer := &libraryv1.ApplyChangeResponse{}
	err := t.ask(ctx, libraryconnect.LibraryServiceApplyChangeProcedure, &libraryv1.ApplyChangeRequest{PlanId: plan, PlanDigest: digest, IdempotencyKey: key}, answer)
	return answer.GetChangeId(), err
}

// Change asks how a change goes there.
func (t There) Change(ctx context.Context, id string) (*libraryv1.GetChangeResponse, error) {
	answer := &libraryv1.GetChangeResponse{}
	return answer, t.ask(ctx, libraryconnect.LibraryServiceGetChangeProcedure, &libraryv1.GetChangeRequest{ChangeId: id}, answer)
}

// SetMode makes the change there and waits for it. When an answer was lost, the
// next try finds the mode set, and has nothing to do.
func (t There) SetMode(ctx context.Context, app string, mode libraryv1.Mode) error {
	plan, err := t.Plan(ctx, []*libraryv1.Wish{{Wish: &libraryv1.Wish_SetMode{SetMode: &libraryv1.SetMode{AppId: app, Mode: mode}}}})
	if err != nil {
		return err
	}
	if len(plan.GetBlockers()) > 0 {
		return no(NotNow, strings.Join(plan.GetBlockers(), " "))
	}
	if len(plan.GetChanges()) == 0 {
		return nil
	}
	sum := sha256.Sum256([]byte(plan.GetPlanId()))
	id, err := t.Apply(ctx, plan.GetPlanId(), plan.GetPlanDigest(), hex.EncodeToString(sum[:16]))
	if err != nil {
		return err
	}
	return follow(ctx, t, id, t.Every, t.Patience)
}

// follow waits for a change on another computer to end. One that does not go on
// has an end too: its worker there may be gone.
func follow(ctx context.Context, there Changes, id string, every, patience time.Duration) error {
	if patience <= 0 {
		patience = usualPatience
	}
	before, since := "", time.Now()
	for {
		change, err := there.Change(ctx, id)
		if err != nil {
			return err
		}
		if change.GetFinished() {
			return trouble(change)
		}
		now := ""
		for _, step := range change.GetSteps() {
			now += step.GetState().String() + " "
		}
		if now != before {
			before, since = now, time.Now()
		}
		if time.Since(since) > patience {
			return no(NotNow, "The other computer began, but does not go on.")
		}
		if err := rest(ctx, every); err != nil {
			return err
		}
	}
}

// trouble is what went wrong with a finished change, nil when nothing did.
func trouble(change *libraryv1.GetChangeResponse) error {
	for _, step := range change.GetSteps() {
		if step.GetState() == libraryv1.StepState_STEP_STATE_FAILED {
			return no(NotNow, cmpText(step.GetError(), "It did not work: "+step.GetChange().GetSentence()))
		}
	}
	return nil
}

func cmpText(first, second string) string {
	if strings.TrimSpace(first) != "" {
		return Sentence(first)
	}
	return Sentence(second)
}

func rest(ctx context.Context, wait time.Duration) error {
	if wait <= 0 {
		wait = time.Second
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Wake opens the app there, which starts it.
func (t There) Wake(ctx context.Context, app string) error {
	return t.ask(ctx, libraryconnect.LibraryServiceOpenAppProcedure, &libraryv1.OpenAppRequest{AppId: app}, &libraryv1.OpenAppResponse{})
}

// HandOver asks for a whole copy of what the app keeps there.
func (t There) HandOver(ctx context.Context, app, key string, done bool) (Parcel, error) {
	answer := &computersv1.HandOverResponse{}
	err := t.ask(ctx, computersconnect.MovingServiceHandOverProcedure, &computersv1.HandOverRequest{AppId: app, IdempotencyKey: key, Done: done}, answer)
	return Parcel{Folder: answer.GetFolder(), Digest: answer.GetDigest(), Bytes: answer.GetBytes()}, err
}

// TakeIn puts a copy that arrived there in its place.
func (t There) TakeIn(ctx context.Context, app string, parcel Parcel, key string) error {
	return t.ask(ctx, computersconnect.MovingServiceTakeInProcedure, &computersv1.TakeInRequest{AppId: app, Folder: parcel.Folder, Digest: parcel.Digest, IdempotencyKey: key}, &computersv1.TakeInResponse{})
}

// Contents reads the apps, shared parts and keys of the computer over there.
func (t There) Contents(ctx context.Context) (Contents, error) {
	var found Contents
	for token := ""; ; {
		page := &libraryv1.ListAppsResponse{}
		if err := t.ask(ctx, libraryconnect.LibraryServiceListAppsProcedure, &libraryv1.ListAppsRequest{Shelves: EveryShelf, PageSize: PageSize, PageToken: token}, page); err != nil {
			return Contents{}, err
		}
		found.Apps = append(found.Apps, page.GetApps()...)
		if token = page.GetNextPageToken(); token == "" {
			break
		}
	}
	parts := &libraryv1.ListPartsResponse{}
	if err := t.ask(ctx, libraryconnect.LibraryServiceListPartsProcedure, &libraryv1.ListPartsRequest{}, parts); err != nil {
		return Contents{}, err
	}
	keys := &keysv1.ListKeysResponse{}
	if err := t.ask(ctx, keysconnect.KeysServiceListKeysProcedure, &keysv1.ListKeysRequest{}, keys); err != nil {
		return Contents{}, err
	}
	found.Parts, found.Keys = parts.GetParts(), keys
	return found, nil
}

// PageSize is how many apps are asked for at once.
const PageSize = 500

// EveryShelf asks for all apps: one that can only be had is one that can come.
var EveryShelf = append(slices.Clone(InHouse), libraryv1.Shelf_SHELF_PUT_AWAY, libraryv1.Shelf_SHELF_AVAILABLE, libraryv1.Shelf_SHELF_UNFINISHED)

// PackKeys asks that computer to lock some of its keys with words.
func (t There) PackKeys(ctx context.Context, keys []string, words string) ([]byte, error) {
	answer := &computersv1.PackKeysResponse{}
	err := t.ask(ctx, computersconnect.MovingServicePackKeysProcedure, &computersv1.PackKeysRequest{Keys: keys, Words: words}, answer)
	return answer.GetFile(), err
}

// KeptSizes asks that computer how much each of these apps keeps.
func (t There) KeptSizes(ctx context.Context, apps []string) (map[string]uint64, error) {
	answer := &computersv1.KeptSizesResponse{}
	err := t.ask(ctx, computersconnect.MovingServiceKeptSizesProcedure, &computersv1.KeptSizesRequest{AppIds: apps}, answer)
	return answer.GetBytes(), err
}
