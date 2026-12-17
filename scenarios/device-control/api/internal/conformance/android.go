// Package conformance owns device-control's provider-neutral Android
// capability self-test. Generated-app behavior belongs to the Android ramp;
// this package only proves that a device can provide the verbs it advertises.
package conformance

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const PlanID = "android-device-capability-self-test-v1"

type Step = execution.Step

func cloneSteps(steps []Step) []Step {
	copy := slices.Clone(steps)
	for i := range copy {
		copy[i].RequiredCapabilities = slices.Clone(copy[i].RequiredCapabilities)
		copy[i].Preconditions = slices.Clone(copy[i].Preconditions)
		copy[i].Postconditions = slices.Clone(copy[i].Postconditions)
		copy[i].Arguments = maps.Clone(copy[i].Arguments)
	}
	return copy
}

type Chapter struct {
	ID                   string   `json:"id"`
	Purpose              string   `json:"purpose"`
	Expected             string   `json:"expected"`
	RequiredCapabilities []string `json:"required_capabilities"`
	Steps                []Step   `json:"steps"`
}

type VerbRoute struct {
	Verb                    string   `json:"verb"`
	DirectRoute             string   `json:"direct_route"`
	DirectCapabilities      []string `json:"direct_capabilities"`
	DirectInterfaces        []string `json:"direct_interfaces"`
	FlowSteps               []Step   `json:"flow_steps"`
	FlowInterfaces          []string `json:"flow_interfaces"`
	TypedVerification       string   `json:"typed_verification"`
	OutcomeContract         string   `json:"outcome_contract"`
	CredentialRequirement   string   `json:"credential_requirement"`
	FlowRequireUnlocked     bool     `json:"flow_require_unlocked,omitempty"`
	FlowAuthProfileRequired bool     `json:"flow_auth_profile_required,omitempty"`
}

func (r VerbRoute) Flow() execution.Flow {
	steps := cloneSteps(r.FlowSteps)
	return execution.Flow{ID: PlanID + ":verb:" + r.Verb, Name: "conformance " + r.Verb, Steps: steps, RequireUnlocked: r.FlowRequireUnlocked}
}

// FlowWithAuthProfile binds the caller's device-scoped profile reference to
// routes that require temporary authentication. The profile resolves its
// secret at execution time; this conformance plan never contains credential
// material or guesses a profile ID.
func (r VerbRoute) FlowWithAuthProfile(profileID string) execution.Flow {
	flow := r.Flow()
	if r.FlowAuthProfileRequired {
		flow.AuthProfileID = strings.TrimSpace(profileID)
	}
	return flow
}

type Plan struct {
	SchemaVersion string      `json:"schema_version"`
	ID            string      `json:"id"`
	Platform      string      `json:"platform"`
	DeviceKind    string      `json:"device_kind"`
	Chapters      []Chapter   `json:"chapters"`
	VerbRoutes    []VerbRoute `json:"verb_routes"`
}

// Supply each operation's catalog capability. Recipes specify only extra
// constraints, such as requiring the semantic tree for a tree-specific test.
func bindCapabilities(steps []Step) []string {
	var required []string
	for i := range steps {
		step := &steps[i]
		if primary := strategy.Operation(step.Kind).Capability; primary != "" {
			step.RequiredCapabilities = append([]string{primary}, step.RequiredCapabilities...)
		}
		for _, name := range step.RequiredCapabilities {
			if !slices.Contains(required, name) {
				required = append(required, name)
			}
		}
	}
	return required
}

func AndroidCapabilityPlan() Plan {
	plan := Plan{
		SchemaVersion: "android-device-capability.v1",
		ID:            PlanID,
		Platform:      "android",
		DeviceKind:    "physical-or-emulator",
		VerbRoutes:    AndroidVerbRoutes(),
		Chapters: []Chapter{
			{ID: "device_observation", Purpose: "Capture one redacted device frame.", Expected: "the device exposes a visible surface", Steps: []Step{{ID: "observe", Kind: "observe"}}},
			{ID: "input_dispatch", Purpose: "Dispatch a provider-neutral input action.", Expected: "input dispatch completes without bypassing the strategy", Steps: []Step{{ID: "key", Kind: "key", Target: "KEYCODE_BACK"}}},
			{ID: "semantic_resolution", Purpose: "Resolve a semantic target through the device strategy.", Expected: "semantic resolution returns a governed target", Steps: []Step{{ID: "semantic", Kind: "semantic-target", Target: "device-control-self-test", RequiredCapabilities: []string{strategy.CapSemanticTree}}}},
			{ID: "network_control", Purpose: "Exercise the network-control verb and restore connectivity.", Expected: "network state can be changed and restored", Steps: []Step{{ID: "offline", Kind: "network", Target: "offline"}, {ID: "online", Kind: "network", Target: "online"}}},
			{ID: "screen_recording", Purpose: "Capture a short native evidence recording.", Expected: "recording is measurable and redacted", Steps: []Step{
				{ID: "record", Kind: "recording-start"},
				{ID: "interval", Kind: "wait", Arguments: map[string]any{"settle_ms": 1000}},
				{ID: "stop", Kind: "recording-stop", Target: "record", Arguments: map[string]any{"minimum_duration_ms": 500}},
			}},
		},
	}
	for i := range plan.Chapters {
		chapter := &plan.Chapters[i]
		chapter.RequiredCapabilities = bindCapabilities(chapter.Steps)
	}
	return plan
}

// AndroidVerbRoutes exposes the supported direct/flow pairs without
// credentials or dispatch. Each call creates fresh routes for its caller.
func AndroidVerbRoutes() []VerbRoute {
	routes := []VerbRoute{
		{Verb: "wake", DirectRoute: "POST /devices/{id}/screen operation=wake", DirectCapabilities: []string{"screen-control"}, DirectInterfaces: []string{"ScreenController", "StateReader"}, FlowSteps: []Step{{ID: "wake", Kind: "screen", Target: "wake", Postconditions: []execution.Condition{{Kind: "screen-on"}}}}, FlowInterfaces: []string{"ScreenController", "StateReader"}, TypedVerification: "fresh StateReader screen_state=on", CredentialRequirement: "none; fixture starts unlocked"},
		{Verb: "sleep", DirectRoute: "POST /devices/{id}/screen operation=sleep", DirectCapabilities: []string{"screen-control"}, DirectInterfaces: []string{"ScreenController", "StateReader"}, FlowSteps: []Step{{ID: "sleep", Kind: "screen", Target: "sleep", Postconditions: []execution.Condition{{Kind: "screen-off"}}}}, FlowInterfaces: []string{"ScreenController", "StateReader"}, TypedVerification: "fresh StateReader screen_state=off", CredentialRequirement: "none"},
		{Verb: "ready", DirectRoute: "POST /devices/{id}/screen operation=ready auth_profile_id=<caller-supplied-profile>", DirectCapabilities: []string{"screen-control"}, DirectInterfaces: []string{"ScreenController", "StateReader", "Unlocker"}, FlowSteps: []Step{{ID: "wake", Kind: "screen", Target: "wake", Postconditions: []execution.Condition{{Kind: "screen-on"}, {Kind: "device-unlocked"}}}}, FlowInterfaces: []string{"ScreenController", "StateReader", "Unlocker"}, TypedVerification: "fresh screen-on and device-unlocked state before safety restoration", CredentialRequirement: "caller supplies an active device-bound auth profile ID; secret is resolved by the auth store at execution and never included in this plan", FlowRequireUnlocked: true, FlowAuthProfileRequired: true},
		{Verb: "home", DirectRoute: "POST /devices/{id}/screen operation=ready home=true auth_profile_id=<caller-supplied-profile>", DirectCapabilities: []string{"screen-control"}, DirectInterfaces: []string{"ScreenController", "StateReader", "HomeNavigator", "Inspector", "Unlocker"}, FlowSteps: []Step{{ID: "home", Kind: "key", Target: "KEYCODE_HOME"}, {ID: "home-foreground", Kind: "assert-foreground", Target: "com.example.home"}}, FlowInterfaces: []string{"InputActuator", "StateReader", "Unlocker"}, TypedVerification: "fresh foreground package equals expected Home", CredentialRequirement: "caller supplies an active device-bound auth profile ID only when locked; secret is resolved at execution and never included in this plan", FlowRequireUnlocked: true, FlowAuthProfileRequired: true},
		{Verb: "launch", DirectRoute: "POST /apps/launch", DirectCapabilities: []string{"app-lifecycle"}, DirectInterfaces: []string{"AppLifecycle", "StateReader"}, FlowSteps: []Step{{ID: "launch", Kind: "launch", Target: "com.example.app"}, {ID: "foreground", Kind: "assert-foreground", Target: "com.example.app"}}, FlowInterfaces: []string{"AppLifecycle", "StateReader"}, TypedVerification: "fresh foreground package equals requested package", CredentialRequirement: "none"},
		{Verb: "install", DirectRoute: "POST /apps/install", DirectCapabilities: []string{"app-lifecycle", "input"}, DirectInterfaces: []string{"AppLifecycle", "InputActuator", "APKInspector"}, FlowSteps: []Step{{ID: "install", Kind: "install-artifact", Arguments: map[string]any{"artifact_ref": "android-debug:" + strings.Repeat("0", 64), "package": "com.example.app", "version_name": "1"}, RequiredCapabilities: []string{strategy.CapInput}}}, FlowInterfaces: []string{"AppLifecycle", "InputActuator", "VerifiedArtifactResolver"}, TypedVerification: "direct package/version readback matches local APK inspection; flow package/version/signer match immutable artifact", CredentialRequirement: "none"},
		{Verb: "capture", DirectRoute: "POST /capture kind=screenshot", DirectCapabilities: []string{"screenshot"}, DirectInterfaces: []string{"Observer"}, FlowSteps: []Step{{ID: "capture", Kind: "observe"}}, FlowInterfaces: []string{"Observer"}, TypedVerification: "persisted screenshot evidence reference", CredentialRequirement: "none; fixture starts unlocked"},
	}
	for i := range routes {
		bindCapabilities(routes[i].FlowSteps)
		routes[i].OutcomeContract = "dispatch status, fresh observation, postcondition, and causality are separate; transport acknowledgement alone is not verified success"
	}
	return routes
}

// AndroidPlan remains a narrow compatibility name for callers that request
// device-control's Android plan. It is deliberately the capability self-test;
// it never names a generated app or fixture.
func AndroidPlan() Plan { return AndroidCapabilityPlan() }

func (p Plan) Validate() error {
	if p.SchemaVersion == "" || p.ID != PlanID || p.Platform != "android" || p.DeviceKind == "" {
		return fmt.Errorf("invalid Android device capability plan identity")
	}
	if len(p.Chapters) != 5 {
		return fmt.Errorf("Android device capability plan has %d chapters, want 5", len(p.Chapters))
	}
	if len(p.VerbRoutes) != 7 {
		return fmt.Errorf("Android device capability plan has %d direct/flow routes, want 7", len(p.VerbRoutes))
	}
	seenVerbs := make(map[string]bool, len(p.VerbRoutes))
	for _, route := range p.VerbRoutes {
		if strings.TrimSpace(route.Verb) == "" || seenVerbs[route.Verb] || strings.TrimSpace(route.DirectRoute) == "" || len(route.DirectCapabilities) == 0 || len(route.DirectInterfaces) == 0 || len(route.FlowSteps) == 0 || len(route.FlowInterfaces) == 0 || strings.TrimSpace(route.TypedVerification) == "" || strings.TrimSpace(route.OutcomeContract) == "" || strings.TrimSpace(route.CredentialRequirement) == "" {
			return fmt.Errorf("invalid or duplicate direct/flow route for verb %q", route.Verb)
		}
		seenVerbs[route.Verb] = true
		flowHasCapability := false
		for _, step := range route.FlowSteps {
			if strings.TrimSpace(step.ID) == "" || strategy.Operation(step.Kind).Route == 0 {
				return fmt.Errorf("verb %q contains incomplete flow step", route.Verb)
			}
			flowHasCapability = flowHasCapability || len(step.RequiredCapabilities) > 0
		}
		if !flowHasCapability {
			return fmt.Errorf("verb %q flow has no declared capability", route.Verb)
		}
		if route.FlowAuthProfileRequired && !route.FlowRequireUnlocked {
			return fmt.Errorf("verb %q requires an auth profile but does not require unlocked state", route.Verb)
		}
		if (route.Verb == "ready" || route.Verb == "home") && (!route.FlowRequireUnlocked || !route.FlowAuthProfileRequired) {
			return fmt.Errorf("%s route must require unlocked state and allow a caller-supplied auth profile", route.Verb)
		}
	}
	seen := make(map[string]bool, len(p.Chapters))
	for _, chapter := range p.Chapters {
		if strings.TrimSpace(chapter.ID) == "" || seen[chapter.ID] {
			return fmt.Errorf("duplicate or empty capability chapter %q", chapter.ID)
		}
		seen[chapter.ID] = true
		if len(chapter.Steps) == 0 || strings.TrimSpace(chapter.Expected) == "" {
			return fmt.Errorf("capability chapter %q has no bounded steps or expected result", chapter.ID)
		}
		for _, step := range chapter.Steps {
			if strings.TrimSpace(step.ID) == "" || strategy.Operation(step.Kind).Route == 0 || step.TimeoutMS < 0 || step.TimeoutMS > 10*60*1000 {
				return fmt.Errorf("capability chapter %q contains an invalid step", chapter.ID)
			}
		}
	}
	return nil
}

func (c Chapter) Flow() execution.Flow {
	steps := cloneSteps(c.Steps)
	return execution.Flow{ID: PlanID + ":" + c.ID, Name: c.Purpose, Steps: steps}
}
