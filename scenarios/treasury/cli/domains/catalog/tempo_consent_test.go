package catalog

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInlineTrialReview(t *testing.T) {
	p := makePlan("m", "openrouter.mpp.tempo.xyz", "Reply OK", 750)
	p.BudgetTarget = "treasury:budget/fresh"
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("FIXTURE", dir)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	r := trialConsent{ID: "one", Run: "run", State: "pending", Rules: []trialRule{{"treasury-wallet-reading", []string{p.BudgetTarget}}, {p.Policy, p.Targets}}}
	save := func() {
		raw, err := json.Marshal([]trialConsent{r})
		if err != nil {
			t.Fatal(err)
		}
		write(r.State, string(raw))
	}
	save()
	r.State = "approved"
	r.Grant.Rules = r.Rules
	r.Grant.Expires = time.Now().Add(time.Hour)
	save()
	write("vrooli", `#!/bin/sh
[ "$*" = "agent authorization run" ] || exit 1
if [ -f "$FIXTURE/done" ]; then /bin/cat "$FIXTURE/approved"; else /bin/cat "$FIXTURE/pending"; fi
`)
	write("agent-manager", `#!/bin/sh
[ "$*" = "run review-access run --local-owner --request one" ] || exit 1
[ ! -f "$FIXTURE/done" ] || exit 1
: > "$FIXTURE/done"
`)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := reviewTrial(ctx, "run", p, true, false); err == nil {
		t.Fatal("noninteractive payment accepted")
	}
	if err := reviewTrial(ctx, "run", p, true, true); err != nil {
		t.Fatal(err)
	}
	if err := reviewTrial(ctx, "run", p, true, true); err == nil {
		t.Fatal("prior grant accepted without local review")
	}
}
