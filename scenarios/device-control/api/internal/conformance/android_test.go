package conformance

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAndroidCapabilityPlanContainsOnlyDeviceOwnedChapters(t *testing.T) {
	plan := AndroidCapabilityPlan()
	require.NoError(t, plan.Validate())
	require.Equal(t, PlanID, plan.ID)
	require.Len(t, plan.Chapters, 5)
	require.Equal(t, "device_observation", plan.Chapters[0].ID)
	for _, chapter := range plan.Chapters {
		require.NotContains(t, chapter.Purpose, "fixture")
		for _, step := range chapter.Steps {
			require.NotContains(t, step.Target, "hello-mobile")
		}
	}
}

func TestCapabilityChapterFlowContainsNoGeneratedAppIdentity(t *testing.T) {
	flow := AndroidCapabilityPlan().Chapters[0].Flow()
	require.Equal(t, PlanID+":device_observation", flow.ID)
	require.Len(t, flow.Steps, 1)
	require.Equal(t, "observe", flow.Steps[0].Kind)
	require.NotContains(t, flow.Name, "apk")
}

func TestAndroidCapabilityPlanRejectsUnboundedSteps(t *testing.T) {
	plan := AndroidCapabilityPlan()
	plan.Chapters[0].Steps[0].TimeoutMS = 11 * 60 * 1000
	require.Error(t, plan.Validate())
}

func TestAndroidVerbRoutesPairDirectAndFlowConformance(t *testing.T) {
	plan := AndroidCapabilityPlan()
	require.NoError(t, plan.Validate())
	wantVerbs := []string{"wake", "sleep", "ready", "home", "launch", "install", "capture"}
	require.Len(t, plan.VerbRoutes, len(wantVerbs))
	for index, route := range plan.VerbRoutes {
		require.Equal(t, wantVerbs[index], route.Verb)
		require.NotEmpty(t, route.DirectRoute)
		require.NotEmpty(t, route.DirectCapabilities)
		require.NotEmpty(t, route.DirectInterfaces)
		require.NotEmpty(t, route.FlowInterfaces)
		require.NotEmpty(t, route.TypedVerification)
		require.Contains(t, route.OutcomeContract, "transport acknowledgement alone is not verified success")
		require.NotEmpty(t, route.CredentialRequirement)
		require.NotEmpty(t, route.FlowSteps)
		for _, step := range route.FlowSteps {
			require.NotEmpty(t, step.ID)
			require.NotEmpty(t, step.Kind)
		}
		flow := route.Flow()
		require.Equal(t, PlanID+":verb:"+route.Verb, flow.ID)
		require.Len(t, flow.Steps, len(route.FlowSteps))
	}
	ready := plan.VerbRoutes[2]
	require.Contains(t, ready.CredentialRequirement, "caller supplies an active device-bound auth profile ID")
	require.True(t, ready.FlowRequireUnlocked)
	require.True(t, ready.FlowAuthProfileRequired)
	require.Contains(t, ready.DirectInterfaces, "Unlocker")
	require.Contains(t, ready.FlowInterfaces, "Unlocker")
	require.True(t, ready.Flow().RequireUnlocked)
	require.Empty(t, ready.Flow().AuthProfileID, "profile is supplied at execution, never guessed by the plan")
	boundReady := ready.FlowWithAuthProfile("operator-profile")
	require.Equal(t, "operator-profile", boundReady.AuthProfileID)
	require.True(t, boundReady.RequireUnlocked)
	require.NotContains(t, ready.CredentialRequirement, "secret value")
	home := plan.VerbRoutes[3]
	require.True(t, home.FlowRequireUnlocked, "Home flow must preserve direct ready/unlock precondition")
	require.True(t, home.FlowAuthProfileRequired, "locked Home route accepts only a caller-bound profile")
	require.Contains(t, home.DirectInterfaces, "Unlocker")
	require.Contains(t, home.FlowInterfaces, "Unlocker")
	require.Equal(t, "operator-profile", home.FlowWithAuthProfile("operator-profile").AuthProfileID)
	install := plan.VerbRoutes[5]
	require.Contains(t, install.TypedVerification, "local APK inspection")
	require.Contains(t, install.TypedVerification, "immutable artifact")
	require.Contains(t, install.DirectInterfaces, "APKInspector")
	require.Contains(t, install.FlowInterfaces, "VerifiedArtifactResolver")
}

func TestAndroidVerbRouteRejectsMissingExecutableOrReadbackContract(t *testing.T) {
	for _, mutate := range []func(*Plan){
		func(plan *Plan) { plan.VerbRoutes[0].DirectRoute = "" },
		func(plan *Plan) { plan.VerbRoutes[0].DirectCapabilities = nil },
		func(plan *Plan) { plan.VerbRoutes[0].FlowSteps = nil },
		func(plan *Plan) { plan.VerbRoutes[0].TypedVerification = "" },
		func(plan *Plan) { plan.VerbRoutes[0].OutcomeContract = "" },
		func(plan *Plan) { plan.VerbRoutes[2].FlowAuthProfileRequired = false },
		func(plan *Plan) { plan.VerbRoutes[2].FlowRequireUnlocked = false },
		func(plan *Plan) { plan.VerbRoutes[0].Verb = plan.VerbRoutes[1].Verb },
	} {
		plan := AndroidCapabilityPlan()
		mutate(&plan)
		require.Error(t, plan.Validate())
	}
}
