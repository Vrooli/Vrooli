package heartbeat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"prompt-manager/internal/sourceledger"
)

// A direct question used to inherit the scheduler's stop instruction when
// Source Ledger was down. Exercise the description sent to Agent Manager,
// including an operator correction that a summary would lose.
func TestMemberConversationDoesNotWakeTeamWork(t *testing.T) {
	h, client, send := conversationFixture(t)
	var reads atomic.Int32
	ledger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reads.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer ledger.Close()
	h.teamStore.SetSourceLedger(sourceledger.NewAt(ledger.URL))
	findings := &stubContractFindings{findings: []ContractFinding{{Detail: "UNRELATED_REMINDER"}}}
	h.executor.SetContractFindingsProvider(findings)
	objectives := &stubTeamObjectives{byTeam: map[string]TeamObjectiveContext{
		"team-1": {Objectives: []TeamObjective{{Title: "Protect the garden"}}},
	}}
	h.executor.SetTeamObjectiveProvider(objectives)

	const message = "I meant the winter garden.  What changed after the frost?  "
	w := send(strings.Replace(conversationBody, "How is the garden?", message, 1))
	if w.Code != http.StatusOK || len(client.createTaskCalls) != 1 {
		t.Fatalf("conversation returned %d, tasks %d", w.Code, len(client.createTaskCalls))
	}
	description := client.createTaskCalls[0].Description
	if !strings.HasSuffix(description, conversationBoundary+message) {
		t.Error("lost the exact operator request")
	}
	for _, want := range []string{"Protect the garden", "CARE_FOR_REFERENCE_GARDEN", "<operating-policy-team", "<operating-policy-member", "<storage-map>", "<topic-contract", "<agent-files"} {
		if !strings.Contains(description, want) {
			t.Errorf("conversation lost %q", want)
		}
	}
	for _, unexpected := range []string{"<continuity-fallback", "<team-context-wake", "UNRELATED_REMINDER", "AUTOMATIC_TASK_MUST_NOT_RUN", "canonical `plan_ref`"} {
		if strings.Contains(description, unexpected) {
			t.Errorf("conversation inherited %q", unexpected)
		}
	}
	if reads.Load() != 0 || findings.calls != 0 {
		t.Errorf("conversation loaded team wake %d times and findings %d times", reads.Load(), findings.calls)
	}
	// A missing ledger must still be visible to an actual heartbeat.
	scheduled, err := h.executor.BuildPrompt(context.Background(), "team-1", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<continuity-fallback", "UNRELATED_REMINDER", "AUTOMATIC_TASK_MUST_NOT_RUN"} {
		if !strings.Contains(scheduled, want) {
			t.Errorf("heartbeat lost %q", want)
		}
	}
}

// The compatibility soul operation and the profile's file editor must change
// the same source that a new conversation reads. A retry keeps its first task.
func TestMemberConversationReadsCurrentAgentProse(t *testing.T) {
	h, client, send := conversationFixture(t)
	ctx := context.Background()
	const first = "Report the air temperature."
	const correction = "Check the root temperature after the frost."
	if err := h.agentStore.SetProse(ctx, "agent-1", first); err != nil {
		t.Fatal(err)
	}
	if w := send(conversationBody); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	task := client.createTaskCalls[0]
	if !strings.Contains(task.Description, first) {
		t.Fatal("first task did not see the saved instructions")
	}
	client.getTasks = map[string]*Task{task.ID: task}
	if err := h.agentStore.WriteFile(ctx, "agent-1", "AGENT.md", correction); err != nil {
		t.Fatal(err)
	}
	if got, err := h.agentStore.GetProse(ctx, "agent-1"); err != nil || got != correction {
		t.Fatalf("profile and file disagree after correction: %q, %v", got, err)
	}
	if w := send(conversationBody); w.Code != http.StatusOK || len(client.createTaskCalls) != 1 || !strings.Contains(task.Description, first) {
		t.Fatal("retry replaced the original task")
	}
	fresh := strings.Replace(conversationBody, "7acf8d90", "7acf8d91", 1)
	if w := send(fresh); w.Code != http.StatusOK || len(client.createTaskCalls) != 2 {
		t.Fatal(w.Body.String())
	}
	next := client.createTaskCalls[1].Description
	if !strings.Contains(next, `source="agents/agent-1/AGENT.md"`) || strings.Count(next, correction) != 1 || strings.Contains(next, first) {
		t.Fatal("fresh task did not receive exactly one corrected copy of AGENT.md")
	}
}
