package compute_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	computeH "treasury/handlers/compute"
	"treasury/internal/authorization"
	"treasury/internal/budget"
	domain "treasury/internal/compute"
	"treasury/internal/identity"
	"treasury/internal/modules"
	"treasury/internal/settlement"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	coreidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	computev1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute"
	computeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute/compute_v1connect"
)

// Agent Manager vouches for these tokens. A run is new each time; the launch
// profile is who the agent is.
type agents map[string]identity.Claims

func (a agents) Verify(_ context.Context, token string) (identity.Claims, error) {
	if claims, ok := a[token]; ok {
		// Mirror the real HTTP verifier: a verified run with no owner subject is
		// returned together with the distinct unattributed sentinel.
		if claims.Subject == "" {
			return claims, identity.ErrOwnerUnattributed
		}
		return claims, nil
	}
	return identity.Claims{}, identity.ErrUnverifiable
}

type signIns map[string]coreidentity.Principal

func (s signIns) Verify(_ context.Context, token string) (coreidentity.Principal, error) {
	if p, ok := s[token]; ok {
		return p, nil
	}
	return coreidentity.Principal{}, errors.New("unknown token")
}

func person(subject string, roles ...string) coreidentity.Principal {
	return coreidentity.Principal{Subject: subject, Kind: coreidentity.ActorHuman, Source: coreidentity.SourceScenarioAuthenticator, Verified: true, Roles: roles, AuthenticationMethods: []string{"pwd"}}
}

type town struct {
	t     *testing.T
	db    *database.RoutedDB
	clock *schedule.Fake
	url   string

	service *domain.Service
}

func newTown(t *testing.T) *town {
	t.Helper()
	db, err := database.Open(context.Background(), database.Config{Driver: "sqlite", DSN: "file:" + filepath.Join(t.TempDir(), "treasury.db")})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...))
	clock := schedule.NewFake(time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
	budgets := budget.NewService(budget.NewSQLiteRepository(db), clock)
	agent := func(profile, run string) identity.Claims {
		return identity.Claims{Subject: "owner-account", ProfileKey: profile, RunID: run}
	}
	router := mux.NewRouter()
	spends := domain.NewService(db, clock, budgets)
	computeH.Module(spends,
		agents{"session": {Subject: "owner-account", ProfileKey: "claude-code", RunID: "run-4", Meta: map[string]string{"execution_mode": "attached", "harness_kind": "claude-code"}},
			"profile": agent("claude-code", "run-5"), "posing": agent("sessions:claude-code", "run-6"),
			"unattributed": {ProfileKey: "opencode", RunID: "run-7", Meta: map[string]string{"execution_mode": "attached", "harness_kind": "opencode", "harness_session": "opencode-1"}},
			"fixer-1":      agent("test-fixer", "run-1"), "fixer-2": agent("test-fixer", "run-2"), "other": agent("renderer", "run-3")},
		signIns{"owner": person("matt", "owner"), "member": person("guest", "user")}).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &town{t: t, db: db, clock: clock, url: server.URL, service: spends}
}

func request[T any](msg *T, header ...string) *connect.Request[T] {
	r := connect.NewRequest(msg)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header().Set(header[i], header[i+1])
	}
	return r
}

func (w *town) spends() computeconnect.ComputeSpendServiceClient {
	return computeconnect.NewComputeSpendServiceClient(http.DefaultClient, w.url)
}

func (w *town) admin() computeconnect.ComputeAllowanceAdminServiceClient {
	return computeconnect.NewComputeAllowanceAdminServiceClient(http.DefaultClient, w.url)
}

func (w *town) propose(token, id string, cents int64) *computev1.Spend {
	w.t.Helper()
	res, err := w.spends().ProposeSpend(context.Background(), request(&computev1.ProposeSpendRequest{Id: id, AmountMinor: cents, Currency: "USD", Provider: "hetzner", ReviewDigest: "digest-" + id, Summary: "a small box"}, identity.HeaderAgentIdentityToken, token))
	require.NoError(w.t, err)
	return res.Msg.GetSpend()
}

func (w *town) allow(profile string, weekly, askAbove int64) {
	w.t.Helper()
	_, err := w.admin().SetAllowance(context.Background(), request(&computev1.SetAllowanceRequest{AgentProfile: profile, Enabled: true, WeeklyMinor: weekly, AskAboveMinor: askAbove, Currency: "USD"}, "Authorization", "Bearer owner"))
	require.NoError(w.t, err)
}

func (w *town) resolve(id string, approve bool, header ...string) (*computev1.Spend, error) {
	res, err := w.admin().ResolveSpend(context.Background(), request(&computev1.ResolveSpendRequest{Id: id, Approve: approve}, header...))
	if err != nil {
		return nil, err
	}
	return res.Msg.GetSpend(), nil
}

const (
	approved = computev1.SpendStatus_SPEND_STATUS_APPROVED
	pending  = computev1.SpendStatus_SPEND_STATUS_PENDING
	refused  = computev1.SpendStatus_SPEND_STATUS_REFUSED
	declined = computev1.SpendStatus_SPEND_STATUS_DECLINED
	expired  = computev1.SpendStatus_SPEND_STATUS_EXPIRED
)

func TestAnAgentSpendsOnlyWhatItsAllowanceLets(t *testing.T) {
	w := newTown(t)
	// Off until a person switches it on: every ask waits.
	assert.Equal(t, pending, w.propose("fixer-1", "before", 100).GetStatus())

	w.allow("test-fixer", 1000, 500)
	assert.Equal(t, pending, w.propose("fixer-1", "big", 501).GetStatus())
	assert.Equal(t, approved, w.propose("fixer-1", "a", 500).GetStatus())
	assert.Equal(t, approved, w.propose("fixer-1", "a", 500).GetStatus(), "the same spend again")
	// A new run of the same agent shares the week; another name starts with nothing.
	assert.Equal(t, refused, w.propose("fixer-2", "b", 501).GetStatus())
	assert.Equal(t, approved, w.propose("fixer-2", "c", 500).GetStatus())
	assert.Equal(t, refused, w.propose("fixer-2", "d", 1).GetStatus())
	assert.Equal(t, pending, w.propose("other", "e", 1).GetStatus())

	_, err := w.spends().ProposeSpend(context.Background(), request(&computev1.ProposeSpendRequest{Id: "a", AmountMinor: 400, Currency: "USD", Provider: "hetzner", ReviewDigest: "digest-a"}, identity.HeaderAgentIdentityToken, "fixer-1"))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "one id is one spend")
	_, err = w.spends().GetSpend(context.Background(), request(&computev1.GetSpendRequest{Id: "a"}, identity.HeaderAgentIdentityToken, "other"))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// The week moves on.
	w.clock.Advance(8 * 24 * time.Hour)
	assert.Equal(t, approved, w.propose("fixer-1", "next-week", 500).GetStatus())
}

func TestAnUnattributedRunSpendsAndTheDecisionIsLogged(t *testing.T) {
	w := newTown(t)
	w.allow("sessions:opencode", 1000, 500)

	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	assert.Equal(t, approved, w.propose("unattributed", "u1", 100).GetStatus())
	line := logs.String()
	assert.Contains(t, line, "fail-open")
	assert.Contains(t, line, "owner_identity_unavailable")
	assert.Contains(t, line, "run_id=run-7")
	assert.Contains(t, line, "harness_kind=opencode")
	assert.Contains(t, line, "harness_session=opencode-1")

	// The weekly allowance is still the real control: over it, the spend is refused.
	assert.Equal(t, refused, w.propose("unattributed", "u2", 1001).GetStatus())
}

func TestOnlyTheOwnerChoosesAndAnswers(t *testing.T) {
	w := newTown(t)
	w.propose("fixer-1", "ask", 700)
	for name, header := range map[string][]string{
		"nobody":                 nil,
		"another account":        {"Authorization", "Bearer member"},
		"the agent itself":       {identity.HeaderAgentIdentityToken, "fixer-1"},
		"the agent as a bearer":  {"Authorization", "Bearer fixer-1"},
		"an agent with a person": {"Authorization", "Bearer owner", identity.HeaderAgentIdentityToken, "fixer-1"},
	} {
		_, err := w.resolve("ask", true, header...)
		assert.Contains(t, []connect.Code{connect.CodeUnauthenticated, connect.CodePermissionDenied}, connect.CodeOf(err), name)
		_, err = w.admin().SetAllowance(context.Background(), request(&computev1.SetAllowanceRequest{AgentProfile: "test-fixer", Enabled: true, WeeklyMinor: 1000, Currency: "USD"}, header...))
		assert.Error(t, err, name)
	}

	got, err := w.resolve("ask", true, "Authorization", "Bearer owner")
	require.NoError(t, err)
	assert.Equal(t, approved, got.GetStatus())
	_, err = w.resolve("ask", false, "Authorization", "Bearer owner")
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "an answer is final")

	w.propose("fixer-1", "no", 700)
	got, err = w.resolve("no", false, "Authorization", "Bearer owner")
	require.NoError(t, err)
	assert.Equal(t, declined, got.GetStatus())

	w.propose("fixer-1", "late", 700)
	w.clock.Advance(25 * time.Hour)
	_, err = w.resolve("late", true, "Authorization", "Bearer owner")
	assert.Error(t, err)
	res, err := w.spends().GetSpend(context.Background(), request(&computev1.GetSpendRequest{Id: "late"}, identity.HeaderAgentIdentityToken, "fixer-1"))
	require.NoError(t, err)
	assert.Equal(t, expired, res.Msg.GetSpend().GetStatus())

	list, err := w.admin().ListAllowances(context.Background(), request(&computev1.ListAllowancesRequest{}, "Authorization", "Bearer owner"))
	require.NoError(t, err)
	require.Len(t, list.Msg.GetAllowances(), 1, "an agent that only asked is there to be switched on")
	assert.False(t, list.Msg.GetAllowances()[0].GetEnabled())
}

func TestAFreezeStopsAgents(t *testing.T) {
	w := newTown(t)
	w.allow("test-fixer", 1000, 500)
	w.propose("fixer-1", "waiting", 700)
	budgets := budget.NewService(budget.NewSQLiteRepository(w.db), w.clock)
	_, err := budgets.SetScopeFrozen(context.Background(), budget.FreezeScopeScenario, "*", true)
	require.NoError(t, err)

	assert.Equal(t, refused, w.propose("fixer-1", "a", 100).GetStatus())
	_, err = w.resolve("waiting", true, "Authorization", "Bearer owner")
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

func (w *town) others(t *testing.T) map[string]int {
	t.Helper()
	ctx := context.Background()
	rows, err := w.db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'compute_%'`)
	require.NoError(t, err)
	var tables []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		tables = append(tables, name)
	}
	require.NoError(t, rows.Close())
	counts := map[string]int{}
	for _, table := range tables {
		var n int
		require.NoError(t, w.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n))
		counts[table] = n
	}
	return counts
}

// A compute allowance is a count and nothing else. Whoever holds its ids, the
// parts of Treasury that move money do not know them.
func TestNothingHereCanReachMoney(t *testing.T) {
	w := newTown(t)
	ctx := context.Background()
	w.allow("test-fixer", 1000, 500)
	w.propose("fixer-1", "spend-1", 500)
	w.propose("fixer-1", "spend-2", 100)

	// Every other table holds what it held before any agent asked.
	before := newTown(t).others(t)
	require.NotEmpty(t, before)
	assert.Equal(t, before, w.others(t))
	_, err := authorization.NewSQLiteRepository(w.db).Get(ctx, "spend-1")
	assert.ErrorIs(t, err, authorization.ErrNotFound)
	_, err = settlement.NewSQLiteRepository(w.db).Get(ctx, "spend-1")
	assert.ErrorIs(t, err, settlement.ErrNotFound)
}

func TestSessionsAPersonStartsAreTheirOwnAgent(t *testing.T) {
	w := newTown(t)
	w.allow("claude-code", 1000, 500)
	// A launch profile's allowance is not the sessions', and theirs is not its.
	assert.Equal(t, pending, w.propose("session", "a", 100).GetStatus())
	assert.Equal(t, approved, w.propose("profile", "b", 100).GetStatus())
	w.allow("sessions:claude-code", 200, 200)
	assert.Equal(t, approved, w.propose("session", "c", 200).GetStatus())
	assert.Equal(t, approved, w.propose("profile", "d", 500).GetStatus())

	// No launch profile may pass for the sessions.
	_, err := w.spends().GetOwnAllowance(context.Background(), request(&computev1.GetOwnAllowanceRequest{}, identity.HeaderAgentIdentityToken, "posing"))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	own, err := w.spends().GetOwnAllowance(context.Background(), request(&computev1.GetOwnAllowanceRequest{}, identity.HeaderAgentIdentityToken, "session"))
	require.NoError(t, err)
	assert.Equal(t, "sessions:claude-code", own.Msg.GetAllowance().GetAgentProfile())
	assert.Equal(t, "Claude Code sessions you start in Web Console, signed in", own.Msg.GetAllowance().GetName())
}
