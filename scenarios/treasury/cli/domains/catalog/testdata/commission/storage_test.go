package catalog

import (
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	bookRPC "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/book/book_v1connect"
	budgetRPC "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/budget/budget_v1connect"
	fundingRPC "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/funding/funding_v1connect"
	instrumentRPC "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/instrument/instrument_v1connect"
	mandateRPC "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/mandate/mandate_v1connect"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	bookH "treasury/handlers/book"
	budgetH "treasury/handlers/budget"
	fundingH "treasury/handlers/funding"
	instrumentH "treasury/handlers/instrument"
	mandateH "treasury/handlers/mandate"
	"treasury/internal/book"
	"treasury/internal/budget"
	"treasury/internal/instrument"
	"treasury/internal/mandate"
	"treasury/internal/modules"
	"treasury/internal/operatorauth"
	"treasury/internal/wallet"
	"treasury/internal/walletops"
)

type memory map[string]string

func (s memory) Put(k, v, x string) error { s[k+"/"+v] = x; return nil }
func (s memory) Get(k, v string) (string, error) {
	x, ok := s[k+"/"+v]
	if !ok {
		return "", authority.ErrNotFound
	}
	return x, nil
}
func (s memory) Delete(k, v string) error { delete(s, k+"/"+v); return nil }

type tempoOnly struct{}

func (tempoOnly) Has(r string) bool { return r == "tempo-mpp" }
func TestCommissionSQLite(t *testing.T) {
	for _, mode := range []string{"legacy", "issue", "pay"} {
		legacy := mode == "legacy"
		ctx := t.Context()
		db := databasetest.NewSQLite(t)
		require.NoError(t, database.EnsureSchemas(ctx, db, modules.AllSchemas()...))
		now := time.Now().UTC().Truncate(time.Second)
		clock := schedule.NewFake(now)
		books := book.NewService(book.NewSQLiteRepository(db), clock)
		if legacy {
			_, err := books.Create(ctx, book.CreateInput{ID: "phase8-book", Name: "Phase 8 attended drill", BeneficiaryIdentity: "operator:phase8"})
			require.NoError(t, err)
		}
		budgets := budget.NewService(budget.NewSQLiteRepository(db), clock)
		signer, err := mandate.NewHMACSigner([]byte("test-only-commission-key"))
		require.NoError(t, err)
		mandates := mandate.NewService(mandate.NewSQLiteRepository(db), clock, signer)
		creds, err := authority.NewAuthority(memory{})
		require.NoError(t, err)
		wallets := wallet.NewService(wallet.NewSQLiteRepository(db), books, creds, clock, nil)
		ops := walletops.New(walletops.Config{DB: db, Wallets: wallets, Books: books, Budgets: budgets, Clock: clock, Mandates: mandates})
		instruments := instrument.NewService(instrument.NewSQLiteRepository(db), mandates, tempoOnly{}, nil, clock)
		op, err := operatorauth.NewStaticToken("fixture")
		require.NoError(t, err)
		mux := http.NewServeMux()
		mux.Handle(bookRPC.NewBookAdminServiceHandler(bookH.NewConnectHandler(op, books)))
		mux.Handle(budgetRPC.NewBudgetAdminServiceHandler(budgetH.NewConnectHandler(op, budgets)))
		mux.Handle(mandateRPC.NewMandateAdminServiceHandler(mandateH.NewConnectHandler(op, mandates, ops)))
		mux.Handle(fundingRPC.NewFundingAdminServiceHandler(fundingH.NewConnectHandler(op, ops, ops, nil)))
		mux.Handle(instrumentRPC.NewInstrumentAdminServiceHandler(instrumentH.NewConnectHandler(op, instruments)))
		server := httptest.NewServer(mux)
		defer server.Close()
		c := commission{pay: mode == "pay", admin: &operatorClient{ctx, server.URL, "fixture", server.Client()}, owner: "11111111-1111-4111-8111-111111111111", book: "tempo-book-fixture", budget: "tempo-budget-fixture", mandate: "tempo-mandate-fixture", provider: "openrouter", party: "openrouter.mpp.tempo.xyz", input: "Reply OK", amount: 750}
		err = c.prepare()
		if legacy {
			require.ErrorContains(t, err, "different beneficiary")
			prior, err := books.Get(ctx, "phase8-book")
			require.NoError(t, err)
			require.Equal(t, "operator:phase8", prior.BeneficiaryIdentity)
			_, err = budgets.Get(ctx, c.budget)
			require.ErrorIs(t, err, budget.ErrNotFound)
			continue
		}
		require.NoError(t, err)
		require.NoError(t, c.issue("22222222-2222-4222-8222-222222222222", now))
		policy, err := budgets.Get(ctx, c.budget)
		require.NoError(t, err)
		require.Equal(t, mode != "pay", policy.RequiresApproval)
		grant, err := mandates.RequireLive(ctx, c.mandate)
		require.NoError(t, err)
		require.Equal(t, int64(750), grant.CapMinor)
		require.Equal(t, "22222222-2222-4222-8222-222222222222", grant.AgentRunID)
	}
}
