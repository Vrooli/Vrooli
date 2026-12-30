// Package computers serves a person's computers, and what one of them does for an
// app that moves.
package computers

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/livechange"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers/computersv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/neighbours"
)

// Module handles the local computer list and the user's actions on it.
// Unknown callers see only this computer.
func Module(service *computers.Service) module.Module {
	path, handler := computersconnect.NewComputersServiceHandler(&connectHandler{service: service}, connect.WithInterceptors(
		authz.MutationInterceptor(), authz.SomebodyInterceptor(computersconnect.ComputersServiceListComputersProcedure)))
	return module.Connect("computers", path, neighbours.WithRequest(handler), Endpoints)
}

// LiveEndpoints describes the shared generated ChangeFeedService WatchChanges
// route used by the computers roster UI. It has no REST alias or CLI mapping.
var LiveEndpoints = livechange.Endpoints()

// LiveModule uses the same access check as a full ListComputers response.
// A local-only caller cannot learn that another computer changed.
func LiveModule(watcher computers.RosterWatcher) module.Module {
	var watch func(context.Context, string) (string, error)
	if watcher != nil {
		watch = watcher.WatchRoster
	}
	path, handler := livechange.NewForwardingHandler(watch, connect.WithInterceptors(
		authz.MutationInterceptor(), authz.SomebodyInterceptor(),
	))
	return module.Connect("live-changes", path, handler, LiveEndpoints)
}

// Moving is this computer's side of a move.
type Moving interface {
	HandOver(ctx context.Context, app, key string, done bool) (computers.Parcel, error)
	TakeIn(ctx context.Context, app string, parcel computers.Parcel, key string) error
	PackKeys(ctx context.Context, keys []string, words string) ([]byte, error)
	KeptSizes(ctx context.Context, apps []string) (map[string]uint64, error)
}

// MovingModule mounts MovingService, on the computer that a request names.
func MovingModule(moving Moving, targetInterceptors ...connect.Interceptor) module.Module {
	interceptors := append([]connect.Interceptor{authz.MutationInterceptor()}, targetInterceptors...)
	path, handler := computersconnect.NewMovingServiceHandler(&movingHandler{moving: moving}, connect.WithInterceptors(interceptors...))
	return module.Connect("moving", path, handler, MovingEndpoints)
}

func endpoint(id, procedure, summary, description string, errs ...module.ErrorDesc) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: id, Path: procedure, Method: http.MethodPost, Summary: summary, Description: description, Category: "computers", Errors: errs}
}

var (
	notNow      = module.ErrorDesc{Status: 400, Code: "failed_precondition", Description: "Something is in the way. The message says what"}
	notThere    = module.ErrorDesc{Status: 404, Code: "not_found", Description: "There is no such computer, or nothing with this id"}
	notPossible = module.ErrorDesc{Status: 501, Code: "unimplemented", Description: "Vrooli has no way to do this yet. The message says what to do instead"}
	silent      = module.ErrorDesc{Status: 503, Code: "unavailable", Description: "Somebody who must answer does not. Nothing was done"}
	changed     = module.ErrorDesc{Status: 409, Code: "aborted", Description: "It is no longer what was agreed to. Plan it again"}
	needsPerson = module.ErrorDesc{Status: 401, Code: "unauthenticated", Description: "The person has to sign in first"}
)

// Endpoints describes every route of the computers module: ComputersService and
// the shared roster watch.
var Endpoints = []module.EndpointDescriptor{
	endpoint("computers_list", computersconnect.ComputersServiceListComputersProcedure, "List your computers", "This one first. Each with when it was last heard, what may be done there, and what it costs."),
	endpoint("computers_invite", computersconnect.ComputersServiceCreateInviteProcedure, "Add a computer", "Make a minimal setup command for this installed release with a local look-only limit. The owner still compares words and chooses access.", notNow, needsPerson, silent),
	endpoint("computers_knocks", computersconnect.ComputersServiceListKnocksProcedure, "List who asks to join", "Each with three words that the other computer shows too.", silent),
	endpoint("computers_answer_knock", computersconnect.ComputersServiceAnswerKnockProcedure, "Let a computer in, or not", "A yes requires an explicit level. Look only grants Vrooli and Bridge reads. A refusal grants nothing.", notNow, notThere, silent),
	endpoint("computers_waiting", computersconnect.ComputersServiceListWaitingProcedure, "List changes that wait", "Changes for a computer that sleeps, in order. After 7 days they are dropped, with a message."),
	endpoint("computers_queue", computersconnect.ComputersServiceQueueChangeProcedure, "Keep a change until a computer wakes", "The other computer plans it again when it is awake, and a warning there stops it.", notNow, notThere, notPossible, silent, changed),
	endpoint("computers_cancel_waiting", computersconnect.ComputersServiceCancelWaitingProcedure, "Take a waiting change away", "Also clears the message about one that was dropped.", notNow, notThere),
	endpoint("computers_plan_move", computersconnect.ComputersServicePlanMoveProcedure, "Plan the move of an app", "What goes along, what the other computer lacks, and what is in the way. Changes nothing.", notNow, notThere, silent),
	endpoint("computers_start_move", computersconnect.ComputersServiceStartMoveProcedure, "Move an app", "The old copy stays, and stops only after the new one has answered.", notNow, notThere, changed),
	endpoint("computers_get_move", computersconnect.ComputersServiceGetMoveProcedure, "Follow a move", "Every step, and whether it went back.", notThere),
	endpoint("computers_give_back", computersconnect.ComputersServiceGiveBackProcedure, "Give a rented computer back", "Ask again to follow it. The bill has ended only when the provider confirmed it.", notNow, notThere, silent, needsPerson),
	endpoint("computers_nearby", computersconnect.ComputersServiceListNearbyProcedure, "Look for computers near you", "Other computers that this one could join.", notPossible),
	endpoint("computers_ask_to_join", computersconnect.ComputersServiceAskToJoinProcedure, "Ask to join another computer", "A person there says yes.", notPossible),
	endpoint("computers_get_ask", computersconnect.ComputersServiceGetAskProcedure, "Read the answer to an ask", "Waiting, yes, no, or too late.", notThere),
	endpoint("computers_review_join", computersconnect.ComputersServiceReviewJoinProcedure, "Check an invitation", "Validate the issuing screen’s typed details against this computer and installed Bridge agent. Changes nothing.", notNow, notPossible),
	endpoint("computers_start_join", computersconnect.ComputersServiceStartJoinProcedure, "Join from an invitation", "Ask Bridge for one time-limited request using the installed agent. The owner still approves with the matching words.", notNow, notPossible, silent),
	endpoint("computers_get_join", computersconnect.ComputersServiceGetJoinProcedure, "Follow an invitation join", "Waiting, approved, refused, expired or failed.", notThere),
	endpoint("computers_cancel_join", computersconnect.ComputersServiceCancelJoinProcedure, "Stop joining", "Stop a waiting invitation request before approval.", notThere, notNow),
	endpoint("computers_set_level", computersconnect.ComputersServiceSetLevelProcedure, "Limit a computer, or lift the limit", "At once. A limit that a person set at that computer itself is refused.", notNow, notThere, silent),
	endpoint("computers_ask_for_more", computersconnect.ComputersServiceAskForMoreProcedure, "Ask for a higher level", "Only for a computer that a person limited over there. That person decides.", notNow, notThere, notPossible, silent),
	endpoint("computers_restart", computersconnect.ComputersServiceRestartComputerProcedure, "Restart a computer", "Its name is the yes.", notNow, notThere, notPossible),
	endpoint("computers_forget", computersconnect.ComputersServiceForgetComputerProcedure, "Forget a computer", "Its name is the yes. Ends the connection and deletes nothing there. Refused while it costs money.", notNow, notThere, silent),
	endpoint("computers_plan_bring", computersconnect.ComputersServicePlanBringProcedure, "Plan bringing a house", "Which apps of another computer would come to this one, which stay and why, and which keys are not here. Changes nothing.", notNow, notThere, silent),
	endpoint("computers_start_bring", computersconnect.ComputersServiceStartBringProcedure, "Bring a house", "One move after another, to this computer. Nothing is removed over there and nothing here is replaced.", notNow, notThere, changed),
	endpoint("computers_get_bring", computersconnect.ComputersServiceGetBringProcedure, "Follow the house that comes", "Every app: waiting, coming, arrived, or staying and why."),
	endpoint("computers_stop_bring", computersconnect.ComputersServiceStopBringProcedure, "Stop bringing", "The app under way arrives or goes back. No other one begins.", notThere),
	endpoint("computers_continue_bring", computersconnect.ComputersServiceContinueBringProcedure, "Go on bringing", "Goes on where it stopped.", notThere),
}

// MovingEndpoints describes every route of MovingService.
var MovingEndpoints = []module.EndpointDescriptor{
	endpoint("moving_hand_over", computersconnect.MovingServiceHandOverProcedure, "Copy what an app keeps", "One whole copy, ready to be carried. The app is put away first.", notNow, notThere, silent),
	endpoint("moving_take_in", computersconnect.MovingServiceTakeInProcedure, "Put a carried copy in its place", "Refused when the app already keeps things of its own there, or when the copy did not arrive whole.", notNow, notThere, silent),
	endpoint("moving_kept_sizes", computersconnect.MovingServiceKeptSizesProcedure, "Say how much apps keep", "How much each of these apps keeps on this computer. It changes nothing."),
	endpoint("moving_pack_keys", computersconnect.MovingServicePackKeysProcedure, "Lock keys for a move", "Some of this computer's keys in a file that only the given words open, for the computer that brings its apps over. Nothing of it stays here."),
}

type connectHandler struct{ service *computers.Service }

func answer[T any](message *T, err error) (*connect.Response[T], error) {
	if err != nil {
		return nil, wireError(err)
	}
	return connect.NewResponse(message), nil
}

func (h *connectHandler) ListComputers(ctx context.Context, _ *connect.Request[computersv1.ListComputersRequest]) (*connect.Response[computersv1.ListComputersResponse], error) {
	if unknown := new(connect.Error); errors.As(authz.RequireSomebody(ctx), &unknown) {
		return answer(h.service.OnlyHere(ctx, unknown.Message()), nil)
	}
	return answer(h.service.List(ctx))
}

func (h *connectHandler) CreateInvite(ctx context.Context, request *connect.Request[computersv1.CreateInviteRequest]) (*connect.Response[computersv1.CreateInviteResponse], error) {
	return answer(h.service.Bridge.Invite(ctx, request.Msg.GetTarget()))
}

func (h *connectHandler) ListKnocks(ctx context.Context, _ *connect.Request[computersv1.ListKnocksRequest]) (*connect.Response[computersv1.ListKnocksResponse], error) {
	knocks, err := h.service.Bridge.Knocks(ctx)
	return answer(&computersv1.ListKnocksResponse{Knocks: knocks}, err)
}

func (h *connectHandler) AnswerKnock(ctx context.Context, request *connect.Request[computersv1.AnswerKnockRequest]) (*connect.Response[computersv1.AnswerKnockResponse], error) {
	target, err := h.service.Answer(ctx, request.Msg.GetId(), request.Msg.GetYes(), request.Msg.GetLevel())
	return answer(&computersv1.AnswerKnockResponse{Target: target}, err)
}

func (h *connectHandler) ListWaiting(ctx context.Context, request *connect.Request[computersv1.ListWaitingRequest]) (*connect.Response[computersv1.ListWaitingResponse], error) {
	waiting, err := h.service.Waiting(ctx, request.Msg.GetTarget())
	return answer(&computersv1.ListWaitingResponse{Waiting: waiting}, err)
}

func (h *connectHandler) QueueChange(ctx context.Context, request *connect.Request[computersv1.QueueChangeRequest]) (*connect.Response[computersv1.QueueChangeResponse], error) {
	waiting, err := h.service.Queue(ctx, request.Msg.GetTarget(), request.Msg.GetWishes(), request.Msg.GetIdempotencyKey())
	return answer(&computersv1.QueueChangeResponse{Waiting: waiting}, err)
}

func (h *connectHandler) CancelWaiting(ctx context.Context, request *connect.Request[computersv1.CancelWaitingRequest]) (*connect.Response[computersv1.CancelWaitingResponse], error) {
	return answer(&computersv1.CancelWaitingResponse{}, h.service.Cancel(ctx, request.Msg.GetId()))
}

func (h *connectHandler) PlanMove(ctx context.Context, request *connect.Request[computersv1.PlanMoveRequest]) (*connect.Response[computersv1.PlanMoveResponse], error) {
	return answer(h.service.PlanMove(ctx, request.Msg.GetAppId(), request.Msg.GetFrom(), request.Msg.GetTo()))
}

func (h *connectHandler) StartMove(ctx context.Context, request *connect.Request[computersv1.StartMoveRequest]) (*connect.Response[computersv1.StartMoveResponse], error) {
	id, err := h.service.StartMove(ctx, request.Msg.GetPlanId(), request.Msg.GetPlanDigest(), request.Msg.GetIdempotencyKey())
	return answer(&computersv1.StartMoveResponse{MoveId: id}, err)
}

func (h *connectHandler) GetMove(ctx context.Context, request *connect.Request[computersv1.GetMoveRequest]) (*connect.Response[computersv1.GetMoveResponse], error) {
	return answer(h.service.GetMove(ctx, request.Msg.GetMoveId()))
}

func (h *connectHandler) GiveBack(ctx context.Context, request *connect.Request[computersv1.GiveBackRequest]) (*connect.Response[computersv1.GiveBackResponse], error) {
	return answer(h.service.GiveBack(ctx, request.Msg.GetTarget(), request.Msg.GetConfirmName()))
}

func (h *connectHandler) ListNearby(ctx context.Context, _ *connect.Request[computersv1.ListNearbyRequest]) (*connect.Response[computersv1.ListNearbyResponse], error) {
	nearby, err := h.service.Bridge.Nearby(ctx)
	return answer(&computersv1.ListNearbyResponse{Nearby: nearby}, err)
}

func (h *connectHandler) AskToJoin(ctx context.Context, request *connect.Request[computersv1.AskToJoinRequest]) (*connect.Response[computersv1.AskToJoinResponse], error) {
	return answer(h.service.Bridge.Ask(ctx, request.Msg.GetNearbyId(), request.Msg.GetUse()))
}

func (h *connectHandler) GetAsk(ctx context.Context, request *connect.Request[computersv1.GetAskRequest]) (*connect.Response[computersv1.GetAskResponse], error) {
	return answer(h.service.Bridge.Asked(ctx, request.Msg.GetAskId()))
}

func (h *connectHandler) ReviewJoin(ctx context.Context, request *connect.Request[computersv1.ReviewJoinRequest]) (*connect.Response[computersv1.ReviewJoinResponse], error) {
	return answer(h.service.ReviewJoin(ctx, request.Msg.GetInvitation()))
}

func (h *connectHandler) StartJoin(ctx context.Context, request *connect.Request[computersv1.StartJoinRequest]) (*connect.Response[computersv1.StartJoinResponse], error) {
	return answer(h.service.StartJoin(ctx, request.Msg.GetInvitation()))
}

func (h *connectHandler) GetJoin(ctx context.Context, request *connect.Request[computersv1.GetJoinRequest]) (*connect.Response[computersv1.GetJoinResponse], error) {
	return answer(h.service.GetJoin(ctx, request.Msg.GetJoinId()))
}

func (h *connectHandler) CancelJoin(ctx context.Context, request *connect.Request[computersv1.CancelJoinRequest]) (*connect.Response[computersv1.CancelJoinResponse], error) {
	return answer(&computersv1.CancelJoinResponse{}, h.service.CancelJoin(ctx, request.Msg.GetJoinId()))
}

func (h *connectHandler) AskForMore(ctx context.Context, request *connect.Request[computersv1.AskForMoreRequest]) (*connect.Response[computersv1.AskForMoreResponse], error) {
	id, err := h.service.Bridge.AskForMore(ctx, request.Msg.GetTarget(), request.Msg.GetLevel())
	return answer(&computersv1.AskForMoreResponse{AskId: id}, err)
}

func (h *connectHandler) SetLevel(ctx context.Context, request *connect.Request[computersv1.SetLevelRequest]) (*connect.Response[computersv1.SetLevelResponse], error) {
	return answer(&computersv1.SetLevelResponse{}, h.service.SetLevel(ctx, request.Msg.GetTarget(), request.Msg.GetLevel()))
}

func (h *connectHandler) RestartComputer(ctx context.Context, request *connect.Request[computersv1.RestartComputerRequest]) (*connect.Response[computersv1.RestartComputerResponse], error) {
	return answer(&computersv1.RestartComputerResponse{}, h.service.Restart(ctx, request.Msg.GetTarget(), request.Msg.GetConfirmName()))
}

func (h *connectHandler) ForgetComputer(ctx context.Context, request *connect.Request[computersv1.ForgetComputerRequest]) (*connect.Response[computersv1.ForgetComputerResponse], error) {
	return answer(&computersv1.ForgetComputerResponse{}, h.service.Forget(ctx, request.Msg.GetTarget(), request.Msg.GetConfirmName()))
}

func (h *connectHandler) PlanBring(ctx context.Context, request *connect.Request[computersv1.PlanBringRequest]) (*connect.Response[computersv1.PlanBringResponse], error) {
	return answer(h.service.PlanBring(ctx, request.Msg.GetFrom()))
}

func (h *connectHandler) StartBring(ctx context.Context, request *connect.Request[computersv1.StartBringRequest]) (*connect.Response[computersv1.StartBringResponse], error) {
	id, err := h.service.StartBring(ctx, request.Msg.GetPlanId(), request.Msg.GetPlanDigest(), request.Msg.GetIdempotencyKey(),
		computers.LockedKeys{File: request.Msg.GetKeysFile(), Words: request.Msg.GetWords()})
	return answer(&computersv1.StartBringResponse{BringId: id}, err)
}

func (h *connectHandler) GetBring(ctx context.Context, _ *connect.Request[computersv1.GetBringRequest]) (*connect.Response[computersv1.GetBringResponse], error) {
	return answer(h.service.GetBring(ctx))
}

func (h *connectHandler) StopBring(ctx context.Context, request *connect.Request[computersv1.StopBringRequest]) (*connect.Response[computersv1.StopBringResponse], error) {
	return answer(&computersv1.StopBringResponse{}, h.service.HoldBring(ctx, request.Msg.GetBringId(), true))
}

func (h *connectHandler) ContinueBring(ctx context.Context, request *connect.Request[computersv1.ContinueBringRequest]) (*connect.Response[computersv1.ContinueBringResponse], error) {
	return answer(&computersv1.ContinueBringResponse{}, h.service.HoldBring(ctx, request.Msg.GetBringId(), false))
}

type movingHandler struct{ moving Moving }

func (h *movingHandler) HandOver(ctx context.Context, request *connect.Request[computersv1.HandOverRequest]) (*connect.Response[computersv1.HandOverResponse], error) {
	parcel, err := h.moving.HandOver(ctx, request.Msg.GetAppId(), request.Msg.GetIdempotencyKey(), request.Msg.GetDone())
	return answer(&computersv1.HandOverResponse{Folder: parcel.Folder, Digest: parcel.Digest, Bytes: parcel.Bytes}, err)
}

func (h *movingHandler) TakeIn(ctx context.Context, request *connect.Request[computersv1.TakeInRequest]) (*connect.Response[computersv1.TakeInResponse], error) {
	parcel := computers.Parcel{Folder: request.Msg.GetFolder(), Digest: request.Msg.GetDigest()}
	return answer(&computersv1.TakeInResponse{}, h.moving.TakeIn(ctx, request.Msg.GetAppId(), parcel, request.Msg.GetIdempotencyKey()))
}

// PackKeys answers with keys, locked, which no cache may keep.
func (h *movingHandler) PackKeys(ctx context.Context, request *connect.Request[computersv1.PackKeysRequest]) (*connect.Response[computersv1.PackKeysResponse], error) {
	file, err := h.moving.PackKeys(ctx, request.Msg.GetKeys(), request.Msg.GetWords())
	response, err := answer(&computersv1.PackKeysResponse{File: file}, err)
	if err == nil {
		response.Header().Set("Cache-Control", "no-store")
	}
	return response, err
}

// KeptSizes answers with what it could read: a size that is missing is not a
// failure of the whole answer.
func (h *movingHandler) KeptSizes(ctx context.Context, request *connect.Request[computersv1.KeptSizesRequest]) (*connect.Response[computersv1.KeptSizesResponse], error) {
	sizes, err := h.moving.KeptSizes(ctx, request.Msg.GetAppIds())
	if err != nil && len(sizes) == 0 {
		return answer[computersv1.KeptSizesResponse](nil, err)
	}
	return connect.NewResponse(&computersv1.KeptSizesResponse{Bytes: sizes}), nil
}

var codes = map[computers.Kind]connect.Code{
	computers.NotNow: connect.CodeFailedPrecondition, computers.NotFound: connect.CodeNotFound, computers.NotPossible: connect.CodeUnimplemented,
	computers.Changed: connect.CodeAborted, computers.Silent: connect.CodeUnavailable, computers.NeedsPerson: connect.CodeUnauthenticated,
}

// wireError gives an error its code. The words stay: they are for a person.
func wireError(err error) error {
	var refusal *computers.Refusal
	code := connect.CodeInternal
	switch {
	case errors.As(err, &refusal):
		return connect.NewError(codes[refusal.Kind], refusal)
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	}
	return connect.NewError(code, err)
}
