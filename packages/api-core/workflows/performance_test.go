package workflows

import "testing"

func TestPerformanceAdmissionDoesNotExpandScheduledObservers(t *testing.T) {
	raw := []byte(`{"metadata":{"execution_mode":"observer","labels":{"intent":"performance","reset":"none"}},"nodes":[
		{"id":"route","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"scenario":"@scenario/self","scenario_path":"/devices"}}},
		{"id":"ready","action":{"type":"ACTION_TYPE_WAIT","wait":{"selector":"@selector/pages.inventory"}}},
		{"id":"scroll","action":{"type":"ACTION_TYPE_SCROLL","scroll":{"delta_y":600}}}]}`)
	def, err := DecodeDefinitionJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckPerformanceInteraction(def, "device-control"); err != nil {
		t.Fatal(err)
	}
	if err := CheckObserverDefinition(def); err == nil {
		t.Fatal("scroll admitted outside performance capture")
	}
	if err := CheckPerformanceInteraction(def, ""); err == nil {
		t.Fatal("scenario navigation admitted without a scenario")
	}
	nav := def.Nodes[0].Action.GetNavigate()
	for _, path := range []string{"https://example.invalid", "//example.invalid", "/%2Fexample.invalid", "/%5Cexample.invalid"} {
		nav.ScenarioPath = &path
		if err := CheckPerformanceInteraction(def, "device-control"); err == nil {
			t.Errorf("accepted foreign path %q", path)
		}
	}
}

func TestPerformanceAdmissionRejectsHiddenMutationAndUnboundTargets(t *testing.T) {
	for name, raw := range map[string]string{
		"script":         `{"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"expression":"true"}}}]}`,
		"click":          `{"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#save"}}}]}`,
		"assert":         `{"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_ASSERT","assert":{}}}]}`,
		"mismatch":       `{"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_SCROLL","click":{"selector":"#save"}}}]}`,
		"cross-scenario": `{"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"scenario":"other"}}}]}`,
		"url":            `{"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":"http://example.invalid/","scenario":"demo"}}}]}`,
		"approval":       `{"metadata":{"labels":{"requires_confirmation":"true"}},"flow_definition":{"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_SCROLL","scroll":{}}}]}}`,
		"mutating":       `{"metadata":{"execution_mode":"mutating"},"flow_definition":{"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_SCROLL","scroll":{}}}]}}`,
		"reset":          `{"metadata":{"reset":"full"},"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`,
		"seed":           `{"metadata":{"labels":{"seed":"load"}},"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`,
		"lease":          `{"metadata":{"labels":{"routed_isolation":"true"}},"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`,
		"headers":        `{"settings":{"browser_profile":{"extra_headers":{"X-Header":"denied"}}},"nodes":[{"id":"unsafe","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			def, err := DecodeDefinitionJSON([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			if err := CheckPerformanceInteraction(def, "demo"); err == nil {
				t.Fatal("unsafe interaction accepted")
			}
		})
	}
}
