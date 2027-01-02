package database

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
)

func TestExecutionRequestOneClaimAcrossWritersAndRetention(t *testing.T) {
	db := setupTestDB(t)
	ctx := t.Context()
	repo := NewRepository(db, logrus.New())
	workflow := &WorkflowIndex{ID: uuid.New(), Name: "Private draft", FolderPath: "/draft"}
	if err := repo.CreateWorkflow(ctx, workflow); err != nil {
		t.Fatal(err)
	}
	key := ExecutionKey{Owner: strings.Repeat("a", 64), OperationDigest: strings.Repeat("b", 64)}
	request := &ExecutionRequest{ExecutionKey: key, RequestDigest: strings.Repeat("d", 64)}
	makeRun := func() *ExecutionIndex {
		return &ExecutionIndex{ID: uuid.New(), WorkflowID: workflow.ID, Request: request, Status: ExecutionStatusPending, StartedAt: time.Now()}
	}
	type result struct {
		id  uuid.UUID
		err error
	}
	results := make(chan result, 10)
	for i := 0; i < cap(results); i++ {
		go func() {
			run := makeRun()
			results <- result{run.ID, repo.CreateExecution(ctx, run)}
		}()
	}
	var winner uuid.UUID
	for i := 0; i < cap(results); i++ {
		got := <-results
		if errors.Is(got.err, ErrRequestClaimed) {
			continue
		}
		if got.err != nil || winner != uuid.Nil {
			t.Fatalf("multiple claims or unexpected error: %v (%v)", got.err, winner)
		}
		winner = got.id
	}
	if winner == uuid.Nil {
		t.Fatal("no claim winner")
	}
	count, err := db.QueryContext(ctx, "SELECT id FROM executions")
	if err != nil {
		t.Fatal(err)
	}
	defer count.Close()
	var actual uuid.UUID
	if !count.Next() || count.Scan(&actual) != nil || actual != winner || count.Next() || count.Err() != nil {
		t.Fatal("a rejected request wrote an execution")
	}
	binding, err := db.LookupExecutionRequest(ctx, key)
	if err != nil || binding.ExecutionID != winner || binding.RequestDigest != request.RequestDigest || binding.Status != ExecutionStatusPending {
		t.Fatalf("binding=%+v err=%v", binding, err)
	}
	other := key
	other.Owner = strings.Repeat("e", 64)
	if _, err := db.LookupExecutionRequest(ctx, other); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign owner read %v", err)
	}
	child := makeRun()
	child.Request = nil
	child.ResumedFromID = &winner
	if err := repo.CreateExecution(ctx, child); !errors.Is(err, ErrReconciliationRequired) {
		t.Fatalf("admitted resume %v", err)
	}
	if err := repo.DeleteExecution(ctx, winner); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateExecution(ctx, makeRun()); !errors.Is(err, ErrRequestClaimed) {
		t.Fatalf("retention reopened key: %v", err)
	}
	binding, err = db.LookupExecutionRequest(ctx, key)
	if err != nil || binding.ExecutionID != winner || binding.Status != "" {
		t.Fatalf("lost original after retention: %v %v", binding, err)
	}
}

func TestExecutionRequestFailureRollsBackIndex(t *testing.T) {
	db := setupTestDB(t)
	ctx := t.Context()
	repo := NewRepository(db, logrus.New())
	workflow := &WorkflowIndex{ID: uuid.New(), Name: "Private draft", FolderPath: "/draft"}
	if err := repo.CreateWorkflow(ctx, workflow); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "DROP TABLE workflow_execution_requests"); err != nil {
		t.Fatal(err)
	}
	run := &ExecutionIndex{ID: uuid.New(), WorkflowID: workflow.ID, Status: ExecutionStatusPending, StartedAt: time.Now(),
		Request: &ExecutionRequest{ExecutionKey: ExecutionKey{Owner: strings.Repeat("a", 64), OperationDigest: strings.Repeat("b", 64)}, RequestDigest: strings.Repeat("c", 64)}}
	if err := repo.CreateExecution(ctx, run); err == nil {
		t.Fatal("missing admission store accepted")
	}
	if _, err := repo.GetExecution(ctx, run.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("partial admission %v", err)
	}
}
