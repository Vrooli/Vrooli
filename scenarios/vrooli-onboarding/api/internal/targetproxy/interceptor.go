// Package targetproxy forwards typed Connect requests to a selected node.
// Target selection is a proto field, so the procedure address remains exactly
// the generated value used by local and remote calls.
package targetproxy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	credentialsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/credentials/credentialsv1connect"
	gitsourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource/gitsourcev1connect"
	hostconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host/hostv1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	setupconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup/setupv1connect"
	supportconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support/supportv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

type Reacher interface {
	CallScenario(context.Context, nodereach.ScenarioRequest) ([]byte, error)
}

const (
	thisComputer = "local"
	onboarding   = "vrooli-onboarding"
	maxResponse  = 8 << 20
	fetchTimeout = 10 * time.Second
)

var now = time.Now

// Interceptor sends a request that names another computer there, and gives back
// only an answer that came from it. An answer of this computer says so too.
func Interceptor(reacher Reacher, here func() *libraryv1.Computer) connect.Interceptor {
	return connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			target := targetValue(request.Any())
			if target == "" || target == thisComputer {
				response, err := next(ctx, request)
				if err == nil {
					signAnswer(response.Any(), here)
				}
				return response, err
			}
			procedure := request.Spec().Procedure
			if why := onlyAtThatComputer(procedure); why != nil {
				return nil, connect.NewError(connect.CodeFailedPrecondition, why)
			}
			if err := reachable(ctx, reacher); err != nil {
				return nil, err
			}
			message, ok := request.Any().(proto.Message)
			if !ok {
				return nil, connect.NewError(connect.CodeInternal, errors.New("target request is not a protobuf message"))
			}
			method, ok := request.Spec().Schema.(protoreflect.MethodDescriptor)
			if !ok || method.Output() == nil {
				return nil, connect.NewError(connect.CodeInternal, errors.New("target procedure has no protobuf response descriptor"))
			}
			output := dynamicpb.NewMessage(method.Output())
			if err := forward(ctx, reacher, target, procedure, request.Header().Get("Authorization"), message, output); err != nil {
				return nil, err
			}
			return connect.NewResponse(output), nil
		}
	})
}

// Call asks another computer one question, under the same rules as a request that
// a person sends there.
func Call(ctx context.Context, reacher Reacher, target, procedure string, request, answer proto.Message) error {
	if reacher == nil {
		return errNoWay
	}
	return forward(ctx, reacher, target, procedure, "", request, answer)
}

func forward(ctx context.Context, reacher Reacher, target, procedure, authorization string, request, answer proto.Message) error {
	body, err := marshalLocalTargetRequest(request)
	if err != nil {
		return connect.NewError(connect.CodeInternal, fmt.Errorf("marshal target request: %w", err))
	}
	timeout := 30 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		timeout = deadline.Sub(now())
	}
	said, err := reacher.CallScenario(ctx, nodereach.ScenarioRequest{
		NodeID: target, Scenario: onboarding, Procedure: procedure,
		Authorization: strings.TrimSpace(authorization), Body: body, Timeout: timeout, MaxResponse: maxResponse,
	})
	if err != nil {
		return mapError(err)
	}
	if err := proto.Unmarshal(said, answer); err != nil {
		return connect.NewError(connect.CodeInternal, fmt.Errorf("unmarshal target response: %w", err))
	}
	if err := checkSender(answer.ProtoReflect(), target); err != nil {
		return err
	}
	retargetResponse(answer.ProtoReflect(), target)
	return nil
}

// Fetch reads a plain address of this API on another computer, under the same
// rules as a call.
func Fetch(ctx context.Context, reacher Reacher, target, path, authorization string) ([]byte, error) {
	if err := reachable(ctx, reacher); err != nil {
		return nil, err
	}
	body, err := reacher.CallScenario(ctx, nodereach.ScenarioRequest{
		NodeID: target, Scenario: onboarding, RESTPath: path, HTTPMethod: http.MethodGet,
		Authorization: strings.TrimSpace(authorization), Timeout: fetchTimeout, MaxResponse: maxResponse,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return body, nil
}

// reachable says whether whoever asks may go on to another computer. Bridge signs
// for this one there, so somebody nobody knows gets no further than this computer.
func reachable(ctx context.Context, reacher Reacher) error {
	if reacher == nil {
		return errNoWay
	}
	return authz.RequireSomebody(ctx)
}

// onlyAtThatComputer says why a call cannot be sent to another computer. A sign-in
// returns to the computer the browser is on, and belongs to it. Bridge does not
// carry the value of a key. Managed connection, Git source and leaving execution
// and verification act only on the local account and installation, so forwarding
// them would silently retarget the work instead of refusing it.
func onlyAtThatComputer(procedure string) error {
	switch procedure {
	case supportconnect.AccountServiceStartSignInProcedure,
		supportconnect.AccountServiceGetSignInProcedure,
		supportconnect.AccountServiceSignOutProcedure:
		return errOnlyThere
	case credentialsconnect.CredentialsServiceRevealCredentialProcedure:
		return errKeyThere
	case setupconnect.SetupServiceExecuteLeavingProcedure,
		setupconnect.SetupServiceVerifyLeavingProcedure:
		return errLeavingThere
	case managedconnect.ManagedServiceGetManagedRuntimeProcedure,
		managedconnect.ManagedServiceReviewManagedRuntimeProcedure,
		managedconnect.ManagedServiceConfirmManagedRuntimeProcedure,
		managedconnect.ManagedServiceReviewManagedRollbackProcedure,
		managedconnect.ManagedServiceConfirmManagedRollbackProcedure,
		managedconnect.ManagedServiceReviewManagedRemovalProcedure,
		managedconnect.ManagedServiceConfirmManagedRemovalProcedure,
		managedconnect.ManagedServiceGetCompanionChoiceProcedure,
		managedconnect.ManagedServiceReviewCompanionChoiceProcedure,
		managedconnect.ManagedServiceConfirmCompanionChoiceProcedure:
		return errManagedThere
	case managedconnect.FullSetupServiceGetFullSetupProcedure,
		managedconnect.FullSetupServiceReviewFullSetupProcedure,
		managedconnect.FullSetupServiceConfirmFullSetupProcedure,
		managedconnect.FullSetupServiceVerifyFullSetupProcedure,
		managedconnect.FullSetupServiceReviewFullSetupUpgradeProcedure,
		managedconnect.FullSetupServiceConfirmFullSetupUpgradeProcedure,
		managedconnect.FullSetupServiceReviewFullSetupRollbackProcedure,
		managedconnect.FullSetupServiceConfirmFullSetupRollbackProcedure:
		return errFullSetupThere
	case gitsourceconnect.GitSourceServiceInspectGitSourceProcedure,
		gitsourceconnect.GitSourceServiceExecuteGitSourceProcedure,
		gitsourceconnect.GitSourceServiceBindGitSourceProcedure,
		gitsourceconnect.GitSourceServicePlanGitSourceProcedure:
		return errSourceThere
	case hostconnect.HostServicePlanAccountToolProcedure,
		hostconnect.HostServiceApplyAccountToolProcedure:
		return errAccountToolThere
	default:
		return nil
	}
}

// The target node owns the local scenario state. Forward the request's selected
// target separately through Bridge, then translate the payload target to local
// so the receiving node executes the owner handler instead of proxying it again.
func marshalLocalTargetRequest(message proto.Message) ([]byte, error) {
	forwarded := proto.Clone(message)
	fields := forwarded.ProtoReflect().Descriptor().Fields()
	field := fields.ByName("target")
	if field == nil || field.Kind() != protoreflect.StringKind {
		return nil, errors.New("target request has no string target field")
	}
	forwarded.ProtoReflect().Set(field, protoreflect.ValueOfString(thisComputer))
	return proto.Marshal(forwarded)
}

// Restore the caller's selected node ID in owner responses. The target node
// correctly identifies itself as local, while the originating UI remains
// scoped to the remote target it selected. Walk message fields only; leave
// arbitrary string maps and user-authored context untouched.
func retargetResponse(message protoreflect.Message, target string) {
	fields := message.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		field := fields.Get(i)
		if field.Name() == "icon_path" && field.Kind() == protoreflect.StringKind && !field.IsList() {
			if path := message.Get(field).String(); path != "" {
				message.Set(field, protoreflect.ValueOfString(path+"?"+url.Values{"target": {target}}.Encode()))
			}
			continue
		}
		if field.Name() == "target" && field.Kind() == protoreflect.StringKind && !field.IsList() && !field.IsMap() {
			if message.Get(field).String() == thisComputer {
				message.Set(field, protoreflect.ValueOfString(target))
			}
			continue
		}
		if field.Kind() != protoreflect.MessageKind || field.IsMap() {
			continue
		}
		if field.IsList() {
			values := message.Get(field).List()
			for item := 0; item < values.Len(); item++ {
				retargetResponse(values.Get(item).Message(), target)
			}
		} else if message.Has(field) {
			retargetResponse(message.Get(field).Message(), target)
		}
	}
}

func targetValue(value any) string {
	message, ok := value.(protoreflect.ProtoMessage)
	if !ok {
		return ""
	}
	fields := message.ProtoReflect().Descriptor().Fields()
	field := fields.ByName("target")
	if field == nil || field.Kind() != protoreflect.StringKind {
		return ""
	}
	return strings.TrimSpace(message.ProtoReflect().Get(field).String())
}

var (
	errNoWay            = connect.NewError(connect.CodeUnavailable, errors.New("other computers cannot be reached from here right now"))
	errOnlyThere        = errors.New("this can only be done at that computer itself")
	errKeyThere         = errors.New("open " + house.ProductName + " on that computer to see this key")
	errLeavingThere     = errors.New("remove Vrooli at that computer itself; it cannot be started from another computer")
	errManagedThere     = errors.New("the managed connection is for that computer itself; open Cepheus there")
	errFullSetupThere   = errors.New("the signed full local setup is for that computer itself; open Cepheus there")
	errSourceThere      = errors.New("source builds run only at that computer itself")
	errAccountToolThere = errors.New("optional account tools can be changed only at that computer itself")
)

// mapError says in plain words why another computer gave no answer. What the
// relay said stays in the log.
func mapError(err error) error {
	said := func(code connect.Code, sentence string) error {
		slog.Debug("another computer gave no answer", "error", err)
		return connect.NewError(code, errors.New(sentence))
	}
	// The app over there explained itself in its own words.
	var reach *nodereach.Error
	if errors.As(err, &reach) && reach.Detail != "" {
		return said(connect.CodeFailedPrecondition, reach.Detail)
	}
	message := strings.ToLower(err.Error())
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(message, word) })
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded), has("deadline exceeded", "timeout"):
		return said(connect.CodeDeadlineExceeded, "that computer did not answer in time")
	case nodereach.IsKind(err, nodereach.ErrMissingScope), has("missing_scope", "missing scope", "grant"):
		return said(connect.CodePermissionDenied, "that computer does not allow this")
	case nodereach.IsKind(err, nodereach.ErrUnauthenticated):
		return said(connect.CodeUnauthenticated, "Vrooli Bridge does not know you. Sign in again")
	case has("target_incompatible", "unimplemented"):
		return errTooOld
	default:
		return said(connect.CodeUnavailable, "that computer does not answer now")
	}
}
