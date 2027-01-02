package commerce

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"path/filepath"
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// The guard under test runs before any store or provider call, so these two
// seams only need to make the dependency check pass; they must never be used.
type unusedStripeStore struct{}

func (unusedStripeStore) QueryRow(string, ...any) *sql.Row                { return nil }
func (unusedStripeStore) QueryRowContext(context.Context, string, ...any) *sql.Row {
	return nil
}
func (unusedStripeStore) Exec(string, ...any) (sql.Result, error) { return nil, errUnusedSeam }
func (unusedStripeStore) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, errUnusedSeam
}
func (unusedStripeStore) Begin() (*sql.Tx, error) { return nil, errUnusedSeam }
func (unusedStripeStore) BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error) {
	return nil, errUnusedSeam
}

type unusedRequester struct{}

func (unusedRequester) Request(context.Context, string, string, io.Reader, string) ([]byte, error) {
	return nil, errUnusedSeam
}

var errUnusedSeam = errors.New("unused checkout seam")

// A plan that grants included credits cannot be checked out account-less. The
// service must return the typed refusal so the transport can answer 4xx instead
// of a misleading internal failure. The catalog is the shipped one so the guard
// is proven against a real credits-bearing plan.
func TestCreateCheckoutCreditsPlanWithoutAccountRefused(t *testing.T) {
	store := NewPlanStoreWithOptions(PlanStoreOptions{
		PlansPath:  filepath.Join("..", "..", "..", ".vrooli", "plans.json"),
		BundleKey:  "business_suite",
		DisplayEnv: "test",
	})
	if err := store.LoadAll(); err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	var target *PlanOption
	for _, plan := range store.GetPlans() {
		if plan.GetMonthlyIncludedCredits() > 0 && plan.GetKind() == shared.PlanKind_PLAN_KIND_SUBSCRIPTION {
			target = plan
			break
		}
	}
	if target == nil {
		t.Fatal("catalog has no credits-bearing subscription to exercise")
	}
	service := NewCheckoutService(CheckoutServiceOptions{
		Plans:     NewPlanServiceWithPlanStore(store),
		Store:     unusedStripeStore{},
		Requester: unusedRequester{},
	})
	_, err := service.CreateForBusinessAccount(context.Background(), target.GetStripePriceId(), "/success", "/cancel", "buyer@example.invalid", "")
	if !errors.Is(err, ErrIncludedCreditsRequireAccount) {
		t.Fatalf("err = %v, want ErrIncludedCreditsRequireAccount", err)
	}
}
