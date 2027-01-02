package teams

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type runsContext struct{ fakeContext }

func (*runsContext) Get(path string, dst interface{}) error {
	if path != "/heartbeats/running" {
		return fmt.Errorf("unexpected path %q", path)
	}
	return json.Unmarshal([]byte(`{"count":3,"agents":[
 {"teamId":"a","agentId":"x","runId":"live","startedAt":"2026-10-14T12:30:00Z","duration":"3m"},
 {"teamId":"b","agentId":"x","runId":"review","state":"needs_review"},
 {"teamId":"b","agentId":"y","runId":"held","state":"paused"}]}`), dst)
}

func TestHeartbeatRuns(t *testing.T) {
	for _, tc := range []struct{ flags, ids string }{
		{"", "live review held"},
		{"--status running", "live"},
		{"--status retained", "review held"},
		{"--team b --agent x", "review"},
		{"--agent x --status retained", "review"},
		{"--team a --status retained", ""},
	} {
		t.Run(tc.flags, func(t *testing.T) {
			out, err := captureTeamStdout(t, func() error {
				return route(&runsContext{}, append([]string{"heartbeat-runs", "--json"}, strings.Fields(tc.flags)...))
			})
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Count  int
				Agents []map[string]string
			}
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			ids := strings.Fields(tc.ids)
			if got.Count != len(ids) || len(got.Agents) != len(ids) || got.Agents == nil {
				t.Fatal(out)
			}
			for i, row := range got.Agents {
				if row["runId"] != ids[i] {
					t.Fatal(out)
				}
				if ids[i] == "live" {
					if row["status"] != "running" || row["duration"] != "3m" || row["startedAt"] != "2026-10-14T12:30:00Z" {
						t.Fatal(out)
					}
				} else {
					if row["status"] != "retained" || row["state"] != map[string]string{"held": "paused", "review": "needs_review"}[ids[i]] {
						t.Fatal(out)
					}
					for _, key := range []string{"duration", "startedAt"} {
						if _, ok := row[key]; ok {
							t.Fatal(out)
						}
					}
				}
			}
		})
	}
}

func TestHeartbeatRunsTable(t *testing.T) {
	out, err := captureTeamStdout(t, func() error { return route(&runsContext{}, []string{"heartbeat-runs", "--team", "b", "--agent", "x"}) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(strings.Fields(out), " "), "b x review retained needs_review unknown") {
		t.Fatal(out)
	}
	if err := route(&runsContext{}, []string{"heartbeat-runs", "--status", "typo"}); err == nil {
		t.Fatal("invalid status accepted")
	}
}
