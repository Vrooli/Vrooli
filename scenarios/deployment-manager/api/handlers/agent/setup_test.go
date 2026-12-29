package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"deployment-manager/internal/releasedecision"
	"deployment-manager/internal/testutil"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/eventbus"
	od "github.com/vrooli/api-core/operatordecision"
)

type inbox struct {
	events      []eventbus.DomainEvent
	unavailable bool
}

func (i *inbox) PublishDomainEvent(_ context.Context, event eventbus.DomainEvent) error {
	if i.unavailable {
		return errors.New("offline")
	}
	i.events = append(i.events, event)
	return nil
}

func TestSetupReviewCannotExpandAgentAuthority(t *testing.T) {
	ctx := t.Context()
	db := testutil.OpenSQLite(t)
	if _, err := db.Exec(releasedecision.Schema()); err != nil {
		t.Fatal(err)
	}
	store := releasedecision.NewSQLStore(db)
	i := new(inbox)
	s := NewSetup(store, i)
	task, run := uuid.NewString(), uuid.NewString()
	p := plan{App: "web-console", Subject: "Google Play", Issues: []string{"Google Play · Enrollment · sensitive project details"}, Minutes: 7,
		setupRequest: setupRequest{Requests: []string{"browser", "mail", "account", "key", "fee"}, Reviewed: 2501, Limit: 2800}}
	if !p.valid() {
		t.Fatal("rejected valid handoff")
	}
	original, req := p.build(task, "owner")
	if strings.Contains(req.GetPrompt(), "2501") || strings.Contains(req.GetPrompt(), "setup_requests") || len(req.RequestedScopes.Scopes) != 0 || req.InlineConfig.Features.EnableBrowser || req.InlineConfig.SandboxConfig.WritePolicy == nil || len(req.InlineConfig.SandboxConfig.WritePolicy.Paths) > 0 {
		t.Fatal("manual steps escaped into run")
	}
	for range 2 {
		receipt := s.status(ctx, task, run, p)
		if receipt == nil || receipt.Status != "requested" || len(receipt.Granted) != 0 || receipt.Authorized != 0 {
			t.Fatalf("request %+v", receipt)
		}
	}
	if len(i.events) != 1 || !s.Handles(i.events[0].EventType) || !strings.Contains(i.events[0].Payload["question"].(string), "$25.01") {
		t.Fatalf("inbox %+v", i.events)
	}
	question := i.events[0].Payload["question"].(string)
	if !strings.Contains(question, "Google Play") || strings.Contains(question, "sensitive project details") {
		t.Fatal(question)
	}
	if releases, err := store.PendingAsks(ctx); err != nil || len(releases) != 0 {
		t.Fatal("release reconciler could see manual handoff", err)
	}
	p.Limit = 2700
	changed, _ := p.build(task, "owner")
	if original.Description == changed.Description {
		t.Fatal("changed ceiling could reuse task")
	}
	res := od.DecisionResolution{SourceEventType: i.events[0].EventType, State: "answered", Answer: "take", AnsweredBy: "a person", AnsweredByIdentityKind: "verified_human", Correlation: map[string]string{"task_id": task, "run_id": run}}
	unverified := res
	unverified.AnsweredByIdentityKind = "unknown"
	if _, err := s.Apply(ctx, unverified); err != nil {
		t.Fatal(err)
	}
	if got := s.status(ctx, task, run, plan{}); got.Status != "requested" {
		t.Fatal("unverified answer affected pending request")
	}
	if ok, err := s.Apply(ctx, res); !ok || err != nil {
		t.Fatal(err)
	}
	res.Answer = "decline"
	if _, err := s.Apply(ctx, res); err != nil {
		t.Fatal(err)
	}
	receipt := s.status(ctx, task, run, plan{})
	if receipt.Status != "accepted" || receipt.Limit != 2800 || len(receipt.Granted) != 0 || receipt.Authorized != 0 {
		t.Fatalf("unexpected handoff %+v", receipt)
	}
	i.unavailable = true
	task = uuid.NewString()
	if got := s.status(ctx, task, run, p); got == nil || got.Status != "manual" {
		t.Fatalf("missing manual fallback %+v", got)
	}
	i.unavailable = false
	if got := s.status(ctx, task, run, p); got.Status != "requested" {
		t.Fatal("recovery failed")
	}
	s.cancel(ctx, task)
	if got := s.status(ctx, task, run, plan{}); got.Status != "closed" {
		t.Fatalf("open request after cancellation %+v", got)
	}
}

func TestRejectAmbiguousSetup(t *testing.T) {
	for _, q := range []setupRequest{
		{Requests: []string{"unknown"}},
		{Requests: []string{"browser", "browser"}},
		{Requests: []string{"fee"}},
		{Requests: []string{"fee"}, Reviewed: -1, Limit: 2},
		{Requests: []string{"fee"}, Reviewed: 2001, Limit: 2000},
		{Requests: []string{"fee"}, Reviewed: 1, Limit: 9007199254740992},
		{Requests: []string{"account"}, Reviewed: 100, Limit: 100},
	} {
		if q.valid() {
			t.Fatalf("accepted %+v", q)
		}
	}
}
