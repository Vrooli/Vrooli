package flows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestAgentObservationPolicyConfigIsStrictAndRevisioned(t *testing.T) {
	t.Run("missing default config keeps the built-in policy", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
		policy, err := NewAgentObservationPolicyFromFile("")
		if err != nil {
			t.Fatal(err)
		}
		if policy != DefaultAgentObservationPolicy() {
			t.Fatalf("missing optional config returned %+v, want default %+v", policy, DefaultAgentObservationPolicy())
		}
	})

	t.Run("valid policy gets content-addressed revision", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "policy.json")
		contents := []byte(`{"version":1,"mode":"accessibility-first"}`)
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		policy, err := NewAgentObservationPolicyFromFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if policy.Mode != "accessibility-first" || !strings.HasPrefix(policy.Revision, "sha256:") {
			t.Fatalf("unexpected policy identity: %+v", policy)
		}
	})

	for name, contents := range map[string]string{
		"unknown field":       `{"version":1,"mode":"available","unexpected":true}`,
		"unsupported version": `{"version":2,"mode":"available"}`,
		"unsupported mode":    `{"version":1,"mode":"semantic-first"}`,
		"multiple objects":    `{"version":1,"mode":"available"} {}`,
		"surrounding spaces":  `{"version":1,"mode":" available "}`,
	} {
		t.Run(name+" is rejected", func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy.json")
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := NewAgentObservationPolicyFromFile(path); err == nil {
				t.Fatal("invalid policy unexpectedly accepted")
			}
		})
	}
}

func TestResolveAgentObservationPlanHonorsPolicyAndPreference(t *testing.T) {
	tests := []struct {
		name       string
		mode       string
		preference string
		want       AgentObservationPlan
		wantErr    bool
	}{
		{name: "default semantic first", preference: "", want: AgentObservationPlan{ObserveAccessibility: true, ImageFallback: true}},
		{name: "available image first", mode: "available", preference: ObservationImageFirst, want: AgentObservationPlan{CaptureImage: true, AccessibilityFallback: true}},
		{name: "accessibility first with image fallback", mode: "accessibility-first", preference: ObservationSemanticFirst, want: AgentObservationPlan{ObserveAccessibility: true, ImageFallback: true}},
		{name: "accessibility only", mode: "accessibility-only", preference: ObservationSemanticFirst, want: AgentObservationPlan{ObserveAccessibility: true}},
		{name: "image only", mode: "image-only", preference: ObservationImageOnly, want: AgentObservationPlan{CaptureImage: true}},
		{name: "text only", mode: "text-only", preference: ObservationSemanticFirst, want: AgentObservationPlan{}},
		{name: "accessibility only rejects image first", mode: "accessibility-only", preference: ObservationImageFirst, wantErr: true},
		{name: "image only rejects semantic only", mode: "image-only", preference: ObservationSemanticOnly, wantErr: true},
		{name: "text only rejects sensor only", mode: "text-only", preference: ObservationImageOnly, wantErr: true},
		{name: "unknown mode", mode: "unknown", preference: ObservationSemanticFirst, wantErr: true},
		{name: "unknown preference", mode: "available", preference: "unrestricted", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			policy := AgentObservationPolicy{Mode: tt.mode}
			got, err := ResolveAgentObservationPlan(policy, tt.preference)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ResolveAgentObservationPlan() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Fatalf("ResolveAgentObservationPlan() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAgentObservationPolicySelectFiltersAndRequiresConfiguredSensors(t *testing.T) {
	world := AgentWorld{
		FrameAvailable: true, FrameMediaType: "image/png", FrameWidth: 640, FrameHeight: 480,
		FrameDigest: "frame-digest", FrameBytes: []byte("frame"),
		Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{ResourceID: "button-1", Text: "Continue", Clickable: true, Enabled: true}}},
	}
	tests := []struct {
		name              string
		mode              string
		wantSelection     string
		wantReason        string
		wantAccessibility bool
		wantImage         bool
		missingFrame      bool
		missingSemantics  bool
		wantErr           bool
	}{
		{name: "available keeps both", mode: "available", wantSelection: "text+accessibility+image", wantReason: "all_available_observations", wantAccessibility: true, wantImage: true},
		{name: "accessibility first selects executable controls", mode: "accessibility-first", wantSelection: "text+accessibility", wantReason: "accessibility_preferred", wantAccessibility: true},
		{name: "accessibility only excludes image", mode: "accessibility-only", wantSelection: "text+accessibility", wantReason: "policy_requires_accessibility", wantAccessibility: true},
		{name: "image only excludes semantics", mode: "image-only", wantSelection: "text+image", wantReason: "policy_requires_image", wantImage: true},
		{name: "text only excludes both", mode: "text-only", wantSelection: "text", wantReason: "policy_excludes_sensor_observations"},
		{name: "required image missing", mode: "image-only", missingFrame: true, wantErr: true},
		{name: "required semantics missing", mode: "accessibility-only", missingSemantics: true, wantErr: true},
		{name: "unknown mode", mode: "unknown", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := world
			if tt.missingFrame {
				input.FrameAvailable = false
			}
			if tt.missingSemantics {
				input.Semantics = nil
			}
			got, selection, reason, err := (AgentObservationPolicy{Mode: tt.mode}).Select(input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Select() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if selection != tt.wantSelection || reason != tt.wantReason {
				t.Fatalf("Select() evidence=(%q,%q), want (%q,%q)", selection, reason, tt.wantSelection, tt.wantReason)
			}
			if (got.Semantics != nil) != tt.wantAccessibility || got.FrameAvailable != tt.wantImage {
				t.Fatalf("Select() retained accessibility=%t image=%t, want %t/%t", got.Semantics != nil, got.FrameAvailable, tt.wantAccessibility, tt.wantImage)
			}
			if !tt.wantImage && (got.FrameMediaType != "" || got.FrameWidth != 0 || got.FrameHeight != 0 || got.FrameDigest != "" || got.FrameBytes != nil) {
				t.Fatalf("Select() retained excluded frame data: %+v", got)
			}
		})
	}

	t.Run("accessibility first keeps image fallback for navigation-only semantics", func(t *testing.T) {
		navigationOnly := AgentWorld{
			StepKinds:      []string{"scroll-to"},
			FrameAvailable: true,
			FrameMediaType: "image/png",
			FrameWidth:     640,
			FrameHeight:    480,
			FrameBytes:     []byte("frame"),
			Semantics: &strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{{
				Scrollable: true,
				Enabled:    true,
			}}},
		}
		if !HasExecutableSemanticOptions(navigationOnly) || HasAddressableSemanticControls(navigationOnly) {
			t.Fatal("fixture must offer navigation without an addressable actionable control")
		}

		got, selection, reason, err := (AgentObservationPolicy{Mode: "accessibility-first"}).Select(navigationOnly)
		if err != nil {
			t.Fatal(err)
		}
		if selection != "text+accessibility+image" || reason != "no_executable_accessibility_target:image_fallback" {
			t.Fatalf("Select() evidence=(%q,%q), want retained navigation and image fallback", selection, reason)
		}
		if got.Semantics == nil || !got.FrameAvailable {
			t.Fatal("accessibility-first discarded a fallback image captured for non-addressable semantics")
		}
	})
}
