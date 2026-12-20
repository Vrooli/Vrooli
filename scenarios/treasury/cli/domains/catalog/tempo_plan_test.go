package catalog

import (
	"slices"
	"strings"
	"testing"
)

func TestReviewScope(t *testing.T) {
	p := makePlan("trial", "openrouter.mpp.tempo.xyz", "sensitive prompt", 750)
	p.BudgetTarget = "treasury:budget/one"
	args := p.reviewArgs("this-session", "trial", "openrouter.mpp.tempo.xyz")
	want := []string{"agent", "authorize", "this-session", "--policy", "treasury-wallet-reading", "--target", "treasury:budget/one", "--policy", "treasury-spending", "--target", p.Targets[0], "--target", p.Targets[1], "--expires-in", "1h", "--reason"}
	if len(args) != len(want)+1 || !slices.Equal(args[:len(want)], want) || strings.Contains(strings.Join(args, " "), "sensitive prompt") || !strings.Contains(args[len(want)], "750 micro-OUSD") {
		t.Fatal("unexpected review scope")
	}
}
func TestReviewRequiresSingleBudgetAndSession(t *testing.T) {
	for _, pair := range [][2]string{{"", "session"}, {"*", "session"}, {"a/b", "session"}, {"budget", ""}, {"budget", "--policy"}} {
		t.Setenv("TREASURY_BUDGET_ID", pair[0])
		t.Setenv("VROOLI_AGENT_SESSION", pair[1])
		if err := tempoPlan([]string{"openrouter", "trial", "--review"}); err == nil || !strings.Contains(err.Error(), "TREASURY_BUDGET_ID") {
			t.Fatal(err)
		}
	}
}
