package handlers

// DOC: docs/reference/api-endpoints.md#tasks

import (
	"context"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity/activity_v1connect"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	costsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs/costs_v1connect"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// TasksHandler serves TaskService.
type TasksHandler struct{ service *tasks.Service }

// NewTasksHandler serves one task service.
func NewTasksHandler(service *tasks.Service) *TasksHandler { return &TasksHandler{service: service} }

type taskRequestKey struct{}

// Mount returns the path and handler. The request itself is kept, because it
// carries the proof that Compute Manager asks of the person.
func (h *TasksHandler) Mount() (string, http.Handler) {
	path, served := tasksconnect.NewTaskServiceHandler(h)
	served = discovery.ExternalHostMiddleware(served)
	return path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), taskRequestKey{}, r)))
	})
}

func taskCaller(ctx context.Context) tasks.Caller {
	request, _ := ctx.Value(taskRequestKey{}).(*http.Request)
	caller := tasks.Caller{Who: &tasksv1.Who{Kind: "person"}, Request: request}
	proof := provenance.FromContext(ctx)
	principal, _ := identity.PrincipalFromContext(ctx)
	if proof.IsAgent() || principal.Kind == identity.ActorAgent || request != nil && len(request.Header.Values("X-Agent-Identity-Token")) > 0 {
		name := firstNonEmpty(proof.ProfileKey, "An agent")
		caller.Who = &tasksv1.Who{Kind: "agent", Id: firstNonEmpty(proof.ProfileKey, proof.Subject, proof.RunID), Name: name}
		return caller
	}
	if principal.Subject == "" || principal.Source == identity.SourceUIFailOpen {
		// Any program here can ask without proof, so this names nobody.
		caller.Who.Name = tasks.SomeoneHere
		return caller
	}
	caller.Who.Id = principal.Subject
	return caller
}

func reply[T any](message *T, err error) (*connect.Response[T], error) {
	if err != nil {
		if connect.CodeOf(err) == connect.CodeUnknown {
			err = connectError(err)
		}
		return nil, err
	}
	return connect.NewResponse(message), nil
}

func (h *TasksHandler) ListTasks(ctx context.Context, req *connect.Request[tasksv1.ListTasksRequest]) (*connect.Response[tasksv1.ListTasksResponse], error) {
	return reply(h.service.List(ctx, taskCaller(ctx), req.Msg))
}

func (h *TasksHandler) GetTask(ctx context.Context, req *connect.Request[tasksv1.GetTaskRequest]) (*connect.Response[tasksv1.GetTaskResponse], error) {
	task, err := h.service.Get(ctx, taskCaller(ctx), req.Msg.GetId())
	return reply(&tasksv1.GetTaskResponse{Task: task}, err)
}

func (h *TasksHandler) ListKinds(ctx context.Context, _ *connect.Request[tasksv1.ListKindsRequest]) (*connect.Response[tasksv1.ListKindsResponse], error) {
	kinds, err := h.service.Kinds(ctx)
	return reply(&tasksv1.ListKindsResponse{Kinds: kinds}, err)
}

func (h *TasksHandler) Estimate(ctx context.Context, req *connect.Request[tasksv1.EstimateRequest]) (*connect.Response[tasksv1.EstimateResponse], error) {
	need, err := h.service.Estimate(ctx, req.Msg)
	return reply(&tasksv1.EstimateResponse{Need: need}, err)
}

func (h *TasksHandler) FindPlaces(ctx context.Context, req *connect.Request[tasksv1.FindPlacesRequest]) (*connect.Response[tasksv1.FindPlacesResponse], error) {
	placements, err := h.service.Places(ctx, taskCaller(ctx), req.Msg)
	return reply(&tasksv1.FindPlacesResponse{Placements: placements}, err)
}

func (h *TasksHandler) PlanTask(ctx context.Context, req *connect.Request[tasksv1.PlanTaskRequest]) (*connect.Response[tasksv1.PlanTaskResponse], error) {
	task, err := h.service.Plan(ctx, taskCaller(ctx), req.Msg)
	return reply(&tasksv1.PlanTaskResponse{Task: task}, err)
}

func (h *TasksHandler) FindRentalChange(ctx context.Context, req *connect.Request[tasksv1.FindRentalChangeRequest]) (*connect.Response[tasksv1.FindRentalChangeResponse], error) {
	change, err := h.service.FindRentalChange(ctx, taskCaller(ctx), req.Msg)
	return reply(&tasksv1.FindRentalChangeResponse{RentalChange: change}, err)
}

func (h *TasksHandler) UpdateTask(ctx context.Context, req *connect.Request[tasksv1.UpdateTaskRequest]) (*connect.Response[tasksv1.UpdateTaskResponse], error) {
	task, err := h.service.Update(ctx, taskCaller(ctx), req.Msg)
	return reply(&tasksv1.UpdateTaskResponse{Task: task}, err)
}

func (h *TasksHandler) StartTrial(ctx context.Context, req *connect.Request[tasksv1.StartTrialRequest]) (*connect.Response[tasksv1.StartTrialResponse], error) {
	trial, err := h.service.StartTrial(ctx, taskCaller(ctx), req.Msg)
	return reply(&tasksv1.StartTrialResponse{Trial: trial}, err)
}

func (h *TasksHandler) GetTrial(ctx context.Context, req *connect.Request[tasksv1.GetTrialRequest]) (*connect.Response[tasksv1.GetTrialResponse], error) {
	trial, err := h.service.GetTrial(ctx, req.Msg.GetId())
	return reply(&tasksv1.GetTrialResponse{Trial: trial}, err)
}

func (h *TasksHandler) RestTasks(ctx context.Context, req *connect.Request[tasksv1.RestTasksRequest]) (*connect.Response[tasksv1.RestTasksResponse], error) {
	return reply(h.service.Rest(ctx, taskCaller(ctx), req.Msg.GetComputerId()))
}

// relayed is what this app's pages call in other apps, by owner.
var relayed = map[string][]string{
	"compute-manager": {
		computersconnect.ComputersServiceListComputersProcedure, computersconnect.ComputersServiceGetComputerProcedure,
		computersconnect.ComputersServiceUpdateComputerProcedure, computersconnect.ComputersServiceSetUpComputerProcedure, computersconnect.ComputersServiceRemoveComputerProcedure,
		rentalconnect.RentalServiceListOffersProcedure, rentalconnect.RentalServiceReviewChangeProcedure, rentalconnect.RentalServiceApplyChangeProcedure,
		rentalconnect.RentalServiceGetOperationProcedure, rentalconnect.RentalServiceListOperationsProcedure, rentalconnect.RentalServiceCancelOperationProcedure,
		rentalconnect.RentalServiceAnswerRequestProcedure, rentalconnect.RentalServiceListEndedProcedure, rentalconnect.RentalServiceGetReceiptProcedure,
		watchconnect.WatchServiceGetWatcherProcedure, costsconnect.CostsServiceGetMonthProcedure,
		accountsconnect.AccountsServiceListAccountsProcedure, accountsconnect.AccountsServiceGetLimitProcedure, accountsconnect.AccountsServiceListAgentAllowancesProcedure,
		activityconnect.ActivityServiceListActivityProcedure, activityconnect.ActivityServiceGetNoticesProcedure, activityconnect.ActivityServiceSetNoticesProcedure,
	},
	"vrooli-bridge": {
		pairingconnect.PairingServiceListPairingRequestsProcedure, pairingconnect.PairingServiceIssuePairingCodeProcedure, pairingconnect.PairingServiceApprovePairingProcedure,
	},
}

// NewAppRelay lets this app's pages call other apps at this app's own address,
// with the person's own proof. The other app decides what they may do. A call
// without proof reaches it from this computer's own address, as if the person
// here had made it, so mayLook has to say that this is true.
func NewAppRelay(auth authn.Config, resolve func(context.Context, string) (string, error), mayLook func(*http.Request) bool) *authn.Relay {
	relay := &authn.Relay{Auth: auth, Resolve: resolve,
		MayLook: func(r *http.Request) error {
			if !mayLook(r) {
				return authn.ErrHumanRequired
			}
			return nil
		},
	}
	for target, procedures := range relayed {
		for _, procedure := range procedures {
			look := RelayReads(procedure)
			capability := target + ":write"
			if look {
				capability = target + ":read"
			}
			relay.Routes = append(relay.Routes, authn.RelayRoute{Target: target, Procedure: procedure, Capability: capability, Look: look})
		}
	}
	return relay
}

// RelayReads says whether a relayed procedure only looks.
func RelayReads(procedure string) bool {
	_, method, _ := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
	return strings.HasPrefix(method, "List") || strings.HasPrefix(method, "Get") || method == "ReviewChange"
}
