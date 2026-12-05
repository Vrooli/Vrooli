package store

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"prompt-manager/internal/teamconfig"
)

func TestHeartbeatConfigPublicationPreservesInFlightReaderSnapshot(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()
	before := &HeartbeatConfig{
		Enabled:    true,
		Schedule:   "@hourly",
		ProfileKey: "before",
		LastExecution: &HeartbeatExecResult{
			Status: HeartbeatStatusFailed,
			Error:  strings.Repeat("previous execution detail ", 1024),
		},
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "agent-1", before); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.runtimeMemberDir("team-1", "agent-1"), "heartbeat.json")
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	// Pause an in-flight read before publication of a shorter replacement.
	// The original snapshot must remain readable across that publication.
	prefix := make([]byte, len(want)/2)
	if _, err := io.ReadFull(reader, prefix); err != nil {
		t.Fatal(err)
	}
	after := &HeartbeatConfig{
		Enabled: true, Schedule: "@hourly", ProfileKey: "after",
		LastExecution: &HeartbeatExecResult{
			StartedAt: before.LastExecution.StartedAt,
			Status:    before.LastExecution.Status,
		},
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "agent-1", after); err != nil {
		t.Fatal(err)
	}
	suffix, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	got := append(prefix, suffix...)
	var snapshot HeartbeatConfig
	if err := json.Unmarshal(got, &snapshot); err != nil {
		t.Fatalf("in-flight reader received incomplete heartbeat JSON after update: %v", err)
	}
	if string(got) != string(want) {
		t.Fatal("in-flight reader did not retain the complete original snapshot")
	}
	current, err := s.GetHeartbeatConfig(ctx, "team-1", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	if current.ProfileKey != "after" || current.LastExecution == nil || current.LastExecution.Status != HeartbeatStatusFailed {
		t.Fatalf("new reader did not receive replacement heartbeat: %+v", current)
	}
}

func TestHeartbeatHealthLifecycleAndFailureStreak(t *testing.T) {
	cfg := HeartbeatConfig{Enabled: true}
	cfg.RefreshHealth()
	if cfg.LifecycleState != HeartbeatLifecycleNeverFired || cfg.ConsecutiveFailures != 0 {
		t.Fatalf("initial health = %s/%d", cfg.LifecycleState, cfg.ConsecutiveFailures)
	}

	cfg.LastExecution = &HeartbeatExecResult{StartedAt: "first", Status: HeartbeatStatusFailed}
	cfg.RecordLastExecutionOutcome()
	if cfg.LifecycleState != HeartbeatLifecycleDegraded || cfg.ConsecutiveFailures != 1 {
		t.Fatalf("first failure = %s/%d", cfg.LifecycleState, cfg.ConsecutiveFailures)
	}
	cfg.RecordLastExecutionOutcome()
	if cfg.LifecycleState != HeartbeatLifecycleBroken || cfg.ConsecutiveFailures != 2 {
		t.Fatalf("second failure = %s/%d", cfg.LifecycleState, cfg.ConsecutiveFailures)
	}
	cfg.LastExecution = &HeartbeatExecResult{StartedAt: "second", Status: HeartbeatStatusCompleted}
	cfg.RecordLastExecutionOutcome()
	if cfg.LifecycleState != HeartbeatLifecycleHealthy || cfg.ConsecutiveFailures != 0 {
		t.Fatalf("completion = %s/%d", cfg.LifecycleState, cfg.ConsecutiveFailures)
	}
	if cfg.LastSuccessfulExecution == nil || cfg.LastSuccessfulExecution.Status != HeartbeatStatusCompleted {
		t.Fatalf("completion did not hydrate last successful execution: %+v", cfg.LastSuccessfulExecution)
	}
	cfg.LastExecution = &HeartbeatExecResult{StartedAt: "third", Status: HeartbeatStatusCompleted, RunID: "new-success"}
	cfg.RecordLastExecutionOutcome()
	if cfg.LastSuccessfulExecution == nil || cfg.LastSuccessfulExecution.RunID != "new-success" {
		t.Fatalf("new completion did not advance last successful execution: %+v", cfg.LastSuccessfulExecution)
	}
	cfg.LastExecution = &HeartbeatExecResult{Status: HeartbeatStatusRunning}
	cfg.RefreshHealth()
	if cfg.LastSuccessfulExecution == nil || cfg.LastSuccessfulExecution.RunID != "new-success" {
		t.Fatalf("running attempt erased last successful execution: %+v", cfg.LastSuccessfulExecution)
	}
	cfg.LastExecution = &HeartbeatExecResult{Status: HeartbeatStatusApprovalPending}
	cfg.RefreshHealth()
	if cfg.LifecycleState != HeartbeatLifecycleApprovalPending || cfg.ConsecutiveFailures != 0 {
		t.Fatalf("typed approval pending lifecycle = %s/%d", cfg.LifecycleState, cfg.ConsecutiveFailures)
	}
	cfg.LastExecution = &HeartbeatExecResult{Status: HeartbeatStatusNeedsReview}
	cfg.RefreshHealth()
	if cfg.LifecycleState != HeartbeatLifecycleNeedsReview || cfg.ConsecutiveFailures != 0 {
		t.Fatalf("owner review lifecycle = %s/%d", cfg.LifecycleState, cfg.ConsecutiveFailures)
	}
	cfg.Enabled = false
	cfg.RefreshHealth()
	if cfg.LifecycleState != HeartbeatLifecycleDisabled {
		t.Fatalf("disabled lifecycle = %s", cfg.LifecycleState)
	}
}

func TestHeartbeatExecutionTransitionGraphAndStoreBoundary(t *testing.T) {
	valid := [][2]HeartbeatExecutionStatus{
		{HeartbeatExecutionRunning, HeartbeatExecutionCompleted},
		{HeartbeatExecutionRunning, HeartbeatExecutionFailed},
		{HeartbeatExecutionRunning, HeartbeatExecutionCancelled},
		{HeartbeatExecutionRunning, HeartbeatExecutionApprovalPending},
		{HeartbeatExecutionRunning, HeartbeatExecutionNeedsReview},
		{HeartbeatExecutionRunning, HeartbeatExecutionObserverUnavailable},
		{HeartbeatExecutionObserverUnavailable, HeartbeatExecutionRunning},
		{HeartbeatExecutionApprovalPending, HeartbeatExecutionRunning},
		{HeartbeatExecutionNeedsReview, HeartbeatExecutionCompleted},
	}
	for _, edge := range valid {
		status := edge[0]
		if !status.CanTransitionTo(edge[1]) {
			t.Errorf("expected valid edge %q -> %q", status, edge[1])
		}
	}
	invalid := [][2]HeartbeatExecutionStatus{
		{HeartbeatExecutionCompleted, HeartbeatExecutionRunning},
		{HeartbeatExecutionFailed, HeartbeatExecutionCompleted},
		{HeartbeatExecutionCancelled, HeartbeatExecutionRunning},
		{HeartbeatExecutionRunning, "future_status"},
		{"future_status", HeartbeatExecutionRunning},
	}
	for _, edge := range invalid {
		status := edge[0]
		if status.CanTransitionTo(edge[1]) {
			t.Errorf("expected invalid edge %q -> %q", status, edge[1])
		}
	}
	terminal := &HeartbeatExecResult{RunID: "terminal-run", Status: HeartbeatStatusCompleted}
	if err := terminal.TransitionTo(HeartbeatExecutionRunning); err == nil || terminal.Status != HeartbeatStatusCompleted {
		t.Fatalf("generic transition reopened terminal execution: status=%q err=%v", terminal.Status, err)
	}
	if err := terminal.ResumeRun("different-run"); err == nil || terminal.Status != HeartbeatStatusCompleted {
		t.Fatalf("resume accepted a different run: status=%q err=%v", terminal.Status, err)
	}

	s := setupStateTestStore(t)
	ctx := context.Background()
	config := &HeartbeatConfig{
		Enabled: true,
		LastExecution: &HeartbeatExecResult{
			ExecutionID: "old-execution",
			StartedAt:   "2026-11-24T00:00:00Z",
			RunID:       "old-run",
			Status:      HeartbeatStatusCompleted,
		},
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "agent-1", config); err != nil {
		t.Fatal(err)
	}
	config.LastExecution.Status = HeartbeatStatusRunning
	if err := s.SetHeartbeatConfig(ctx, "team-1", "agent-1", config); err == nil {
		t.Fatal("terminal reversal persisted")
	}
	stored, err := s.GetHeartbeatConfig(ctx, "team-1", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.LastExecution.Status != HeartbeatStatusCompleted {
		t.Fatalf("rejected write changed durable status to %q", stored.LastExecution.Status)
	}
	config.LastExecution = stored.LastExecution
	if err := config.LastExecution.ResumeRun("old-run"); err != nil {
		t.Fatalf("same-run continuation: %v", err)
	}
	unauthorizedNewExecution := &HeartbeatExecResult{
		ExecutionID: "new-execution", RunID: "new-run", Status: HeartbeatStatusRunning,
	}
	if err := ValidateHeartbeatExecutionTransition(stored.LastExecution, unauthorizedNewExecution); err == nil {
		t.Fatal("new execution identity bypassed BeginRun")
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "agent-1", config); err != nil {
		t.Fatalf("owner-approved same-run continuation: %v", err)
	}
	if err := config.LastExecution.BeginRun("2026-11-25T00:00:00Z", "new-run"); err != nil {
		t.Fatalf("explicit new run start: %v", err)
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "agent-1", config); err != nil {
		t.Fatalf("new latest execution may start: %v", err)
	}
	if config.LastExecution.Status != HeartbeatStatusRunning {
		t.Fatalf("new run status = %q", config.LastExecution.Status)
	}
}

func TestGetHeartbeatConfigClassifiesLegacyRecord(t *testing.T) {
	s := setupStateTestStore(t)
	path := filepath.Join(s.runtimeMemberDir("team-1", "agent-1"), "heartbeat.json")
	legacy := []byte(`{"teamId":"team-1","agentId":"agent-1","enabled":true,"schedule":"0 * * * *"}`)
	if err := os.WriteFile(path, legacy, 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := s.GetHeartbeatConfig(context.Background(), "team-1", "agent-1")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConsecutiveFailures != 0 || cfg.LifecycleState != HeartbeatLifecycleNeverFired {
		t.Fatalf("legacy health = %s/%d", cfg.LifecycleState, cfg.ConsecutiveFailures)
	}
}

func TestValidateHeartbeatRosterRejectsOrphanAndMissingSchedule(t *testing.T) {
	s := setupStateTestStore(t)
	relations := NewFileRelationStore(s.configRoot)
	s.relationStore = relations
	ctx := context.Background()
	if err := relations.SetTeamMember(ctx, &TeamMemberRelation{TeamID: "team-1", AgentID: "agent-1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "orphan", &HeartbeatConfig{Enabled: true, Schedule: "0 * * * *"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateHeartbeatRoster(ctx, "team-1"); err == nil || !strings.Contains(err.Error(), "orphaned=[orphan]") || !strings.Contains(err.Error(), "unscheduled=[agent-1]") {
		t.Fatalf("validation error = %v", err)
	}
	if err := s.DeleteHeartbeatConfig(ctx, "team-1", "orphan"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "agent-1", &HeartbeatConfig{Enabled: true, Schedule: "0 * * * *"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateHeartbeatRoster(ctx, "team-1"); err != nil {
		t.Fatalf("matching roster rejected: %v", err)
	}
}

func setupStateTestStore(t *testing.T) *FileTeamStore {
	t.Helper()
	dir := t.TempDir()
	storeDir := filepath.Join(dir, "store")
	if err := os.MkdirAll(filepath.Join(storeDir, "teams", "team-1", "members", "agent-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	team := newIndependentTestTeam("team-1", "Test")
	team.Kind = KindTeam
	team.SchemaVersion = CurrentSchemaVersion
	team.Timestamps = NewTimestamps()
	if err := SaveJSON(filepath.Join(storeDir, "teams", "team-1", "team.json"), team); err != nil {
		t.Fatal(err)
	}
	return NewFileTeamStore(storeDir, storeDir, nil)
}

func TestGetSetLastHandoff(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	if err := s.SetLastHandoff(ctx, "team-1", "agent-1", "**Status**: Done"); err != nil {
		t.Fatalf("SetLastHandoff: %v", err)
	}

	got, err := s.GetLastHandoff(ctx, "team-1", "agent-1")
	if err != nil {
		t.Fatalf("GetLastHandoff: %v", err)
	}
	if got != "**Status**: Done" {
		t.Errorf("expected '**Status**: Done', got: %s", got)
	}
}

func TestGetLastHandoffMissing(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	got, err := s.GetLastHandoff(ctx, "team-1", "agent-1")
	if err != nil {
		t.Fatalf("GetLastHandoff: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty, got: %s", got)
	}
}

func TestAppendAndGetHandoffHistory(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	entries := []HandoffEntry{
		{AgentID: "agent-1", RunID: "run-1", Timestamp: "2025-01-01T00:00:00Z", Content: "First"},
		{AgentID: "agent-2", RunID: "run-2", Timestamp: "2025-01-01T01:00:00Z", Content: "Second"},
		{AgentID: "agent-1", RunID: "run-3", Timestamp: "2025-01-01T02:00:00Z", Content: "Third"},
	}
	for i := range entries {
		if err := s.AppendHandoffHistory(ctx, "team-1", &entries[i]); err != nil {
			t.Fatalf("AppendHandoffHistory: %v", err)
		}
	}

	// Get all
	all, err := s.GetHandoffHistory(ctx, "team-1", "", 0)
	if err != nil {
		t.Fatalf("GetHandoffHistory all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(all))
	}

	// Filter by agent
	agent1, err := s.GetHandoffHistory(ctx, "team-1", "agent-1", 0)
	if err != nil {
		t.Fatalf("GetHandoffHistory filtered: %v", err)
	}
	if len(agent1) != 2 {
		t.Fatalf("expected 2 entries for agent-1, got %d", len(agent1))
	}

	// Limit
	limited, err := s.GetHandoffHistory(ctx, "team-1", "", 2)
	if err != nil {
		t.Fatalf("GetHandoffHistory limited: %v", err)
	}
	if len(limited) != 2 {
		t.Fatalf("expected 2 entries with limit, got %d", len(limited))
	}
	if limited[0].Content != "Third" {
		t.Errorf("expected 'Third' first in limited results (newest-first), got: %s", limited[0].Content)
	}
	if limited[1].Content != "Second" {
		t.Errorf("expected 'Second' second in limited results (newest-first), got: %s", limited[1].Content)
	}
}

func TestGetHandoffHistoryCapsPositiveLimit(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()
	for i := 0; i < MaxHandoffHistoryEntries+2; i++ {
		entry := HandoffEntry{AgentID: "agent-1", RunID: fmt.Sprintf("run-%03d", i), Timestamp: "2025-01-01T00:00:00Z", Content: fmt.Sprintf("entry-%03d", i)}
		if err := s.AppendHandoffHistory(ctx, "team-1", &entry); err != nil {
			t.Fatalf("AppendHandoffHistory(%d): %v", i, err)
		}
	}

	got, err := s.GetHandoffHistory(ctx, "team-1", "", MaxHandoffHistoryEntries+1)
	if err != nil {
		t.Fatalf("GetHandoffHistory: %v", err)
	}
	if len(got) != MaxHandoffHistoryEntries {
		t.Fatalf("expected store to cap at %d entries, got %d", MaxHandoffHistoryEntries, len(got))
	}
	if got[0].RunID != "run-101" || got[len(got)-1].RunID != "run-002" {
		t.Fatalf("expected newest-first capped result, got first=%q last=%q", got[0].RunID, got[len(got)-1].RunID)
	}
}

func TestGetHandoffHistoryPreservesEmptySliceBehavior(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	empty, err := s.GetHandoffHistory(ctx, "team-empty", "", 20)
	if err != nil {
		t.Fatalf("GetHandoffHistory empty team: %v", err)
	}
	if empty != nil {
		t.Fatalf("expected nil for a team with no stored history, got %#v", empty)
	}

	entry := HandoffEntry{AgentID: "agent-1", RunID: "run-1", Timestamp: "2025-01-01T00:00:00Z", Content: "handoff"}
	if err := s.AppendHandoffHistory(ctx, "team-1", &entry); err != nil {
		t.Fatalf("AppendHandoffHistory: %v", err)
	}
	filtered, err := s.GetHandoffHistory(ctx, "team-1", "agent-missing", 20)
	if err != nil {
		t.Fatalf("GetHandoffHistory unmatched filter: %v", err)
	}
	if filtered == nil || len(filtered) != 0 {
		t.Fatalf("expected a non-nil empty result for a populated history with no matching agent, got %#v", filtered)
	}
}

func TestListHeartbeatAttemptsIncludesPreRunLastExecution(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	cfg := &HeartbeatConfig{
		Enabled:    true,
		Schedule:   "0 * * * *",
		ProfileKey: "prompt-manager-heartbeat",
		LastExecution: &HeartbeatExecResult{
			StartedAt: "2026-05-06T12:00:00Z",
			EndedAt:   "2026-05-06T12:00:01Z",
			Status:    HeartbeatStatusFailed,
			Error:     "creating run: validation error",
		},
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "agent-1", cfg); err != nil {
		t.Fatalf("SetHeartbeatConfig: %v", err)
	}

	attempts, total, err := s.ListHeartbeatAttempts(ctx, "", "", HeartbeatStatusFailed, "prompt-manager-heartbeat", 10, 0)
	if err != nil {
		t.Fatalf("ListHeartbeatAttempts: %v", err)
	}
	if total != 1 || len(attempts) != 1 {
		t.Fatalf("expected one derived attempt, total=%d len=%d", total, len(attempts))
	}
	if attempts[0].Phase != "pre_run_failure" || attempts[0].Error == "" {
		t.Fatalf("unexpected derived attempt: %+v", attempts[0])
	}
}

func TestClearHandoffHistory(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	entries := []HandoffEntry{
		{AgentID: "agent-1", RunID: "r1", Timestamp: "2025-01-01T00:00:00Z", Content: "A1"},
		{AgentID: "agent-2", RunID: "r2", Timestamp: "2025-01-01T01:00:00Z", Content: "A2"},
		{AgentID: "agent-1", RunID: "r3", Timestamp: "2025-01-01T02:00:00Z", Content: "A1b"},
	}
	for i := range entries {
		if err := s.AppendHandoffHistory(ctx, "team-1", &entries[i]); err != nil {
			t.Fatalf("append: %v", err)
		}
	}

	// Clear by agent
	if err := s.ClearHandoffHistory(ctx, "team-1", "agent-1"); err != nil {
		t.Fatalf("ClearHandoffHistory agent-1: %v", err)
	}
	remaining, err := s.GetHandoffHistory(ctx, "team-1", "", 0)
	if err != nil {
		t.Fatalf("GetHandoffHistory after agent clear: %v", err)
	}
	if len(remaining) != 1 {
		t.Fatalf("expected 1 entry after agent clear, got %d", len(remaining))
	}
	if remaining[0].AgentID != "agent-2" {
		t.Errorf("expected agent-2, got %s", remaining[0].AgentID)
	}

	// Clear all
	if err := s.ClearHandoffHistory(ctx, "team-1", ""); err != nil {
		t.Fatalf("ClearHandoffHistory all: %v", err)
	}
	all, err := s.GetHandoffHistory(ctx, "team-1", "", 0)
	if err != nil {
		t.Fatalf("GetHandoffHistory after full clear: %v", err)
	}
	if len(all) != 0 {
		t.Errorf("expected 0 entries after full clear, got %d", len(all))
	}

	// Idempotent: clearing again should not error
	if err := s.ClearHandoffHistory(ctx, "team-1", ""); err != nil {
		t.Errorf("expected idempotent clear, got error: %v", err)
	}
}

func TestClearLastHandoff(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	if err := s.SetLastHandoff(ctx, "team-1", "agent-1", "test content"); err != nil {
		t.Fatalf("SetLastHandoff: %v", err)
	}

	if err := s.ClearLastHandoff(ctx, "team-1", "agent-1"); err != nil {
		t.Fatalf("ClearLastHandoff: %v", err)
	}

	content, err := s.GetLastHandoff(ctx, "team-1", "agent-1")
	if err != nil {
		t.Fatalf("GetLastHandoff after clear: %v", err)
	}
	if content != "" {
		t.Errorf("expected empty after clear, got: %s", content)
	}

	// Idempotent
	if err := s.ClearLastHandoff(ctx, "team-1", "agent-1"); err != nil {
		t.Errorf("expected idempotent clear, got error: %v", err)
	}
}

func TestGetTaskBoardEmpty(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	board, err := s.GetTaskBoard(ctx, "team-1")
	if err != nil {
		t.Fatalf("GetTaskBoard: %v", err)
	}
	if len(board.Tasks) != 0 {
		t.Errorf("expected empty board, got %d tasks", len(board.Tasks))
	}
}

func TestSaveAndGetTaskBoard(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	board := &TeamTaskBoard{
		Tasks: []TeamTask{
			{ID: "task-1", Title: "Test task", Status: "todo", Priority: "P2", CreatedBy: "agent-1"},
		},
	}
	if err := s.SaveTaskBoard(ctx, "team-1", board); err != nil {
		t.Fatalf("SaveTaskBoard: %v", err)
	}

	got, err := s.GetTaskBoard(ctx, "team-1")
	if err != nil {
		t.Fatalf("GetTaskBoard: %v", err)
	}
	if len(got.Tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(got.Tasks))
	}
	if got.Tasks[0].Title != "Test task" {
		t.Errorf("expected 'Test task', got: %s", got.Tasks[0].Title)
	}
}

func TestGetTask(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	board := &TeamTaskBoard{
		Tasks: []TeamTask{
			{ID: "task-1", Title: "First"},
			{ID: "task-2", Title: "Second"},
		},
	}
	if err := s.SaveTaskBoard(ctx, "team-1", board); err != nil {
		t.Fatal(err)
	}

	task, err := s.GetTask(ctx, "team-1", "task-2")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if task == nil {
		t.Fatal("expected task, got nil")
	}
	if task.Title != "Second" {
		t.Errorf("expected 'Second', got: %s", task.Title)
	}

	// Not found
	missing, err := s.GetTask(ctx, "team-1", "task-999")
	if err != nil {
		t.Fatalf("GetTask missing: %v", err)
	}
	if missing != nil {
		t.Errorf("expected nil for missing task, got: %v", missing)
	}
}

func TestUpdateTask(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	board := &TeamTaskBoard{
		Tasks: []TeamTask{
			{ID: "task-1", Title: "Original", Status: "todo"},
		},
	}
	if err := s.SaveTaskBoard(ctx, "team-1", board); err != nil {
		t.Fatal(err)
	}

	err := s.UpdateTask(ctx, "team-1", "task-1", func(task *TeamTask) {
		task.Status = "done"
		task.Title = "Updated"
	})
	if err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}

	task, err := s.GetTask(ctx, "team-1", "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != "done" {
		t.Errorf("expected 'done', got: %s", task.Status)
	}
	if task.Title != "Updated" {
		t.Errorf("expected 'Updated', got: %s", task.Title)
	}
}

func TestDeleteTask(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	board := &TeamTaskBoard{
		Tasks: []TeamTask{
			{ID: "task-1", Title: "Keep"},
			{ID: "task-2", Title: "Delete"},
		},
	}
	if err := s.SaveTaskBoard(ctx, "team-1", board); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteTask(ctx, "team-1", "task-2"); err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}

	got, err := s.GetTaskBoard(ctx, "team-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != 1 {
		t.Fatalf("expected 1 task after delete, got %d", len(got.Tasks))
	}
	if got.Tasks[0].ID != "task-1" {
		t.Errorf("expected task-1, got: %s", got.Tasks[0].ID)
	}
}

func TestUpdatePersistsRuntime(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()

	updates := newIndependentTestTeam("ignored", "ignored")
	updates.Runtime.Mode = teamconfig.RuntimeModeSingleProcess
	updates.Coordination.Pattern = teamconfig.CoordinationPatternLeaderLed
	updates.Coordination.LeadAgentID = "lead"
	updates.Coordination.ReportingMode = teamconfig.ReportingModeLeader
	updates.Coordination.MessagingMode = teamconfig.MessagingModeInSession
	updates.Execution.QueuePolicy = teamconfig.QueuePolicySerialized
	updates.Execution.MaxConcurrentRuns = 1
	if err := s.Update(ctx, "team-1", updates); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, err := s.Get(ctx, "team-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Runtime.Mode != teamconfig.RuntimeModeSingleProcess {
		t.Errorf("expected runtime.mode %q, got %q", teamconfig.RuntimeModeSingleProcess, got.Runtime.Mode)
	}
}

func TestUpdatePreservesFieldsOutsideTeamModel(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()
	path := filepath.Join(s.configTeamsDir(), "team-1", "team.json")
	var document map[string]json.RawMessage
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &document); err != nil {
		t.Fatal(err)
	}
	document["topicCatalog"] = json.RawMessage(`[{"prefix":"evidence/*","status":"live"}]`)
	document["objectivesServed"] = json.RawMessage(`[{"id":"T1"}]`)
	if err := SaveJSON(path, &document); err != nil {
		t.Fatal(err)
	}

	if err := s.Update(ctx, "team-1", &Team{Enabled: true, EnabledSet: true}); err != nil {
		t.Fatal(err)
	}
	payload, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payload, &document); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"topicCatalog", "objectivesServed"} {
		if len(document[key]) == 0 {
			t.Fatalf("partial update dropped %s", key)
		}
	}
}

func TestTeamMetadataPersistsWithoutChangingAuthorityOrLosingOwnedRecords(t *testing.T) {
	s := setupStateTestStore(t)
	ctx := context.Background()
	original, err := s.Get(ctx, "team-1")
	if err != nil {
		t.Fatal(err)
	}
	if original.Purpose != "" || original.Lifetime != "" {
		t.Fatal("missing metadata must stay unspecified")
	}
	path := filepath.Join(s.configTeamsDir(), "team-1", "team.json")
	payload, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(payload, &doc); err != nil {
		t.Fatal(err)
	}
	doc["objectivesServed"] = json.RawMessage(`[{"id":"T1","role":"contributor","coverage":"partial","note":"retain","acknowledgedRevision":"r3","future":"retained"}]`)
	doc["instrument"] = json.RawMessage(`{"feedback":{"provider":"custom"}}`)
	doc["futureMetadata"] = json.RawMessage(`{"keep":true}`)
	if err := SaveJSON(path, &doc); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]any
	if err := json.Unmarshal(before, &expected); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, "team-1", &Team{Purpose: "delivery", PurposeSet: true, Lifetime: "standing", LifetimeSet: true, EffortRefs: []string{"effort:aquila"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, "team-1", &Team{DisplayName: "Renamed"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "team-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Purpose != "delivery" || got.Lifetime != "standing" || !reflect.DeepEqual(got.EffortRefs, []string{"effort:aquila"}) {
		t.Fatalf("metadata not preserved: %+v", got)
	}
	if len(got.ObjectivesServed) != 1 || got.ObjectivesServed[0].AcknowledgedRevision != "r3" {
		t.Fatalf("objective records not exposed: %+v", got.ObjectivesServed)
	}
	if got.Enabled != original.Enabled || !reflect.DeepEqual(got.Runtime, original.Runtime) || !reflect.DeepEqual(got.Execution, original.Execution) || !reflect.DeepEqual(got.Coordination, original.Coordination) || !reflect.DeepEqual(got.OperatingContract, original.OperatingContract) {
		t.Fatal("descriptive metadata changed runtime or authority")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var actual map[string]any
	if err := json.Unmarshal(after, &actual); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"objectivesServed", "instrument", "futureMetadata"} {
		if !reflect.DeepEqual(expected[key], actual[key]) {
			t.Errorf("update changed %s: %v", key, actual[key])
		}
	}
	if err := s.Update(ctx, "team-1", &Team{PurposeSet: true, LifetimeSet: true, EffortRefs: []string{}}); err != nil {
		t.Fatal(err)
	}
	got, err = s.Get(ctx, "team-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Purpose != "" || got.Lifetime != "" || len(got.EffortRefs) != 0 {
		t.Fatal("explicit clears did not persist")
	}
}

func TestValidateHeartbeatRosterAcceptsDisabledOnDemandReviewer(t *testing.T) {
	s := setupStateTestStore(t)
	relations := NewFileRelationStore(s.configRoot)
	s.relationStore = relations
	ctx := context.Background()
	for _, agent := range []string{"leader", "reviewer"} {
		if err := relations.SetTeamMember(ctx, &TeamMemberRelation{TeamID: "team-1", AgentID: agent}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "leader", &HeartbeatConfig{Enabled: true, Schedule: "0 * * * *"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHeartbeatConfig(ctx, "team-1", "reviewer", &HeartbeatConfig{Enabled: false, ProfileKey: "prompt-manager/heartbeat-inspection"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateHeartbeatRoster(ctx, "team-1"); err != nil {
		t.Fatal(err)
	}
	configs, err := s.ListHeartbeatConfigs(ctx, "team-1")
	if err != nil {
		t.Fatal(err)
	}
	active := []string{}
	for _, cfg := range configs {
		if cfg.Enabled {
			active = append(active, cfg.AgentID)
		}
		if cfg.AgentID == "reviewer" && cfg.Schedule != "" {
			t.Fatal("on-demand reviewer acquired a timer")
		}
	}
	if len(active) != 1 || active[0] != "leader" {
		t.Fatalf("wrong scheduled roster: %v", active)
	}
}
