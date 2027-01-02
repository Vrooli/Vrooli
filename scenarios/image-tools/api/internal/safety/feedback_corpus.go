package safety

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// FeedbackLabelCount is one label's case count.
type FeedbackLabelCount struct {
	Label FeedbackLabel
	Cases int64
}

// FeedbackBucket is the false-positive record for one reason code or profile.
type FeedbackBucket struct {
	Key               string
	Cases             int64
	FalsePositives    int64
	Confirmed         int64
	FalsePositiveRate float64
}

// FeedbackStats summarises the labelled corpus.
type FeedbackStats struct {
	Total             int64
	FalsePositives    int64
	Confirmed         int64
	Uncertain         int64
	FalsePositiveRate float64
	ByLabel           []FeedbackLabelCount
	ByReason          []FeedbackBucket
	ByProfile         []FeedbackBucket
	Since             time.Time
}

// A single grouped query gives each breakdown the same owner, time
// boundary and snapshot, even while another request records feedback.
func (s *FeedbackStore) Stats(ctx context.Context, since time.Time) (FeedbackStats, error) {
	out := FeedbackStats{Since: since}
	if s == nil || s.db == nil {
		return out, nil
	}
	where, args := (FeedbackFilters{Since: since}).where(ctx)
	rows, err := s.db.QueryContext(ctx, `SELECT label,reason_code,profile_name,COUNT(*) FROM safety_feedback`+where+
		` GROUP BY label,reason_code,profile_name ORDER BY label`, args...)
	if err != nil {
		return out, fmt.Errorf("safety: feedback stats: %w", err)
	}
	defer rows.Close()
	reasons, profiles := feedbackBuckets{}, feedbackBuckets{}
	for rows.Next() {
		var label FeedbackLabel
		var reason, profile string
		var cases int64
		if err := rows.Scan(&label, &reason, &profile, &cases); err != nil {
			return out, err
		}
		out.add(label, cases)
		reasons.add(reason, label, cases)
		profiles.add(profile, label, cases)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	out.FalsePositiveRate = rate(out.FalsePositives, out.Confirmed)
	out.ByProfile, out.ByReason = profiles.sorted(), reasons.sorted()
	return out, nil
}

// Input is ordered by label. Uncertain cases count in totals only.
func (stats *FeedbackStats) add(label FeedbackLabel, n int64) {
	last := len(stats.ByLabel) - 1
	if last < 0 || stats.ByLabel[last].Label != label {
		stats.ByLabel = append(stats.ByLabel, FeedbackLabelCount{Label: label})
		last++
	}
	stats.ByLabel[last].Cases += n
	stats.Total += n
	switch label {
	case FeedbackFalsePositive:
		stats.FalsePositives += n
	case FeedbackConfirmed:
		stats.Confirmed += n
	case FeedbackUncertain:
		stats.Uncertain += n
	}
}

type feedbackBuckets map[string]FeedbackBucket

func (b feedbackBuckets) add(key string, label FeedbackLabel, n int64) {
	bucket := b[key]
	bucket.Key = key
	bucket.Cases += n
	switch label {
	case FeedbackFalsePositive:
		bucket.FalsePositives += n
	case FeedbackConfirmed:
		bucket.Confirmed += n
	}
	b[key] = bucket
}

func (b feedbackBuckets) sorted() []FeedbackBucket {
	out := make([]FeedbackBucket, 0, len(b))
	for _, bucket := range b {
		bucket.FalsePositiveRate = rate(bucket.FalsePositives, bucket.Confirmed)
		out = append(out, bucket)
	}
	slices.SortFunc(out, func(a, b FeedbackBucket) int { return cmp.Or(cmp.Compare(b.Cases, a.Cases), cmp.Compare(a.Key, b.Key)) })
	return out
}

func rate(falsePositives, confirmed int64) float64 {
	decisive := falsePositives + confirmed
	if decisive == 0 {
		return 0
	}
	return float64(falsePositives) / float64(decisive)
}

// corpusLine is the stable JSON Lines record the export emits. Evidence and
// finding stay objects (not quoted strings) so a calibration script can read
// them directly.
type corpusLine struct {
	SchemaVersion int             `json:"schema_version"`
	ID            int64           `json:"id"`
	JobID         string          `json:"job_id"`
	OutputRef     string          `json:"output_ref,omitempty"`
	Label         string          `json:"label"`
	RecordedAt    string          `json:"recorded_at"`
	Note          string          `json:"note,omitempty"`
	Actor         string          `json:"actor,omitempty"`
	Safety        corpusSafety    `json:"safety"`
	Evidence      json.RawMessage `json:"evidence,omitempty"`
	Finding       json.RawMessage `json:"finding,omitempty"`
}

type corpusSafety struct {
	Action          string  `json:"action"`
	ReasonCode      string  `json:"reason_code"`
	SafetyReview    string  `json:"safety_review,omitempty"`
	Score           float64 `json:"score"`
	Operation       string  `json:"operation,omitempty"`
	ModelID         string  `json:"model_id,omitempty"`
	ProfileName     string  `json:"profile_name,omitempty"`
	ReviewerVersion string  `json:"reviewer_version,omitempty"`
}

// Export renders the labelled corpus as JSON Lines. limit defaults to 5000 and
// is capped at 20000.
func (s *FeedbackStore) Export(ctx context.Context, filters FeedbackFilters, limit int) (string, int, error) {
	if limit <= 0 {
		limit = 5000
	}
	if limit > 20000 {
		limit = 20000
	}
	cases, _, err := s.List(ctx, filters, limit, 0)
	if err != nil {
		return "", 0, err
	}
	var b strings.Builder
	for _, item := range cases {
		line := corpusLine{
			SchemaVersion: 1,
			ID:            item.ID,
			JobID:         item.JobID,
			OutputRef:     item.OutputRef,
			Label:         string(item.Label),
			RecordedAt:    item.RecordedAt.UTC().Format(time.RFC3339),
			Note:          item.Note,
			Actor:         item.Actor,
			Safety: corpusSafety{
				Action:          item.Action,
				ReasonCode:      item.ReasonCode,
				SafetyReview:    item.SafetyReview,
				Score:           item.Score,
				Operation:       item.Operation,
				ModelID:         item.ModelID,
				ProfileName:     item.ProfileName,
				ReviewerVersion: item.ReviewerVersion,
			},
		}
		if json.Valid([]byte(item.Evidence)) {
			line.Evidence = json.RawMessage(item.Evidence)
		}
		if json.Valid([]byte(item.Finding)) {
			line.Finding = json.RawMessage(item.Finding)
		}
		encoded, err := json.Marshal(line)
		if err != nil {
			return "", 0, fmt.Errorf("safety: encode corpus case %d: %w", item.ID, err)
		}
		b.Write(encoded)
		b.WriteByte('\n')
	}
	return b.String(), len(cases), nil
}
