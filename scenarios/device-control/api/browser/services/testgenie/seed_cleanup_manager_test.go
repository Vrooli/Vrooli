package testgenie

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

type stubExecutionReader struct {
	status string
	err    error
}

func (s *stubExecutionReader) GetExecution(ctx context.Context, id uuid.UUID) (*database.ExecutionIndex, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &database.ExecutionIndex{
		ID:     id,
		Status: s.status,
	}, nil
}

func TestSeedCleanupManager_CleansUpCompletedExecution(t *testing.T) {
	execID := uuid.New()
	seedScenario := "device-control"
	cleanupToken := "cleanup-token"

	errCh := make(chan error, 1)
	cleanupCalled := make(chan struct{}, 1)
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			errCh <- fmt.Errorf("expected POST, got %s", r.Method)
			http.Error(w, "invalid method", http.StatusMethodNotAllowed)
			return
		}
		if !strings.Contains(r.URL.Path, "/api/v1/scenarios/"+seedScenario+"/playbooks/seed/cleanup") {
			errCh <- fmt.Errorf("unexpected cleanup path: %s", r.URL.Path)
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}
		var payload struct {
			CleanupToken string `json:"cleanup_token"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			errCh <- fmt.Errorf("decode cleanup payload: %w", err)
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		if payload.CleanupToken != cleanupToken {
			errCh <- fmt.Errorf("expected cleanup_token %q, got %q", cleanupToken, payload.CleanupToken)
			http.Error(w, "invalid token", http.StatusBadRequest)
			return
		}
		cleanupCalled <- struct{}{}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":   "cleaned",
			"scenario": seedScenario,
			"run_id":   "run-1",
		})
	}))

	resolver := discovery.NewStaticResolver(server.URL)
	client := NewClient(resolver, server.Client())

	manager := &SeedCleanupManager{
		exec:          &stubExecutionReader{status: database.ExecutionStatusCompleted},
		client:        client,
		log:           logrus.New(),
		pollInterval:  time.Second,
		maxWait:       time.Minute,
		retryInterval: 0,
		jobs:          map[uuid.UUID]*seedCleanupJob{},
	}

	if err := manager.Schedule(execID.String(), seedScenario, cleanupToken); err != nil {
		t.Fatalf("schedule cleanup: %v", err)
	}

	manager.processJobs()

	select {
	case err := <-errCh:
		t.Fatalf("cleanup handler error: %v", err)
	default:
	}
	select {
	case <-cleanupCalled:
	default:
		t.Fatalf("expected cleanup to be called")
	}
	if len(manager.jobs) != 0 {
		t.Fatalf("expected cleanup job to be removed")
	}
}
