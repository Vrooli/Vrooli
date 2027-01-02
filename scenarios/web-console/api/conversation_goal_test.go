package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"web-console/backends/opencode"

	"github.com/gorilla/mux"
)

type goalFixture struct {
	*conversationGoals
	t    *testing.T
	o    goalObservation
	sent []string
}

func fixtureGoal(t *testing.T) *goalFixture {
	t.Helper()
	db := setupTestDB(t)
	if _, err := db.Exec("INSERT INTO sessions(id) VALUES('chat')"); err != nil {
		t.Fatal(err)
	}
	f := &goalFixture{t: t, o: goalObservation{Managed: true, Idle: true, Binding: "chat/thread", Sequence: 5}}
	f.conversationGoals = &conversationGoals{db: db, observe: func(ctx context.Context, id string) (goalObservation, error) {
		if id != "chat" {
			return goalObservation{}, errors.New("wrong id")
		}
		return f.o, nil
	}, send: func(ctx context.Context, id string, o goalObservation, msg string) error {
		if id != "chat" || o.Binding != "chat/thread" || o.Sequence != f.o.Sequence || !f.o.Idle {
			return errors.New("wrong target")
		}
		f.sent = append(f.sent, msg)
		return nil
	}, decide: func(ctx context.Context, in goalDecisionInput) (goalDecision, error) {
		if in.Initial {
			return goalDecision{Prompt: in.Objective + in.Steering, Status: "running", Action: "start"}, nil
		}
		if in.Output == "done" {
			return goalDecision{Status: "stalled", Reason: "pending_verification"}, nil
		}
		return goalDecision{Status: "running", Action: "continue", Prompt: "next"}, nil
	}}
	return f
}
func (f *goalFixture) request(action string, rev int64) goalState {
	f.t.Helper()
	v, err := f.process(context.Background(), "chat", goalRequest{Action: action, Revision: rev, Mode: "managed", Objective: "ship", Message: "check docs"}, false)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}
func TestConversationGoalLifecycle(t *testing.T) {
	f := fixtureGoal(t)
	ctx := context.Background()
	v := f.request("start", 0)
	if len(f.sent) != 1 || v.Goal.Turns != 1 {
		t.Fatal(v)
	}
	f.o.Sequence, f.o.OutputSequence, f.o.Output, f.o.Idle = 7, 7, "progress", false
	f.sweep(ctx)
	v = f.request("pause", v.Revision)
	f.o.Idle = true
	f.sweep(ctx)
	if len(f.sent) != 1 {
		t.Fatal(f.sent)
	}
	v = f.request("resume", v.Revision)
	f.sweep(ctx)
	f.sweep(ctx)
	if len(f.sent) != 2 || f.sent[1] != "next" {
		t.Fatal(f.sent)
	}
	if _, err := f.process(ctx, "chat", goalRequest{Action: "stop", Revision: v.Revision}, false); !errors.Is(err, errGoalConflict) {
		t.Fatal(err)
	}
	f.o.Output, f.o.Sequence, f.o.OutputSequence = "done", 10, 10
	f.sweep(ctx)
	v = f.request("", 0)
	if v.Goal.Status != "stalled" || v.Goal.Checks[0].Verified {
		t.Fatal(v.Goal)
	}
	v = f.request("guide", v.Revision)
	if !strings.Contains(f.sent[2], "check docs") {
		t.Fatal(f.sent)
	}
	f.o.Sequence, f.o.OutputSequence = 12, 12
	f.sweep(ctx)
	v = f.request("", 0)
	v = f.request("complete", v.Revision)
	if !v.Goal.Checks[0].Verified || v.Goal.Status != "completed" {
		t.Fatal(v.Goal)
	}
	v = f.request("start", v.Revision)
	f.request("stop", v.Revision)
	f.o.Sequence, f.o.OutputSequence = 15, 15
	f.sweep(ctx)
	if len(f.sent) != 4 {
		t.Fatal(f.sent)
	}
}
func TestConversationGoalInterruptedDispatch(t *testing.T) {
	f := fixtureGoal(t)
	ctx := context.Background()
	f.request("start", 0)
	r, err := f.load(ctx, "chat")
	if err != nil {
		t.Fatal(err)
	}
	r.Intent = "continue"
	if err := f.save(ctx, "chat", &r); err != nil {
		t.Fatal(err)
	}
	restarted := conversationGoals{db: f.db, observe: f.observe}
	restarted.sweep(ctx)
	v := f.request("", 0)
	if v.Goal.Status != "stalled" || len(f.sent) != 1 {
		t.Fatal(v)
	}
	f.o.Binding = "new"
	if _, err := f.process(ctx, "chat", goalRequest{Action: "resume", Revision: v.Revision}, false); err == nil {
		t.Fatal("resumed into another thread")
	}
}
func TestConversationGoalRESTConcurrentStart(t *testing.T) {
	f := fixtureGoal(t)
	srv := &Server{goals: f.conversationGoals}
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/sessions/{id}/goal", srv.handleConversationGoal)
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/sessions/chat/goal", strings.NewReader(`{"action":"start","revision":0,"mode":"managed","objective":"hello"}`)))
			codes <- w.Code
		}()
	}
	wg.Wait()
	if len(f.sent) != 1 || <-codes+<-codes != 609 {
		t.Fatal(f.sent)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/sessions/chat/goal", nil))
	var v goalState
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Goal == nil || v.Goal.Objective != "hello" || strings.Contains(w.Body.String(), "chat/thread") {
		t.Fatal(w.Body.String())
	}
}
func TestConversationGoalNative(t *testing.T) {
	f := fixtureGoal(t)
	f.o.Builtin = true
	f.o.NativeObjective, f.o.NativeStatus = "existing", "running"
	f.native = func(_ context.Context, _ string, _ goalObservation, action, objective string) error {
		f.o.NativeStatus = "paused"
		return nil
	}
	v := f.request("", 0)
	if v.Goal.Mode != "builtin" {
		t.Fatal(v)
	}
	f.request("stop", v.Revision)
	if f.request("", 0).Goal.Status != "stopped" {
		t.Fatal("provider pause resurrected stopped goal")
	}
}
func TestConversationGoalDecisionTransport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in goalDecisionInput
		if r.URL.Path != "/api/v1/goals/decide" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Objective != "goal" {
			t.Error("bad request")
		}
		w.Write([]byte(`{"status":"running","action":"start","prompt":"goal"}`))
	}))
	defer server.Close()
	d, err := requestGoalDecision(context.Background(), server.URL, goalDecisionInput{Objective: "goal", Initial: true})
	if err != nil || d.Prompt != "goal" {
		t.Fatal(err, d)
	}
	if _, err = requestGoalDecision(context.Background(), "http://example.com", goalDecisionInput{}); err == nil {
		t.Fatal("remote URL accepted")
	}
}

func TestFirstGoalRequiresMatchingNativeInput(t *testing.T) {
	for _, match := range []bool{true, false} {
		f := fixtureGoal(t)
		f.o.InitialBinding = f.o.Binding
		f.o.Sequence = 0
		f.request("start", 0)
		f.o.Binding = "chat/new"
		f.o.ThreadID = "new"
		f.o.OutputSequence = 2
		f.o.Output = "progress"
		tick := func() goalState {
			v, err := f.process(t.Context(), "chat", goalRequest{}, true)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		if tick().Goal.Status != "running" || len(f.sent) != 1 {
			t.Fatal("advanced before native input")
		}
		f.o.UserDigest = goalPromptDigest("different")
		if match {
			f.o.UserDigest = goalPromptDigest("ship")
		}
		f.o.Idle = false
		v := tick()
		r, err := f.load(t.Context(), "chat")
		if err != nil || (r.Binding == "chat/new") != match || (v.Goal.Status == "running") != match || len(f.sent) != 1 {
			t.Fatalf("match=%v record=%+v err=%v", match, r, err)
		}
	}
}

func TestGoalReconnectAcrossRestart(t *testing.T) {
	for _, outcome := range []string{"recover", "changed", "timeout", "pause"} {
		t.Run(outcome, func(t *testing.T) {
			f := fixtureGoal(t)
			ctx := context.Background()
			f.request("start", 0)
			observe := f.observe
			f.observe = func(context.Context, string) (goalObservation, error) {
				return goalObservation{}, errors.New("watcher offline")
			}
			f.sweep(ctx)
			restarted := &conversationGoals{db: f.db, observe: f.observe, send: f.send, decide: f.decide}
			restarted.sweep(ctx)
			r, err := restarted.load(ctx, "chat")
			if err != nil || !r.Reconnecting || len(f.sent) != 1 || r.Revision != 3 {
				t.Fatal(r, err, f.sent)
			}
			f.o.Output, f.o.Sequence, f.o.OutputSequence = "progress", 7, 7
			want, count := "stalled", 1
			switch outcome {
			case "timeout":
				r.Goal.UpdatedAt = time.Now().Add(-3 * time.Minute)
				if err := restarted.save(ctx, "chat", &r); err != nil {
					t.Fatal(err)
				}
			case "changed":
				f.o.Binding = "other"
				restarted.observe = observe
			case "pause":
				f.request("pause", r.Revision)
				restarted.observe = observe
				want = "paused"
			case "recover":
				restarted.observe = observe
				want, count = "running", 2
			}
			restarted.sweep(ctx)
			restarted.sweep(ctx)
			r, err = restarted.load(ctx, "chat")
			if err != nil || r.Goal.Status != want || r.Reconnecting || len(f.sent) != count {
				t.Fatal(r.Goal, err, f.sent)
			}
		})
	}
}

func TestGoalRecoverVisibleContinuation(t *testing.T) {
	const line = "GOAL-STATUS: continue - finish replacing remaining routing branches."
	events := []opencode.Emission{{Role: "user", Text: "ship"}, {Role: "assistant", Text: "Major slice delivered. Remaining direction\n" + line}}
	if !goalThreadEvidence(events, goalPromptDigest("ship"), line) || goalThreadEvidence(events, goalPromptDigest("other"), line) || goalThreadEvidence(events, goalPromptDigest("ship"), "different") || goalThreadEvidence(append(events, events[0]), goalPromptDigest("ship"), line) {
		t.Fatal("wrong thread evidence")
	}
	f := fixtureGoal(t)
	ctx := context.Background()
	f.o.InitialBinding = "chat"
	f.o.ThreadID = "thread"
	f.request("start", 0)
	r, _ := f.load(ctx, "chat")
	r.note("stalled", "Needs review", "Missing reply")
	if err := f.save(ctx, "chat", &r); err != nil {
		t.Fatal(err)
	}
	if _, err := f.process(ctx, "chat", goalRequest{Revision: r.Revision, Action: "complete"}, false); err == nil {
		t.Fatal("completed without claim")
	}
	f.recoverThread = func(_ context.Context, _ string, _ goalObservation, digest string, _ time.Time) string {
		if digest != goalPromptDigest("ship") {
			t.Fatal("wrong prompt")
		}
		return "new"
	}
	f.request("recover", r.Revision)
	f.sweep(ctx)
	if len(f.sent) != 1 {
		t.Fatal("resent goal")
	}
	f.o.ThreadID, f.o.Binding, f.o.UserDigest = "new", "chat/new", goalPromptDigest("ship")
	f.send = func(_ context.Context, id string, o goalObservation, msg string) error {
		if id != "chat" || o.Binding != "chat/new" {
			t.Fatal("wrong recovered target")
		}
		f.sent = append(f.sent, msg)
		return nil
	}
	f.o.Output, f.o.Sequence, f.o.OutputSequence = line, 7, 7
	f.sweep(ctx)
	if len(f.sent) != 2 || f.sent[1] != "next" {
		t.Fatal(f.sent)
	}
}

func TestGoalOpenCodeNativeTurnEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session/ses_a/message":
			w.Write([]byte(`{"data":[
 {"type":"assistant","id":"old","time":{"completed":1},"tokens":{"output":999},"content":[{"type":"tool","name":"read","state":{"status":"completed"}}]},
 {"type":"user","id":"u","time":{"created":1},"text":"next"},
 {"type":"assistant","id":"work","time":{"completed":2},"tokens":{"output":18,"reasoning":2},"content":[{"type":"tool","name":"bash","state":{"status":"completed","metadata":{"exit":1}}},{"type":"tool","name":"read","state":{"status":"error"}},{"type":"tool","name":"bash","state":{"status":"completed","metadata":{"exit":0}}}]},
 {"type":"assistant","id":"reply","model":{"providerID":"router","id":"p/m"},"time":{"completed":3},"tokens":{"input":500,"cache":{"read":100},"output":5},"content":[{"type":"text","text":"done"}]}]}`))
		case "/api/session/ses_a/compact":
			if r.Method != "POST" {
				t.Error(r.Method)
			}
			w.Write([]byte(`{"data":{"id":"compact","type":"compaction","sessionID":"ses_a"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := opencode.NewV2HTTPClient(server.URL, "")
	messages, err := c.SessionMessages(t.Context(), "ses_a")
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := opencode.Normalize(messages, opencode.Cursor{}); len(out) != 2 || out[1].Text != "done" {
		t.Fatal(out)
	}
	w := &OpenCodeWatcher{}
	w.cacheContextUsage("ses_a", messages)
	u, ok := w.ContextUsage("ses_a")
	if !ok || u.Tools != 1 || u.ReplyID != "reply" || u.Output != 25 || u.Context != 605 || u.Model != "router/p/m" {
		t.Fatal(u)
	}
	if request, err := c.QueueCompaction(t.Context(), "ses_a"); err != nil || request != "compact" {
		t.Fatal(err)
	}
}

func TestGoalDecisionHistorySurvivesSweep(t *testing.T) {
	f := fixtureGoal(t)
	f.request("start", 0)
	f.o.OutputTokens, f.o.ContextTokens, f.o.ContextLimit = 20, 600, 1000
	f.o.ReplyID = "reply"
	f.compact = func(ctx context.Context, id string, o goalObservation, request string) (string, error) {
		if request == "" {
			return "compaction", nil
		}
		if request != "compaction" {
			t.Fatal(request)
		}
		return "completed", nil
	}
	f.decide = func(ctx context.Context, in goalDecisionInput) (goalDecision, error) {
		if in.OutputTokens != 20 || in.ContextTokens != 600 || in.ContextLimit != 1000 || in.Repaired != (in.Turn > 0) || in.IdleRetry != (in.Turn == 2) {
			t.Fatalf("%+v", in)
		}
		if in.Turn == 0 {
			return goalDecision{Status: "running", Action: "verify", Prompt: "check"}, nil
		}
		return goalDecision{Status: "running", Action: "continue", IdleRetry: true, Compact: true, Prompt: "next"}, nil
	}
	f.send = func(ctx context.Context, id string, o goalObservation, msg string) error {
		if o.Compact != (msg == "next") {
			t.Fatal(o)
		}
		f.sent = append(f.sent, msg)
		return nil
	}
	for i := int64(6); i <= 8; i++ {
		f.o.Sequence, f.o.OutputSequence, f.o.Output = i, i, "working"
		f.sweep(t.Context())
		if i > 6 {
			if len(f.sent) != int(i-5) {
				t.Fatal("delivered before confirmation")
			}
			f.sweep(t.Context())
		}
	}
	if len(f.sent) != 4 {
		t.Fatal(f.sent)
	}
}

func TestManagedGoalWaitsForIndexAfterLongTurn(t *testing.T) {
	ctx := context.Background()
	f := fixtureGoal(t)
	f.request("start", 0)
	r, err := f.load(ctx, "chat")
	if err != nil {
		t.Fatal(err)
	}
	r.Goal.UpdatedAt = time.Now().Add(-7 * time.Minute)
	if err = f.save(ctx, "chat", &r); err != nil {
		t.Fatal(err)
	}
	f.o.Sequence = 6
	f.sweep(ctx)
	r, err = f.load(ctx, "chat")
	if err != nil || r.Goal.Status != "running" || r.AwaitingReplySince.IsZero() || len(f.sent) != 1 {
		t.Fatalf("premature stall or replay: %+v %v", r, err)
	}
	f.o.Sequence, f.o.OutputSequence, f.o.Output = 7, 7, "progress"
	f.sweep(ctx)
	r, err = f.load(ctx, "chat")
	if err != nil || !r.AwaitingReplySince.IsZero() || len(f.sent) != 2 {
		t.Fatalf("late reply not consumed once: %+v %v", r, err)
	}
	f.sweep(ctx)
	r, err = f.load(ctx, "chat")
	if err != nil {
		t.Fatal(err)
	}
	r.AwaitingReplySince = time.Now().Add(-3 * time.Minute)
	if err = f.save(ctx, "chat", &r); err != nil {
		t.Fatal(err)
	}
	f.sweep(ctx)
	if v := f.request("", 0); v.Goal.Status != "stalled" || len(f.sent) != 2 {
		t.Fatal(v)
	}
}

func TestGoalCompactionRequiresExactCompletion(t *testing.T) {
	for _, tc := range []struct {
		status  string
		changed bool
		want    string
	}{
		{"failed", false, "stalled"}, {"running", false, "running"}, {"completed", true, "stalled"}, {"completed", false, "running"},
	} {
		f := fixtureGoal(t)
		f.request("start", 0)
		f.o.Sequence, f.o.OutputSequence, f.o.ReplyID, f.o.Output = 7, 7, "message", "continue"
		f.decide = func(context.Context, goalDecisionInput) (goalDecision, error) {
			return goalDecision{Status: "running", Action: "continue", Prompt: "anchored", Compact: true}, nil
		}
		count := 0
		f.compact = func(ctx context.Context, id string, o goalObservation, req string) (string, error) {
			if req == "" {
				count++
				return "exact", nil
			}
			if req != "exact" {
				t.Fatal(req)
			}
			return tc.status, nil
		}
		f.sweep(t.Context())
		if len(f.sent) != 1 {
			t.Fatal("follow-up crossed admission early")
		}
		if tc.changed {
			f.o.InputRevision++
		}
		f.sweep(t.Context())
		r, err := f.load(t.Context(), "chat")
		if err != nil || r.Goal.Status != tc.want || count != 1 || (len(f.sent) == 2) != (tc.status == "completed" && !tc.changed) {
			t.Fatalf("%+v %v %+v %v", tc, err, r.Goal, f.sent)
		}
	}
}

func TestGoalGuideCompactsWithLatestSteering(t *testing.T) {
	f := fixtureGoal(t)
	v := f.request("start", 0)
	f.o.ReplyID = "reply"
	f.o.Sequence, f.o.OutputSequence, f.o.Output = 6, 6, "result"
	f.o.ContextTokens, f.o.ContextLimit = 440, 1000
	f.decide = func(ctx context.Context, in goalDecisionInput) (goalDecision, error) {
		if in.Steering != "check docs" || in.Output != "result" || in.ContextTokens != 440 || in.ContextLimit != 1000 {
			t.Fatalf("missing steering or context: %+v", in)
		}
		return goalDecision{Status: "running", Action: "start", Prompt: "ship and check docs", Compact: true}, nil
	}
	f.compact = func(ctx context.Context, id string, o goalObservation, request string) (string, error) {
		if request == "" {
			return "summary", nil
		}
		if request != "summary" {
			t.Fatalf("unexpected compaction %s", request)
		}
		return "completed", nil
	}
	v = f.request("guide", v.Revision)
	if _, err := f.process(t.Context(), "chat", goalRequest{Action: "guide", Revision: v.Revision, Message: "another"}, false); err == nil {
		t.Fatal("second guide replaced a pending summary")
	}
	if len(f.sent) != 1 {
		t.Fatal("guidance sent before compaction")
	}
	f.sweep(t.Context())
	r, err := f.load(t.Context(), "chat")
	if err != nil || r.Steering != "check docs" || len(f.sent) != 2 || f.sent[1] != "ship and check docs" || r.Compaction != nil {
		t.Fatalf("%+v %v %v", r, f.sent, err)
	}
}

func TestGoalWaitsForMatchingUsageBeforeEvaluating(t *testing.T) {
	f := fixtureGoal(t)
	f.request("start", 0)
	f.o.Sequence, f.o.OutputSequence, f.o.Output, f.o.ReplyID = 9, 9, "progress", "reply"
	f.o.UsagePending = true
	f.sweep(t.Context())
	r, err := f.load(t.Context(), "chat")
	if err != nil || r.AwaitingReplySince.IsZero() || len(f.sent) != 1 {
		t.Fatalf("premature follow-up: %+v %v", r, err)
	}
	if _, err := f.process(t.Context(), "chat", goalRequest{Action: "guide", Revision: r.Revision, Message: "guide"}, false); err == nil {
		t.Fatal("guide bypassed missing usage")
	}
	f.o.UsagePending = false
	f.o.ContextTokens, f.o.ContextLimit = 350, 1000
	f.decide = func(_ context.Context, in goalDecisionInput) (goalDecision, error) {
		if in.ContextTokens != 350 {
			t.Fatal("stale usage")
		}
		return goalDecision{Status: "running", Compact: true, Action: "continue", Prompt: "next"}, nil
	}
	f.compact = func(context.Context, string, goalObservation, string) (string, error) { return "request", nil }
	f.sweep(t.Context())
	r, err = f.load(t.Context(), "chat")
	if err != nil || r.Compaction == nil || len(f.sent) != 1 {
		t.Fatalf("did not await compaction: %+v %v", r, err)
	}
}
