package planworkshop

import (
	"context"
	"testing"
)

func TestFreshMaintainerReviewStartReusesPersistedRunningWorkflow(t *testing.T) {
	dataRoot := t.TempDir()
	loader := func(Subject) (string, string, string, error) {
		return "subject-v1", "plan-1", "plan-hash-1", nil
	}

	first := NewService(NewStore(dataRoot), loader)
	starts := 0
	first.SetReviewStarter(func(context.Context, Session) (WorkflowProvenance, error) {
		starts++
		return WorkflowProvenance{
			Transition:       "plan.workshop.review",
			ExecutionID:      "review-execution-1",
			DefinitionDigest: "sha256:review-definition",
			RunID:            "review-run-1",
			StartedAt:        "2026-11-22T12:00:00Z",
		}, nil
	})

	session, err := first.Open(Subject{Kind: SubjectBacklog, Ref: "execute/fresh-maintainer"}, ReviewPacket{})
	if err != nil {
		t.Fatal(err)
	}
	startedSession, startedRun, err := first.StartReview(context.Background(), session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if startedRun.State != ReviewRunning || startedSession.Review == nil || starts != 1 {
		t.Fatalf("initial start: state=%q session review=%+v starts=%d", startedRun.State, startedSession.Review, starts)
	}

	// Reopening the public store over the same data root verifies durable JSON
	// state instead of relying on the original service's in-memory mutex/state.
	reopenedStore := NewStore(dataRoot)
	persisted, err := reopenedStore.Load(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Review == nil || persisted.Review.State != ReviewRunning || persisted.Review.Workflow != startedRun.Workflow {
		t.Fatalf("persisted review = %+v, want running workflow %+v", persisted.Review, startedRun.Workflow)
	}

	reopenedService := NewService(reopenedStore, loader)
	reopenedService.SetReviewStarter(func(context.Context, Session) (WorkflowProvenance, error) {
		starts++
		return WorkflowProvenance{}, nil
	})
	reusedSession, reusedRun, err := reopenedService.StartReview(context.Background(), session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reusedRun.State != ReviewRunning || reusedRun.Workflow != startedRun.Workflow {
		t.Fatalf("reopened StartReview = %+v, want existing running workflow %+v", reusedRun, startedRun.Workflow)
	}
	if reusedSession.Review == nil || reusedSession.Review.Workflow != startedRun.Workflow {
		t.Fatalf("reopened session review = %+v, want existing workflow %+v", reusedSession.Review, startedRun.Workflow)
	}
	if starts != 1 {
		t.Fatalf("review workflow starts = %d, want exactly 1", starts)
	}
}
