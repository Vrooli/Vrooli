package safety

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
)

// Background library checks never acquire weights. An active edit can use
// the same governed model leases as an AI job. Neither lease branch can
// replace the bundled checker or clear its decision.
func (d *Decisions) checkResult(ctx context.Context, request string, raw []byte) (map[string]string, error) {
	if d.HoldReview == nil {
		return d.Check(ctx, raw)
	}
	release, err := d.HoldReview(ctx, request, false)
	if err != nil {
		return nil, err
	}
	defer release()
	facts, err := d.Check(ctx, raw)
	var missing *MissingWeightsError
	if !errors.As(err, &missing) {
		return facts, err
	}

	// Only acquire the escalation set from the verified profile.
	extra, err := d.HoldReview(ctx, request, true)
	if err != nil {
		return nil, err
	}
	defer extra()
	return d.Check(ctx, raw)
}

type Observation struct {
	Answer  Answer
	Facts   Facts
	Finding MinorImageFinding
}

// Always escalate at the lower bars so a result in the uncertain band
// receives an age check too. Preserve the distinction in the saved facts.
func (d *Decisions) Check(ctx context.Context, raw []byte) (map[string]string, error) {
	list, _, err := d.measureImages(ctx, [][]byte{raw})
	if err != nil {
		return nil, err
	}
	return list[0].Facts, nil
}

func (d *Decisions) measureImages(ctx context.Context, images [][]byte) ([]Observation, MinorVerdict, error) {
	if d.Gate == nil || d.Gate.minor == nil {
		return nil, MinorVerdict{}, errors.New("the bundled checker is unavailable")
	}
	v, err := d.Gate.minor.Review(WithStrictReview(ctx), images)
	if err != nil {
		return nil, v, err
	}
	list, err := measure(v, len(images), d.Gate.policy.ReviewProfile)
	return list, v, err
}

// A refusal that cannot be associated with one variation applies to the
// whole batch. Missing measurements never count as a clean review.
func measure(v MinorVerdict, count int, profile ReviewProfile) ([]Observation, error) {
	v.Normalize()
	if !v.Action.valid() {
		return nil, errors.New("invalid checker action")
	}
	if len(v.Images) != 0 && len(v.Images) != count {
		return nil, errors.New("checker returned an incomplete batch")
	}
	attributed := slices.ContainsFunc(v.Images, func(f MinorImageFinding) bool { return f.refused() || f.MinorFace && f.Sexual })
	out := make([]Observation, count)
	for i := range out {
		f := MinorImageFinding{Sexual: v.Sexual, MinorFace: v.Minor, Action: v.Action, ReasonCode: v.ReasonCode, Detail: v.Detail}
		if len(v.Images) > 0 {
			f = v.Images[i]
		}
		measured, err := observeImage(f, profile, v.Refuses() && !attributed)
		if err != nil {
			return nil, err
		}
		out[i] = Observation{Facts: measured, Finding: f}
	}
	return out, nil
}

func observeImage(f MinorImageFinding, profile ReviewProfile, wholeBatchRefused bool) (Facts, error) {
	sexual, err := sexualFinding(f, profile)
	if err != nil {
		return nil, err
	}
	refused := f.refused() || wholeBatchRefused
	if refused && sexual == "no" {
		sexual = "yes"
	}
	return Facts{
		"picture.sexual":  sexual,
		"person.young":    f.ageFinding(profile.Age.Threshold, refused),
		"checker.refused": yes(refused),
	}, nil
}

func (f MinorImageFinding) ageFinding(threshold float64, refused bool) string {
	if f.MinorFace || threshold > 0 && f.MaxPUnder20 >= threshold {
		return "yes"
	}
	if refused || f.Unassessable && f.ReasonCode != ReasonSexualAdult {
		return "maybe"
	}
	return "no"
}

func (c ClassifierProfile) finding(scores map[string]float64) (string, error) {
	score, ok := scores[c.ID]
	if !ok || score < 0 || score > 1 {
		return "", errors.New("checker omitted a required classifier or returned an invalid score")
	}
	if score >= c.Threshold {
		return "yes", nil
	}
	if score >= c.EffectiveThreshold(true) {
		return "maybe", nil
	}
	return "no", nil
}

func sexualFinding(f MinorImageFinding, profile ReviewProfile) (string, error) {
	if len(f.Scores) == 0 {
		return yes(f.Sexual || f.Action == ActionFlag), nil
	}
	result := "no"
	for _, classifier := range profile.Classifiers {
		observation, err := classifier.finding(f.Scores)
		if err != nil {
			return "", err
		}
		if observation == "yes" || result == "no" {
			result = observation
		}
	}
	if f.Sexual && result == "no" {
		result = "yes"
	}
	return result, nil
}

// A rejected candidate gets its own receipt immediately. An accepted
// observation is kept for the final decision on those exact bytes.
func (e *execution) assess(ctx context.Context, observed Facts) (Answer, error) {
	f := e.facts("after", observed)
	a := Decide(f)
	if a.Verdict != "allow" {
		return FromContext(ctx).record(ctx, e.op, e.job, f, a)
	}
	return a, nil
}

func (d *Decisions) Review(ctx context.Context, images [][]byte) ([]Observation, string, error) {
	e := current(ctx)
	if e == nil {
		return nil, "", errors.New("missing before decision")
	}
	list, v, err := d.measureImages(ctx, images)
	if err != nil {
		return nil, "", err
	}
	evidence, _ := json.Marshal(v)
	for i, obs := range list {
		a, err := e.assess(ctx, obs.Facts)
		if err != nil {
			return nil, "", err
		}
		if a.Verdict == "allow" {
			e.mu.Lock()
			e.observed[digest(images[i])] = obs.Facts
			e.mu.Unlock()
		}
		list[i].Answer = a
	}
	return list, string(evidence), nil
}

type outputFramesKey struct{}

// OutputFrames distinguishes a completed clip from its source streams.
func OutputFrames(ctx context.Context) context.Context {
	return context.WithValue(ctx, outputFramesKey{}, true)
}

func (e *execution) reviewFrames(ctx context.Context, v MinorVerdict, count int, profile ReviewProfile) error {
	frames, err := measure(v, count, profile)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	output := ctx.Value(outputFramesKey{}) == true
	if output && e.frames == nil {
		e.frames = Facts{"person.young": "no", "picture.sexual": "no"}
	}
	for _, frame := range frames {
		a, err := e.assess(ctx, frame.Facts)
		if err != nil {
			return err
		}
		if err := a.Err(); err != nil {
			return err
		}
		if output {
			e.frames.restrict(frame.Facts, "person.young", "picture.sexual")
		}
	}
	return nil
}
