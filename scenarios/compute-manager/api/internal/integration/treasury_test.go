package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	computev1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute"
	computeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute/compute_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var askedUntil = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

type treasuryFixture struct {
	computeconnect.UnimplementedComputeSpendServiceHandler
	allowance *computev1.Allowance
	status    computev1.SpendStatus
	proof     []string
	asked     []*computev1.ProposeSpendRequest
}

func (f *treasuryFixture) GetOwnAllowance(_ context.Context, req *connect.Request[computev1.GetOwnAllowanceRequest]) (*connect.Response[computev1.GetOwnAllowanceResponse], error) {
	f.proof = append(f.proof, req.Header().Get("X-Agent-Identity-Token"))
	return connect.NewResponse(&computev1.GetOwnAllowanceResponse{Allowance: f.allowance}), nil
}

func (f *treasuryFixture) ProposeSpend(_ context.Context, req *connect.Request[computev1.ProposeSpendRequest]) (*connect.Response[computev1.ProposeSpendResponse], error) {
	f.asked = append(f.asked, req.Msg)
	return connect.NewResponse(&computev1.ProposeSpendResponse{Spend: &computev1.Spend{Status: f.status, Reason: "because", ExpiresAt: timestamppb.New(askedUntil)}}), nil
}

// asAgent runs f inside a request whose agent proof was verified.
func asAgent(t *testing.T, f func(context.Context)) {
	t.Helper()
	verified := provenance.VerifierFunc(func(string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: true, Claims: &cliutil.VerifiedClaims{RunID: "run-1", Subject: "rigel"}}, nil
	})
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("X-Agent-Identity-Token", "proof")
	provenance.Middleware(verified)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { f(r.Context()) })).ServeHTTP(httptest.NewRecorder(), r)
}

func TestAnAgentsSpendIsAskedOfTreasuryAsThatAgent(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	const (
		yes  = computev1.SpendStatus_SPEND_STATUS_APPROVED
		wait = computev1.SpendStatus_SPEND_STATUS_PENDING
		no   = computev1.SpendStatus_SPEND_STATUS_REFUSED
	)
	for name, tc := range map[string]struct {
		status        computev1.SpendStatus
		currency      string
		allowed, asks bool
		cents         int64
		inCurrency    string
	}{
		"inside its allowance":        {yes, "USD", true, false, 201, "USD"},
		"a person has to answer":      {wait, "USD", false, true, 201, "USD"},
		"refused":                     {no, "USD", false, false, 201, "USD"},
		"an allowance in other money": {yes, "EUR", true, false, 100, "EUR"},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := &treasuryFixture{status: tc.status, allowance: &computev1.Allowance{Enabled: true, Currency: tc.currency}}
			_, handler := computeconnect.NewComputeSpendServiceHandler(fixture)
			server := httptest.NewServer(handler)
			t.Cleanup(server.Close)
			treasury := &Treasury{
				Resolve: func(context.Context, string) (string, error) { return server.URL, nil },
				Convert: func(_ context.Context, m *sharedv1.Money, currency string) (*sharedv1.Money, error) {
					return &sharedv1.Money{Currency: currency, Micros: m.GetMicros() / 2}, nil
				},
			}
			asAgent(t, func(ctx context.Context) {
				spend := rental.Spend{OperationID: "one press", Amount: limit.Money("USD", 2_000_001), Provider: "fake", Digest: "r1"}
				got, err := treasury.Spend(ctx, spend)
				require.NoError(t, err)
				assert.Equal(t, tc.allowed, got.Allowed)
				assert.Equal(t, tc.asks, got.Ask)
				assert.Equal(t, tc.asks, got.Approval != "")
				assert.Equal(t, tc.asks, got.Until.Equal(askedUntil))
				_, err = treasury.Spend(ctx, spend)
				require.NoError(t, err)
			})
			require.Len(t, fixture.asked, 2)
			assert.Equal(t, fixture.asked[0].Id, fixture.asked[1].Id, "a repeat is the same spend")
			assert.Equal(t, tc.cents, fixture.asked[0].AmountMinor)
			assert.Equal(t, tc.inCurrency, fixture.asked[0].Currency)
			assert.Equal(t, "r1", fixture.asked[0].ReviewDigest)
			assert.Equal(t, "proof", fixture.proof[0])
		})
	}
}

// A session that no signed-in person started has no one to spend for. Treasury
// answers that, so nobody may read that Treasury is silent.
func TestAnAgentNobodyVouchesForHearsWhy(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	_, handler := computeconnect.NewComputeSpendServiceHandler(nobodysAgent{})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	treasury := &Treasury{Resolve: func(context.Context, string) (string, error) { return server.URL, nil }}
	hears := func(ctx context.Context) {
		got, err := treasury.Spend(ctx, rental.Spend{OperationID: "one press", Amount: limit.Money("USD", 1)})
		require.NoError(t, err)
		assert.False(t, got.Allowed || got.Ask)
		assert.Contains(t, got.Reason, "Start its session in Web Console while you are signed in")
		assert.NotContains(t, got.Reason, "subject")
	}
	asAgent(t, hears)
	hears(t.Context())
}

type nobodysAgent struct {
	computeconnect.UnimplementedComputeSpendServiceHandler
}

func (nobodysAgent) GetOwnAllowance(context.Context, *connect.Request[computev1.GetOwnAllowanceRequest]) (*connect.Response[computev1.GetOwnAllowanceResponse], error) {
	return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("verified claims omit subject"))
}

func TestAnAppThatIsAwayIsSaidInPlainWords(t *testing.T) {
	cause := errors.New(`api-core discovery err=exec: "vrooli": not found in $PATH`)
	resolve := func(context.Context, string) (string, error) { return "", cause }
	_, monitor := (&SystemMonitor{Resolve: resolve}).service(context.Background())
	_, _, bridge := (&BridgeClient{Address: func(context.Context) (string, error) { return "", cause }}).clients(context.Background())
	for want, err := range map[string]error{
		"System Monitor is not running": monitor,
		"Bridge is not running":         bridge,
		"Treasury is not running":       (&Treasury{Resolve: resolve}).Answer(context.Background(), "Bearer p", "ask", true),
	} {
		assert.EqualError(t, err, want)
		assert.ErrorIs(t, err, cause)
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	err := (&Treasury{Resolve: func(context.Context, string) (string, error) { return closed.URL, nil }}).Answer(context.Background(), "Bearer p", "ask", true)
	assert.EqualError(t, err, "Treasury does not answer")
}

func TestAPersonsChoiceNeedsTheirSignIn(t *testing.T) {
	treasury := &Treasury{}
	err := treasury.Answer(context.Background(), "", "ask", true)
	var needed *rental.PersonNeeded
	assert.True(t, errors.As(err, &needed), "%v", err)
}

type allowanceAdminFixture struct {
	computeconnect.UnimplementedComputeAllowanceAdminServiceHandler
	set  *computev1.SetAllowanceRequest
	list []*computev1.Allowance
	auth []string
	name string
	used int64
}

func (f *allowanceAdminFixture) SetAllowance(_ context.Context, req *connect.Request[computev1.SetAllowanceRequest]) (*connect.Response[computev1.SetAllowanceResponse], error) {
	f.set = req.Msg
	f.auth = append(f.auth, req.Header().Get("Authorization"))
	return connect.NewResponse(&computev1.SetAllowanceResponse{Allowance: &computev1.Allowance{
		AgentProfile: req.Msg.GetAgentProfile(), Enabled: req.Msg.GetEnabled(), Currency: req.Msg.GetCurrency(),
		WeeklyMinor: req.Msg.GetWeeklyMinor(), AskAboveMinor: req.Msg.GetAskAboveMinor(),
		UsedMinor: f.used, Name: f.name,
	}}), nil
}

func (f *allowanceAdminFixture) ListAllowances(_ context.Context, req *connect.Request[computev1.ListAllowancesRequest]) (*connect.Response[computev1.ListAllowancesResponse], error) {
	f.auth = append(f.auth, req.Header().Get("Authorization"))
	return connect.NewResponse(&computev1.ListAllowancesResponse{Allowances: f.list}), nil
}

// TestAllowanceAmountsAndFlagsKeepTheirMeaningAcrossTreasury proves the
// setup/CLI values arrive at Treasury in whole cents with the same weekly and
// ask-above meaning, currency and enabled flag, and come back unchanged to the
// page. Weekly and ask-above are different amounts on purpose so a swap fails.
func TestAllowanceAmountsAndFlagsKeepTheirMeaningAcrossTreasury(t *testing.T) {
	fixture := &allowanceAdminFixture{name: "OpenCode", used: 12_345}
	_, handler := computeconnect.NewComputeAllowanceAdminServiceHandler(fixture)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	treasury := &Treasury{Resolve: func(context.Context, string) (string, error) { return server.URL, nil }}
	asked := &accountsv1.AgentAllowance{
		AgentId: "sessions:opencode", Enabled: true,
		Weekly:   &sharedv1.Money{Currency: "USD", Micros: 10_000_000},
		AskAbove: &sharedv1.Money{Currency: "USD", Micros: 5_250_000},
	}
	got, err := treasury.Set(context.Background(), "Bearer session", asked)
	require.NoError(t, err)
	require.NotNil(t, fixture.set)
	assert.Equal(t, "sessions:opencode", fixture.set.GetAgentProfile())
	assert.True(t, fixture.set.GetEnabled())
	assert.Equal(t, "USD", fixture.set.GetCurrency())
	assert.Equal(t, int64(1000), fixture.set.GetWeeklyMinor(), "$10 is 1000 cents, not 10 or 100000")
	assert.Equal(t, int64(525), fixture.set.GetAskAboveMinor(), "$5.25 is 525 cents")
	assert.Equal(t, []string{"Bearer session"}, fixture.auth)
	assert.Equal(t, "sessions:opencode", got.GetAgentId())
	assert.True(t, got.GetEnabled())
	assert.Equal(t, int64(10_000_000), got.GetWeekly().GetMicros())
	assert.Equal(t, int64(5_250_000), got.GetAskAbove().GetMicros())
	assert.Equal(t, "USD", got.GetWeekly().GetCurrency())
	assert.Equal(t, int64(123_450_000), got.GetSpentThisWeek().GetMicros())
}

// A disabled allowance keeps its disabled flag, and a sub-cent weekly amount
// rounds up rather than being silently lost.
func TestAllowanceRoundingAndDisabledFlagAreKept(t *testing.T) {
	fixture := &allowanceAdminFixture{}
	_, handler := computeconnect.NewComputeAllowanceAdminServiceHandler(fixture)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	treasury := &Treasury{Resolve: func(context.Context, string) (string, error) { return server.URL, nil }}
	got, err := treasury.Set(context.Background(), "Bearer session", &accountsv1.AgentAllowance{
		AgentId: "sessions:opencode", Enabled: false,
		Weekly:   &sharedv1.Money{Currency: "USD", Micros: 10_000_001},
		AskAbove: &sharedv1.Money{Currency: "USD", Micros: 0},
	})
	require.NoError(t, err)
	assert.False(t, fixture.set.GetEnabled())
	assert.Equal(t, int64(1001), fixture.set.GetWeeklyMinor())
	assert.Equal(t, int64(0), fixture.set.GetAskAboveMinor())
	assert.False(t, got.GetEnabled())
	assert.Equal(t, int64(10_010_000), got.GetWeekly().GetMicros())
}

// A person's sign-in is required to change what an agent may spend.
func TestSettingAnAllowanceNeedsAPersonsSignIn(t *testing.T) {
	treasury := &Treasury{}
	_, err := treasury.Set(context.Background(), "", &accountsv1.AgentAllowance{AgentId: "sessions:opencode"})
	var needed *rental.PersonNeeded
	assert.True(t, errors.As(err, &needed), "%v", err)
}
