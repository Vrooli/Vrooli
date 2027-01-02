package flows

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxAgentObservationPolicyBytes = 16 << 10

type AgentObservationPolicy struct {
	Mode     string
	Revision string
}

// AgentObservationPlan is the single resolved sensing decision consumed by
// the agent loop. The configured mode acts as the owner's boundary; the run
// preference chooses priority only inside that boundary.
type AgentObservationPlan struct {
	ObserveAccessibility  bool
	CaptureImage          bool
	ImageFallback         bool
	AccessibilityFallback bool
}

func ResolveAgentObservationPlan(policy AgentObservationPolicy, preference string) (AgentObservationPlan, error) {
	if policy.Mode == "" {
		policy = DefaultAgentObservationPolicy()
	}
	preference, err := NormalizeObservationPreference(preference)
	if err != nil {
		return AgentObservationPlan{}, err
	}
	plan := AgentObservationPlan{
		ObserveAccessibility:  preference != ObservationImageFirst && preference != ObservationImageOnly,
		CaptureImage:          preference == ObservationImageFirst || preference == ObservationImageOnly,
		ImageFallback:         preference == ObservationSemanticFirst,
		AccessibilityFallback: preference == ObservationImageFirst,
	}
	switch policy.Mode {
	case "available":
	case "accessibility-first":
		if preference == ObservationImageFirst || preference == ObservationImageOnly {
			return AgentObservationPlan{}, fmt.Errorf("observation preference %q conflicts with configured %q policy", preference, policy.Mode)
		}
		plan.ObserveAccessibility = true
		plan.CaptureImage = false
		plan.ImageFallback = preference != ObservationSemanticOnly
	case "accessibility-only":
		if preference == ObservationImageFirst || preference == ObservationImageOnly {
			return AgentObservationPlan{}, fmt.Errorf("observation preference %q conflicts with configured %q policy", preference, policy.Mode)
		}
		plan = AgentObservationPlan{ObserveAccessibility: true}
	case "image-only":
		if preference == ObservationSemanticOnly {
			return AgentObservationPlan{}, fmt.Errorf("observation preference %q conflicts with configured %q policy", preference, policy.Mode)
		}
		plan = AgentObservationPlan{CaptureImage: true}
	case "text-only":
		if preference == ObservationImageOnly || preference == ObservationSemanticOnly {
			return AgentObservationPlan{}, fmt.Errorf("observation preference %q conflicts with configured %q policy", preference, policy.Mode)
		}
		plan = AgentObservationPlan{}
	default:
		return AgentObservationPlan{}, fmt.Errorf("unsupported agent observation policy mode %q", policy.Mode)
	}
	return plan, nil
}

type agentObservationPolicyFile struct {
	Version int    `json:"version"`
	Mode    string `json:"mode"`
}

// DefaultAgentObservationPolicy preserves the current behavior while making
// the selected modalities explicit in per-run inference evidence.
func DefaultAgentObservationPolicy() AgentObservationPolicy {
	return AgentObservationPolicy{Mode: "available", Revision: "builtin-agent-observation-v1"}
}

// NewAgentObservationPolicyFromFile loads an optional owner-local observation
// policy. Invalid configured files fail startup instead of silently changing
// modality behavior.
func NewAgentObservationPolicyFromFile(path string) (AgentObservationPolicy, error) {
	path = strings.TrimSpace(path)
	optionalDefault := false
	if path == "" {
		configDir, err := os.UserConfigDir()
		if err != nil || strings.TrimSpace(configDir) == "" {
			return DefaultAgentObservationPolicy(), nil
		}
		path = filepath.Join(configDir, "vrooli", "device-control", "agent-observation-policy.json")
		optionalDefault = true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if optionalDefault && os.IsNotExist(err) {
			return DefaultAgentObservationPolicy(), nil
		}
		return AgentObservationPolicy{}, fmt.Errorf("read agent observation policy: %w", err)
	}
	if len(data) == 0 || len(data) > maxAgentObservationPolicyBytes {
		return AgentObservationPolicy{}, fmt.Errorf("agent observation policy must contain 1 to %d bytes", maxAgentObservationPolicyBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var file agentObservationPolicyFile
	if err := decoder.Decode(&file); err != nil {
		return AgentObservationPolicy{}, fmt.Errorf("decode agent observation policy: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return AgentObservationPolicy{}, errors.New("agent observation policy must contain exactly one JSON object")
	}
	if file.Version != 1 {
		return AgentObservationPolicy{}, fmt.Errorf("unsupported agent observation policy version %d", file.Version)
	}
	policy := AgentObservationPolicy{Mode: strings.TrimSpace(file.Mode)}
	if policy.Mode != file.Mode {
		return AgentObservationPolicy{}, errors.New("agent observation policy mode must not contain surrounding whitespace")
	}
	switch policy.Mode {
	case "available", "accessibility-first", "accessibility-only", "image-only", "text-only":
	default:
		return AgentObservationPolicy{}, fmt.Errorf("unsupported agent observation policy mode %q", policy.Mode)
	}
	digest := sha256.Sum256(data)
	policy.Revision = "sha256:" + hex.EncodeToString(digest[:])
	return policy, nil
}

// Select removes observations the configured mode did not admit. It never
// creates a modality that the current device snapshot did not provide.
func (p AgentObservationPolicy) Select(world AgentWorld) (AgentWorld, string, string, error) {
	if p.Mode == "" {
		p = DefaultAgentObservationPolicy()
	}
	selected := world
	hasAccessibility := world.Semantics != nil
	hasImage := world.FrameAvailable
	selection := "text"
	reason := "no_sensor_observation_available"
	keepAccessibility, keepImage := hasAccessibility, hasImage
	switch p.Mode {
	case "available":
		if hasAccessibility && hasImage {
			selection, reason = "text+accessibility+image", "all_available_observations"
		} else if hasAccessibility {
			selection, reason = "text+accessibility", "available_accessibility"
		} else if hasImage {
			selection, reason = "text+image", "available_image"
		}
	case "accessibility-first":
		if hasAccessibility && HasAddressableSemanticControls(world) {
			keepImage = false
			selection, reason = "text+accessibility", "accessibility_preferred"
		} else if hasImage {
			if hasAccessibility {
				selection, reason = "text+accessibility+image", "no_executable_accessibility_target:image_fallback"
			} else {
				selection, reason = "text+image", "accessibility_unavailable:image_fallback"
			}
		} else if hasAccessibility {
			selection, reason = "text+accessibility", "no_executable_accessibility_target:image_unavailable"
		}
	case "accessibility-only":
		if !hasAccessibility {
			return AgentWorld{}, "", "", errors.New("agent observation policy requires an accessibility snapshot")
		}
		keepImage = false
		selection, reason = "text+accessibility", "policy_requires_accessibility"
	case "image-only":
		if !hasImage {
			return AgentWorld{}, "", "", errors.New("agent observation policy requires a current image")
		}
		keepAccessibility = false
		selection, reason = "text+image", "policy_requires_image"
	case "text-only":
		keepAccessibility, keepImage = false, false
		selection, reason = "text", "policy_excludes_sensor_observations"
	default:
		return AgentWorld{}, "", "", fmt.Errorf("unsupported agent observation policy mode %q", p.Mode)
	}
	if !keepAccessibility {
		selected.Semantics = nil
	}
	if !keepImage {
		selected.FrameAvailable = false
		selected.FrameMediaType = ""
		selected.FrameWidth = 0
		selected.FrameHeight = 0
		selected.FrameDigest = ""
		selected.FrameBytes = nil
	}
	return selected, selection, reason, nil
}
