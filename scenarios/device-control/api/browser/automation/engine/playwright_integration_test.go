package engine

import (
	"context"
	"testing"

	"github.com/google/uuid"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/integration"
)

// Requires a running Playwright driver (PLAYWRIGHT_DRIVER_URL). Skipped otherwise.
func TestPlaywrightEngine_IntegrationSmoke(t *testing.T) {
	integration.RequireEnv(t, "PLAYWRIGHT_DRIVER_URL", "Playwright engine smoke test")

	broker, err := session.NewManager(session.WithLogger(nil))
	if err != nil {
		t.Fatalf("session broker init: %v", err)
	}
	eng, err := NewPlaywrightEngineWithSessionManager(broker, nil)
	if err != nil {
		t.Fatalf("engine init: %v", err)
	}

	sess, err := eng.StartSession(context.Background(), SessionSpec{
		ExecutionID:    uuid.New(),
		WorkflowID:     uuid.New(),
		ViewportWidth:  1200,
		ViewportHeight: 800,
	})
	if err != nil {
		t.Fatalf("start session: %v", err)
	}
	defer sess.Close(context.Background())

	out, err := sess.Run(context.Background(), contracts.CompiledInstruction{
		Index:  0,
		NodeID: "nav-1",
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_NAVIGATE,
			Params: &basactions.ActionDefinition_Navigate{
				Navigate: &basactions.NavigateParams{Url: "https://example.com"},
			},
		},
	})
	if err != nil {
		t.Fatalf("run navigate: %v", err)
	}
	if !out.Success {
		t.Fatalf("navigate failed: %+v", out.Failure)
	}
	if out.Screenshot == nil {
		t.Fatalf("expected screenshot in outcome")
	}
}
