// Package access serves the limit that a person sets at a computer that joined,
// and the questions of the first computer to lift it.
package access

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	internal "vrooli-bridge/internal/access"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/channelsign"
	"vrooli-bridge/internal/module"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/platform-go/nodestate"

	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access/access_v1connect"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ProofChecker verifies that a node really is who it says.
type ProofChecker interface {
	VerifyProof(context.Context, nodeauth.Proof) error
}

type Deps struct {
	Service *internal.Service
	Proofs  ProofChecker
	// StateDir is the folder of the agent that joined this computer to another.
	StateDir string
	// ThisComputer is its name, for whoever is asked.
	ThisComputer string
	Logger       *log.Logger
	Now          func() time.Time
}

type handler struct{ Deps }

func Schema() string { return internal.Schema() }

// Module returns the AccessService.
func Module(deps Deps) module.Module {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	path, h := accessconnect.NewAccessServiceHandler(&handler{deps})
	return module.Module{
		Name: "access", Endpoints: Endpoints,
		Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: h}) },
	}
}

// NewSender pushes a question over the signed channel.
func NewSender(hub *presence.Hub, signer channelsign.Signer) func(context.Context, internal.Ask) (bool, error) {
	return func(_ context.Context, ask internal.Ask) (bool, error) {
		if !hub.IsOnline(ask.NodeID) {
			return false, nil
		}
		frame := &channelv1.ServerFrame{FrameId: uuid.NewString(), Payload: &channelv1.ServerFrame_AccessAsk{AccessAsk: &channelv1.AccessAsk{
			AskId: ask.ID, Level: ask.Level, Reason: ask.Reason, AskedBy: ask.AskedBy,
			AskedAt: timestamppb.New(ask.AskedAt), ExpiresAt: timestamppb.New(ask.ExpiresAt),
		}}}
		payload, err := channelsign.Marshal(signer, frame)
		if err != nil {
			return false, err
		}
		return hub.PushFrame(ask.NodeID, frame.GetFrameId(), payload) > 0, nil
	}
}

// known lets in every caller that Bridge knows, an agent too: asking and reading
// give nobody any right.
func known(ctx context.Context) (auth.Identity, error) {
	id, ok := auth.OwnerFromContext(ctx)
	if !ok || id.OwnerID == "" || id.Kind == identity.ActorConflict {
		return auth.Identity{}, auth.ToConnectError(auth.ErrUnauthenticated)
	}
	return id, nil
}

func (h *handler) AskForMore(ctx context.Context, req *connect.Request[accessv1.AskForMoreRequest]) (*connect.Response[accessv1.AskForMoreResponse], error) {
	id, err := known(ctx)
	if err != nil {
		return nil, err
	}
	by := req.Msg.GetAskedBy()
	if by != "" && id.Kind == identity.ActorAgent {
		// Whoever answers has to know that it was not a person who asked.
		by += " (an agent)"
	}
	if by != "" && h.ThisComputer != "" {
		by += ", on " + h.ThisComputer
	}
	ask, err := h.Service.AskForMore(ctx, req.Msg.GetNodeId(), req.Msg.GetLevel(), req.Msg.GetReason(), by)
	if err != nil {
		return nil, h.fail("ask", err)
	}
	return connect.NewResponse(&accessv1.AskForMoreResponse{Ask: wire(ask)}), nil
}

func (h *handler) GetAsk(ctx context.Context, req *connect.Request[accessv1.GetAskRequest]) (*connect.Response[accessv1.GetAskResponse], error) {
	if _, err := known(ctx); err != nil {
		return nil, err
	}
	ask, err := h.Service.Get(ctx, req.Msg.GetId())
	if err != nil {
		return nil, h.fail("get", err)
	}
	return connect.NewResponse(&accessv1.GetAskResponse{Ask: wire(ask)}), nil
}

func (h *handler) ListAsks(ctx context.Context, req *connect.Request[accessv1.ListAsksRequest]) (*connect.Response[accessv1.ListAsksResponse], error) {
	if _, err := known(ctx); err != nil {
		return nil, err
	}
	asks, err := h.Service.List(ctx, req.Msg.GetNodeId())
	if err != nil {
		return nil, h.fail("list", err)
	}
	answer := &accessv1.ListAsksResponse{}
	for _, ask := range asks {
		answer.Asks = append(answer.Asks, wire(ask))
	}
	return connect.NewResponse(answer), nil
}

func (h *handler) ListReceivedAsks(ctx context.Context, _ *connect.Request[accessv1.ListReceivedAsksRequest]) (*connect.Response[accessv1.ListReceivedAsksResponse], error) {
	if _, err := known(ctx); err != nil {
		return nil, err
	}
	entries, err := nodestate.AccessAsks(h.StateDir)
	if err != nil {
		return nil, h.fail("list received", err)
	}
	answer := &accessv1.ListReceivedAsksResponse{AllowedLevel: nodestate.LevelFull}
	if _, err := os.Stat(nodestate.ControlPlaneKeyPath(h.StateDir)); err == nil {
		answer.Joined = true
	}
	switch limit, err := nodestate.ReadAccessLimit(h.StateDir); {
	case err != nil:
		h.Logger.Printf("access: %v", err)
		answer.AllowedLevel, answer.LimitUnreadable = nodestate.LevelLook, true
	case limit != nil:
		answer.AllowedLevel, answer.LimitSetBy, answer.LimitSetAt = limit.Level, limit.SetBy, timestamppb.New(limit.SetAt)
	}
	for _, entry := range entries {
		if entry.Answer == nil && h.Now().Before(entry.ExpiresAt) {
			answer.Asks = append(answer.Asks, h.wireReceived(entry))
		}
	}
	return connect.NewResponse(answer), nil
}

var errOnlyHere = connect.NewError(connect.CodePermissionDenied, errors.New("only a person at this computer can do this"))

// personHere is who may lift a limit of this computer: a verified person, and
// nobody who comes through the other computer.
func personHere(ctx context.Context, header http.Header) (string, error) {
	if nodecaller.Marked(header) {
		return "", errOnlyHere
	}
	person, err := auth.RequireOwner(ctx)
	if err != nil {
		return "", auth.ToConnectError(err)
	}
	if person.Email != "" {
		return person.Email, nil
	}
	return person.OwnerID, nil
}

// SetLimit writes the record that the agent asks at every step.
func (h *handler) SetLimit(ctx context.Context, req *connect.Request[accessv1.SetLimitRequest]) (*connect.Response[accessv1.SetLimitResponse], error) {
	by, err := personHere(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if !slices.Contains(nodestate.Levels(), req.Msg.GetLevel()) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("level: %q is not one of %s", req.Msg.GetLevel(), strings.Join(nodestate.Levels(), ", ")))
	}
	if err := nodestate.LimitAccess(h.StateDir, req.Msg.GetLevel(), by, h.Now()); err != nil {
		return nil, h.fail("set the limit", err)
	}
	level, err := nodestate.AllowedLevel(h.StateDir)
	if err != nil {
		return nil, h.fail("read the limit", err)
	}
	return connect.NewResponse(&accessv1.SetLimitResponse{AllowedLevel: level}), nil
}

// AnswerReceivedAsk takes a person's word. The agent brings it back from the
// record that this writes.
func (h *handler) AnswerReceivedAsk(ctx context.Context, req *connect.Request[accessv1.AnswerReceivedAskRequest]) (*connect.Response[accessv1.AnswerReceivedAskResponse], error) {
	by, err := personHere(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	entry, err := nodestate.AnswerAccessAsk(h.StateDir, req.Msg.GetId(), req.Msg.GetAllow(), by, h.Now())
	if err != nil {
		return nil, h.fail("answer", err)
	}
	return connect.NewResponse(&accessv1.AnswerReceivedAskResponse{Ask: h.wireReceived(entry)}), nil
}

func (h *handler) ReportAnswer(ctx context.Context, req *connect.Request[accessv1.ReportAnswerRequest]) (*connect.Response[accessv1.ReportAnswerResponse], error) {
	node := req.Header().Get(nodeauth.HeaderNode)
	refused := connect.NewError(connect.CodeUnauthenticated, errors.New("the node did not prove who it is"))
	if node == "" || node != req.Msg.GetNodeId() || h.Proofs == nil {
		return nil, refused
	}
	proof, err := nodeauth.ParseHeaders(node, req.Header().Get(nodeauth.HeaderTS), req.Header().Get(nodeauth.HeaderSig))
	if err == nil {
		err = h.Proofs.VerifyProof(ctx, proof)
	}
	if err != nil {
		h.Logger.Printf("access: an answer from %q has no good proof: %v", node, err)
		return nil, refused
	}
	answer := internal.Answer{AskID: req.Msg.GetAskId(), NodeID: node, Allowed: req.Msg.GetAllowed(), By: req.Msg.GetAnsweredBy()}
	if at := req.Msg.GetAnsweredAt(); at != nil {
		answer.At = at.AsTime()
	}
	if err := h.Service.Answered(ctx, answer); err != nil {
		return nil, h.fail("take an answer", err)
	}
	return connect.NewResponse(&accessv1.ReportAnswerResponse{}), nil
}

func (h *handler) fail(what string, err error) error {
	var refusal internal.Refusal
	var invalid internal.ErrInvalid
	var gone registry.ErrNodeNotFound
	switch {
	case errors.As(err, &refusal):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.As(err, &invalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, internal.ErrNotFound), errors.Is(err, nodestate.ErrAskNotFound), errors.As(err, &gone):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, nodestate.ErrAskAnswered):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	}
	h.Logger.Printf("access: %s: %v", what, err)
	return registry.ToConnectError(err)
}

var states = map[internal.State]accessv1.AskState{
	internal.Waiting: accessv1.AskState_ASK_STATE_WAITING, internal.Allowed: accessv1.AskState_ASK_STATE_ALLOWED,
	internal.Refused: accessv1.AskState_ASK_STATE_REFUSED, internal.Expired: accessv1.AskState_ASK_STATE_EXPIRED,
}

func wire(ask internal.Ask) *accessv1.Ask {
	wired := &accessv1.Ask{
		Id: ask.ID, NodeId: ask.NodeID, Level: ask.Level, Reason: ask.Reason, AskedBy: ask.AskedBy, State: states[ask.State],
		AskedAt: timestamppb.New(ask.AskedAt), ExpiresAt: timestamppb.New(ask.ExpiresAt), AnsweredBy: ask.AnsweredBy, Delivered: ask.Delivered,
	}
	if !ask.AnsweredAt.IsZero() {
		wired.AnsweredAt = timestamppb.New(ask.AnsweredAt)
	}
	return wired
}

func (h *handler) wireReceived(entry nodestate.AccessEntry) *accessv1.Ask {
	ask := internal.Ask{ID: entry.ID, Level: entry.Level, Reason: entry.Reason, AskedBy: entry.AskedBy, State: internal.Waiting, AskedAt: entry.AskedAt, ExpiresAt: entry.ExpiresAt, Delivered: true}
	if id, err := os.ReadFile(nodestate.NodeIDPath(h.StateDir)); err == nil {
		ask.NodeID = strings.TrimSpace(string(id))
	}
	if entry.Answer != nil {
		ask.State, ask.AnsweredBy, ask.AnsweredAt = internal.Refused, entry.Answer.AnsweredBy, entry.Answer.AnsweredAt
		if entry.Answer.Allowed {
			ask.State = internal.Allowed
		}
	}
	return wire(ask)
}
