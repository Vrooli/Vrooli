package channelmanager

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Provenance struct {
	SourceKind     string   `json:"source_kind"`
	Confidence     string   `json:"confidence"`
	CapturedAt     string   `json:"captured_at"`
	RevisitTrigger string   `json:"revisit_trigger"`
	Sources        []string `json:"sources"`
}

func (p Provenance) Valid() bool {
	return p.SourceKind != "" && p.Confidence != "" && p.CapturedAt != "" && p.RevisitTrigger != "" && len(p.Sources) > 0
}

type Platform struct {
	ID                    string      `json:"id"`
	ManualHandoffOnly     bool        `json:"manual_handoff_only"`
	DailyCeiling          int         `json:"daily_ceiling"`
	CaptionLimit          int         `json:"caption_limit"`
	TitleLimit            int         `json:"title_limit"`
	ActionKinds           []string    `json:"action_kinds"`
	PostTypes             []PostType  `json:"post_types"`
	DisclosureRequired    bool        `json:"disclosure_required"`
	DisclosurePlacement   string      `json:"disclosure_placement"`
	FirstCommentSupported bool        `json:"first_comment_supported"`
	Provenance            Provenance  `json:"provenance"`
	Retry                 RetryPolicy `json:"retry"`
	Formats               []Format    `json:"formats"`
}

// PostType names a descriptor-declared publishing shape. It keeps platform
// variations out of queue and preview branching.
type PostType struct {
	ID              string `json:"id"`
	FormatKind      string `json:"format_kind"`
	CaptionRequired bool   `json:"caption_required"`
	TitleRequired   bool   `json:"title_required"`
}

// RetryPolicy is descriptor-owned because platform failure codes, retry
// exposure, and safe backoff are not global assumptions.
type RetryPolicy struct {
	RetryableCodes []string `json:"retryable_codes"`
	MaxAttempts    int      `json:"max_attempts"`
	BackoffMinutes int      `json:"backoff_minutes"`
}

func (p RetryPolicy) Valid() error {
	if p.MaxAttempts < 0 || p.BackoffMinutes < 0 {
		return errors.New("retry policy values must not be negative")
	}
	if len(p.RetryableCodes) > 0 && p.MaxAttempts < 1 {
		return errors.New("retryable platform codes require a positive attempt limit")
	}
	return nil
}

// Format is a platform-owned media contract. Limits declared as runtime
// resolved must be queried from the platform for the particular identity;
// they must never be replaced with a guessed global maximum.
type Format struct {
	Kind                 string   `json:"kind"`
	TextOnly             bool     `json:"text_only"`
	MIMETypes            []string `json:"mime_types"`
	MaxBytes             int64    `json:"max_bytes"`
	BytesResolved        bool     `json:"bytes_resolved_per_identity"`
	MaxDurationSecs      int      `json:"max_duration_secs"`
	DurationResolved     bool     `json:"duration_resolved_per_identity"`
	MinWidth             int      `json:"min_width"`
	MinHeight            int      `json:"min_height"`
	MaxWidth             int      `json:"max_width"`
	MaxHeight            int      `json:"max_height"`
	PreferredAspectRatio string   `json:"preferred_aspect_ratio"`
	PreviewFit           string   `json:"preview_fit"`
}

func (p Platform) Valid() error {
	if p.ID == "" || p.DailyCeiling < 1 || len(p.ActionKinds) == 0 || len(p.Formats) == 0 {
		return errors.New("platform descriptor requires id, positive daily_ceiling, action_kinds, and formats")
	}
	if err := p.Retry.Valid(); err != nil {
		return fmt.Errorf("platform retry policy: %w", err)
	}
	for _, format := range p.Formats {
		if !format.valid() {
			return fmt.Errorf("invalid platform format %q", format.Kind)
		}
	}
	return p.checkPostTypes()
}
func (f Format) valid() bool {
	if f.Kind == "" || len(f.MIMETypes) == 0 {
		return false
	}
	if f.TextOnly {
		return true
	}
	return f.validLimits() && f.MinWidth > 0 && f.MinHeight > 0 && f.MaxWidth >= f.MinWidth && f.MaxHeight >= f.MinHeight
}
func (f Format) validLimits() bool {
	return (f.BytesResolved || f.MaxBytes >= 1) && (f.DurationResolved || f.MaxDurationSecs >= 1)
}
func (p Platform) checkPostTypes() error {
	for _, postType := range p.PostTypes {
		if postType.ID == "" || postType.FormatKind == "" || !slices.ContainsFunc(p.Formats, func(format Format) bool { return format.Kind == postType.FormatKind }) {
			return fmt.Errorf("invalid platform post type %q", postType.ID)
		}
	}
	return nil
}

type SessionPolicy struct {
	Count             int `json:"count"`
	DurationMinutes   int `json:"duration_minutes"`
	MinimumGapMinutes int `json:"minimum_gap_minutes"`
}
type Phase struct {
	ID        string   `json:"id"`
	Allowed   []string `json:"allowed"`
	Forbidden []string `json:"forbidden"`
	CountMin  int      `json:"count_min"`
	CountMax  int      `json:"count_max"`
}
type Gate struct {
	ID          string  `json:"id"`
	Metric      string  `json:"metric"`
	Minimum     float64 `json:"minimum"`
	WaitMinutes int     `json:"wait_minutes"`
	MaxRepeats  int     `json:"max_repeats"`
}
type Program struct {
	ID                 string        `json:"id"`
	PlatformID         string        `json:"platform_id"`
	Preconditions      []string      `json:"preconditions"`
	Sessions           SessionPolicy `json:"sessions"`
	Phases             []Phase       `json:"phases"`
	GraduationCriteria []string      `json:"graduation_criteria"`
	Gates              []Gate        `json:"gates"`
	Provenance         Provenance    `json:"provenance"`
}

func (p Program) Valid(platform Platform) error {
	if p.ID == "" || p.PlatformID != platform.ID || !p.Provenance.Valid() || len(p.Phases) == 0 {
		return errors.New("warming program requires platform, phases, and complete provenance")
	}
	for _, phase := range p.Phases {
		if err := phase.validate(platform.ActionKinds); err != nil {
			return err
		}
	}
	return p.checkGates()
}
func (phase Phase) validate(kinds []string) error {

	if phase.ID == "" || phase.CountMin < 0 || phase.CountMax < phase.CountMin {
		return fmt.Errorf("invalid phase %q", phase.ID)
	}
	for _, k := range slices.Concat(phase.Allowed, phase.Forbidden) {
		if !slices.Contains(kinds, k) {
			return fmt.Errorf("phase %q uses unknown action kind %q", phase.ID, k)
		}
	}
	return nil
}
func (p Program) checkGates() error {
	for _, gate := range p.Gates {
		if gate.ID == "" || gate.Metric == "" || gate.WaitMinutes < 0 || gate.MaxRepeats < 1 {
			return fmt.Errorf("invalid gate %q", gate.ID)
		}
	}
	for _, criterion := range p.GraduationCriteria {
		if strings.HasPrefix(criterion, "gate:") {
			id := strings.TrimPrefix(criterion, "gate:")
			if !slices.ContainsFunc(p.Gates, func(g Gate) bool { return g.ID == id }) {
				return fmt.Errorf("graduation criterion references unknown gate %q", id)
			}
		}
	}
	return nil
}

// PortfolioPolicy constrains publish timing across identities. It deliberately
// does not affect warming or manual engagement actions: the policy exists to
// keep a portfolio of published accounts from presenting coordinated output.
// A zero-value policy is disabled until an operator configures it.
type PortfolioPolicy struct {
	MinimumPostGapMinutes int `json:"minimum_post_gap_minutes"`
	WindowMinutes         int `json:"window_minutes"`
	MaxPostsPerWindow     int `json:"max_posts_per_window"`
}

func (p PortfolioPolicy) Valid() error {
	if p.MinimumPostGapMinutes < 0 || p.WindowMinutes < 0 || p.MaxPostsPerWindow < 0 {
		return errors.New("portfolio policy values must not be negative")
	}
	if p.WindowMinutes > int((1<<63-1)/time.Minute) || p.MinimumPostGapMinutes > int((1<<63-1)/time.Minute) {
		return errors.New("portfolio interval too long")
	}
	if p.MaxPostsPerWindow > 0 && p.WindowMinutes < 1 {
		return errors.New("portfolio window must be positive when a ceiling is configured")
	}
	return nil
}
