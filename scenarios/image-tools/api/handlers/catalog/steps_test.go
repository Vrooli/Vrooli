package catalog

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"

	"image-tools/internal/access"
	"image-tools/internal/jobs"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
)

// Submitting a book tool creates one saved three-stage run. An offline first
// stage remains observable by its owner. Reusing the same key cannot launch a
// second sequence or change the requested print size.
func TestSavedRunObservation(t *testing.T) {
	db := databasetest.NewSQLite(t)
	principal := identity.Principal{Kind: identity.ActorHuman, Verified: true, Source: identity.SourceUIFailOpen, Subject: "test", CanonicalSubject: "fixture:one", Scopes: []string{"*"}, ExpiresAt: time.Now().Add(time.Hour)}
	ctx := access.WithOwner(identity.WithPrincipal(t.Context(), principal), "fixture:one")
	if _, err := db.ExecContext(ctx, jobs.Schema()+steps.Schema()); err != nil {
		t.Fatal(err)
	}
	store := storage.NewWithBlobStore(blobstore.NewMemoryBlobStore(), t.TempDir())
	manager := jobs.New(db, jobs.Config{Runner: func(context.Context, jobs.Job, func(int, string)) (jobs.Result, error) {
		return jobs.Result{}, errors.New("no model jobs in this fixture")
	}})
	if err := manager.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	engine := &steps.Engine{DB: db, Jobs: manager, Blobs: store, Guard: storage.DefaultGuard(), Lifetime: t.Context()}
	called := make(chan steps.Submission, 2)
	engine.AI = func(_ context.Context, sub steps.Submission) (string, error) {
		called <- sub
		return "", errors.New("test model offline")
	}
	h := runner{engine: engine}
	args := map[string]any{"width_in": 6, "height_in": 9, "seed": 0, "prompt": "Paper shapes"}
	request := toolCall(t, "book_art_cover", nil, args)
	request.Msg.OperationId = "81b3062d-be28-405e-961e-46820a916398"
	reply, err := h.RunTool(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	result := reply.Msg.GetSteps()
	if result.GetId() == "" || result.Revision == "" || result.OperationId != request.Msg.OperationId || result.StepCount != 3 {
		t.Fatalf("invalid steps receipt %v", result)
	}
	get := connect.NewRequest(&catalogv1.GetToolRunRequest{Id: result.Id})
	if _, err := h.GetToolRun(access.WithOwner(ctx, "fixture:other"), get); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("another caller could see the run: %v", err)
	}
	for until := time.Now().Add(5 * time.Second); ; {
		status, err := h.GetToolRun(ctx, get)
		if err != nil {
			t.Fatal(err)
		}
		if status.Msg.Status == "failed" {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("never observed the failed run, got %+v", status.Msg)
		}
		time.Sleep(time.Millisecond * 5)
	}
	same, err := h.RunTool(ctx, request)
	if err != nil || same.Msg.GetSteps().GetId() != result.Id {
		t.Fatalf("retry %v, %v", same, err)
	}
	args["width_in"] = 7
	changed := toolCall(t, "book_art_cover", nil, args)
	changed.Msg.OperationId = request.Msg.OperationId
	if _, err := h.RunTool(ctx, changed); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("changed dimensions reused an existing operation id: %v", err)
	}
	if len(called) != 1 {
		t.Fatalf("AI ran %d times", len(called))
	}
	if call := <-called; call.Seed != 0 || bytes.Contains(call.Params, []byte("width_in")) {
		t.Errorf("unexpected generation options %s", call.Params)
	}
}

func TestSavedRunStateAndInputErrors(t *testing.T) {
	h := runner{}
	words := map[string]any{"prompt": "paper triangles"}
	req := toolCall(t, "book_art_cover", nil, words)
	if _, err := h.RunTool(t.Context(), req); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("missing engine: %v", err)
	}
	if _, err := h.GetToolRun(t.Context(), connect.NewRequest(&catalogv1.GetToolRunRequest{Id: "unknown"})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("missing engine: %v", err)
	}
	h.engine = &steps.Engine{}
	req.Msg.Inputs = map[string]string{"image": "photo"}
	if _, err := h.RunTool(t.Context(), req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unexpected source: %v", err)
	}
	req.Msg.Inputs = nil
	req.Msg.Ai = &sharedv1.AIParams{Prompt: "duplicate"}
	if _, err := h.RunTool(t.Context(), req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("duplicate prompt: %v", err)
	}
	req.Msg.Ai = nil
	if _, err := h.RunTool(t.Context(), req); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("invalid UUID: %v", err)
	}
}
