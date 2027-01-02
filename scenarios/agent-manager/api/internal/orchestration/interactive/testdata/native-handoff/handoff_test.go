package interactive

import (
	w "agent-manager/internal/adapters/webconsole"
	"connectrpc.com/connect"
	"context"
	"errors"
	s "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions/sessions_v1connect"
	"net/http/httptest"
	"os"
	"testing"
	"time"
	c "web-console/backends/codex"
)

type bridge struct {
	rpc.UnimplementedSessionsServiceHandler
	o *c.ManagedOwner
}

func (b bridge) Get(ctx context.Context, r *connect.Request[s.GetRequest]) (*connect.Response[s.GetResponse], error) {
	return connect.NewResponse(&s.GetResponse{Session: &s.Session{Id: r.Msg.Id, NativeOwner: b.o.OwnerID(), NativeThreadId: b.o.ThreadID(), ControlMode: "native_capable", LaunchMode: "codex_app_server"}}), nil
}
func (b bridge) ReadNativeThreadState(ctx context.Context, r *connect.Request[s.ReadNativeThreadStateRequest]) (*connect.Response[s.ReadNativeThreadStateResponse], error) {
	states, e := b.o.ReadNativeThreadStates(ctx, r.Msg.ThreadIds)
	if e != nil {
		return nil, e
	}
	v := states[0]
	m := &s.NativeThreadState{ThreadId: v.ThreadID, Status: v.Status, ActiveTurnId: v.ActiveTurnID, GoalAvailable: v.GoalAvailable, HasGoal: v.Goal != nil}
	if v.Goal != nil {
		m.GoalStatus = v.Goal.Status
	}
	return connect.NewResponse(&s.ReadNativeThreadStateResponse{Threads: []*s.NativeThreadState{m}}), nil
}
func (b bridge) DeliverNativePrompt(ctx context.Context, r *connect.Request[s.DeliverNativePromptRequest]) (*connect.Response[s.DeliverNativePromptResponse], error) {
	time.Sleep(5 * time.Millisecond)
	if r.Msg.ExpectedNativeOwner != b.o.OwnerID() {
		return nil, errors.New("wrong owner")
	}
	turn, delivery, e := b.o.DeliverPrompt(ctx, r.Msg.ExpectedThreadId, r.Msg.ExpectedTurnId, r.Msg.Text)
	if e != nil {
		return nil, e
	}
	return connect.NewResponse(&s.DeliverNativePromptResponse{ThreadId: b.o.ThreadID(), TurnId: turn, Delivery: delivery}), nil
}
func TestRealHandoff(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		t.Run(map[bool]string{false: "initial", true: "recovery"}[recovery], func(t *testing.T) { realHandoff(t, recovery) })
	}
}
func realHandoff(t *testing.T, recovery bool) {
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	o, e := c.StartManagedWithEnv(ctx, os.Getenv("HANDOFF_CODEX"), "test-owner", "test", "1", home, []string{"HOME=" + home, "CODEX_HOME=" + home, "PATH=" + os.Getenv("PATH"), "OPENAI_BASE_URL=http://127.0.0.1:1/v1"}, "app-server", "--stdio", "-c", `model="gpt-6-luna"`, "-c", `approval_policy="never"`, "-c", `sandbox_mode="read-only"`)
	if e != nil {
		t.Fatal(e)
	}
	defer o.Close()
	id := o.ThreadID()
	_, handler := rpc.NewSessionsServiceHandler(bridge{o: o})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := w.NewClient(server.URL, server.Client())
	info, e := client.GetSession(ctx, "session")
	if e != nil {
		t.Fatal(e)
	}
	if recovery {
		state, err := client.ObserveNativeAgent(ctx, info.ID, id)
		if err != nil || !carryRecoveredGoal(LaunchParams{FreshRecovery: true, NativeGoalOrigin: w.NativeGoalAutomatic, PromptCarriedFallback: "Report ready"}, state) {
			t.Fatalf("empty goal check %+v %v", state, err)
		}
	} else {
		_, e = o.SetGoal(ctx, id, "Report ready", "active", c.GoalOriginUserDirected, nil)
		if e != nil {
			t.Fatal(e)
		}
		state, e := client.ObserveNativeAgent(ctx, info.ID, id)
		if e != nil {
			t.Fatal(e)
		}
		if e = awaitGoalTurn(ctx, client, info, state); e != nil {
			t.Fatal(e)
		}
	}
	receipt, e := client.SendPromptForNativeOwner(ctx, info.ID, id, info.NativeOwner, "Report ready", "agent-manager:run-fixture")
	if e != nil || !receipt.Verified {
		t.Fatal("unverified delivery", e)
	}
}
