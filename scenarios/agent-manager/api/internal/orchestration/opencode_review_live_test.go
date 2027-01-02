//go:build integration

package orchestration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/protoconv"
	"github.com/google/uuid"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

// Exercise the installed OpenCode and Agent Manager CLIs. The loopback
// transport only accepts a self-park for this probe's temporary run.
type localReviewProbe struct {
	session              chan string
	folder               string
	server               *httptest.Server
	runID                uuid.UUID
	key                  string
	issued, parked, woke atomic.Bool
}

func newLocalReviewProbe(t *testing.T, svc *Orchestrator, folder string) *localReviewProbe {
	p := &localReviewProbe{folder: folder, session: make(chan string, 1)}
	registry := NewAwaitRegistry(svc, NewReviewTimerWaiter())
	svc.SetAwaitRegistry(registry)
	t.Cleanup(registry.Stop)
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/api/v1/identity/verify" && p.issued.Load() {
			var request struct{ Token string }
			if json.NewDecoder(r.Body).Decode(&request) != nil {
				http.Error(w, "missing identity", 400)
				return
			}
			identity, err := svc.VerifyIdentityToken(r.Context(), request.Token)
			if err != nil || !identity.Valid || identity.Claims == nil || identity.Claims.RunID != p.runID {
				http.Error(w, "wrong identity", 403)
				return
			}
			fmt.Fprintf(w, `{"valid":true,"claims":{"run_id":%q}}`, p.runID.String())
			return
		}
		if !p.issued.Load() || r.Method != "POST" || r.URL.Path != "/api/v1/runs/"+p.runID.String()+"/park" {
			http.NotFound(w, r)
			return
		}
		data, err := io.ReadAll(r.Body)
		var req pb.ParkRunRequest
		decodeErr := protoconv.UnmarshalJSON(data, &req)
		if err != nil || decodeErr != nil || req.Key != p.key || req.Producer != ProducerReviewTimer || req.RunId != p.runID.String() {
			t.Errorf("unexpected review request: decoded=%t key=%t producer=%t run=%t", decodeErr == nil, req.Key == p.key, req.Producer == ProducerReviewTimer, req.RunId == p.runID.String())
			http.Error(w, "invalid request", 400)
			return
		}
		deadline := time.Unix(req.DeadlineUnix, 0)
		result, err := svc.ParkRunFromAgent(r.Context(), ParkRunFromAgentRequest{RunID: p.runID, Key: p.key, Producer: req.Producer, IdentityToken: req.IdentityToken, Deadline: &deadline})
		if err != nil || result.Refused || result.Run.Status != domain.RunStatusParked {
			t.Errorf("review park refused: %v", err)
			http.Error(w, "park refused", 400)
			return
		}
		p.parked.Store(true)
		reply, err := protoconv.MarshalJSON(&pb.ParkRunResponse{Success: true, Run: protoconv.RunToProto(result.Run)})
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(reply)
	}))
	t.Cleanup(p.server.Close)
	return p
}

func (p *localReviewProbe) respond(t *testing.T, ctx context.Context, w http.ResponseWriter, body string, pressure bool) {
	if !p.issued.Load() {
		command, err := p.command()
		if err != nil {
			t.Error(err)
			return
		}
		args, _ := json.Marshal(map[string]string{"command": command, "description": "Arm the fixture manager review"})
		escaped, _ := json.Marshal(string(args))
		p.issued.Store(true)
		fmt.Fprintf(w, "data: "+`{"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_park","type":"function","function":{"name":"bash","arguments":%s}}]},"finish_reason":null}]}`+"\n\n", escaped)
		input := 5000
		if pressure {
			input = 50000
		}
		fmt.Fprintf(w, "data: "+`{"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":%d,"completion_tokens":9,"total_tokens":%d}}`+"\n\ndata: [DONE]\n\n", input, input+9)
		return
	}
	if !strings.Contains(body, "does not establish worker health or completion") {
		if !p.parked.Load() {
			t.Error("OpenCode returned without a park receipt")
			fmt.Fprint(w, "data: "+`{"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{"role":"assistant","content":"GOAL-STATUS: blocked - operator must approve publication"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(20 * time.Second):
			t.Error("parked process did not stop")
		}
		return
	}
	if strings.Contains(body, "Treat the assistant handoff as unverified") != pressure {
		t.Error("wake did not honor measured context pressure")
	}
	data, err := os.ReadFile(filepath.Join(p.folder, "timer.json"))
	var receipt struct {
		State, Key string
		RunID      string `json:"run_id"`
	}
	if err != nil || json.Unmarshal(data, &receipt) != nil || receipt.State != "park_confirmed" || receipt.Key != p.key || receipt.RunID != p.runID.String() {
		t.Error("Desk did not retain the exact park receipt")
	}
	at, _ := parseReviewTime(p.key)
	if !p.parked.Load() || time.Now().Before(at) || p.woke.Swap(true) {
		t.Error("unconfirmed, early or duplicate wake")
	}
	fmt.Fprint(w, "data: "+`{"id":"probe","object":"chat.completion.chunk","model":"loop","choices":[{"index":0,"delta":{"role":"assistant","content":"GOAL-STATUS: blocked - operator must approve publication"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
}

// Retain a scheduled direct report under the authenticated manager. Leave
// the header and sweep later to verify that Desk selects the ledger time.
func (p *localReviewProbe) command() (string, error) {
	var session string
	select {
	case session = <-p.session:
	case <-time.After(8 * time.Second):
		return "", fmt.Errorf("dispatch session unavailable")
	}
	at := time.Now().UTC().Add(12 * time.Second).Truncate(time.Microsecond)
	p.key = at.Format("2006-01-02T15:04:05.000000Z")
	cid := filepath.Base(p.folder)
	root := filepath.Dir(filepath.Dir(p.folder))
	actor := filepath.Join(root, "actors", p.runID.String())
	if err := os.MkdirAll(actor, 0700); err != nil {
		return "", err
	}
	sent := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	auth := fmt.Sprintf(`{"source":"agent_provenance","operation":"research.launch","target":"research-desk:commission/%s","checked_at":%q}`, cid, sent)
	files := map[string]string{
		filepath.Join(p.folder, "PACKET.json"):    fmt.Sprintf(`{"schema":"research-desk.packet/v1","commission_id":%q,"spec":{"manager_runtime":"agent-manager","manager_runner":"opencode","allowance_hours":12}}`, cid),
		filepath.Join(p.folder, "LAUNCH.json"):    fmt.Sprintf(`{"schema":"research-desk.launch/v1","commission_id":%q,"manager_runtime":"agent-manager","manager_runner":"opencode","launched_by":"desk","managed_run_id":%q,"managed_session_id":%q,"goal_delivery":"prompt_carried","authority":%s,"managed_checks":[%s],"steps":[{"step":"goal_sent","at":%q},{"step":"goal_verified","at":%q}]}`, cid, p.runID.String(), session, auth, auth, sent, sent),
		filepath.Join(p.folder, "STATE.md"):       fmt.Sprintf("Last sweep: %s\nNext review: %s\nAllowance end: %s\n", sent, at.Add(5*time.Minute).Format(time.RFC3339), at.Add(10*time.Hour).Format(time.RFC3339)),
		filepath.Join(actor, "supervision.jsonl"): fmt.Sprintf(`{"event":"decision","id":"d","commission_id":%q,"role":"research-manager","subject":"owner","cause":"await-proof","episode":"e","mode":"monitor","recorded_at":%q,"review_by":%q,"next_observation":"Check proof","exit_condition":"Proof arrives","action":"wait"}`+"\n", cid, sent, p.key),
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			return "", err
		}
	}
	script, err := filepath.Abs("../../../../research-desk/skills/research-coordination/scripts/supervision.py")
	if err != nil {
		return "", err
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	return fmt.Sprintf("AGENT_MANAGER_API_BASE=%s python3 -I %s arm-review --home %s --goal-home %s | tee %s", p.server.URL, quote(script), quote(p.folder), quote(root), quote(filepath.Join(p.folder, "timer.json"))), nil
}
