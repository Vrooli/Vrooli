package control

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestPlanKnownGoalUsesSingleConfirmedGraphRouteOwner(t *testing.T) {
	db, err := sql.Open("sqlite", "file:known-goal-route-owner-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	adapter := fakes.New("route-owner-fixture", strategy.StatusAvailable, strategy.CapInput, strategy.CapSemanticTree)
	svc, err := NewWithDB(strategyregistry.New(adapter), db)
	require.NoError(t, err)
	const deviceID = "route-owner-device"
	from := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Home", Enabled: true}, {Text: "Settings", Clickable: true, Enabled: true}}}
	middle := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "Settings", Enabled: true}, {Text: "System", Clickable: true, Enabled: true}}}
	terminal := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{Text: "System", Enabled: true}, {Text: "About", Selected: boolPointer(true)}}}
	goalKey, err := flows.HashAgentPayload(map[string]string{"goal": "open system about"})
	require.NoError(t, err)
	now := time.Now().UTC()
	first := navigationmemory.Transition{From: navigationmemory.Fingerprint(from), Action: "click", Target: "Settings", To: navigationmemory.Fingerprint(middle), Evidence: "run-1", Confirmed: true}
	second := navigationmemory.Transition{From: navigationmemory.Fingerprint(middle), Action: "click", Target: "System", To: navigationmemory.Fingerprint(terminal), Evidence: "run-2", Confirmed: true}
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, first, now))
	require.NoError(t, svc.RememberNavigationTransition(context.Background(), deviceID, second, now))
	require.NoError(t, svc.RememberVerifiedGoal(context.Background(), deviceID, goalKey, terminal, "terminal-assertion", now))

	path, found, err := svc.PlanKnownGoal(context.Background(), deviceID, goalKey, from)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, []navigationmemory.Transition{first, second}, path)
	require.Empty(t, adapter.Calls(), "planning a known route reads local graph state only")
}

func boolPointer(value bool) *bool { return &value }
