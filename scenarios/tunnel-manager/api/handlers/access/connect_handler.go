package access

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"

	internalaccess "tunnel-manager/internal/access"
	"tunnel-manager/internal/authz"
	"tunnel-manager/internal/logging"

	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
)

// Deps wires the seams the Connect access handler needs.
type Deps struct {
	Service    internalaccess.Service
	Logger     *log.Logger
	Authorizer authz.Authorizer
	// Changed asks for a round of the check soon. Nil in tests.
	Changed func()
}

type connectHandler struct{ deps Deps }

// NewConnectHandler builds the AccessService handler.
func NewConnectHandler(d Deps) *connectHandler {
	d.Logger = logging.DefaultLogger(d.Logger)
	d.Authorizer = authz.DefaultLocalOperator(d.Authorizer)
	if d.Changed == nil {
		d.Changed = func() {}
	}
	return &connectHandler{deps: d}
}

func (h *connectHandler) AuditAccess(ctx context.Context, _ *connect.Request[accessv1.AuditAccessRequest]) (*connect.Response[accessv1.AuditAccessResponse], error) {
	report, err := h.deps.Service.Audit(ctx)
	if err != nil {
		return nil, h.fail("AuditAccess", err)
	}
	return connect.NewResponse(reportToProto(report)), nil
}

// RepairAccess only ever closes, so an agent may call it. The order says who
// gave it, because some steps take a known caller and some a person.
func (h *connectHandler) RepairAccess(ctx context.Context, req *connect.Request[accessv1.RepairAccessRequest]) (*connect.Response[accessv1.RepairAccessResponse], error) {
	if !req.Msg.DryRun {
		if err := h.deps.Authorizer.Authorize(ctx, authz.OperationAccessRepair, req.Header()); err != nil {
			return nil, authz.ToConnectError(err)
		}
	}
	_, byPerson := person(ctx)
	round, err := h.deps.Service.Repair(ctx, internalaccess.Order{
		DryRun: req.Msg.DryRun, Host: strings.TrimSpace(req.Msg.Hostname), By: caller(ctx), ByPerson: byPerson,
	})
	if err != nil {
		return nil, h.fail("RepairAccess", err)
	}
	resp := &accessv1.RepairAccessResponse{Audit: reportToProto(round.Report)}
	for _, s := range round.Steps {
		resp.Steps = append(resp.Steps, stepToProto(s))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) RestoreAccess(ctx context.Context, req *connect.Request[accessv1.RestoreAccessRequest]) (*connect.Response[accessv1.RestoreAccessResponse], error) {
	if err := h.needsPerson(ctx, authz.OperationAccessRestore, req.Header()); err != nil {
		return nil, err
	}
	saved, finding, err := h.deps.Service.Restore(ctx, strings.TrimSpace(req.Msg.SavedId))
	if err != nil {
		return nil, h.fail("RestoreAccess", err)
	}
	h.deps.Changed()
	resp := &accessv1.RestoreAccessResponse{Saved: savedToProto(saved)}
	if finding != nil {
		resp.Finding = findingToProto(*finding)
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) DeclarePublic(ctx context.Context, req *connect.Request[accessv1.DeclarePublicRequest]) (*connect.Response[accessv1.DeclarePublicResponse], error) {
	order := internalaccess.Declaration{Host: req.Msg.Hostname}
	if req.Msg.OpenToEveryone {
		if err := h.needsPerson(ctx, authz.OperationAccessDeclare, req.Header()); err != nil {
			return nil, err
		}
		if order.Reason = strings.TrimSpace(req.Msg.Reason); order.Reason == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("say why this address should be open to everyone"))
		}
		who, _ := person(ctx)
		order.DeclaredBy = who.Subject
	} else if err := h.deps.Authorizer.Authorize(ctx, authz.OperationAccessDeclare, req.Header()); err != nil {
		return nil, authz.ToConnectError(err)
	}
	declared, err := h.deps.Service.DeclarePublic(ctx, order)
	if err != nil {
		return nil, h.fail("DeclarePublic", err)
	}
	h.deps.Changed()
	resp := &accessv1.DeclarePublicResponse{}
	if declared != nil {
		resp.Declaration = declarationToProto(*declared)
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) GetAccessHistory(ctx context.Context, req *connect.Request[accessv1.GetAccessHistoryRequest]) (*connect.Response[accessv1.GetAccessHistoryResponse], error) {
	history, err := h.deps.Service.History(ctx, int(req.Msg.Limit))
	if err != nil {
		return nil, h.fail("GetAccessHistory", err)
	}
	return connect.NewResponse(historyToProto(history)), nil
}

// caller names whoever's identity is verified, for the record; empty for
// everybody else.
func caller(ctx context.Context) string {
	if who, ok := person(ctx); ok {
		return "a person (" + who.Subject + ")"
	}
	claim := provenance.FromContext(ctx)
	switch {
	case claim.IsVerifiedAgent():
		return "an agent (run " + claim.RunID + ")"
	case claim.IsAgent(), claim.VerificationStatus == provenance.VerificationUnavailable, claim.VerificationStatus == provenance.VerificationInvalid:
		return ""
	}
	if who, ok := identity.PrincipalFromContext(ctx); ok && who.Source != identity.SourceUIFailOpen {
		return fmt.Sprintf("%s (%s)", who.Subject, who.Kind)
	}
	return ""
}

// person says who the caller is when they are a person. Whoever brings an
// agent's identity isn't one, also when it can't be verified right now or comes
// together with a person's sign-in. Any program here can ask for a token in
// this computer's name, so a sign-in at this computer counts only with the
// owner's typed password.
func person(ctx context.Context) (identity.Principal, bool) {
	claim := provenance.FromContext(ctx)
	if claim.IsAgent() || claim.VerificationStatus == provenance.VerificationUnavailable || claim.VerificationStatus == provenance.VerificationInvalid {
		return identity.Principal{}, false
	}
	who, err := authn.RequireIndependentHuman(ctx)
	if err != nil {
		return identity.Principal{}, false
	}
	return who, who.Source == identity.SourceCloudflareAccess || authn.ProvenOwner(who, "")
}

// needsPerson lets only a person through, whichever way they come. Everything
// that can open an address goes through here.
func (h *connectHandler) needsPerson(ctx context.Context, operation string, headers map[string][]string) error {
	if err := h.deps.Authorizer.Authorize(ctx, operation, headers); err != nil {
		return authz.ToConnectError(err)
	}
	if _, ok := person(ctx); !ok {
		return connect.NewError(connect.CodePermissionDenied, errors.New("this can open an address to everyone, so a person has to do it: on Tunnel Manager's page at its own address, or signed in here as the owner"))
	}
	return nil
}

func (h *connectHandler) fail(call string, err error) error {
	var unknown internalaccess.ErrUnknownAddress
	var notSaved internalaccess.ErrNotSaved
	var refused internalaccess.ErrRefused
	var unverified internalaccess.ErrNotVerified
	var needsPerson internalaccess.ErrNeedsPerson
	switch {
	case errors.As(err, &unverified):
		return connect.NewError(connect.CodeUnauthenticated, unverified)
	case errors.As(err, &needsPerson):
		return connect.NewError(connect.CodePermissionDenied, needsPerson)
	case errors.As(err, &unknown):
		return connect.NewError(connect.CodeNotFound, unknown)
	case errors.As(err, &notSaved):
		return connect.NewError(connect.CodeNotFound, notSaved)
	case errors.As(err, &refused):
		return connect.NewError(connect.CodeFailedPrecondition, refused)
	}
	h.deps.Logger.Printf("access.%s: %v", call, err)
	return connectx.WrapError(err, nil)
}
