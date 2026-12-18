package scopes

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	"google.golang.org/protobuf/types/known/timestamppb"

	"source-ledger/internal/access"
	"source-ledger/internal/policy"
)

func (h *connectHandler) GetCorpusAccess(ctx context.Context, req *connect.Request[scopesv1.GetCorpusAccessRequest]) (*connect.Response[scopesv1.GetCorpusAccessResponse], error) {
	gate := access.FromContext(ctx)
	if gate == nil || !gate.IsPrivate(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, access.ErrDenied)
	}
	snapshot, err := gate.Service.Current(ctx, string(policy.NormalizeScope(req.Msg.GetScope())))
	if err != nil {
		return nil, accessError(err)
	}
	out := &scopesv1.CorpusAccessPolicy{Mode: string(snapshot.Mode), Tenant: snapshot.Tenant, Owner: snapshot.Owner, OwnerProvider: snapshot.OwnerProvider, OwnerIssuer: snapshot.OwnerIssuer, OwnerRealm: snapshot.OwnerRealm, ValidUntil: optionalTimestamp(snapshot.ValidUntil)}
	for _, grant := range snapshot.Grants {
		pb := &scopesv1.CorpusGrant{PrincipalKind: grant.Kind, Subject: grant.Subject, Provider: grant.Provider, Issuer: grant.Issuer, Realm: grant.Realm, ExpiresAt: optionalTimestamp(grant.ExpiresAt)}
		for _, permission := range grant.Permissions {
			pb.Permissions = append(pb.Permissions, string(permission))
		}
		out.Grants = append(out.Grants, pb)
	}
	return connect.NewResponse(&scopesv1.GetCorpusAccessResponse{Policy: out, Revision: snapshot.Revision}), nil
}

func (h *connectHandler) ReplaceCorpusAccess(ctx context.Context, req *connect.Request[scopesv1.ReplaceCorpusAccessRequest]) (*connect.Response[scopesv1.ReplaceCorpusAccessResponse], error) {
	gate := access.FromContext(ctx)
	if gate == nil || !gate.IsPrivate(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, access.ErrDenied)
	}
	input := req.Msg.GetPolicy()
	if input == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("corpus access policy is required"))
	}
	next := access.Policy{Mode: access.Mode(input.GetMode()), Tenant: input.GetTenant(), Owner: input.GetOwner(), OwnerProvider: input.GetOwnerProvider(), OwnerIssuer: input.GetOwnerIssuer(), OwnerRealm: input.GetOwnerRealm()}
	if expiry := input.GetValidUntil(); expiry != nil {
		if err := expiry.CheckValid(); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		next.ValidUntil = expiry.AsTime()
	}
	for _, g := range input.GetGrants() {
		grant := access.Grant{Kind: g.GetPrincipalKind(), Subject: g.GetSubject(), Provider: g.GetProvider(), Issuer: g.GetIssuer(), Realm: g.GetRealm()}
		if expiry := g.GetExpiresAt(); expiry != nil {
			if err := expiry.CheckValid(); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err)
			}
			grant.ExpiresAt = expiry.AsTime()
		}
		for _, permission := range g.GetPermissions() {
			grant.Permissions = append(grant.Permissions, access.Permission(permission))
		}
		next.Grants = append(next.Grants, grant)
	}
	revision, err := gate.Service.Replace(ctx, string(policy.NormalizeScope(req.Msg.GetScope())), next, req.Msg.GetExpectedRevision(), access.LocalOwner, req.Msg.GetReason())
	if err != nil {
		return nil, accessError(err)
	}
	return connect.NewResponse(&scopesv1.ReplaceCorpusAccessResponse{Revision: revision}), nil
}

func optionalTimestamp(value time.Time) *timestamppb.Timestamp {
	if value.IsZero() {
		return nil
	}
	return timestamppb.New(value)
}

func accessError(err error) error {
	switch {
	case errors.Is(err, access.ErrUnknownScope):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, access.ErrConflict):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, access.ErrInvalid):
		return connect.NewError(connect.CodeInvalidArgument, err)
	default:
		return connect.NewError(connect.CodeUnavailable, errors.New("corpus access policy unavailable"))
	}
}
