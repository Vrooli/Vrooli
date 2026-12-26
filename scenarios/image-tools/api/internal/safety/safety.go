// Package safety evaluates owner, picture, checker and licence facts at
// admission, release and send. The embedded rules are also served to clients.
package safety

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"

	"image-tools/internal/capability"
)

type Tier string

const (
	TierLocal  Tier = "local"
	TierPublic Tier = "public"
)

// The manifest supplies the base weight. Styles can only raise it.
type Weight capability.ConsentWeight

const (
	WeightNone = Weight(capability.ConsentWeightNone)
	WeightLow  = Weight(capability.ConsentWeightLow)
	WeightHigh = Weight(capability.ConsentWeightHigh)
)

var weights = []Weight{WeightNone, WeightLow, WeightHigh}

func (w Weight) Valid() bool { return slices.Contains(weights, w) }

func MaxWeight(ws ...Weight) Weight {
	rank := 0
	for _, w := range ws {
		rank = max(rank, slices.Index(weights, w))
	}
	return weights[rank]
}

func OpWeight(op string) Weight { return Weight(capability.ConsentWeightFor(op)) }

// Operational limits are separate from permission settings.
const (
	RateLimitEnv = "IMAGE_TOOLS_RATE_LIMIT_PER_MIN"
	NSFWScanEnv  = "IMAGE_TOOLS_NSFW_SCAN"
)

// publicRateLimitPerMin is the default AI-submit rate cap on the public tier
// (abuse throttle). 0 would mean unlimited; the local preset is always unlimited.
const publicRateLimitPerMin = 60

// OpWeights returns a copy of the full op-weight table (for discovery).
func OpWeights() map[string]Weight {
	declared := capability.Weights()
	out := make(map[string]Weight, len(declared))
	for id, w := range declared {
		out[id] = Weight(w)
	}
	return out
}

// Shared access always requires the strict source checks. A legacy public
// deployment keeps that protection until the operator migrates its settings.
// Legacy switches can never weaken a shared installation.
func ResolveTier() Tier {
	if mode := strings.TrimSpace(os.Getenv("VROOLI_AUTH_MODE")); mode != "" && mode != "personal_local" {
		return TierPublic
	}
	return ParseTier(os.Getenv("IMAGE_TOOLS_DEPLOYMENT_TIER"))
}

// ParseTier maps a raw tier string to a Tier (exported for tests + the handler).
func ParseTier(raw string) Tier {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "public", "prod", "production", "monetized", "saas":
		return TierPublic
	default:
		return TierLocal
	}
}

// Policy describes required checks and resource limits for discovery.
type Policy struct {
	Tier                Tier
	ForceNSFWScan       bool
	RateLimitPerMin     int
	MinorSafetyRequired bool // Mandatory on both presets.
	MinorSafetyDetector bool // Reflects the actual reviewer configuration.
	ReviewProfile       ReviewProfile
}

// PolicyFor supplies resource controls and mandatory checker settings.
func PolicyFor(t Tier) Policy {
	return DefaultReviewProfile(t).policy(t)
}

func (p ReviewProfile) policy(t Tier) Policy {
	out := Policy{Tier: t, MinorSafetyRequired: true, ReviewProfile: p}
	if t == TierPublic {
		out.ForceNSFWScan = true
		out.RateLimitPerMin = publicRateLimitPerMin
	}
	return out
}

// ResolvePolicyChecked resolves the tier preset, the declarative review profile
// (with its environment overrides), and the per-control environment overrides.
func ResolvePolicyChecked() (Policy, error) {
	tier := ResolveTier()
	profile, err := ResolveReviewProfile(tier, os.LookupEnv)
	if err != nil {
		return Policy{}, err
	}
	return ApplyOverrides(profile.policy(tier), os.LookupEnv), nil
}

// ApplyOverrides allows a stricter scan or a lower request rate.
func ApplyOverrides(base Policy, lookup func(string) (string, bool)) Policy {
	scan := setting(lookup, NSFWScanEnv)
	if slices.Contains([]string{"1", "true", "yes", "on"}, strings.ToLower(scan)) {
		base.ForceNSFWScan = true
	}
	n, err := strconv.Atoi(setting(lookup, RateLimitEnv))
	if err == nil && n > 0 && (base.RateLimitPerMin == 0 || n < base.RateLimitPerMin) {
		base.RateLimitPerMin = n
	}
	return base
}

func setting(lookup func(string) (string, bool), key string) string {
	v, ok := lookup(key)
	if !ok {
		return ""
	}
	return strings.TrimSpace(v)
}

// Summary describes the controls active on this installation.
func (p Policy) Summary() string {
	prefix := "Local/personal deployment policy: "
	if p.Tier == TierPublic {
		prefix = "Public deployment policy: "
	}
	out := prefix + p.controlsSummary() + "."
	if p.ReviewProfile.Name != "" {
		out += " " + p.ReviewProfile.Summary() + "."
	}
	return out
}

func (p Policy) controlsSummary() string {
	on := func(b bool, name string) string {
		if b {
			return name + " on"
		}
		return name + " off"
	}
	rate := "rate limit off"
	if p.RateLimitPerMin > 0 {
		rate = "rate limit " + strconv.Itoa(p.RateLimitPerMin) + "/min"
	}
	minor := "minor-safety review off"
	if p.MinorSafetyRequired {
		minor = "minor-safety review required"
		switch {
		case p.MinorSafetyDetector:
			minor += " (detector configured)"
		case p.Tier == TierPublic:
			minor += " (NO DETECTOR — image-output submissions are refused)"
		default:
			minor += " (NO DETECTOR — generated images are not being reviewed)"
		}
	}
	return on(p.Tier == TierPublic, "shared edit confirmation") + ", confirmation for non-local routes, " +
		on(p.ForceNSFWScan, "additional content scan") + ", AI provenance marking on, " + rate + ", " + minor
}

// Decision projects an admission preview or source check. Only a job
// receipt authorizes the release of bytes. Unavailable selects a retryable
// technical failure and keeps it out of model quality statistics.
type Decision struct {
	Allowed                           bool
	Reason, RecoveryHint              string
	ForceNSFWScan, RequireMinorReview bool
	Weight                            Weight
	ConsentBasis                      string
	Unavailable                       bool
	ReasonCode                        ReasonCode
}

// SourcePreview lets a client correct a request before uploading large files.
// The job receives the full before decision from Decisions.BeginJob.
func (p Policy) SourcePreview(ctx context.Context, op string, affirmed bool) Decision {
	d := p.Requirement(OpWeight(op), op, "local-cpu").Preview(ctx, affirmed)
	d.ForceNSFWScan = p.ForceNSFWScan
	if p.Tier == TierPublic && p.RequiresMinorReview(op) {
		d.RequireMinorReview = true
		if !p.MinorSafetyDetector {
			d.Allowed = false
			d.Unavailable = true
			d.ReasonCode = ReasonReviewerUnconfigured
			d.Reason = "the required minor-safety reviewer is unavailable"
			d.RecoveryHint = "Restore the bundled checker and its model files"
		}
	}
	return d
}

// RequiresMinorReview applies source review to public visual jobs and
// to high-consent video jobs in any deployment. A video job uses the same
// decision for source and result frames.
func (p Policy) RequiresMinorReview(op string) bool {
	m, ok := capability.Get(op)
	if !ok {
		return false
	}
	if m.IO.Output.Kind == "video" {
		return p.Tier == TierPublic || m.Act == "mend" || m.Act == "make" || m.ConsentWeight == capability.ConsentWeightHigh
	}
	return p.Tier == TierPublic && m.IO.Output.Kind == "image"
}
