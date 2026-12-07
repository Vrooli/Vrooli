package modelvariant

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ReproductionSchema is the durable manifest that answers "what exactly
// produced this artifact?". It is emitted beside a behavior-edit receipt and
// verified by tools/verify_reproduce.py. The Go type is the contract the rest
// of the plane can inspect; it deliberately does not re-canonicalize the
// Python digest, because the verifier owns that recomputation.
const ReproductionSchema = "model-variant-reproduction/v1"

// ReproductionScorer names one deterministic scorer and its settings.
type ReproductionScorer struct {
	Name     string         `json:"name"`
	Settings map[string]any `json:"settings,omitempty"`
}

// ReproductionPrompts pins the calibration corpus by count and digest.
type ReproductionPrompts struct {
	Count  int    `json:"count"`
	Digest string `json:"digest"`
}

// ReproductionBase pins the exact base files the run loaded.
type ReproductionBase struct {
	Source string    `json:"source"`
	Files  []FilePin `json:"files"`
}

// ReproductionManifest is the behavior-run reproduction record. It is
// intentionally narrower than a full job plan: it captures the engine,
// modifier, scorers, prompt identity, base file digests, environment pins, and
// measured before/after scores that a reviewer needs to reproduce the edit.
type ReproductionManifest struct {
	Schema           string               `json:"schema"`
	CreatedAt        string               `json:"created_at,omitempty"`
	Kind             string               `json:"kind"`
	Engine           string               `json:"engine"`
	Config           string               `json:"config,omitempty"`
	Modifier         string               `json:"modifier,omitempty"`
	ModifierSettings map[string]any       `json:"modifier_settings,omitempty"`
	Scorers          []ReproductionScorer `json:"scorers,omitempty"`
	ScoreTargets     []string             `json:"score_targets,omitempty"`
	KLWeight         float64              `json:"kl_weight,omitempty"`
	Seed             int64                `json:"seed,omitempty"`
	Prompts          ReproductionPrompts  `json:"prompts"`
	Base             ReproductionBase     `json:"base"`
	Environment      map[string]any       `json:"environment,omitempty"`
	Scores           map[string]any       `json:"scores,omitempty"`
	Output           string               `json:"output,omitempty"`
	Digest           string               `json:"digest"`
}

var reproductionDigestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

var reproductionScorers = map[string]bool{
	"slop": true, "refusal": true, "terse": true, "sycophancy": true,
}

// ValidateReproductionManifest checks the structural promises a verifier and a
// reviewer rely on. A manifest naming an unimplemented modifier fails closed.
func ValidateReproductionManifest(manifest ReproductionManifest) error {
	if manifest.Schema != ReproductionSchema {
		return fmt.Errorf("reproduction schema must be %q", ReproductionSchema)
	}
	if strings.TrimSpace(manifest.Kind) == "" || strings.TrimSpace(manifest.Engine) == "" {
		return errors.New("reproduction manifest needs a kind and engine")
	}
	if !reproductionDigestPattern.MatchString(strings.TrimSpace(manifest.Digest)) {
		return errors.New("reproduction manifest digest must be 64 lowercase hex characters")
	}
	switch strings.ToLower(strings.TrimSpace(manifest.Modifier)) {
	case "", "directional":
	case "ara":
		return errors.New(`reproduction modifier "ara" is not implemented by the owned adapter`)
	default:
		return fmt.Errorf("reproduction manifest names unknown modifier %q", manifest.Modifier)
	}
	for _, scorer := range manifest.Scorers {
		name := strings.ToLower(strings.TrimSpace(scorer.Name))
		if !reproductionScorers[name] {
			return fmt.Errorf("reproduction manifest names unknown scorer %q", scorer.Name)
		}
	}
	if manifest.Prompts.Count <= 0 {
		return errors.New("reproduction manifest needs at least one prompt pair")
	}
	if !reproductionDigestPattern.MatchString(strings.TrimSpace(manifest.Prompts.Digest)) {
		return errors.New("reproduction prompt digest must be 64 lowercase hex characters")
	}
	if strings.TrimSpace(manifest.Base.Source) == "" || len(manifest.Base.Files) == 0 {
		return errors.New("reproduction manifest needs a base source and pinned files")
	}
	for _, file := range manifest.Base.Files {
		if strings.TrimSpace(file.Path) == "" || !reproductionDigestPattern.MatchString(file.SHA256) || file.Bytes <= 0 {
			return fmt.Errorf("reproduction base file pin is incomplete: %q", file.Path)
		}
	}
	for _, key := range []string{"python", "torch", "transformers"} {
		value, ok := manifest.Environment[key]
		if !ok || strings.TrimSpace(fmt.Sprint(value)) == "" {
			return fmt.Errorf("reproduction manifest is missing the %s environment pin", key)
		}
	}
	return nil
}
