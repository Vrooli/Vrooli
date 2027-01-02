package control

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/skills"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func skillsTestService(t *testing.T, capabilities ...string) (*Service, *sessionFixture) {
	t.Helper()
	fixture := &sessionFixture{Strategy: fakes.New("skills-fixture", strategy.StatusAvailable, capabilities...)}
	db, err := sql.Open("sqlite", "file:skills-test-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	svc, err := NewWithDB(registry.New(fixture), db, evidenceRoots(t))
	require.NoError(t, err)
	svc.devices.Upsert(devicedomain.Record{
		ID: "skills-device", StrategyID: fixture.ID(), Transport: "usb",
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
	})
	return svc, fixture
}

func TestAgentSessionSkillsProjectCatalogAndRunCatalogSkill(t *testing.T) {
	svc, fixture := skillsTestService(t, strategy.CapInput, strategy.CapScreenshot, strategy.CapSemanticTree, strategy.CapAppLifecycle)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "skills-device", Goal: "Use declared device skills", Modalities: []string{"state"},
	})
	require.NoError(t, err)

	projected, err := svc.AgentSessionSkills(ctx, "operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, session.ID, projected.SessionID)
	require.Equal(t, session.Revision, projected.Revision)
	require.Equal(t, "skills-device", projected.DeviceID)
	require.Equal(t, "usb", projected.Transport)
	require.Equal(t, 1, projected.CatalogVersion)
	require.NotEmpty(t, projected.Skills)

	byID := map[string]AgentSessionSkillView{}
	for _, view := range projected.Skills {
		byID[view.ID] = view
	}
	for _, id := range []string{"settle", "select-control", "type-into-control", "send-key", "launch-app", "assert-foreground"} {
		require.True(t, byID[id].Applicable, "%s gaps: %v", id, byID[id].Gaps)
	}
	require.Empty(t, byID["launch-app"].Gaps)

	result, err := svc.RunCatalogAgentSessionSkill(ctx, "operator", session.ID, AgentSessionSkillInput{
		Skill: "settle", Arguments: map[string]any{"settle_ms": float64(2), "count": float64(3)},
		ExpectedRevision: session.Revision,
	})
	require.NoError(t, err)
	require.Len(t, result.Outcomes, 3)
	for _, outcome := range result.Outcomes {
		require.Equal(t, "passed", outcome.Status, outcome.Message)
	}
	require.Greater(t, result.Session.Revision, session.Revision)
	found := false
	for _, event := range result.Session.Events {
		if event.Type == "skill_executed" {
			found = true
			require.Equal(t, "settle", event.Detail["skill"])
			require.Equal(t, "catalog", event.Detail["source"])
			require.Equal(t, 1, event.Detail["catalog_version"])
			require.Equal(t, 3, event.Detail["actions"])
			arguments, ok := event.Detail["arguments"].(map[string]any)
			require.True(t, ok)
			require.Equal(t, float64(3), arguments["count"])
		}
	}
	require.True(t, found, "catalog skill execution must record skill_executed with its arguments")

	keyed, err := svc.RunCatalogAgentSessionSkill(ctx, "operator", session.ID, AgentSessionSkillInput{
		Skill: "send-key", Arguments: map[string]any{"key": "KEYCODE_BACK"},
		ExpectedRevision: result.Session.Revision,
	})
	require.NoError(t, err)
	require.Len(t, keyed.Outcomes, 1)
	require.Equal(t, "passed", keyed.Outcomes[0].Status, keyed.Outcomes[0].Message)
	calls := fixture.Calls()
	require.NotEmpty(t, calls)
	require.NotNil(t, calls[len(calls)-1].Key)
	require.Equal(t, "KEYCODE_BACK", calls[len(calls)-1].Key.Key)
}

func TestRunCatalogAgentSessionSkillFailsClosed(t *testing.T) {
	svc, fixture := skillsTestService(t, strategy.CapScreenshot)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "skills-device", Goal: "Limited surface", Modalities: []string{"state"},
	})
	require.NoError(t, err)

	projected, err := svc.AgentSessionSkills(ctx, "operator", session.ID)
	require.NoError(t, err)
	byID := map[string]AgentSessionSkillView{}
	for _, view := range projected.Skills {
		byID[view.ID] = view
	}
	require.True(t, byID["settle"].Applicable)
	require.False(t, byID["launch-app"].Applicable)
	require.NotEmpty(t, byID["launch-app"].Gaps)
	require.NotEmpty(t, byID["send-key"].Gaps)

	_, err = svc.RunCatalogAgentSessionSkill(ctx, "operator", session.ID, AgentSessionSkillInput{
		Skill: "unknown", ExpectedRevision: session.Revision,
	})
	require.ErrorContains(t, err, "unknown device skill")

	_, err = svc.RunCatalogAgentSessionSkill(ctx, "operator", session.ID, AgentSessionSkillInput{
		Skill: "launch-app", ExpectedRevision: session.Revision,
	})
	require.ErrorContains(t, err, "requires argument \"package\"")

	_, err = svc.RunCatalogAgentSessionSkill(ctx, "operator", session.ID, AgentSessionSkillInput{
		Skill: "settle", Arguments: map[string]any{"count": float64(2)}, ExpectedRevision: session.Revision + 1,
	})
	require.ErrorIs(t, err, ErrAgentSessionStale)

	before := len(fixture.Calls())
	_, err = svc.RunCatalogAgentSessionSkill(ctx, "operator", session.ID, AgentSessionSkillInput{
		Skill: "launch-app", Arguments: map[string]any{"package": "com.example.app"}, ExpectedRevision: session.Revision,
	})
	require.ErrorContains(t, err, "not applicable")
	require.Len(t, fixture.Calls(), before, "an inapplicable skill must fail before actuation")
	require.Empty(t, fixture.LifecycleCalls(), "an inapplicable skill must fail before lifecycle dispatch")

	_, err = svc.RunCatalogAgentSessionSkill(ctx, "other-owner", session.ID, AgentSessionSkillInput{
		Skill: "settle", ExpectedRevision: session.Revision,
	})
	require.ErrorIs(t, err, ErrAgentSessionNotFound)
}

func TestSetSkillCatalogReplacesProjection(t *testing.T) {
	svc, _ := skillsTestService(t, strategy.CapInput)
	raw := []byte(`{
		"schema": "device-control.skills.catalog/v1",
		"version": 7,
		"skills": [{"id": "operator-wait", "name": "Operator wait", "description": "Operator declared", "steps": [{"kind": "wait"}]}]
	}`)
	catalog, err := skills.ParseCatalog(raw)
	require.NoError(t, err)
	svc.SetSkillCatalog(catalog)
	ctx := context.Background()
	session, err := svc.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "skills-device", Goal: "Overlay", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	projected, err := svc.AgentSessionSkills(ctx, "operator", session.ID)
	require.NoError(t, err)
	require.Equal(t, 7, projected.CatalogVersion)
	require.Len(t, projected.Skills, 1)
	require.Equal(t, "operator-wait", projected.Skills[0].ID)
	require.True(t, projected.Skills[0].Applicable)
}
