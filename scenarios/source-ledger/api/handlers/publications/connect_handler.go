package publications

import (
	"context"
	"errors"
	"log"

	"connectrpc.com/connect"
	publicationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/publications"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"

	"source-ledger/internal/access"
	"source-ledger/internal/publications"
	"source-ledger/internal/sourcepolicy"
)

type handler struct {
	service *publications.Service
	logger  *log.Logger
}

func (h *handler) Publish(ctx context.Context, req *connect.Request[publicationsv1.PublishRequest]) (*connect.Response[publicationsv1.PublishResponse], error) {
	command, err := authorizedCommand(ctx, req.Msg.GetScope(), req.Msg.GetPublicationId(), req.Msg.GetRequestKey(), req.Msg.GetExpectedRevision())
	if err != nil {
		return nil, err
	}
	receipt, err := h.service.Publish(ctx, publications.Publish{
		Command: command, EntryID: req.Msg.GetEntryId(), ExpectedBodySHA256: req.Msg.GetExpectedBodySha256(),
		ReuseTerms: req.Msg.GetReuseTerms(), RightsBasis: req.Msg.GetRightsBasis(),
		IncludeSourceReference: req.Msg.GetIncludeSourceReference(),
	})
	if err != nil {
		return nil, h.connectError(err)
	}
	return connect.NewResponse(&publicationsv1.PublishResponse{Receipt: receiptProto(receipt)}), nil
}

func (h *handler) Withdraw(ctx context.Context, req *connect.Request[publicationsv1.WithdrawRequest]) (*connect.Response[publicationsv1.WithdrawResponse], error) {
	command, err := authorizedCommand(ctx, req.Msg.GetScope(), req.Msg.GetPublicationId(), req.Msg.GetRequestKey(), req.Msg.GetExpectedRevision())
	if err != nil {
		return nil, err
	}
	receipt, err := h.service.Withdraw(ctx, publications.Withdraw{Command: command, Reason: req.Msg.GetReason()})
	if err != nil {
		return nil, h.connectError(err)
	}
	return connect.NewResponse(&publicationsv1.WithdrawResponse{Receipt: receiptProto(receipt)}), nil
}

func (h *handler) GetCurrent(ctx context.Context, req *connect.Request[publicationsv1.GetCurrentRequest]) (*connect.Response[publicationsv1.GetCurrentResponse], error) {
	if access.FromContext(ctx) == nil {
		return nil, connect.NewError(connect.CodePermissionDenied, access.ErrDenied)
	}
	current, err := h.service.Current(ctx, req.Msg.GetPublicationId())
	if err != nil {
		return nil, h.connectError(err)
	}
	response := &publicationsv1.GetCurrentResponse{Receipt: receiptProto(current.Receipt)}
	if artifact := current.Artifact; artifact != nil {
		// A recipient can cite the verified publisher's stable identifier
		// without receiving the publisher's provider account identifiers.
		response.Artifact = &publicationsv1.PublishedArtifact{
			Body: artifact.Body, BodySha256: artifact.BodySHA256, ReuseTerms: artifact.ReuseTerms, RightsBasis: artifact.RightsBasis,
			Publisher: &sharedv1.Submitter{
				PrincipalId: artifact.Publisher.PrincipalID, ActorKind: artifact.Publisher.Kind, IdentitySource: artifact.Publisher.Source,
			},
			Source: artifact.Source.Proto(),
		}
	}
	if err := h.service.ConfirmCurrent(ctx, current.Receipt); err != nil {
		return nil, h.connectError(err)
	}
	out := connect.NewResponse(response)
	out.Header().Set("Cache-Control", "no-store")
	return out, nil
}

func authorizedCommand(ctx context.Context, scope, id, key string, expected int64) (publications.Command, error) {
	if _, _, ok := access.AuthorizedRevision(ctx); !ok {
		return publications.Command{}, connect.NewError(connect.CodePermissionDenied, access.ErrDenied)
	}
	actor := sourcepolicy.SubmitterFromContext(ctx, access.Actor(ctx))
	if actor.PrincipalID == "" {
		return publications.Command{}, connect.NewError(connect.CodeUnauthenticated, access.ErrIdentityRequired)
	}
	return publications.Command{
		Scope: scope, PublicationID: id, RequestKey: key, ExpectedRevision: expected, Actor: actor,
	}, nil
}

func receiptProto(receipt publications.Receipt) *publicationsv1.PublicationReceipt {
	var state publicationsv1.PublicationState
	switch receipt.State {
	case publications.Available:
		state = publicationsv1.PublicationState_PUBLICATION_STATE_AVAILABLE
	case publications.Withdrawn:
		state = publicationsv1.PublicationState_PUBLICATION_STATE_WITHDRAWN
	case publications.Unavailable:
		state = publicationsv1.PublicationState_PUBLICATION_STATE_UNAVAILABLE
	}
	return &publicationsv1.PublicationReceipt{
		PublicationId: receipt.ID, Revision: receipt.Revision, ArtifactVersion: receipt.ArtifactVersion,
		State: state, ChangedAt: timestamppb.New(receipt.ChangedAt),
	}
}

func (h *handler) connectError(err error) error {
	switch {
	case errors.Is(err, publications.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, publications.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, publications.ErrNotFound)
	case errors.Is(err, publications.ErrConflict), errors.Is(err, access.ErrConflict):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, access.ErrExpired):
		return connect.NewError(connect.CodeUnavailable, access.ErrExpired)
	case errors.Is(err, access.ErrDenied):
		return connect.NewError(connect.CodePermissionDenied, access.ErrDenied)
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, context.Canceled)
	default:
		h.logger.Printf("publications: %v", err)
		return connect.NewError(connect.CodeInternal, errors.New("publication storage unavailable"))
	}
}
