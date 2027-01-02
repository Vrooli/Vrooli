package integration

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"compute-manager/internal/plain"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/provenance"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	computev1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute"
	computeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute/compute_v1connect"
)

// microsInMinor is how many millionths make one cent. Treasury counts cents.
const microsInMinor = 10_000

// Treasury owns what agents may spend. An agent's spend carries that agent's
// own proof and never this app's, so Treasury judges who asks. A person's
// choice carries that person's sign-in.
type Treasury struct {
	Resolve Resolve
	Client  *http.Client
	// Convert puts an amount into the currency of an allowance.
	Convert func(ctx context.Context, m *sharedv1.Money, currency string) (*sharedv1.Money, error)
}

var _ rental.Allowance = (*Treasury)(nil)

func (t *Treasury) reach(ctx context.Context, header, value string) (*http.Client, string, connect.ClientOption, error) {
	base, err := t.Resolve.address(ctx, "treasury")
	if err != nil {
		return nil, "", nil, err
	}
	client := t.Client
	if client == nil {
		client = http.DefaultClient
	}
	return client, base, connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set(header, value)
			return next(ctx, req)
		}
	})), nil
}

func (t *Treasury) asAgent(ctx context.Context) (computeconnect.ComputeSpendServiceClient, error) {
	identity := provenance.ForwardedIdentityToken(ctx)
	if identity == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("this request carries no agent proof for Treasury"))
	}
	client, base, proof, err := t.reach(ctx, "X-Agent-Identity-Token", identity)
	if err != nil {
		return nil, err
	}
	return computeconnect.NewComputeSpendServiceClient(client, base, proof), nil
}

func signInAgain() error {
	return &rental.PersonNeeded{Reason: "Sign in with your password to show this is you."}
}

func (t *Treasury) asPerson(ctx context.Context, signIn string) (computeconnect.ComputeAllowanceAdminServiceClient, error) {
	if signIn == "" {
		return nil, signInAgain()
	}
	client, base, proof, err := t.reach(ctx, "Authorization", signIn)
	if err != nil {
		return nil, err
	}
	return computeconnect.NewComputeAllowanceAdminServiceClient(client, base, proof), nil
}

// Spend has Treasury count an amount against the agent's allowance, or hold it
// for the person.
func (t *Treasury) Spend(ctx context.Context, s rental.Spend) (rental.Verdict, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*quick)
	defer cancel()
	service, err := t.asAgent(ctx)
	var own *connect.Response[computev1.GetOwnAllowanceResponse]
	if err == nil {
		own, err = service.GetOwnAllowance(ctx, connect.NewRequest(&computev1.GetOwnAllowanceRequest{}))
	}
	switch connect.CodeOf(err) {
	case connect.CodeFailedPrecondition:
		return rental.Verdict{Reason: said(err)}, nil
	case connect.CodeUnauthenticated:
		// It answered. Its words are about tokens, so they go to the log.
		slog.Warn("Treasury does not accept an agent's proof", "error", err)
		return rental.Verdict{Reason: "Treasury could not check whom this agent works for, so it cannot spend. Start its session in Web Console while you are signed in."}, nil
	}
	if err != nil {
		return rental.Verdict{}, fmt.Errorf("read the agent's allowance: %w", err)
	}
	amount := s.Amount
	if a := own.Msg.GetAllowance(); a.GetEnabled() && a.GetCurrency() != amount.GetCurrency() {
		if amount, err = t.Convert(ctx, amount, a.GetCurrency()); err != nil {
			return rental.Verdict{}, err
		}
	}
	// The same request always makes the same spend, so a repeat counts once.
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("vrooli:compute-manager:agent-spend:"+s.OperationID)).String()
	proposed, err := service.ProposeSpend(ctx, connect.NewRequest(&computev1.ProposeSpendRequest{
		Id: id, AmountMinor: minor(amount.GetMicros()), Currency: amount.GetCurrency(), Provider: s.Provider, ReviewDigest: s.Digest, Summary: s.Summary,
	}))
	if err != nil {
		return rental.Verdict{}, fmt.Errorf("ask Treasury: %w", err)
	}
	switch spend := proposed.Msg.GetSpend(); spend.GetStatus() {
	case computev1.SpendStatus_SPEND_STATUS_APPROVED:
		return rental.Verdict{Allowed: true}, nil
	case computev1.SpendStatus_SPEND_STATUS_PENDING:
		reason := spend.GetReason()
		if reason == "" {
			reason = "A person has not answered yet."
		}
		verdict := rental.Verdict{Ask: true, Reason: reason, Approval: id}
		if until := spend.GetExpiresAt(); until.IsValid() {
			verdict.Until = until.AsTime()
		}
		return verdict, nil
	case computev1.SpendStatus_SPEND_STATUS_REFUSED:
		return rental.Verdict{Reason: spend.GetReason()}, nil
	default:
		return rental.Verdict{Reason: "A person already said no to this."}, nil
	}
}

// Check reads what became of an ask, for the agent that made it.
func (t *Treasury) Check(ctx context.Context, approval string) (rental.Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, quick)
	defer cancel()
	service, err := t.asAgent(ctx)
	if err != nil {
		return rental.Waiting, err
	}
	got, err := service.GetSpend(ctx, connect.NewRequest(&computev1.GetSpendRequest{Id: approval}))
	if err != nil {
		return rental.Waiting, err
	}
	switch got.Msg.GetSpend().GetStatus() {
	case computev1.SpendStatus_SPEND_STATUS_APPROVED:
		return rental.Yes, nil
	case computev1.SpendStatus_SPEND_STATUS_DECLINED:
		return rental.No, nil
	case computev1.SpendStatus_SPEND_STATUS_EXPIRED:
		return rental.TooLate, nil
	}
	return rental.Waiting, nil
}

// Answer records a person's yes or no where the money rules are.
func (t *Treasury) Answer(ctx context.Context, signIn, approval string, approve bool) error {
	ctx, cancel := context.WithTimeout(ctx, quick)
	defer cancel()
	service, err := t.asPerson(ctx, signIn)
	if err != nil {
		return err
	}
	_, err = service.ResolveSpend(ctx, connect.NewRequest(&computev1.ResolveSpendRequest{Id: approval, Approve: approve}))
	if connect.CodeOf(err) == connect.CodeUnauthenticated {
		return signInAgain()
	}
	var gone *Away
	var refused *connect.Error
	switch {
	case err == nil, errors.As(err, &gone):
		return err
	case errors.As(err, &refused) && slices.Contains([]connect.Code{connect.CodeFailedPrecondition, connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodePermissionDenied}, refused.Code()):
		return plain.New(refused.Message())
	}
	return &plain.Error{Says: "Treasury does not answer", Cause: err}
}

// List is what every agent may spend.
func (t *Treasury) List(ctx context.Context, signIn string) ([]*accountsv1.AgentAllowance, error) {
	ctx, cancel := context.WithTimeout(ctx, quick)
	defer cancel()
	service, err := t.asPerson(ctx, signIn)
	if err != nil {
		return nil, err
	}
	got, err := service.ListAllowances(ctx, connect.NewRequest(&computev1.ListAllowancesRequest{}))
	if err != nil {
		return nil, err
	}
	var out []*accountsv1.AgentAllowance
	for _, a := range got.Msg.GetAllowances() {
		out = append(out, allowanceOf(a))
	}
	return out, nil
}

// Set is the person's choice for one agent.
func (t *Treasury) Set(ctx context.Context, signIn string, a *accountsv1.AgentAllowance) (*accountsv1.AgentAllowance, error) {
	ctx, cancel := context.WithTimeout(ctx, quick)
	defer cancel()
	service, err := t.asPerson(ctx, signIn)
	if err != nil {
		return nil, err
	}
	currency := a.GetWeekly().GetCurrency()
	if currency == "" {
		currency = "USD"
	}
	got, err := service.SetAllowance(ctx, connect.NewRequest(&computev1.SetAllowanceRequest{
		AgentProfile: a.GetAgentId(), Enabled: a.GetEnabled(), Currency: currency,
		WeeklyMinor: minor(a.GetWeekly().GetMicros()), AskAboveMinor: minor(a.GetAskAbove().GetMicros()),
	}))
	if err != nil {
		return nil, err
	}
	return allowanceOf(got.Msg.GetAllowance()), nil
}

func allowanceOf(a *computev1.Allowance) *accountsv1.AgentAllowance {
	money := func(cents int64) *sharedv1.Money {
		return &sharedv1.Money{Currency: a.GetCurrency(), Micros: cents * microsInMinor}
	}
	out := &accountsv1.AgentAllowance{AgentId: a.GetAgentProfile(), Name: a.GetName(), Enabled: a.GetEnabled()}
	if a.GetCurrency() != "" {
		out.Weekly, out.SpentThisWeek, out.AskAbove = money(a.GetWeeklyMinor()), money(a.GetUsedMinor()), money(a.GetAskAboveMinor())
	}
	return out
}

// said is what the other app told the caller, without the transport's words.
func said(err error) string {
	var refused *connect.Error
	if errors.As(err, &refused) {
		return refused.Message()
	}
	return plain.Of(err, plain.Fault)
}

// minor rounds up, so that a part of a cent is never left out.
func minor(micros int64) int64 { return (max(micros, 0) + microsInMinor - 1) / microsInMinor }
