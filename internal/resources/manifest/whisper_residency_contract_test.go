package manifest_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	manifest "github.com/vrooli/vrooli/internal/resources/manifest"
)

// Whisper exposes a true unloaded rung only with a required stable activity
// edge, so a stopped model retains its request and wake owner.
func TestWhisperUnloadRungKeepsStableWakeOwner(t *testing.T) {
	root := findRepoRoot(t)
	path := filepath.Join(root, "resources", "whisper", "resource.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Acceleration struct {
			Claim struct {
				Profile struct {
					Model struct {
						Name   string `json:"name"`
						Digest string `json:"digest"`
					} `json:"model"`
					Steps []struct {
						Label       string `json:"label"`
						AmountBytes int64  `json:"default_amount_bytes"`
					} `json:"steps"`
				} `json:"profile"`
			} `json:"claim"`
		} `json:"acceleration"`
		Companions []struct {
			Name     string `json:"name"`
			Required bool   `json:"required"`
		} `json:"companions"`
		ManagedService struct {
			DataArtifacts []struct {
				Path        string `json:"path"`
				Acquisition struct {
					Targets []struct {
						SHA256 string `json:"sha256"`
					} `json:"targets"`
				} `json:"acquisition"`
			} `json:"data_artifacts"`
		} `json:"managed_service"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	labels := make([]string, 0, len(doc.Acceleration.Claim.Profile.Steps))
	unloadedBytes := int64(-1)
	for _, step := range doc.Acceleration.Claim.Profile.Steps {
		labels = append(labels, step.Label)
		if step.Label == "unloaded" {
			unloadedBytes = step.AmountBytes
		}
	}
	if len(labels) != 3 || labels[0] != "vulkan" || labels[1] != "cpu" || labels[2] != "unloaded" || unloadedBytes != 0 {
		t.Fatalf("Whisper capacity steps = %v with unloaded amount %d, want [vulkan cpu unloaded@0]", labels, unloadedBytes)
	}
	wakeBoundary := false
	for _, companion := range doc.Companions {
		if companion.Name == manifest.ActivityEdgeCompanionName && companion.Required {
			wakeBoundary = true
		}
	}
	if !wakeBoundary {
		t.Fatal("Whisper must retain its required activity-edge request boundary")
	}
	// The claim must name a model the manifest actually pins. Which tier is the
	// default is an operator decision; pointing at an undeclared or re-hashed
	// model is the drift this test exists to catch.
	if got := doc.Acceleration.Claim.Profile.Model; !pinnedWhisperModel(doc.ManagedService.DataArtifacts, got.Name, got.Digest) {
		t.Fatalf("Whisper claim model = %+v, want a model pinned by its data artifacts", got)
	}
	loaded, err := manifest.Load(path)
	if err != nil {
		t.Fatalf("load whisper manifest: %v", err)
	}
	cpu, ok := loaded.EffectiveAcceleration().Config(manifest.BackendCPU)
	if !ok || len(cpu.Arguments) != 1 || cpu.Arguments[0] != "--no-gpu" {
		t.Fatalf("Whisper CPU arguments = %v (present=%t), want [--no-gpu]", cpu.Arguments, ok)
	}
}

// pinnedWhisperModel reports whether the claim names a data artifact the
// manifest declares with the same checksum.
func pinnedWhisperModel(artifacts []struct {
	Path        string `json:"path"`
	Acquisition struct {
		Targets []struct {
			SHA256 string `json:"sha256"`
		} `json:"targets"`
	} `json:"acquisition"`
}, name, digest string) bool {
	for _, artifact := range artifacts {
		if filepath.Base(artifact.Path) != name {
			continue
		}
		for _, target := range artifact.Acquisition.Targets {
			if target.SHA256 == digest {
				return true
			}
		}
	}
	return false
}
