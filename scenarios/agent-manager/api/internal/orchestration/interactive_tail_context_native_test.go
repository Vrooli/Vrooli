package orchestration

import (
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration/interactive"
	"agent-manager/internal/runstate"
	"context"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNativeGoalRecoveryWithoutMeta(t *testing.T) {
	root := t.TempDir()
	resolve := func(context.Context) (string, error) { return root, nil }
	now := time.Now()
	run := &domain.Run{ID: uuid.New(), StartedAt: &now, SessionID: "thread", WebConsoleSessionID: "session", GoalDelivery: interactive.GoalDeliveryNativeVerified, ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeCodex}}
	dir, err := runstate.RunDir(root, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	run.TranscriptPath = filepath.Join(dir, "codex", "sessions", "rollout.jsonl")
	if err := os.MkdirAll(filepath.Dir(run.TranscriptPath), 0700); err != nil {
		t.Fatal(err)
	}
	tc, err := loadInteractiveTailContextForRun(t.Context(), run, resolve)
	if err != nil || tc.RunDir != dir || !tc.LaunchedAt.Equal(now) {
		t.Fatal(tc, err)
	}
	other := *run
	other.TranscriptPath = filepath.Join(root, "outside.jsonl")
	if _, err := loadInteractiveTailContextForRun(t.Context(), &other, resolve); err == nil {
		t.Fatal("accepted outside path")
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadInteractiveTailContextForRun(t.Context(), run, resolve); err == nil {
		t.Fatal("ignored corrupt metadata")
	}
}
