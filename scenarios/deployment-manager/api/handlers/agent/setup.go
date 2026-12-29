package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	od "github.com/vrooli/api-core/operatordecision"
)

const setupKind = "setup"

var setupLabels = map[string]string{
	"browser": "share one Chrome tab through Device Control",
	"mail":    "check a verification email in Vrooli Mail",
	"account": "open a developer account",
	"key":     "store a signing key in Secrets Manager",
	"fee":     "review the enrollment fee",
}

// setupRequest is a request for a person to handle these steps. No field in
// it maps to runner capabilities, network access, credentials or payment.
type setupRequest struct {
	Requests []string `json:"setup_requests,omitempty"`
	Reviewed int64    `json:"reviewed_fee_cents,omitempty"`
	Limit    int64    `json:"fee_limit_cents"`
}

func (q setupRequest) valid() bool {
	seen := map[string]bool{}
	for _, key := range q.Requests {
		if setupLabels[key] == "" || seen[key] {
			return false
		}
		seen[key] = true
	}
	if !seen["fee"] {
		return q.Reviewed == 0 && q.Limit == 0
	}
	return q.Reviewed > 0 && q.Reviewed <= q.Limit && q.Limit <= 9007199254740991
}

type setupReceipt struct {
	setupRequest
	Status     string   `json:"status"`
	Granted    []string `json:"granted"`
	Authorized int64    `json:"authorized_fee_cents"`
}

type Setup struct{ raiser od.Raiser }

func NewSetup(store od.PendingStore, publisher od.Publisher) *Setup {
	return &Setup{raiser: od.Raiser{Source: "deployment-manager", Kind: setupKind, Store: store, Publisher: publisher}}
}

func setupID(task string) string { return od.CorrelationID(setupKind, task) }

func usd(cents int64) string { return fmt.Sprintf("$%d.%02d", cents/100, cents%100) }

func setupFacts(p plan, task, run string) od.Facts {
	app, q := p.App, p.setupRequest
	// The inbox may appear on a lock screen. Only an installed app slug and
	// known destination label can accompany the fixed list of requested steps.
	if len(p.Issues) > 0 {
		destination, _, _ := strings.Cut(p.Issues[0], " · ")
		switch destination {
		case "Google Play", "Microsoft Store", "App Store", "Mac App Store", "Linux":
			app += " on " + destination
		}
	}
	var actions []string
	for _, key := range q.Requests {
		actions = append(actions, setupLabels[key])
	}
	details := strings.Join(actions, ", ") + "."
	if slices.Contains(q.Requests, "fee") {
		details += " Reviewed fee " + usd(q.Reviewed) + ", ceiling " + usd(q.Limit) + ". Recheck any changed quote."
	}
	return od.Facts{
		Subject:          "Manual setup for " + app,
		Question:         "Will you handle these setup steps for " + app + " yourself? " + details,
		BigPicture:       "The agent can investigate in its sandbox. Taking these steps reserves them for a person. No answer gives the agent access or authorizes a purchase.",
		TechnicalDetails: "Agent Manager run " + run,
		AnswerWindow:     od.AnswerWindowDeadline,
		Options:          []od.Option{{Key: "take", Label: "I’ll handle these steps myself"}, {Key: "decline", Label: "Leave the setup on hold"}},
		Correlation:      map[string]string{"task_id": task, "run_id": run},
	}
}

// Track the handoff independently of the agent. A failed notification must
// never cause a second run or convert an operator request into a grant.
func (s *Setup) status(ctx context.Context, task, run string, p plan) *setupReceipt {
	ask := s.handoff(ctx, task, run, p)
	if ask == nil || ask.Extra["run_id"] != run {
		if len(p.Requests) == 0 {
			return nil
		}
		return &setupReceipt{setupRequest: p.setupRequest, Status: "manual", Granted: []string{}}
	}
	return setupResult(ask)
}

func (s *Setup) handoff(ctx context.Context, task, run string, p plan) *od.PendingAsk {
	if s == nil || s.raiser.Store == nil || database.IsTestMode(ctx) {
		return nil
	}
	id := setupID(task)
	ask, err := s.raiser.Store.Get(ctx, id)
	if err != nil {
		return nil
	}
	if len(p.Requests) == 0 || (ask != nil && (!ask.Outstanding(time.Now()) || ask.Published)) {
		return ask
	}
	facts := setupFacts(p, task, run)
	if facts.Validate() != nil {
		return ask
	}
	data, _ := json.Marshal(p.setupRequest)
	_, _ = s.raiser.Raise(ctx, od.PendingAsk{ID: id, Subject: "setup:" + p.App, Extra: map[string]string{"run_id": run, "request": string(data)}}, facts)
	// Publication can fail after persistence. Use the ledger as the receipt.
	ask, _ = s.raiser.Store.Get(ctx, id)
	return ask
}

func setupResult(ask *od.PendingAsk) *setupReceipt {
	var q setupRequest
	if json.Unmarshal([]byte(ask.Extra["request"]), &q) != nil || !q.valid() {
		return nil
	}
	result := &setupReceipt{setupRequest: q, Status: "manual", Granted: []string{}}
	switch {
	case ask.State == od.PendingStateApproved:
		result.Status = "accepted"
	case ask.State == od.PendingStateRejected:
		result.Status = "declined"
	case !ask.Outstanding(time.Now()):
		result.Status = "closed"
	case ask.Published:
		result.Status = "requested"
	}
	return result
}

func (s *Setup) cancel(ctx context.Context, task string) {
	if !database.IsTestMode(ctx) {
		_, _ = s.raiser.Withdraw(ctx, setupID(task), "", "The operator stopped this deployment investigation.")
	}
}

func (s *Setup) Handles(source string) bool {
	return source == od.DecisionRequestedEventType("deployment-manager", setupKind)
}

// Apply only records who took responsibility for the manual work. It cannot
// start a run, change the existing sandbox, issue a grant or approve release.
func (s *Setup) Apply(ctx context.Context, res od.DecisionResolution) (bool, error) {
	task, run := res.Correlation["task_id"], res.Correlation["run_id"]
	if !s.Handles(res.SourceEventType) || uuid.Validate(task) != nil || uuid.Validate(run) != nil {
		return false, nil
	}
	ask, err := s.raiser.Store.Get(ctx, setupID(task))
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	if !ask.Outstanding(now) || ask.Extra["run_id"] != run {
		return true, nil
	}
	answer := setupAnswer(res)
	if answer == "" {
		return true, nil
	}
	ask.State = answer
	ask.ResolvedAt = &now
	ask.ResolvedBy = res.AnsweredBy
	return true, s.raiser.Store.Put(ctx, ask)
}

func setupAnswer(res od.DecisionResolution) string {
	switch res.State {
	case "dismissed", "expired", od.StateWithdrawn:
		return od.PendingStateWithdrawn
	case "answered":
		if res.ByDefault || res.Late || strings.TrimSpace(res.AnsweredBy) == "" || res.AnsweredByIdentityKind != "verified_human" {
			return ""
		}
		switch res.Answer {
		case "take":
			return od.PendingStateApproved
		case "decline":
			return od.PendingStateRejected
		}
	}
	return ""
}
