package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
	"web-console/backends/opencode"
	"web-console/internal/sessionstore"
	"web-console/session"
)

func TestOpenCodeProviderCreditInterruption(t *testing.T) {
	n, sched, _ := newTestNotifier()
	var events []eventbus.DomainEvent
	n.publish = func(_ context.Context, e eventbus.DomainEvent) error { events = append(events, e); return nil }
	n.notice = func(context.Context, string) (string, error) { return "", nil }
	s := &Server{sessionNotifier: n, sessionStore: sessionstore.NewInMemory()}
	w := &OpenCodeWatcher{server: s, claimed: map[string]string{"thread": "chat"}}
	s.opencodeWatcher = &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{w}}
	if err := s.sessionStore.Save(t.Context(), sessionstore.Metadata{ID: "chat", AgentType: sessionstore.AgentOpenCode, AgentSessionID: "thread", Status: sessionstore.StatusLive}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"data":[{"type":"user","id":"ask","text":"provider.quota credit error 402"},{"type":"assistant","id":"fail","time":{"created":12,"completed":13},"finish":"error","model":{"providerID":"openrouter","id":"deepseek/test"},"content":[],"error":{"type":"provider.quota","status":402,"message":"This request would exceed your available credits given your current in-flight requests.","response":{"body":"private"}}},{"type":"idle","outcome":"failed"}]}`))
	}))
	defer srv.Close()
	messages, err := opencode.NewV2HTTPClient(srv.URL, "").SessionMessages(t.Context(), "thread")
	if err != nil || len(messages) != 2 {
		t.Fatal(messages, err)
	}
	w.cacheContextUsage("thread", messages[:1])
	if _, ok := s.openCodeCreditLimit(t.Context(), "chat"); ok {
		t.Fatal("user text interpreted as provider error")
	}
	w.cacheContextUsage("thread", messages)
	w.cacheContextUsage("thread", messages)
	n.observe("chat", session.Activity{State: session.ActivityIdle})
	if len(sched.timers) != 1 {
		t.Fatal("expected a single notice", len(sched.timers))
	}
	sched.last().fire()
	if len(events) != 1 || events[0].Payload["category"] != categoryAgentInterrupted || events[0].Payload["body"] != goalCreditReason {
		t.Fatal(events)
	}
	if p, ok := s.openCodeCreditLimit(t.Context(), "chat"); !ok || p != "openrouter" {
		t.Fatal(p, ok)
	}
	o := goalObservation{ThreadID: "thread", ReplyID: "previous", OutputSequence: 7}
	s.goalOpenCodeUsage(sessionstore.Metadata{}, &o)
	limit, provider := s.sessionCodingLimit(t.Context(), "opencode", "chat", false)
	if !limit.Exhausted(time.Now()) || limitView(limit, provider).BillingURL != "https://openrouter.ai/settings/credits" {
		t.Fatal(limit, provider)
	}
	if _, provider := s.sessionCodingLimit(t.Context(), "opencode", "chat", true); provider != "" {
		t.Fatal("offered direct billing to a Vrooli session")
	}
	if !o.CreditLimited || o.UsagePending {
		t.Fatal(o)
	}
	// A new user turn or newer assistant response ends the old incident.
	messages = append(messages, messages[0])
	w.cacheContextUsage("thread", messages)
	if _, ok := s.openCodeCreditLimit(t.Context(), "chat"); ok {
		t.Fatal("old failure survived new user prompt")
	}
	n.creditTransition("other", "baseline", false)
	if len(sched.timers) != 1 {
		t.Fatal("replayed startup notification")
	}
	n.creditTransition("other", "next", true)
	n.creditTransition("other", "", true)
	sched.last().fire()
	if len(events) != 1 {
		t.Fatal("noticed a resolved interruption")
	}
}

func TestGoalCreditFailureStopsBeforeEvaluation(t *testing.T) {
	f := fixtureGoal(t)
	f.request("start", 0)
	f.o.CreditLimited = true
	f.o.OutputSequence, f.o.Sequence = 7, 7
	f.sweep(t.Context())
	g := f.request("", 0).Goal
	if g.Reason != goalCreditReason || g.Status != "stalled" || len(f.sent) != 1 || time.Since(g.UpdatedAt) > time.Minute {
		t.Fatal(g)
	}
}
