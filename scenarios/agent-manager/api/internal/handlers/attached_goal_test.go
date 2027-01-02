package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAttachedGoalHarness(t *testing.T) {
	for _, h := range []string{"", "opencode", "codex", "claude-code", "unrecognized"} {
		t.Run(h, func(t *testing.T) {
			body := `{"objective":"deliver","initial":true,"contextTokens":350,"contextLimit":1000,"harness":"` + h + `"}`
			w := httptest.NewRecorder()
			DecideAttachedGoal(nil)(w, httptest.NewRequest("POST", GoalDecisionPath, strings.NewReader(body)))
			if h == "unrecognized" {
				if w.Code != 400 {
					t.Fatal(w.Code)
				}
			} else if w.Code != 200 || !strings.Contains(w.Body.String(), `"compact":true`) {
				t.Fatal(w.Body.String())
			}
		})
	}
}

func TestAttachedGoalOverrides(t *testing.T) {
	for _, tc := range []struct {
		extra string
		code  int
		want  string
	}{
		{`"maxFollowUps":0`, 400, ""},
		{`"maxFollowUps":1001`, 400, ""},
		{`"compactPercent":0`, 400, ""},
		{`"compactPercent":101`, 400, ""},
		{`"compactPercent":1.2`, 400, ""},
		{`"maxFollowUps":1,"turn":1`, 200, `"action":"stop"`},
		{`"maxFollowUps":1000,"turn":40`, 200, `"action":"continue"`},
		{`"compactPercent":100`, 200, "threshold 100%"},
		{`"compactPercent":1`, 200, `"compact":true`},
	} {
		body := `{"objective":"ship widgets","steering":"prioritize tests","refreshObjective":true,"contextTokens":350,"contextLimit":1000,"output":"GOAL-STATUS: continue - run","tools":1,` + tc.extra + `}`
		w := httptest.NewRecorder()
		DecideAttachedGoal(nil)(w, httptest.NewRequest("POST", GoalDecisionPath, strings.NewReader(body)))
		got := w.Body.String()
		if w.Code != tc.code || !strings.Contains(got, tc.want) {
			t.Errorf("%s returned %d %s", tc.extra, w.Code, got)
		}
		if tc.code == 200 && strings.Contains(got, `"action":"continue"`) && (strings.Count(got, "ship widgets") != 1 || strings.Count(got, "prioritize tests") != 1) {
			t.Errorf("missing or duplicated edits %s", got)
		}
	}
}
