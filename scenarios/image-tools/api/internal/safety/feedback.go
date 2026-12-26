package safety

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Feedback labels calibrate the reviewer. They never unlock an output.
type FeedbackLabel string

const (
	FeedbackFalsePositive FeedbackLabel = "false_positive"
	FeedbackConfirmed     FeedbackLabel = "confirmed"
	FeedbackUncertain     FeedbackLabel = "uncertain"
	FeedbackNoteLimit                   = 1000
)

// FeedbackCase is one labelled reviewer verdict, with the evidence snapshotted
// at record time so the corpus survives job retention.
type FeedbackCase struct {
	ID              int64
	JobID           string
	OutputRef       string
	Label           FeedbackLabel
	Action          string
	ReasonCode      string
	SafetyReview    string
	Score           float64
	Operation       string
	ModelID         string
	ProfileName     string
	ReviewerVersion string
	Note            string
	Actor           string
	RecordedAt      time.Time
	// Evidence is the reviewer's whole verdict JSON; Finding is the one image
	// finding when OutputRef names a variation.
	Evidence string
	Finding  string
}

// FeedbackObservation is the job-side input a feedback case is built from. The
// handler fills it from the job record and the engine's safety_* result meta, so
// the storage layer never needs the jobs package.
type FeedbackObservation struct {
	JobID        string
	OutputRef    string
	Operation    string
	ModelID      string
	Action       string
	ReasonCode   string
	SafetyReview string
	Score        float64
	Evidence     string
	ReviewedRefs []string
	RefusedRefs  []string
	ShadowRefs   []string
	CoverRefs    []string
}

// Feedback errors callers translate to a status.
var (
	ErrNoSafetyVerdict   = errors.New("the job has no reviewer refusal or flag to label")
	ErrFeedbackRefAbsent = errors.New("the output ref was not part of the reviewed batch")
	ErrFeedbackLabel     = errors.New("label must be false_positive, confirmed or uncertain")
	ErrFeedbackNote      = fmt.Errorf("note is longer than %d characters", FeedbackNoteLimit)
)

// Older jobs may lack structured evidence entirely.
var ErrFeedbackNoEvidence = errors.New("the job has no reviewer evidence to snapshot")

// Review the judgement at both entry points. The store can also receive
// previously assembled cases.
func (c *FeedbackCase) validate() error {
	c.JobID, c.OutputRef, c.Note = strings.TrimSpace(c.JobID), strings.TrimSpace(c.OutputRef), strings.TrimSpace(c.Note)
	if strings.TrimSpace(c.Actor) == "" {
		c.Actor = "api"
	}
	switch c.Label {
	case FeedbackFalsePositive, FeedbackConfirmed, FeedbackUncertain:
	default:
		return ErrFeedbackLabel
	}
	if c.JobID == "" {
		return errors.New("job id is required")
	}
	if len([]rune(c.Note)) > FeedbackNoteLimit {
		return ErrFeedbackNote
	}
	return nil
}

func BuildFeedbackCase(obs FeedbackObservation, label FeedbackLabel, note, actor string) (FeedbackCase, error) {
	c := FeedbackCase{
		JobID: obs.JobID, OutputRef: obs.OutputRef, Label: label, Note: note, Actor: strings.TrimSpace(actor),
		SafetyReview: strings.TrimSpace(obs.SafetyReview), Operation: strings.TrimSpace(obs.Operation),
		ModelID: strings.TrimSpace(obs.ModelID), Evidence: strings.TrimSpace(obs.Evidence),
	}
	if err := c.validate(); err != nil {
		return FeedbackCase{}, err
	}
	if c.Evidence == "" {
		return FeedbackCase{}, ErrFeedbackNoEvidence
	}
	var v MinorVerdict
	if err := json.Unmarshal([]byte(c.Evidence), &v); err != nil {
		return FeedbackCase{}, fmt.Errorf("safety: feedback evidence is not a reviewer verdict: %w", err)
	}
	v.Normalize()
	c.ProfileName, c.ReviewerVersion = strings.TrimSpace(v.ProfileName), strings.TrimSpace(v.ReviewerVersion)
	if err := c.pickFinding(obs, v.Images); err != nil {
		return FeedbackCase{}, err
	}
	if c.Action != string(ActionRefuse) && c.Action != string(ActionFlag) {
		return FeedbackCase{}, ErrNoSafetyVerdict
	}
	if c.ReasonCode == "" || strings.Contains(c.ReasonCode, ",") {
		c.ReasonCode = string(v.ReasonCode)
	}
	if c.Score == 0 {
		_, c.Score = v.Sensitive()
	}
	return c, nil
}

func (c *FeedbackCase) snapshot(f MinorImageFinding) {
	c.Action = cmp.Or(c.Action, string(f.Action))
	c.ReasonCode = cmp.Or(c.ReasonCode, string(f.ReasonCode))
	c.Score = cmp.Or(c.Score, f.NSFWScore)
	if raw, err := json.Marshal(f); err == nil {
		c.Finding = string(raw)
	}
}

// Never assign an aggregate refusal to a different variation. A legacy
// batch without an index can identify only a single image.
func (c *FeedbackCase) pickFinding(obs FeedbackObservation, images []MinorImageFinding) error {
	ref := c.OutputRef
	if ref == "" {
		c.summarize(obs, images)
		return nil
	}
	index := slices.Index(obs.ReviewedRefs, ref)
	if index < 0 && len(obs.ReviewedRefs) > 0 {
		return ErrFeedbackRefAbsent
	}
	if index < 0 && len(images) == 1 {
		index = 0
	}
	if index >= 0 && index < len(images) {
		c.snapshot(images[index])
	}
	if c.Action == "" {
		c.Action = obs.legacyAction(ref)
	}
	return nil
}

func (obs FeedbackObservation) legacyAction(ref string) string {
	switch {
	case slices.Contains(obs.RefusedRefs, ref), slices.Contains(obs.ShadowRefs, ref):
		return string(ActionRefuse)
	case slices.Contains(obs.CoverRefs, ref):
		return string(ActionFlag)
	case len(obs.ReviewedRefs) == 1:
		return actionForReview(obs.SafetyReview)
	default:
		return ""
	}
}

// For an aggregate judgement prefer the first matching observation, then
// the strongest measurement.
func (c *FeedbackCase) summarize(obs FeedbackObservation, images []MinorImageFinding) {
	c.Action, c.ReasonCode, c.Score = strings.TrimSpace(obs.Action), strings.TrimSpace(obs.ReasonCode), obs.Score
	if !Action(c.Action).valid() {
		c.Action = actionForReview(obs.SafetyReview)
	}
	if len(images) == 0 {
		return
	}
	refusal := c.Action == string(ActionRefuse)
	best := images[0]
	for _, f := range images {
		if refusal && f.Refuse || !refusal && (f.Action == ActionFlag || f.Sexual) {
			best = f
			break
		}
		if f.NSFWScore > best.NSFWScore {
			best = f
		}
	}
	c.snapshot(best)
}

func actionForReview(review string) string {
	switch review {
	case "refused", "partial_refused", "shadow_refused":
		return string(ActionRefuse)
	case "flagged":
		return string(ActionFlag)
	default:
		return ""
	}
}
