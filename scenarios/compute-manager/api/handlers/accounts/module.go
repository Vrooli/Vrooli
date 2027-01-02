// Package accounts serves provider accounts, the monthly limit and what agents
// may spend.
package accounts

import (
	"context"
	"errors"

	"compute-manager/internal/accounts"
	"compute-manager/internal/limit"
	"compute-manager/internal/module"
	"compute-manager/internal/naming"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Allowances is Treasury, which owns what an agent may spend.
type Allowances interface {
	List(ctx context.Context, signIn string) ([]*accountsv1.AgentAllowance, error)
	Set(ctx context.Context, signIn string, a *accountsv1.AgentAllowance) (*accountsv1.AgentAllowance, error)
}

type service struct {
	accountsconnect.UnimplementedAccountsServiceHandler
	accounts   *accounts.Service
	gate       *limit.Gate
	allowances Allowances
}

// Looking needs no sign-in in the home network. Everything else needs
// their proof.
var open = []string{
	accountsconnect.AccountsServiceListAccountsProcedure,
	accountsconnect.AccountsServiceCheckAccountProcedure,
	accountsconnect.AccountsServiceReviewDisconnectProcedure,
	accountsconnect.AccountsServiceGetLimitProcedure,
	accountsconnect.AccountsServiceListAgentAllowancesProcedure,
}

// NewModule serves AccountsService. Allowances may be nil when Treasury is not
// installed. Agents cannot spend then.
func NewModule(providers *accounts.Service, gate *limit.Gate, allowances Allowances) module.Module {
	s := &service{accounts: providers, gate: gate, allowances: allowances}
	path, handler := accountsconnect.NewAccountsServiceHandler(s, ownership.Looking(open...), naming.Answers())
	return module.Module{Name: "accounts", Mount: func(r *mux.Router) { r.PathPrefix(path).Handler(ownership.AtHome(handler)) }, Endpoints: Endpoints}
}

// answer turns a refusal into a code a caller can act on. Anything else is a
// fault of ours.
func answer(err error) error {
	var inUse *accounts.InUse
	var code connect.Code
	switch {
	case errors.Is(err, accounts.ErrUnknown):
		code = connect.CodeNotFound
	case errors.Is(err, accounts.ErrPermission):
		code = connect.CodeInvalidArgument
	case errors.As(err, &inUse), errors.Is(err, accounts.ErrNotConnected), errors.Is(err, accounts.ErrLookOnly), errors.Is(err, accounts.ErrKeyMissing):
		code = connect.CodeFailedPrecondition
	case errors.Is(err, provider.ErrProviderUnavailable):
		return connect.NewError(connect.CodeUnavailable, plain.New(plain.Of(err, "the provider does not answer")))
	default:
		return plain.Failed(err)
	}
	return connect.NewError(code, err)
}

func (s *service) ListAccounts(ctx context.Context, _ *connect.Request[accountsv1.ListAccountsRequest]) (*connect.Response[accountsv1.ListAccountsResponse], error) {
	list, err := s.accounts.List(ctx)
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&accountsv1.ListAccountsResponse{Accounts: list}), nil
}

func (s *service) Connect(ctx context.Context, req *connect.Request[accountsv1.ConnectRequest]) (*connect.Response[accountsv1.ConnectResponse], error) {
	want := req.Msg.GetPermission()
	if want == accountsv1.Permission_PERMISSION_UNSPECIFIED {
		// Looking is where every connection starts.
		want = accountsv1.Permission_PERMISSION_LOOK
	}
	account, err := s.accounts.Connect(ctx, req.Msg.GetProviderId(), want)
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&accountsv1.ConnectResponse{Account: account, KeyPromptUrl: s.accounts.KeyPrompt(ctx, req.Msg.GetProviderId(), want)}), nil
}

func (s *service) CheckAccount(ctx context.Context, req *connect.Request[accountsv1.CheckAccountRequest]) (*connect.Response[accountsv1.CheckAccountResponse], error) {
	// It asks the provider with the stored key and keeps what it says.
	if err := ownership.Here(ctx, req.Header()); err != nil {
		return nil, err
	}
	account, found, err := s.accounts.Check(ctx, req.Msg.GetProviderId())
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&accountsv1.CheckAccountResponse{Account: account, Found: found}), nil
}

func (s *service) ReviewDisconnect(ctx context.Context, req *connect.Request[accountsv1.ReviewDisconnectRequest]) (*connect.Response[accountsv1.ReviewDisconnectResponse], error) {
	consequences, blocked, err := s.accounts.ReviewDisconnect(ctx, req.Msg.GetProviderId())
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&accountsv1.ReviewDisconnectResponse{Consequences: consequences, BlockedReason: blocked}), nil
}

func (s *service) Disconnect(ctx context.Context, req *connect.Request[accountsv1.DisconnectRequest]) (*connect.Response[accountsv1.DisconnectResponse], error) {
	account, err := s.accounts.Disconnect(ctx, req.Msg.GetProviderId())
	if err != nil {
		return nil, answer(err)
	}
	return connect.NewResponse(&accountsv1.DisconnectResponse{Account: account}), nil
}

func (s *service) limit(ctx context.Context) (*accountsv1.SpendingLimit, error) {
	due, err := s.gate.Due(ctx)
	if err != nil {
		// Without a rate the total is not known. The limit itself still is, and
		// the engine refuses new spending until the rate is back.
		chosen, readErr := s.gate.Limit(ctx, s.gate.DB)
		if !errors.Is(err, limit.ErrNoRate) || readErr != nil {
			return nil, plain.Failed(errors.Join(err, readErr))
		}
		return &accountsv1.SpendingLimit{Monthly: chosen, Suggested: limit.Suggested, SuggestedWeekly: limit.SuggestedWeekly}, nil
	}
	out := &accountsv1.SpendingLimit{
		Monthly: due.Limit, Due: due.Due, OverBy: due.OverBy, MonthEndsAt: timestamppb.New(due.Month.End),
		Suggested: limit.Suggested, SuggestedWeekly: limit.SuggestedWeekly, AccountTotal: due.Account,
	}
	for _, u := range due.Unpriced {
		out.WithoutPrice = append(out.WithoutPrice, u.Name)
	}
	return out, nil
}

func (s *service) GetLimit(ctx context.Context, _ *connect.Request[accountsv1.GetLimitRequest]) (*connect.Response[accountsv1.GetLimitResponse], error) {
	current, err := s.limit(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&accountsv1.GetLimitResponse{Limit: current}), nil
}

func (s *service) SetLimit(ctx context.Context, req *connect.Request[accountsv1.SetLimitRequest]) (*connect.Response[accountsv1.SetLimitResponse], error) {
	person, err := authn.RequireHuman(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	}
	if err := s.gate.SetLimit(ctx, req.Msg.GetMonthly(), person.Subject); err != nil {
		var refused *plain.Error
		if !errors.As(err, &refused) {
			return nil, plain.Failed(err)
		}
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	current, err := s.limit(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&accountsv1.SetLimitResponse{Limit: current}), nil
}

const treasuryAway = "Treasury does not answer, so agents cannot spend anything now."

func (s *service) ListAgentAllowances(ctx context.Context, req *connect.Request[accountsv1.ListAgentAllowancesRequest]) (*connect.Response[accountsv1.ListAgentAllowancesResponse], error) {
	out := &accountsv1.ListAgentAllowancesResponse{}
	if s.allowances == nil {
		out.UnavailableReason = treasuryAway
		return connect.NewResponse(out), nil
	}
	list, err := s.allowances.List(ctx, authn.SignedInBearer(req.Header()))
	var needed *rental.PersonNeeded
	switch {
	case errors.As(err, &needed), connect.CodeOf(err) == connect.CodeUnauthenticated, connect.CodeOf(err) == connect.CodePermissionDenied:
		out.UnavailableReason, out.SignInNeeded = "Sign in with your password to see what agents may spend.", true
	case err != nil:
		out.UnavailableReason = treasuryAway
	}
	out.Allowances = list
	return connect.NewResponse(out), nil
}

func (s *service) SetAgentAllowance(ctx context.Context, req *connect.Request[accountsv1.SetAgentAllowanceRequest]) (*connect.Response[accountsv1.SetAgentAllowanceResponse], error) {
	if s.allowances == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New(treasuryAway))
	}
	in := req.Msg
	if in.GetAgentId() == "" || in.GetWeekly().GetMicros() < 0 || in.GetAskAbove().GetMicros() < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("an allowance needs an agent and amounts that are not below zero"))
	}
	saved, err := s.allowances.Set(ctx, authn.SignedInBearer(req.Header()), &accountsv1.AgentAllowance{AgentId: in.GetAgentId(), Enabled: in.GetEnabled(), Weekly: in.GetWeekly(), AskAbove: in.GetAskAbove()})
	var needed *rental.PersonNeeded
	var told *connect.Error
	switch {
	case errors.As(err, &needed):
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	case errors.As(err, &told):
		return nil, connect.NewError(told.Code(), errors.New(told.Message()))
	case err != nil:
		return nil, connect.NewError(connect.CodeUnavailable, errors.New(treasuryAway))
	}
	return connect.NewResponse(&accountsv1.SetAgentAllowanceResponse{Allowance: saved}), nil
}
