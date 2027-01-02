package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"workspace-sandbox/internal/testutil/mocks/sandboxiface"
	"workspace-sandbox/internal/types"
)

func TestUndoNamesTheFilesThatStopIt(t *testing.T) {
	id := uuid.New()
	live := newLive(t, &sandboxiface.FakeService{
		UndoFn: func(_ context.Context, req *types.UndoRequest) (*types.UndoResult, error) {
			if req.SandboxID != id || req.Actor != "sam" {
				t.Fatalf("request changed on the way: %+v", req)
			}
			return nil, &types.UndoRefusedError{Reason: "Changed since: a.go.", ChangedFiles: []string{"a.go"}}
		},
		CheckUndoFn: func(context.Context, uuid.UUID) (*types.UndoState, error) {
			return &types.UndoState{SandboxID: id, CanUndo: true}, nil
		},
	})

	response, body := live.DoJSON(t, "POST", sandboxesPath(id, "/undo"), `{"actor":"sam"}`)
	var refusal struct {
		Error   string `json:"error"`
		Details struct {
			Code         string   `json:"code"`
			ChangedFiles []string `json:"changedFiles"`
		} `json:"details"`
	}
	if err := json.Unmarshal(body, &refusal); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusConflict || refusal.Details.Code != "UNDO_REFUSED" ||
		len(refusal.Details.ChangedFiles) != 1 || refusal.Details.ChangedFiles[0] != "a.go" {
		t.Fatalf("HTTP %d: %s", response.StatusCode, body)
	}

	response, body = live.DoJSON(t, "GET", sandboxesPath(id, "/undo"), "")
	var state types.UndoState
	if err := json.Unmarshal(body, &state); err != nil || response.StatusCode != http.StatusOK || !state.CanUndo {
		t.Fatalf("HTTP %d: %s (%v)", response.StatusCode, body, err)
	}
	if response, _ = live.DoJSON(t, "POST", sandboxesPath(id, "/undo"), `{"force":true}`); response.StatusCode != http.StatusBadRequest {
		t.Fatalf("an unknown option was accepted: HTTP %d", response.StatusCode)
	}
}
