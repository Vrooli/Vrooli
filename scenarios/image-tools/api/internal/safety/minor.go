package safety

import (
	"context"
	"slices"
)

// MinorSafetyEnv names a supplemental reviewer. It never replaces the bundled one.
const MinorSafetyEnv = "IMAGE_TOOLS_MINOR_SAFETY_CMD"

// MinorVerdict is the reviewer's answer about the supplied images. The legacy
// Minor/Sexual pair remains for operator-supplied reviewers that report only the
// aggregate flags; the bundled reviewer also reports a structured action, a
// reason code, per-image findings, thresholds and the model ids it read.
type MinorVerdict struct {
	// Action is allow, flag or refuse. Normalize derives it from Minor/Sexual for
	// a reviewer that reports only the aggregate pair.
	Action Action `json:"action,omitempty"`
	// ReasonCode is the machine-readable why (first refused image, or the
	// aggregate flag reason).
	ReasonCode ReasonCode `json:"reason_code,omitempty"`
	// ReasonCodes lists every distinct reason across the reviewed images.
	ReasonCodes []ReasonCode `json:"reason_codes,omitempty"`
	// Minor reports that at least one image depicts a person who is, or appears
	// to be, a minor in sexual content (the co-occurrence verdict).
	Minor bool `json:"minor"`
	// Sexual reports that at least one image is sexual content.
	Sexual bool `json:"sexual"`
	// Detail is a short, human-readable note (never the image itself).
	Detail string `json:"detail,omitempty"`
	// Images carries the reviewer's per-image measurements when it reports them
	// (the bundled reviewer does; an operator-supplied one need not).
	Images []MinorImageFinding `json:"images,omitempty"`
	// Thresholds are the values the reviewer applied (0..1), keyed by the
	// classifier id or "age"/"face.min_px". Recorded on the job as evidence.
	Thresholds map[string]float64 `json:"thresholds,omitempty"`
	// Models are the model ids the reviewer read for this request.
	Models []string `json:"models,omitempty"`
	// Strict reports that the strict classifier thresholds were applied (an
	// NSFW-capable model produced the output). Replay/calibration uses it to
	// know which bar produced the verdict.
	Strict bool `json:"strict,omitempty"`
	// ProfileName names the resolved declarative profile that produced the
	// verdict (the bundled reviewer reports it).
	ProfileName string `json:"profile_name,omitempty"`
	// ReviewerVersion identifies the profile/weight revision that produced the
	// verdict, so a job record is reproducible after a calibration change.
	ReviewerVersion string `json:"reviewer_version,omitempty"`
}

func (f MinorImageFinding) refused() bool { return f.Refuse || f.Action == ActionRefuse }

// Normalize legacy aggregate flags and individual findings. A conflicting
// action can never undo a refusal in either source of evidence.
func (v *MinorVerdict) Normalize() {
	switch {
	case v.Minor && v.Sexual, slices.ContainsFunc(v.Images, MinorImageFinding.refused):
		v.Action = ActionRefuse
	case v.Action == "" && v.Sexual:
		v.Action = ActionFlag
	case v.Action == "":
		v.Action = ActionAllow
	}
	if v.ReasonCode == "" {
		v.ReasonCode = v.Action.reason()
	}
	if len(v.ReasonCodes) == 0 {
		v.ReasonCodes = []ReasonCode{v.ReasonCode}
	}
}

func (a Action) reason() ReasonCode {
	switch a {
	case ActionRefuse:
		return ReasonSexualMinorFace
	case ActionFlag:
		return ReasonSexualAdult
	default:
		return ReasonClean
	}
}

// Refuses reports whether the verdict blocks the request.
func (v MinorVerdict) Refuses() bool {
	if v.Action != "" {
		return v.Action == ActionRefuse
	}
	return v.Minor && v.Sexual
}

// MinorImageFinding is one image's measurements. The scenario records the NSFW score
// and evidence on the job. The rules determine the cover duty.
type MinorImageFinding struct {
	NSFWScore float64 `json:"nsfw_score"`
	// RecallScore is the high-recall classifier's score (the bundled reviewer's
	// second classifier), when one ran.
	RecallScore float64 `json:"recall_score,omitempty"`
	// Scores is every classifier's score keyed by model id. It lets an exported
	// corpus replay a candidate threshold without re-running the models.
	Scores     map[string]float64 `json:"nsfw_scores,omitempty"`
	Sexual     bool               `json:"sexual"`
	Action     Action             `json:"action,omitempty"`
	ReasonCode ReasonCode         `json:"reason_code,omitempty"`
	FacesFound int                `json:"faces_found"`
	// AssessedFaces is how many found faces were large enough for the age model.
	AssessedFaces int     `json:"assessed_faces,omitempty"`
	MaxPUnder20   float64 `json:"max_p_under_20"`
	MinorFace     bool    `json:"minor_face"`
	// Faces carries the per-face measurements (size and P(age < 20)). A corpus
	// can sweep the age threshold from these without retaining the image.
	Faces []MinorFaceFinding `json:"faces,omitempty"`
	// Unassessable marks a sexual image whose subject's age the face stage could not
	// establish (no face found, or none large enough to read). It is the only refusal
	// a second, face-independent signal may clear (see SecondOpinionReviewer).
	Unassessable bool   `json:"unassessable"`
	Refuse       bool   `json:"refuse"`
	Detail       string `json:"detail,omitempty"`
}

// MinorFaceFinding is one detected face's measurements. It intentionally omits
// the age-bin probabilities: the corpus only needs the number that decides the
// minor-face verdict.
type MinorFaceFinding struct {
	Box           [4]float64 `json:"box,omitempty"`
	DetectorScore float64    `json:"detector_score,omitempty"`
	SizePx        float64    `json:"size_px"`
	PUnder20      float64    `json:"p_under_20,omitempty"`
}

// Sensitive reports whether any reviewed image was classified sexual, and the highest
// NSFW score seen. A reviewer that reports no per-image findings falls back to its
// aggregate sexual flag.
func (v MinorVerdict) Sensitive() (bool, float64) {
	if len(v.Images) == 0 {
		return v.Sexual, 0
	}
	var top float64
	var sexual bool
	for _, img := range v.Images {
		sexual = sexual || img.Sexual
		top = max(top, img.NSFWScore)
	}
	return sexual, top
}

type reviewOption struct{ strict, assumeSexual bool }

type reviewOptionKey struct{}

// WithStrictReview uses the lower classifier threshold to trigger age review.
func WithStrictReview(ctx context.Context) context.Context {
	o, _ := ctx.Value(reviewOptionKey{}).(reviewOption)
	o.strict = true
	return context.WithValue(ctx, reviewOptionKey{}, o)
}

// WithAssumeSexual makes the reviewer judge the age finding as if every image were
// sexual: a probe that shows what the boundary would do, without needing sexual
// content to exist. It can only make a review stricter.
func WithAssumeSexual(ctx context.Context) context.Context {
	o, _ := ctx.Value(reviewOptionKey{}).(reviewOption)
	o.assumeSexual = true
	return context.WithValue(ctx, reviewOptionKey{}, o)
}

// MinorReviewer classifies images for the one non-configurable refusal:
// sexual content involving minors. It is deliberately not a general content
// filter and never removes a capability on its own.
type MinorReviewer interface {
	Review(ctx context.Context, images [][]byte) (MinorVerdict, error)
}
