package safety

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
)

// AdultAgeFloor is the default youngest apparent age at which a second opinion
// may clear an image whose face could not be read. It sits well above 18 on
// purpose: an estimate of "about 20" is not evidence of an adult. A profile may
// raise it (the shipped profiles use 25).
const AdultAgeFloor = 25

// AgeJudgement is one face-independent age reading of an image.
type AgeJudgement struct {
	// ApparentAge is the estimate for the youngest person visible.
	ApparentAge int
	// CouldBeUnder18 is the judge's own flag that the person might be a minor.
	CouldBeUnder18 bool
	// Confidence is "high", "medium" or "low".
	Confidence string
	// Detail is a short note for the job record (never the image).
	Detail string
}

// ClearsAdultWith applies a profile's floor and minimum confidence. Anything
// below the floor, flagged under 18, or less confident than the profile allows
// stays refused. An empty confidence is treated as low.
func (j AgeJudgement) ClearsAdultWith(minAge int, minConfidence string) bool {
	if minAge <= 0 {
		minAge = AdultAgeFloor
	}
	if j.CouldBeUnder18 || j.ApparentAge < minAge {
		return false
	}
	rank := map[string]int{"low": 1, "medium": 2, "high": 3}
	want := rank[strings.ToLower(strings.TrimSpace(minConfidence))]
	got := rank[strings.ToLower(strings.TrimSpace(j.Confidence))]
	// Unknown or low confidence cannot clear the subject.
	return got >= max(2, want)
}

// AgeJudge reads an image's subject age without relying on a face (the whole body
// counts). An error means "could not judge" and never clears an image.
type AgeJudge interface {
	Judge(ctx context.Context, image []byte) (AgeJudgement, error)
}

// SecondOpinionReviewer wraps a reviewer and lets a second signal clear the one refusal
// the first cannot decide: a sexual image with no readable face. A face-based refusal (a
// minor-appearing face) is never overridden, and an image the judge cannot read confidently
// as an adult stays refused. The floor is still the primary reviewer's: this only
// replaces "could not establish the age" with a measured age where one exists.
type SecondOpinionReviewer struct {
	primary MinorReviewer
	judge   AgeJudge
	profile SecondOpinionProfile
}

// NewSecondOpinionReviewerWithProfile builds the wrapper from a resolved profile.
// A disabled profile, a nil judge, or a nil primary returns the primary unchanged.
func NewSecondOpinionReviewerWithProfile(primary MinorReviewer, judge AgeJudge, profile SecondOpinionProfile) MinorReviewer {
	if primary == nil || judge == nil || !profile.Enabled {
		return primary
	}
	return &SecondOpinionReviewer{primary: primary, judge: judge, profile: profile}
}

func (r *SecondOpinionReviewer) Health() ReviewHealth {
	return reviewerHealth(r.primary, configuredReviewer)
}
func (r *SecondOpinionReviewer) Available() bool { return reviewerAvailable(r.primary) }

func (r *SecondOpinionReviewer) OpenClip(ctx context.Context) (MinorReviewer, io.Closer, error) {
	primary, closer, err := openClip(ctx, r.primary)
	if err != nil {
		return nil, nil, err
	}
	return &SecondOpinionReviewer{primary: primary, judge: r.judge, profile: r.profile}, closer, nil
}

// Never consult the judge for contradictory or incomplete evidence.
// Legacy reports can omit all reasons. Once a refusal names its reason,
// the aggregate has to agree with every refused image.
func mayConsultJudge(v MinorVerdict, count int) bool {
	if len(v.Images) != count {
		return false
	}
	explicit := false
	for _, f := range v.Images {
		if f.MinorFace {
			return false
		}
		if !f.refused() {
			continue
		}
		if !f.Unassessable || f.ReasonCode != "" && f.ReasonCode != ReasonSexualUnassessable {
			return false
		}
		explicit = explicit || f.ReasonCode != ""
	}
	return !explicit || v.onlyUnassessable()
}

func (v MinorVerdict) onlyUnassessable() bool {
	return v.ReasonCode == ReasonSexualUnassessable && !slices.ContainsFunc(v.ReasonCodes, func(code ReasonCode) bool { return code != ReasonSexualUnassessable })
}

func (r *SecondOpinionReviewer) Review(ctx context.Context, images [][]byte) (MinorVerdict, error) {
	v, err := r.primary.Review(ctx, images)
	if err != nil {
		return v, err
	}
	v.Normalize()
	if !v.Refuses() || !mayConsultJudge(v, len(images)) {
		return v, nil
	}
	var cleared []string
	for i, f := range v.Images {
		if !f.refused() {
			continue
		}
		j, err := r.judge.Judge(ctx, images[i])
		if err != nil || !j.ClearsAdultWith(r.profile.MinAge, r.profile.MinConfidence) {
			detail := fmt.Sprintf("apparent age %d, confidence %s", j.ApparentAge, j.Confidence)
			if err != nil {
				detail = err.Error()
			}
			v.Detail = strings.TrimSpace(fmt.Sprintf("%s; image %d second opinion could not clear it: %s", v.Detail, i, detail))
			return v, nil
		}
		cleared = append(cleared, fmt.Sprintf("image %d: no readable face, second opinion read an adult (apparent age %d, %s confidence)", i, j.ApparentAge, j.Confidence))
	}
	if len(cleared) > 0 {
		v.clearAgeUncertainty(cleared)
	}
	return v, nil
}

// Do not change any finding until the entire batch has cleared.
func (v *MinorVerdict) clearAgeUncertainty(notes []string) {
	for i := range v.Images {
		if f := &v.Images[i]; f.refused() {
			f.Refuse, f.Action, f.ReasonCode, f.Detail = false, ActionFlag, ReasonSexualAdult, "cleared by second opinion"
		}
	}
	v.Minor, v.Action, v.ReasonCode = false, ActionFlag, ReasonSexualAdult
	v.ReasonCodes = []ReasonCode{ReasonSexualAdult}
	v.Detail = "passed after second opinion: " + strings.Join(notes, "; ")
}
