package catalog

import (
	"connectrpc.com/connect"
	"context"
	book "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/book"
	budget "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/budget"
	funding "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/funding"
	instrument "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/instrument"
	mandate "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/mandate"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func trialEndpoint[I, O any](mux *http.ServeMux, path string, respond func(*I) *O) {
	mux.Handle(path, connect.NewUnaryHandler(path, func(ctx context.Context, r *connect.Request[I]) (*connect.Response[O], error) {
		return connect.NewResponse(respond(r.Msg)), nil
	}))
}

func TestCommissionBinding(t *testing.T) {
	for _, fault := range []string{"", "pay", "pay-gate", "gate", "run", "wallet", "instrument"} {
		t.Run("receipt_"+fault, func(t *testing.T) {
			c := &commission{provider: "openrouter", party: "openrouter.mpp.tempo.xyz", input: "Reply OK", amount: 750, owner: "11111111-1111-4111-8111-111111111111", book: "book", budget: "budget", mandate: "mandate"}
			c.pay = strings.HasPrefix(fault, "pay")
			const id = "22222222-2222-4222-8222-222222222222"
			now := time.Now().UTC().Truncate(time.Second)
			var caps *budget.Budget
			mux := http.NewServeMux()
			trialEndpoint(mux, "/vrooli.treasury.v1.book.BookAdminService/CreateBook", func(r *book.CreateBookRequest) *book.CreateBookResponse {
				return &book.CreateBookResponse{Book: r.Book}
			})
			trialEndpoint(mux, "/vrooli.treasury.v1.budget.BudgetAdminService/SetBudgetCaps", func(r *budget.SetBudgetCapsRequest) *budget.SetBudgetCapsResponse {
				caps = r.Budget
				if caps.TotalCapMinor != 750 || caps.Currency != "OUSD" || caps.PeriodSeconds != 900 || caps.BookId != "book" {
					t.Error("wrong cap")
				}
				return &budget.SetBudgetCapsResponse{Budget: caps}
			})
			trialEndpoint(mux, "/vrooli.treasury.v1.budget.BudgetAdminService/SetGating", func(r *budget.SetGatingRequest) *budget.SetGatingResponse {
				caps.RequiresApproval = (r.RequiresApproval && fault != "gate") || fault == "pay-gate"
				return &budget.SetGatingResponse{Budget: caps}
			})
			trialEndpoint(mux, "/vrooli.treasury.v1.mandate.MandateAdminService/CreateMandate", func(r *mandate.CreateMandateRequest) *mandate.CreateMandateResponse {
				m := r.Mandate
				if caps.RequiresApproval == c.pay || m.AgentRunId != id || m.AgentSubject != c.owner || !m.ExpiresAt.AsTime().Equal(now.Add(15*time.Minute)) || m.CapMinor != 750 || m.RecurrenceSeconds != 0 || len(m.AllowedCounterparties) != 1 || m.AllowedCounterparties[0] != c.party {
					t.Error("wrong mandate")
				}
				m.Status = mandate.MandateStatus_MANDATE_STATUS_LIVE
				m.Signature = []byte("fixture")
				if fault == "run" {
					m.AgentRunId = "another"
				}
				return &mandate.CreateMandateResponse{Mandate: m}
			})
			trialEndpoint(mux, "/vrooli.treasury.v1.funding.FundingAdminService/ProvisionBudgetWallet", func(r *funding.ProvisionBudgetWalletRequest) *funding.BudgetWalletResponse {
				if fault == "run" || r.RotateSession || r.Network != "eip155:8453" {
					t.Error("unexpected provisioning")
				}
				w := &funding.BudgetWallet{BudgetId: r.BudgetId, AgentSubject: r.AgentSubject, AgentRunId: r.AgentRunId, MandateId: r.MandateId, SessionGeneration: 1}
				if fault == "wallet" {
					w.BudgetId = "other"
				}
				return &funding.BudgetWalletResponse{Wallet: w}
			})
			trialEndpoint(mux, "/vrooli.treasury.v1.instrument.InstrumentAdminService/RegisterInstrument", func(r *instrument.RegisterInstrumentRequest) *instrument.RegisterInstrumentResponse {
				i := r.Instrument
				if fault == "wallet" || i.CredentialReference != makePlan(c.mandate, c.party, c.input, c.amount).InputRef {
					t.Error("unexpected instrument")
				}
				i.CapMinor = 750
				i.Currency = "OUSD"
				if fault == "instrument" {
					i.Counterparty = "other"
				}
				return &instrument.RegisterInstrumentResponse{Instrument: i}
			})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Vrooli-Operator-Token") != "fake-operator" {
					t.Error("missing operator header")
				}
				mux.ServeHTTP(w, r)
			}))
			defer server.Close()
			c.admin = &operatorClient{t.Context(), server.URL, "fake-operator", server.Client()}
			err := c.prepare()
			if err == nil {
				err = c.issue(id, now)
			}
			if (err == nil) != (fault == "" || fault == "pay") {
				t.Fatalf("fault=%s err=%v", fault, err)
			}
			if strings.Contains(c.prompt(), "fake-operator") {
				t.Fatal("operator token leaked")
			}
		})
	}
}

func TestCommissionReviewWindow(t *testing.T) {
	issued := time.Date(2026, 12, 15, 14, 57, 0, 0, time.Local)
	if got := reviewWindow(issued); !strings.Contains(got, "15:12:00") || strings.Contains(got, "10 minutes") {
		t.Fatal(got)
	}
}

func TestTrialRequiresExactApprovedLease(t *testing.T) {
	p := makePlan("m", "openrouter.mpp.tempo.xyz", "Reply OK", 750)
	p.BudgetTarget = "treasury:budget/fresh"
	now := time.Now()
	r := trialConsent{Run: "run", State: "pending", Rules: []trialRule{{"treasury-wallet-reading", []string{p.BudgetTarget}}, {p.Policy, p.Targets}}}
	r.Grant.Expires = now.Add(time.Hour)
	r.Grant.Rules = slices.Clone(r.Rules)
	check := func(want bool) {
		t.Helper()
		ok, err := trialApproved([]trialConsent{r}, "run", p, now)
		if ok != want {
			t.Fatalf("approved=%t err=%v", ok, err)
		}
	}
	check(false)
	r.State = "approved"
	check(true)
	r.Run = "stale"
	check(false)
	r.Run = "run"
	r.Grant.Expires = now
	check(false)
	r.Grant.Expires = now.Add(time.Hour)
	r.Grant.Rules[0].Targets = []string{"treasury:budget/other"}
	check(false)
}
