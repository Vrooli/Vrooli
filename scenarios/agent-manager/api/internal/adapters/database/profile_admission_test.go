package database

import (
	"agent-manager/internal/domain"
	"context"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"testing"
)

func TestProfileRevisionFencesTaskAdmission(t *testing.T) {
	ctx := context.Background()
	repos := NewRepositories(setupTestDB(t), logrus.New())
	profile := &domain.AgentProfile{ID: uuid.New(), Name: "reviewed", ProfileKey: "reviewed", RoleRef: "code.default", MaxTurns: 5}
	if err := repos.Profiles.Create(ctx, profile); err != nil {
		t.Fatal(err)
	}
	reviewed, err := repos.Profiles.Get(ctx, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	revision := domain.ProfileRevision(reviewed)
	reviewed.MaxTurns = 8
	if err := repos.Profiles.Update(ctx, reviewed); err != nil {
		t.Fatal(err)
	}
	task := createQueuedTask(t, repos, "profile revision")
	run := pendingTaskRun(task.ID)
	guarded := repos.Runs.(interface {
		CreateTaskAttemptWithProfile(context.Context, *domain.Task, *domain.Task, *domain.Run, *uuid.UUID, uuid.UUID, string) error
	})
	if err := guarded.CreateTaskAttemptWithProfile(ctx, task, task, run, nil, profile.ID, revision); err == nil {
		t.Fatal("stale profile admitted")
	}
	storedRun, err := repos.Runs.Get(ctx, run.ID)
	if err != nil || storedRun != nil {
		t.Fatalf("stale admission persisted run: %v %v", storedRun, err)
	}
	storedTask, err := repos.Tasks.Get(ctx, task.ID)
	if err != nil || storedTask.Status != domain.TaskStatusQueued || storedTask.CurrentRunID != nil {
		t.Fatalf("stale admission changed task: %+v %v", storedTask, err)
	}
	current, err := repos.Profiles.Get(ctx, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := guarded.CreateTaskAttemptWithProfile(ctx, storedTask, storedTask, run, nil, profile.ID, domain.ProfileRevision(current)); err != nil {
		t.Fatalf("current profile refused: %v", err)
	}
}
