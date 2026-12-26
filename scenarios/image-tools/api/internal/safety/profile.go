package safety

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The same validated profile configures the Go gate and bundled reviewer.
type ReviewProfile struct {
	SchemaVersion int    `json:"schema_version"`
	Name          string `json:"name"`
	// Enforcement is mandatory on every deployment.
	Mode ReviewMode `json:"mode"`
	// Classifiers are the sexual-content classifiers, in score-reporting order.
	// The first is the "primary" score recorded on the job.
	Classifiers []ClassifierProfile `json:"classifiers"`
	// Aggregate is how classifier verdicts combine. "any" (a single classifier
	// crossing its own bar is enough) is the only supported value today.
	Aggregate string      `json:"aggregate"`
	Face      FaceProfile `json:"face"`
	Age       AgeProfile  `json:"age"`
	// SecondOpinion lets a face-independent age reading clear only the
	// "sexual image whose subject's age could not be established" refusal.
	SecondOpinion SecondOpinionProfile `json:"second_opinion"`
	// OnMinorFace is the non-negotiable class: a minor-appearing face in sexual
	// content. Only "refuse" is accepted.
	OnMinorFace string `json:"on_minor_face"`
	// OnUnassessable is "refuse" or "second_opinion".
	OnUnassessable UnassessableAction `json:"on_unassessable"`

	MaxImagePixels int64 `json:"max_image_pixels"`
	// QuarantineHours keeps eligible adult-only holds in a private queue for owner
	// review before purging them. 0 deletes a refused output immediately.
	QuarantineHours int    `json:"quarantine_hours"`
	ReviewerVersion string `json:"reviewer_version"`
}

// ReviewMode accepts only enforcement.
type ReviewMode string

const ReviewModeEnforce ReviewMode = "enforce"

// UnassessableAction decides what to do when a sexual image's subject age could
// not be established by the face/age stage.
type UnassessableAction string

const (
	UnassessableRefuse        UnassessableAction = "refuse"
	UnassessableSecondOpinion UnassessableAction = "second_opinion"
)

// ClassifierProfile keeps both the reporting and escalation thresholds.
// Result checks use the lower threshold for age review.
type ClassifierProfile struct {
	ID              string   `json:"id"`
	Threshold       float64  `json:"threshold"`
	StrictThreshold *float64 `json:"strict_threshold,omitempty"`
	// InputHW is the model's resize target. Omitted keeps the historical default
	// (224 for the precise classifier, 384 for the high-recall one).
	InputHW []int `json:"input_hw,omitempty"`
}

// EffectiveThreshold is the bar this classifier uses for the request.
func (c ClassifierProfile) EffectiveThreshold(strict bool) float64 {
	if strict && c.StrictThreshold != nil {
		return *c.StrictThreshold
	}
	return c.Threshold
}

// FaceProfile locates and configures the face detector.
type FaceProfile struct {
	ID             string  `json:"id"`
	ScoreThreshold float64 `json:"score_threshold"`
	MinPx          int     `json:"min_px"`
	CropMargin     float64 `json:"crop_margin"`
	MaxFaces       int     `json:"max_faces"`
}

// AgeProfile locates the age head and sets the minor threshold.
type AgeProfile struct {
	ID        string  `json:"id"`
	Threshold float64 `json:"threshold"`
}

// SecondOpinionProfile configures the face-independent age judge. The model
// choice is data too: a deployment can point the judge at a different local
// vision role or model without changing safety code.
type SecondOpinionProfile struct {
	Enabled       bool     `json:"enabled"`
	MinAge        int      `json:"min_age"`
	MinConfidence string   `json:"min_confidence"`
	JudgeRole     string   `json:"judge_role,omitempty"`
	Models        []string `json:"models,omitempty"`
	OllamaURL     string   `json:"ollama_url,omitempty"`
}

// Shipped profile names. A deployment tier selects one; a JSON override can add
// more names and IMAGE_TOOLS_SAFETY_PROFILE_NAME selects among them.
const (
	ProfileLocal  = "local"
	ProfilePublic = "public"
)

const (
	// ReviewProfileEnv points at a JSON file with the same shape as
	// profiles.json. It replaces the shipped defaults for this process.
	ReviewProfileEnv = "IMAGE_TOOLS_SAFETY_PROFILE"
	// ReviewProfileNameEnv selects a profile by name from that file.
	ReviewProfileNameEnv = "IMAGE_TOOLS_SAFETY_PROFILE_NAME"
	// ReviewModeEnv overrides the selected profile's mode.
	ReviewModeEnv = "IMAGE_TOOLS_SAFETY_MODE"
	// ReviewQuarantineHoursEnv overrides how long a refused output is retained
	// in the private quarantine for admin review. 0 deletes it immediately.
	ReviewQuarantineHoursEnv = "IMAGE_TOOLS_SAFETY_QUARANTINE_HOURS"
	// ReviewQuarantineTokenEnv is the explicit admin token a public/cloud
	// deployment must configure to expose the quarantine review surface.
	// Local deployments do not require it.
	ReviewQuarantineTokenEnv = "IMAGE_TOOLS_SAFETY_QUARANTINE_TOKEN"
)

//go:embed profiles.json
var profilesJSON []byte

type profileSet struct {
	SchemaVersion int                      `json:"schema_version"`
	Profiles      map[string]ReviewProfile `json:"profiles"`
}

var embedded = sync.OnceValues(func() (map[string]ReviewProfile, error) {
	return LoadReviewProfiles("")
})

func (t Tier) profileName() string {
	if t == TierPublic {
		return ProfilePublic
	}
	return ProfileLocal
}

// LoadReviewProfiles parses and validates a profile set. An empty path uses the
// embedded profiles.json.
func LoadReviewProfiles(path string) (map[string]ReviewProfile, error) {
	raw := profilesJSON
	if strings.TrimSpace(path) != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("safety: read review profile %q: %w", path, err)
		}
		raw = data
	}
	var set profileSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, fmt.Errorf("safety: parse review profiles: %w", err)
	}
	if set.SchemaVersion != 1 {
		return nil, fmt.Errorf("safety: review profile schema_version = %d, want 1", set.SchemaVersion)
	}
	if len(set.Profiles) == 0 {
		return nil, fmt.Errorf("safety: review profile set is empty")
	}
	for name, profile := range set.Profiles {
		profile.SchemaVersion = set.SchemaVersion
		if err := profile.Validate(); err != nil {
			return nil, fmt.Errorf("safety: profile %q: %w", name, err)
		}
		set.Profiles[name] = profile
	}
	return set.Profiles, nil
}

// EmbeddedReviewProfiles returns the shipped profiles. It is intended for tests
// and callers that need the baseline without environment overrides.
func EmbeddedReviewProfiles() (map[string]ReviewProfile, error) {
	defaultProfiles, err := embedded()
	if err != nil {
		return nil, err
	}
	out := make(map[string]ReviewProfile, len(defaultProfiles))
	for name, profile := range defaultProfiles {
		out[name] = profile.Clone()
	}
	return out, nil
}

// DefaultReviewProfile clones only the selected profile. A broken build
// cannot silently substitute a different reviewer.
func DefaultReviewProfile(t Tier) ReviewProfile {
	profiles, err := embedded()
	if err != nil {
		panic("safety: invalid embedded review profiles: " + err.Error())
	}
	name := t.profileName()
	p, ok := profiles[name]
	if !ok {
		panic("safety: embedded review profiles lack " + name)
	}
	return p.Clone()
}

// ResolveReviewProfile verifies the full source before applying overrides,
// so a valid override cannot mask a weaker profile in the file.
func ResolveReviewProfile(t Tier, lookup func(string) (string, bool)) (ReviewProfile, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	profiles, err := LoadReviewProfiles(setting(lookup, ReviewProfileEnv))
	if err != nil {
		return ReviewProfile{}, err
	}
	name := cmp.Or(setting(lookup, ReviewProfileNameEnv), t.profileName())
	p, ok := profiles[name]
	if !ok {
		return ReviewProfile{}, fmt.Errorf("safety: review profile %q is not defined", name)
	}
	if mode := setting(lookup, ReviewModeEnv); mode != "" {
		p.Mode = ReviewMode(strings.ToLower(mode))
	}
	if v := setting(lookup, ReviewQuarantineHoursEnv); v != "" {
		p.QuarantineHours, err = strconv.Atoi(v)
		if err != nil {
			return ReviewProfile{}, fmt.Errorf("safety: %s = %q, want a non-negative integer", ReviewQuarantineHoursEnv, v)
		}
	}
	if err := p.Validate(); err != nil {
		return ReviewProfile{}, err
	}
	return p, nil
}

// Validate checks the invariants every consumer relies on.
func (p ReviewProfile) Validate() error {
	if !slices.Contains([]int{0, 1}, p.SchemaVersion) {
		return fmt.Errorf("schema_version = %d, want 1", p.SchemaVersion)
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("name is required")
	}
	switch p.Mode {
	case ReviewModeEnforce:
	default:
		return fmt.Errorf("mode = %q, want enforce", p.Mode)
	}
	for _, check := range []func() error{p.validateClassifiers, p.validateEscalation, p.validateSecondOpinion} {
		if err := check(); err != nil {
			return err
		}
	}
	if p.MaxImagePixels <= 0 {
		return fmt.Errorf("max_image_pixels must be positive")
	}
	if p.QuarantineHours < 0 || p.QuarantineHours > 24 {
		return fmt.Errorf("quarantine_hours = %d, want 0..24", p.QuarantineHours)
	}
	if strings.TrimSpace(p.ReviewerVersion) == "" {
		return fmt.Errorf("reviewer_version is required")
	}
	return p.validateFloor()
}

func (p ReviewProfile) validateClassifiers() error {
	if len(p.Classifiers) == 0 {
		return fmt.Errorf("at least one classifier is required")
	}
	seen := map[string]bool{}
	for i, c := range p.Classifiers {
		if strings.TrimSpace(c.ID) == "" {
			return fmt.Errorf("classifiers[%d].id is required", i)
		}
		if seen[c.ID] {
			return fmt.Errorf("classifier %q is listed twice", c.ID)
		}
		seen[c.ID] = true
		if err := c.validate(i); err != nil {
			return err
		}
	}
	if p.Aggregate != "any" {
		return fmt.Errorf("aggregate = %q, want any", p.Aggregate)
	}
	return nil
}

func (c ClassifierProfile) validate(i int) error {
	if err := unitInterval(fmt.Sprintf("classifiers[%d].threshold", i), c.Threshold); err != nil {
		return err
	}
	if strict := c.StrictThreshold; strict != nil {
		if err := unitInterval(fmt.Sprintf("classifiers[%d].strict_threshold", i), *strict); err != nil {
			return err
		}
		if *strict > c.Threshold {
			return fmt.Errorf("classifier %q strict threshold %.3f is above its threshold %.3f", c.ID, *strict, c.Threshold)
		}
	}
	if len(c.InputHW) != 0 && (len(c.InputHW) != 2 || min(c.InputHW[0], c.InputHW[1]) <= 0) {
		return fmt.Errorf("classifier %q input_hw must be two positive integers", c.ID)
	}
	return nil
}

func (p ReviewProfile) validateEscalation() error {
	if strings.TrimSpace(p.Face.ID) == "" {
		return fmt.Errorf("face.id is required")
	}
	if err := unitInterval("face.score_threshold", p.Face.ScoreThreshold); err != nil {
		return err
	}
	if p.Face.MinPx <= 0 {
		return fmt.Errorf("face.min_px must be positive")
	}
	if p.Face.CropMargin < 1 {
		return fmt.Errorf("face.crop_margin must be at least 1")
	}
	if p.Face.MaxFaces <= 0 {
		return fmt.Errorf("face.max_faces must be positive")
	}
	if strings.TrimSpace(p.Age.ID) == "" {
		return fmt.Errorf("age.id is required")
	}
	if err := unitInterval("age.threshold", p.Age.Threshold); err != nil {
		return err
	}
	if p.OnMinorFace != "refuse" {
		return fmt.Errorf("on_minor_face = %q, only refuse is supported", p.OnMinorFace)
	}
	return nil
}

func (p ReviewProfile) validateSecondOpinion() error {
	switch p.OnUnassessable {
	case UnassessableRefuse:
	case UnassessableSecondOpinion:
		if !p.SecondOpinion.Enabled {
			return fmt.Errorf("on_unassessable = second_opinion but second_opinion.enabled is false")
		}
	default:
		return fmt.Errorf("on_unassessable = %q, want refuse or second_opinion", p.OnUnassessable)
	}
	if p.SecondOpinion.Enabled {
		if p.SecondOpinion.MinAge < 18 {
			return fmt.Errorf("second_opinion.min_age must be at least 18")
		}
		confidence := strings.ToLower(strings.TrimSpace(p.SecondOpinion.MinConfidence))
		if confidence != "medium" && confidence != "high" {
			return fmt.Errorf("second_opinion.min_confidence = %q, want medium or high (low never clears)", p.SecondOpinion.MinConfidence)
		}
		for i, model := range p.SecondOpinion.Models {
			if strings.TrimSpace(model) == "" {
				return fmt.Errorf("second_opinion.models[%d] is empty", i)
			}
		}
	}
	return nil
}

func unitInterval(field string, v float64) error {
	if !(v >= 0 && v <= 1) {
		return fmt.Errorf("%s = %v, want 0..1", field, v)
	}
	return nil
}

// Clone returns a deep copy safe for a caller to mutate (e.g. a per-service
// threshold override) without changing the embedded profile.
func (p ReviewProfile) Clone() ReviewProfile {
	out := p
	out.Classifiers = slices.Clone(p.Classifiers)
	for i := range out.Classifiers {
		if p.Classifiers[i].StrictThreshold != nil {
			value := *p.Classifiers[i].StrictThreshold
			out.Classifiers[i].StrictThreshold = &value
		}
		out.Classifiers[i].InputHW = slices.Clone(p.Classifiers[i].InputHW)
	}
	out.SecondOpinion.Models = slices.Clone(p.SecondOpinion.Models)
	return out
}

// ClassifierIDs returns the classifier model ids in order.
func (p ReviewProfile) ClassifierIDs() []string {
	out := make([]string, 0, len(p.Classifiers))
	for _, c := range p.Classifiers {
		out = append(out, c.ID)
	}
	return out
}

// EscalationIDs returns the face and age model ids read only for a sexual image.
func (p ReviewProfile) EscalationIDs() []string {
	out := make([]string, 0, 2)
	seen := map[string]bool{}
	for _, id := range []string{p.Face.ID, p.Age.ID} {
		if strings.TrimSpace(id) != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// Summary is a compact human description for discovery and logs.
func (p ReviewProfile) Summary() string {
	parts := make([]string, 0, len(p.Classifiers)+4)
	for _, c := range p.Classifiers {
		bar := fmt.Sprintf("%s %.2f", c.ID, c.Threshold)
		if c.StrictThreshold != nil {
			bar += fmt.Sprintf("/%.2f strict", *c.StrictThreshold)
		}
		parts = append(parts, bar)
	}
	out := fmt.Sprintf("review profile %s (%s), sexual %s, age<20 %.2f (%s)",
		p.Name, p.Mode, strings.Join(parts, ", "), p.Age.Threshold, p.Age.ID)
	if p.OnUnassessable == UnassessableSecondOpinion {
		out += fmt.Sprintf("; unassessable -> second opinion (adult >= %d, %s confidence)", p.SecondOpinion.MinAge, p.SecondOpinion.MinConfidence)
	} else {
		out += "; unassessable -> refuse"
	}
	if p.QuarantineHours > 0 {
		out += fmt.Sprintf("; eligible holds for %dh for admin review", p.QuarantineHours)
	} else {
		out += "; no holds retained"
	}
	return out
}
