package wiring

import (
	"encoding/json"
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"

	"agent-manager/internal/orchestration"
)

func TestAttachedGoalDecision(t *testing.T) {
	h := mux.NewRouter()
	SetupRoutes(h, RouteDependencies{})
	for _, tc := range []struct{ name, extra, action, contains string }{
		{"initial", `,"initial":true`, "start", "ship"},
		{"plain done", `,"output":"done"`, "continue", "no status line"},
		{"unknown exhausted", `,"output":"done","previousOutput":"done","turn":1`, "stop", "no_verdict"},
		{"blocked", `,"output":"GOAL-STATUS: blocked - choose host"`, "stop", "choose host"},
		{"bare blocker", `,"output":"GOAL-STATUS: blocked"`, "continue", "no status line"},
		{"budget", `,"turn":40,"output":"GOAL-STATUS: continue"`, "stop", "budget"},
		{"repair", `,"output":"GOAL-STATUS: achieved"`, "verify", "reproducible evidence"},
		{"claim", `,"output":"GOAL-STATUS: achieved","tools":1`, "stop", "pending_verification"},
		{"repeat claim", `,"turn":1,"output":"GOAL-STATUS: achieved","previousOutput":"GOAL-STATUS: achieved"`, "stop", "pending_verification"},
		{"repeat step", `,"turn":1,"output":"GOAL-STATUS: continue - wait","previousOutput":"GOAL-STATUS: continue - wait"`, "continue", "repeated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/v1/goals/decide", strings.NewReader(`{"objective":"ship"`+tc.extra+`}`))
			r.RemoteAddr = "127.0.0.1:5555"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			var got orchestration.AttachedGoalDecision
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Action != tc.action || !strings.Contains(got.Prompt+got.Reason, tc.contains) {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
			if tc.action == "stop" {
				if got.Status != "stalled" || got.Prompt != "" {
					t.Fatal(got)
				}
			} else if got.Status != "running" || !strings.Contains(got.Prompt, "ship") || !strings.Contains(got.Prompt, orchestration.GoalMarkerInstruction) {
				t.Fatal(got)
			}
		})
	}
	for _, tc := range []struct {
		peer, body string
		want       int
	}{
		{"192.0.2.10:5555", `{"objective":"ship"}`, 403},
		{"127.0.0.1:5555", `{"objective":"ship","turn":-1}`, 400},
		{"127.0.0.1:5555", `{"objective":"ship"}{}`, 400},
		{"127.0.0.1:5555", `{}`, 400},
	} {
		r := httptest.NewRequest("POST", "/api/v1/goals/decide", strings.NewReader(tc.body))
		r.RemoteAddr = tc.peer
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("got %d want %d", w.Code, tc.want)
		}
	}
}
