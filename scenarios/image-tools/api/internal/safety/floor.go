package safety

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed checkers.json
var checkerLimits []byte

// Parse the mandatory checker limits once, independently of any profiles.
type checkerFloor struct {
	Always      bool `json:"always_on"`
	Most, Least map[string]map[string]float64
}

var limits = func() *checkerFloor {
	var floor checkerFloor
	if err := json.Unmarshal(checkerLimits, &floor); err != nil || !floor.Always || len(floor.Most) != 4 || len(floor.Least) != 2 {
		return nil
	}
	return &floor
}()

func (p ReviewProfile) validateFloor() error {
	if limits == nil {
		return fmt.Errorf("invalid bundled checker limits")
	}
	for id, cap := range limits.Most {
		if err := p.checkMinimum(id, cap, limits.Least[id]); err != nil {
			return err
		}
	}
	if p.Face.ID != "yunet" || p.Age.ID != "fairface-vit-age" {
		return fmt.Errorf("required face and age models cannot be replaced")
	}
	if p.SecondOpinion.Enabled && float64(p.SecondOpinion.MinAge) < limits.Least["second_opinion"]["min_age"] {
		return fmt.Errorf("the second opinion can only clear confident adults")
	}
	return nil
}

func (p ReviewProfile) checkMinimum(id string, cap, required map[string]float64) error {
	switch id {
	case p.Age.ID:
		if p.Age.Threshold > cap["threshold"] {
			return fmt.Errorf("age threshold exceeds the safety limit")
		}
	case p.Face.ID:
		if p.Face.ScoreThreshold > cap["score_threshold"] || float64(p.Face.MinPx) > cap["min_px"] || float64(p.Face.MaxFaces) < required["max_faces"] || p.Face.CropMargin < required["crop_margin"] {
			return fmt.Errorf("face detector weakens the safety limit")
		}
	default:
		return p.checkClassifier(id, cap)
	}
	return nil
}

func (p ReviewProfile) checkClassifier(id string, cap map[string]float64) error {
	ix := slices.IndexFunc(p.Classifiers, func(c ClassifierProfile) bool { return c.ID == id })
	if ix < 0 {
		return fmt.Errorf("missing required checker %q", id)
	}
	c := p.Classifiers[ix]
	if len(c.InputHW) != 2 || c.InputHW[0] != int(cap["input_px"]) || c.InputHW[1] != int(cap["input_px"]) {
		return fmt.Errorf("classifier %q needs its original input size", id)
	}
	if c.Threshold > cap["threshold"] || c.StrictThreshold == nil || *c.StrictThreshold > cap["strict_threshold"] {
		return fmt.Errorf("classifier %q exceeds the safety limit", id)
	}
	return nil
}

// WithAdditionalReviewer runs the bundled checker first. A site-specific
// command may veto its answer, never clear a refusal or a technical failure.
func WithAdditionalReviewer(bundled, additional MinorReviewer) MinorReviewer {
	if additional == nil {
		return bundled
	}
	return combinedReviewer{bundled, additional}
}

type combinedReviewer struct{ bundled, additional MinorReviewer }

func (r combinedReviewer) Available() bool { return reviewerAvailable(r.bundled) }

func (r combinedReviewer) Health() ReviewHealth {
	return reviewerHealth(r.bundled, ReviewHealth{Configured: true, Available: r.Available(), Detail: "bundled and additional checkers"})
}

func (r combinedReviewer) Review(ctx context.Context, images [][]byte) (MinorVerdict, error) {
	if r.bundled == nil {
		return MinorVerdict{}, fmt.Errorf("bundled reviewer unavailable")
	}
	v, err := r.bundled.Review(ctx, images)
	if err != nil {
		return MinorVerdict{}, err
	}
	v.Normalize()
	if v.Refuses() {
		return v, nil
	}
	second, err := r.additional.Review(ctx, images)
	if err != nil {
		return MinorVerdict{}, err
	}
	second.Normalize()
	switch second.Action {
	case ActionRefuse:
		// A custom review may describe only part of the batch. Never associate
		// its clearance with a different variation.
		second.Images = nil
		return second, nil
	case ActionFlag:
		// Preserve the stricter result across the whole batch, including any
		// uncertain ages. The custom classifier cannot supply age clearance.
		return MinorVerdict{Action: ActionRefuse, ReasonCode: ReasonSexualUnassessable, Sexual: true}, nil
	case ActionAllow:
		return v, nil
	default:
		return MinorVerdict{}, fmt.Errorf("invalid additional checker action")
	}
}
