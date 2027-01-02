// Package compute serves what agents may spend on rented computers. It is the
// only part of Treasury that accepts the installation's owner sign-in, and it
// accepts it for these records alone.
package compute

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	domain "treasury/internal/compute"
	"treasury/internal/identity"
	"treasury/internal/module"
	"treasury/internal/operatorauth"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/connectx"
	apidb "github.com/vrooli/api-core/database"
	coreidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	computev1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute"
	computeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute/compute_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// OwnerCapability is what a Cloudflare Access identity must be granted to count
// as the owner here.
const OwnerCapability = "treasury:write"

// Schema is this domain's tables.
func Schema() string { return domain.Schema() }

var _ apidb.SchemaProviderFunc = Schema

type SignIn interface {
	Verify(context.Context, string) (coreidentity.Principal, error)
}

type handler struct {
	spends *domain.Service
	agents identity.Verifier
	owner  SignIn
}

// Module serves both services. Without a verifier for either realm, that realm
// is refused.
func Module(spends *domain.Service, agents identity.Verifier, owner SignIn) module.Module {
	h := &handler{spends: spends, agents: agents, owner: owner}
	spendPath, spend := computeconnect.NewComputeSpendServiceHandler(h)
	adminPath, admin := computeconnect.NewComputeAllowanceAdminServiceHandler(h)
	return module.Module{Name: "compute", Mount: func(router *mux.Router) {
		connectx.RegisterServices(router, connectx.ServiceMount{Path: spendPath, Handler: spend}, connectx.ServiceMount{Path: adminPath, Handler: admin})
	}, Endpoints: Endpoints}
}

func (h *handler) agent(ctx context.Context, header http.Header) (domain.Agent, error) {
	claims, err := identity.VerifyRequest(ctx, h.agents, header)
	switch {
	case err == nil:
		// The owner was attributed: normal path.
	case errors.Is(err, identity.ErrOwnerUnattributed):
		// Operator decision (2026-12-29): a live, signed run whose owner could
		// not be attributed may still spend under its allowance. Attribution is
		// best-effort and never blocks here for now or the foreseeable future.
		// This is an explicit, logged decision — never silent — so it stays
		// visible and can be tightened once the attribution path is trusted.
		// Scoped to this compute-spend realm, where the owner-set monthly limit
		// and the agent's weekly allowance are the real controls.
		slog.Warn("compute spend allowed without an attributed owner (fail-open)",
			"attribution", "fail_open",
			"decision", "allow",
			"reason", "owner_identity_unavailable",
			"run_id", claims.RunID,
			"profile_key", claims.ProfileKey,
			"harness_kind", claims.Meta["harness_kind"],
			"harness_session", claims.Meta["harness_session"])
	default:
		return domain.Agent{}, connect.NewError(connect.CodeUnauthenticated, err)
	}
	return domain.Agent{Profile: provenance.AgentProfile(claims.ProfileKey, claims.Meta), RunID: claims.RunID}, nil
}

// proven is the person who runs this installation. An agent never is, whatever
// else it sends.
func (h *handler) proven(ctx context.Context, header http.Header) (string, error) {
	if header.Get(operatorauth.HeaderAgentToken) != "" || header.Get(identity.HeaderAgentOperationToken) != "" {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("an agent cannot choose or answer for a person"))
	}
	parts := strings.Fields(header.Get("Authorization"))
	if h.owner == nil || len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", connect.NewError(connect.CodeUnauthenticated, errors.New("sign in with your password to show this is you"))
	}
	person, err := h.owner.Verify(ctx, parts[1])
	if err != nil {
		return "", connect.NewError(connect.CodeUnauthenticated, errors.New("sign in with your password to show this is you"))
	}
	if !authn.ProvenOwner(person, OwnerCapability) {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("only the person who runs this installation can do that"))
	}
	return person.Subject, nil
}

func answer(err error) error {
	var refusal *domain.Refusal
	code := connect.CodeInternal
	switch {
	case errors.As(err, &refusal):
		code = connect.CodeFailedPrecondition
	case errors.Is(err, domain.ErrInvalid):
		code = connect.CodeInvalidArgument
	case errors.Is(err, domain.ErrNotFound):
		code = connect.CodeNotFound
	}
	return connect.NewError(code, err)
}

func allowanceProto(a domain.Allowance) *computev1.Allowance {
	return &computev1.Allowance{Name: provenance.AgentName(a.Profile), AgentProfile: a.Profile, Enabled: a.Enabled, WeeklyMinor: a.WeeklyMinor, AskAboveMinor: a.AskAboveMinor, Currency: a.Currency, UsedMinor: a.UsedMinor}
}

var statuses = map[domain.Status]computev1.SpendStatus{
	domain.Approved: computev1.SpendStatus_SPEND_STATUS_APPROVED,
	domain.Pending:  computev1.SpendStatus_SPEND_STATUS_PENDING,
	domain.Declined: computev1.SpendStatus_SPEND_STATUS_DECLINED,
	domain.Expired:  computev1.SpendStatus_SPEND_STATUS_EXPIRED,
}

func spendProto(s domain.Spend) *computev1.Spend {
	return &computev1.Spend{Id: s.ID, AgentProfile: s.Profile, AmountMinor: s.AmountMinor, Currency: s.Currency, Provider: s.Provider,
		ReviewDigest: s.ReviewDigest, Status: statuses[s.Status], Reason: s.Reason, ExpiresAt: timestamppb.New(s.ExpiresAt)}
}

func (h *handler) GetOwnAllowance(ctx context.Context, req *connect.Request[computev1.GetOwnAllowanceRequest]) (*connect.Response[computev1.GetOwnAllowanceResponse], error) {
	agent, err := h.agent(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	a, err := h.spends.Own(ctx, agent)
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&computev1.GetOwnAllowanceResponse{Allowance: allowanceProto(a)}), nil
}

func (h *handler) ProposeSpend(ctx context.Context, req *connect.Request[computev1.ProposeSpendRequest]) (*connect.Response[computev1.ProposeSpendResponse], error) {
	agent, err := h.agent(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	in := req.Msg
	spend, err := h.spends.Propose(ctx, agent, domain.Spend{ID: in.GetId(), AmountMinor: in.GetAmountMinor(), Currency: in.GetCurrency(), Provider: in.GetProvider(), ReviewDigest: in.GetReviewDigest(), Summary: in.GetSummary()})
	var refusal *domain.Refusal
	if errors.As(err, &refusal) {
		return connect.NewResponse(&computev1.ProposeSpendResponse{Spend: &computev1.Spend{Id: in.GetId(), Status: computev1.SpendStatus_SPEND_STATUS_REFUSED, Reason: refusal.Reason}}), nil
	}
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&computev1.ProposeSpendResponse{Spend: spendProto(spend)}), nil
}

func (h *handler) GetSpend(ctx context.Context, req *connect.Request[computev1.GetSpendRequest]) (*connect.Response[computev1.GetSpendResponse], error) {
	agent, err := h.agent(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	spend, err := h.spends.Get(ctx, agent, req.Msg.GetId())
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&computev1.GetSpendResponse{Spend: spendProto(spend)}), nil
}

func (h *handler) ListAllowances(ctx context.Context, req *connect.Request[computev1.ListAllowancesRequest]) (*connect.Response[computev1.ListAllowancesResponse], error) {
	if _, err := h.proven(ctx, req.Header()); err != nil {
		return nil, err
	}
	all, err := h.spends.List(ctx)
	if err != nil {
		return nil, answer(err)
	}
	out := &computev1.ListAllowancesResponse{}
	for _, a := range all {
		out.Allowances = append(out.Allowances, allowanceProto(a))
	}
	return connect.NewResponse(out), nil
}

func (h *handler) SetAllowance(ctx context.Context, req *connect.Request[computev1.SetAllowanceRequest]) (*connect.Response[computev1.SetAllowanceResponse], error) {
	person, err := h.proven(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	in := req.Msg
	a, err := h.spends.Set(ctx, domain.Allowance{Profile: in.GetAgentProfile(), Enabled: in.GetEnabled(), WeeklyMinor: in.GetWeeklyMinor(), AskAboveMinor: in.GetAskAboveMinor(), Currency: in.GetCurrency()}, person)
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&computev1.SetAllowanceResponse{Allowance: allowanceProto(a)}), nil
}

func (h *handler) ResolveSpend(ctx context.Context, req *connect.Request[computev1.ResolveSpendRequest]) (*connect.Response[computev1.ResolveSpendResponse], error) {
	person, err := h.proven(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	spend, err := h.spends.Resolve(ctx, req.Msg.GetId(), req.Msg.GetApprove(), person)
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&computev1.ResolveSpendResponse{Spend: spendProto(spend)}), nil
}
