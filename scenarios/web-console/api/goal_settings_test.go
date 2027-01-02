package main

import (
	"context"
	"errors"
	"github.com/vrooli/api-core/identity"
	"strings"
	"testing"
)

func goalOwnerTest(ctx context.Context) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{Verified: true, Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Subject: "owner"})
}

func TestGoalUpdateWhileWorking(t *testing.T) {
	ctx := goalOwnerTest(t.Context())
	f := fixtureGoal(t)
	v := f.request("start", 0)
	f.o.Idle = false
	f.o.Sequence, f.o.OutputSequence, f.o.Output = 7, 7, "update"
	edit := goalRequest{Action: "edit", Revision: v.Revision, Objective: "improve", Checklist: []goalItem{{"verify", false}, {"review", true}}}
	v, err := f.process(ctx, "chat", edit, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.process(ctx, "chat", edit, false); !errors.Is(err, errGoalConflict) {
		t.Fatal(err)
	}
	limit, pct := 11, 48
	v, err = f.process(ctx, "chat", goalRequest{Action: "configure", Revision: v.Revision, Settings: &goalSettings{MaxFollowUps: &limit, CompactPercent: &pct, Guidance: "Record proof", Reference: "https://example.org/chat"}}, false)
	if err != nil || v.Goal.Turns != 1 {
		t.Fatal(v, err)
	}
	f.sweep(ctx)
	if len(f.sent) != 1 {
		t.Fatal("interrupted current work")
	}
	f.o.Idle = true
	f.decide = func(_ context.Context, in goalDecisionInput) (goalDecision, error) {
		if !in.RefreshObjective || *in.MaxFollowUps != 11 || *in.CompactPercent != 48 {
			t.Fatal(in)
		}
		for _, s := range []string{"improve", "[ ] verify", "[x] review", "Record proof", "https://example.org/chat"} {
			if !strings.Contains(in.Objective, s) {
				t.Fatal(s, in)
			}
		}
		return goalDecision{Action: "continue", Status: "running", Prompt: in.Objective}, nil
	}
	f.sweep(ctx)
	r, err := f.load(ctx, "chat")
	if err != nil || r.RefreshObjective || len(f.sent) != 2 || !strings.Contains(f.sent[1], "verify") {
		t.Fatal(r, err, f.sent)
	}
}

func TestGoalLinkDecisions(t *testing.T) {
	for _, action := range []string{"parallel", "transfer", "suggest", "dismiss", "sensitive", "failure"} {
		t.Run(action, func(t *testing.T) {
			f := fixtureGoal(t)
			ctx := goalOwnerTest(t.Context())
			v := f.request("start", 0)
			a := action
			if a == "dismiss" {
				a = "suggest"
			}
			if a == "sensitive" || a == "failure" {
				a = "parallel"
			}
			rule := goalRule{ID: "test", Trigger: "tool", Agent: "opencode", Enabled: true, Action: a, Guidance: "Return evidence"}
			f.validateLink = func(context.Context, string, goalRule) error { return nil }
			v, err := f.process(ctx, "chat", goalRequest{Action: "configure", Revision: v.Revision, Settings: &goalSettings{Rules: []goalRule{rule, {ID: "extra", Trigger: "service", Action: "suggest", Enabled: true, Agent: "codex"}}}}, false)
			if err != nil || len(v.Goal.Settings.Rules) != 2 {
				t.Fatal(v, err)
			}
			if action == "transfer" {
				if _, err := f.db.ExecContext(ctx, "INSERT INTO sessions(id) VALUES('child')"); err != nil {
					t.Fatal(err)
				}
				f.childBinding = func(context.Context, string, string) (string, error) { return "child/new", nil }
			}
			count := 0
			f.launchLink = func(ctx context.Context, id string, r goalRule, prompt string) (string, error) {
				count++
				if ctx.Value(goalLinkOwnerKey{}) != "owner" || id != "chat" || r.ID != "test" || !strings.Contains(prompt, "Return evidence") || !strings.Contains(prompt, "restore renderer") {
					t.Fatal(id, r, prompt)
				}
				stored, e := f.load(ctx, id)
				if e != nil || stored.Intent != "branch" || stored.Goal.Links[0].Status != "starting" {
					t.Fatal(stored, e)
				}
				if action == "failure" {
					return "child", errors.New("lost response")
				}
				return "child", nil
			}
			f.o.Sequence, f.o.OutputSequence, f.o.Output = 6, 6, "first"
			f.sweep(ctx)
			f.o.Sequence, f.o.OutputSequence, f.o.Output = 7, 7, "GOAL-BLOCKER: tool - restore renderer\nGOAL-STATUS: continue - independent work"
			if action == "sensitive" {
				f.o.Output = "Permission required\n" + f.o.Output
			}
			f.sweep(ctx)
			v = f.request("", 0)
			if action == "sensitive" {
				if len(v.Goal.Links) != 0 || count != 0 {
					t.Fatal(v)
				}
				return
			}
			if len(v.Goal.Links) != 1 {
				t.Fatal(v.Goal)
			}
			if a == "suggest" {
				if count != 0 {
					t.Fatal("suggestion auto-launched")
				}
				command := "branch"
				if action == "dismiss" {
					command = "dismiss"
				}
				q := goalRequest{Action: command, LinkID: v.Goal.Links[0].ID, Revision: v.Revision}
				if _, err = f.process(t.Context(), "chat", q, false); err == nil {
					t.Fatal("missing owner permitted")
				}
				v, err = f.process(ctx, "chat", q, false)
				if err != nil {
					t.Fatal(err)
				}
				if action == "dismiss" {
					if v.Goal.Links[0].Status != "dismissed" || count != 0 {
						t.Fatal(v)
					}
					return
				}
			}
			f.sweep(ctx)
			f.sweep(ctx)
			v = f.request("", 0)
			if count != 1 || v.Goal.Links[0].SessionID != "child" {
				t.Fatal(v, count)
			}
			if action == "transfer" {
				child, err := f.load(ctx, "child")
				if err != nil || child.FirstPromptDigest == "" || child.Goal.ParentID != "chat" || child.Goal.Turns != 3 || len(child.Goal.Settings.Rules) != 0 {
					t.Fatal(child, err)
				}
			}
			if action == "transfer" && (v.Goal.Status != "paused" || len(f.sent) != 2) {
				t.Fatal(v, f.sent)
			}
			if action == "parallel" && (v.Goal.Status != "running" || len(f.sent) != 3) {
				t.Fatal(v, f.sent)
			}
			if action == "failure" && (v.Goal.Status != "stalled" || len(f.sent) != 2) {
				t.Fatal(v, f.sent)
			}
		})
	}
}

func TestGoalSettingsRejectInvalidConfiguration(t *testing.T) {
	bad := 0
	rule := goalRule{ID: "one", Trigger: "conflict", Enabled: true, Agent: "codex", Action: "parallel"}
	other := rule
	other.ID = "two"
	for _, s := range []goalSettings{{CompactPercent: &bad}, {MaxFollowUps: &bad}, {Reference: "file:///tmp"}, {Reference: "https://user:pass@example.com"}, {Rules: []goalRule{rule, other}}, {Rules: []goalRule{rule, rule}}} {
		if s.validate() == nil {
			t.Fatal(s)
		}
	}
}

func TestGoalEditAfterCompactionStarted(t *testing.T) {
	f := fixtureGoal(t)
	f.request("start", 0)
	f.o.Sequence, f.o.OutputSequence, f.o.ReplyID, f.o.Output = 6, 6, "reply", "update"
	f.decide = func(_ context.Context, in goalDecisionInput) (goalDecision, error) {
		return goalDecision{Status: "running", Action: "continue", Prompt: in.Objective, Compact: !in.Initial}, nil
	}
	calls := 0
	f.compact = func(_ context.Context, _ string, _ goalObservation, request string) (string, error) {
		if request == "" {
			calls++
			return "summary", nil
		}
		return "completed", nil
	}
	f.sweep(t.Context())
	v := f.request("", 0)
	_, err := f.process(t.Context(), "chat", goalRequest{Action: "edit", Revision: v.Revision, Objective: "new work"}, false)
	if err != nil || len(f.sent) != 1 {
		t.Fatal(f.sent, err)
	}
	f.sweep(t.Context())
	if len(f.sent) != 2 || f.sent[1] != "new work" || calls != 1 {
		t.Fatal(f.sent, calls)
	}
}
