package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/agentmanager"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/memory"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository/sqlite"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type testAttachedVerifier struct{}

func (testAttachedVerifier) VerifyAttachedIdentity(_ context.Context, token string) (*agentmanager.AttachedIdentity, error) {
	session := "codex-one"
	switch token {
	case "first", "second":
	case "other":
		session = "codex-two"
	default:
		return nil, agentmanager.ErrAgentIdentityRejected
	}
	return &agentmanager.AttachedIdentity{RunID: token, HarnessKind: "codex", HarnessSession: session, WebConsoleSessionID: "session"}, nil
}
func TestOwnerAlertAcknowledgment(t *testing.T) {
	db, err := sqlite.NewInMemoryRepository()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for name, repo := range map[string]repository.AlertRepository{"sqlite": db, "memory": memory.NewRepository()} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			for _, id := range []string{"cpu", services.RuleOwnerActionAge} {
				if err := repo.CreateAlert(ctx, &models.Alert{ID: id, Timestamp: time.Now().UTC(), Type: services.ConditionAlertType, MetricName: id, Details: map[string]any{"owner_id": "agent-scope:vrooli-agent-codex-one"}}); err != nil {
					t.Fatal(err)
				}
			}
			original, err := repo.GetAlert(ctx, "cpu")
			if err != nil {
				t.Fatal(err)
			}
			changed, err := repo.GetAlert(ctx, "cpu")
			if err != nil {
				t.Fatal(err)
			}
			changed.Details["owner_id"] = "agent-scope:vrooli-agent-codex-two"
			if err := repo.UpdateAlert(ctx, changed); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(repo.AcknowledgeAlert(ctx, original, "agent-run:first"), repository.ErrAlertChanged) {
				t.Fatal("stale owner accepted")
			}
			if err := repo.UpdateAlert(ctx, original); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			NewOwnerAlertsHandler(nil, repo, testAttachedVerifier{}).Register(mux)
			ack := func(token, id string) int {
				req := httptest.NewRequest("POST", "/api/v1/owner/alerts/"+id+"/acknowledge", nil)
				if token != "" {
					req.Header.Set("X-Agent-Identity-Token", token)
				}
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, req)
				if w.Code == 200 {
					var receipt ownerAlertAckResponse
					if json.Unmarshal(w.Body.Bytes(), &receipt) != nil || receipt.AcknowledgedByRun != token || !receipt.Acknowledged || !receipt.FixReceiptNeeded {
						t.Errorf("bad receipt %s", w.Body)
					}
				}
				return w.Code
			}
			if ack("", "cpu") != 401 || ack("invalid", "cpu") != 401 || ack("other", "cpu") != 404 || ack("first", services.RuleOwnerActionAge) != 404 {
				t.Fatal("invalid scope or derived notice accepted")
			}
			start := make(chan struct{})
			results := make(chan int, 2)
			for _, token := range []string{"first", "second"} {
				go func(token string) { <-start; results <- ack(token, "cpu") }(token)
			}
			close(start)
			a, b := <-results, <-results
			if !(a == 200 && b == 409 || a == 409 && b == 200) {
				t.Fatalf("competing results %d %d", a, b)
			}
			stored, err := repo.GetAlert(ctx, "cpu")
			if err != nil || stored.AckedAt == nil || stored.ResolvedAt != nil {
				t.Fatalf("expected active acknowledged alert %v %v", stored, err)
			}
			winner := stored.AckedBy[len("agent-run:"):]
			if ack(winner, "cpu") != 200 {
				t.Fatal("retry failed")
			}
			after, err := repo.GetAlert(ctx, "cpu")
			if err != nil || !after.AckedAt.Equal(*stored.AckedAt) {
				t.Fatal("ack time changed")
			}
			if err := repo.ResolveAlert(ctx, "cpu"); err != nil {
				t.Fatal(err)
			}
			if ack(winner, "cpu") != 404 || !errors.Is(repo.AcknowledgeAlert(ctx, stored, stored.AckedBy), repository.ErrAlertChanged) {
				t.Fatal("closed alert accepted stale write")
			}
		})
	}
}
