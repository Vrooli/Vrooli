package wiring

// This contract test uses explicit test-only HTTP adapters at the Swarm and
// Prompt Manager boundaries. The final admission endpoint invokes the real
// Agent Manager standing-grant usage reader against seeded repositories.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/testutil"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	requestidentity "github.com/vrooli/api-core/identity"
)

// TestSharedAcceptedGoalPromptAdmissionAndStandingGrantCounter proves one
// HTTP route: accepted Swarm goal -> PM team-cap admission -> AM grant reader.
// Swarm and PM are intentionally represented by test-only HTTP adapters; the
// Agent Manager reader and grant authorization are production implementations.
func TestSharedAcceptedGoalPromptAdmissionAndStandingGrantCounter(t *testing.T) {
	ctx := context.Background()
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	fixtureBytes, err := os.ReadFile(filepath.Join("testdata", "standing-grant-concurrency-20.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture standingGrantConcurrencyFixture
	if err = json.Unmarshal(fixtureBytes, &fixture); err != nil {
		t.Fatal(err)
	}
	task := &domain.Task{ID: uuid.New(), Title: "shared-route-fixture", ScopePath: ".", Status: domain.TaskStatusQueued}
	if err = repos.Tasks.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	for i, seeded := range fixture.OpenRuns {
		run := &domain.Run{ID: uuid.New(), TaskID: task.ID, Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting, OwnerSubject: seeded.Owner, ExecutionMode: domain.ExecutionMode(seeded.Mode), Summary: &domain.RunSummary{CostEstimate: seeded.Cost}}
		if err = repos.Runs.Create(ctx, run); err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}
	reader := standingGrantUsageReader{orch: orchestration.New(nil, repos.Tasks, repos.Runs, orchestration.WithEvents(events))}
	grant := &requestidentity.OperationGrant{ID: "synthetic-shared-route-grant", Approver: fixture.TargetOwner, Policy: "run-creation", Operations: []string{"run.create"}, Targets: []string{"agent-manager:*"}, ExpiresAt: time.Now().Add(time.Hour)}
	teamActive := 0
	const teamCap, grantCap = 3, 3
	am := http.NewServeMux()
	am.HandleFunc("POST /agent-manager/admit", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			GoalID string `json:"goal_id"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.GoalID == "" {
			http.Error(w, "invalid goal", 400)
			return
		}
		usage, _, e := reader.StandingGrantUsageWithRuns(r.Context(), fixture.TargetOwner, 50)
		if e != nil {
			http.Error(w, e.Error(), 500)
			return
		}
		if e = authn.AuthorizeStandingGrant(grant, authn.StandingGrantLimits{MaxConcurrentRuns: grantCap}, usage, "run.create", "agent-manager:*", time.Now()); e != nil {
			http.Error(w, "grant cap", 429)
			return
		}
		run := &domain.Run{ID: uuid.New(), TaskID: task.ID, Status: domain.RunStatusRunning, Phase: domain.RunPhaseExecuting, OwnerSubject: fixture.TargetOwner, ExecutionMode: domain.ExecutionModeCodecPipe}
		if e = repos.Runs.Create(r.Context(), run); e != nil {
			http.Error(w, e.Error(), 500)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	})
	amServer := httptest.NewServer(am)
	defer amServer.Close()
	client := amServer.Client()
	pm := http.NewServeMux()
	pm.HandleFunc("POST /prompt-manager/team/admit", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			GoalID string `json:"goal_id"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.GoalID == "" {
			http.Error(w, "invalid goal", 400)
			return
		}
		if teamActive >= teamCap {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"queued"}`))
			return
		}
		body, _ := json.Marshal(in)
		request, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, amServer.URL+"/agent-manager/admit", bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		resp, e := client.Do(request)
		if e != nil {
			http.Error(w, e.Error(), 502)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"queued"}`))
			return
		}
		if resp.StatusCode != http.StatusAccepted {
			http.Error(w, "AM adapter failed", 502)
			return
		}
		teamActive++
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"started"}`))
	})
	pmServer := httptest.NewServer(pm)
	defer pmServer.Close()
	// Wrap response so the Swarm adapter forwards the PM body as well as status.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/swarm/accepted-goals/dispatch" {
			http.NotFound(w, r)
			return
		}
		var in struct {
			GoalID   string `json:"goal_id"`
			Accepted bool   `json:"accepted"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.GoalID == "" || !in.Accepted {
			http.Error(w, "goal not accepted", 403)
			return
		}
		body, _ := json.Marshal(struct {
			GoalID string `json:"goal_id"`
		}{in.GoalID})
		request, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, pmServer.URL+"/prompt-manager/team/admit", bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		resp, e := client.Do(request)
		if e != nil {
			http.Error(w, e.Error(), 502)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer server.Close()
	dispatch := func(id string) string {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"goal_id": id, "accepted": true})
		resp, e := server.Client().Post(server.URL+"/swarm/accepted-goals/dispatch", "application/json", bytes.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		var result struct {
			Status string `json:"status"`
		}
		if e = json.NewDecoder(resp.Body).Decode(&result); e != nil {
			t.Fatalf("decode dispatch: %v", e)
		}
		if resp.StatusCode != 202 {
			t.Fatalf("dispatch status %d", resp.StatusCode)
		}
		return result.Status
	}
	if got := dispatch("accepted-goal-1"); got != "started" {
		t.Fatalf("first accepted goal: %s", got)
	}
	if got := dispatch("accepted-goal-2"); got != "queued" {
		t.Fatalf("second accepted goal should queue at AM grant cap: %s", got)
	}
	usage, counted, err := reader.StandingGrantUsageWithRuns(ctx, fixture.TargetOwner, 50)
	if err != nil {
		t.Fatal(err)
	}
	if usage.ConcurrentRuns != 3 || usage.CommittedBudgetUSD != 5 || len(counted) != 3 {
		t.Fatalf("shared route usage = %+v, rows=%d; want three eligible runs, $5 preexisting spend", usage, len(counted))
	}
	if len(fixture.OpenRuns) != 24 {
		t.Fatalf("fixture lost 20 unrelated + owner/excluded population: %d", len(fixture.OpenRuns))
	}
}
