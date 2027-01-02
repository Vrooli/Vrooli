package safety

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseTier(t *testing.T) {
	cases := map[string]Tier{
		"":           TierLocal,
		"local":      TierLocal,
		"personal":   TierLocal,
		"PUBLIC":     TierPublic,
		" public ":   TierPublic,
		"prod":       TierPublic,
		"production": TierPublic,
		"monetized":  TierPublic,
		"saas":       TierPublic,
		"nonsense":   TierLocal,
	}
	for in, want := range cases {
		if got := ParseTier(in); got != want {
			t.Errorf("ParseTier(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveTierEnv(t *testing.T) {
	t.Setenv("VROOLI_AUTH_MODE", "local_multi_user")
	t.Setenv("IMAGE_TOOLS_DEPLOYMENT_TIER", "local")
	if ResolveTier() != TierPublic {
		t.Fatal("shared setup disabled its source checks")
	}
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")

	t.Setenv("IMAGE_TOOLS_DEPLOYMENT_TIER", "public")
	if got := ResolveTier(); got != TierPublic {
		t.Errorf("ResolveTier with env=public = %q, want public", got)
	}
	t.Setenv("IMAGE_TOOLS_DEPLOYMENT_TIER", "")
	if got := ResolveTier(); got != TierLocal {
		t.Errorf("ResolveTier with empty env = %q, want local", got)
	}
}

func TestOpWeight(t *testing.T) {
	cases := map[string]Weight{
		"naturalize":         WeightLow,
		"edit_instruct":      WeightHigh,
		"inpaint":            WeightHigh,
		"outpaint":           WeightHigh,
		"object_removal":     WeightHigh,
		"background_replace": WeightHigh,
		"image_to_image":     WeightHigh,
		"text_to_image":      WeightNone,
		"upscale":            WeightNone,
		"background_removal": WeightNone,
		"denoise":            WeightNone,
		"unknown_op":         WeightNone,
	}
	for op, want := range cases {
		if got := OpWeight(op); !got.Valid() || got != want {
			t.Errorf("OpWeight(%q) = %q, want %q", op, got, want)
		}
	}
	// OpWeights returns a copy — mutating it must not affect the canonical table.
	w := OpWeights()
	w["naturalize"] = WeightHigh
	if OpWeight("naturalize") != WeightLow {
		t.Error("OpWeights() must return a defensive copy")
	}
}

func TestSharedConfirmationsCannotBeDisabled(t *testing.T) {
	p := PolicyFor(TierPublic)
	p.MinorSafetyDetector = true
	missing := p.SourcePreview(t.Context(), "inpaint", false)
	require.False(t, missing.Allowed)
	require.Equal(t, WeightHigh, missing.Weight)
	require.NotEmpty(t, missing.Reason)
	require.NotEmpty(t, missing.RecoveryHint)
	confirmed := p.SourcePreview(t.Context(), "inpaint", true)
	require.True(t, confirmed.Allowed)
	require.True(t, confirmed.RequireMinorReview)
	require.True(t, confirmed.ForceNSFWScan)
	require.True(t, p.SourcePreview(t.Context(), "naturalize", false).Allowed)
	require.True(t, PolicyFor(TierLocal).SourcePreview(t.Context(), "inpaint", false).Allowed)
	require.True(t, NewGate(TierPublic).AllowRate())
}

func TestRateLimiter(t *testing.T) {
	base := time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC)
	cur := base
	rl := NewRateLimiter(3).withClock(func() time.Time { return cur })
	for i := 0; i < 3; i++ {
		if !rl.Allow() {
			t.Fatalf("event %d should be allowed (limit 3)", i)
		}
	}
	if rl.Allow() {
		t.Error("4th event within the window should be blocked")
	}
	// Advance past the window — the bucket clears.
	cur = base.Add(61 * time.Second)
	if !rl.Allow() {
		t.Error("after the window elapses the limiter should allow again")
	}
}

func TestRateLimiterDisabled(t *testing.T) {
	rl := NewRateLimiter(0)
	for i := 0; i < 100; i++ {
		if !rl.Allow() {
			t.Fatal("a 0-limit limiter must always allow")
		}
	}
	var nilRL *RateLimiter
	if !nilRL.Allow() {
		t.Error("a nil limiter must allow")
	}
}

// mapLookup builds an env lookup from a map so override tests never mutate the
// process environment.
func mapLookup(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestLegacyOverridesOnlyTighten(t *testing.T) {
	p := ApplyOverrides(PolicyFor(TierPublic), mapLookup(map[string]string{
		"IMAGE_TOOLS_REQUIRE_CONSENT": "0", NSFWScanEnv: "off", RateLimitEnv: "0",
		"IMAGE_TOOLS_REQUIRE_PROVENANCE": "false", "IMAGE_TOOLS_REQUIRE_CONSENT_NONLOCAL": "false",
	}))
	if !p.ForceNSFWScan || p.RateLimitPerMin != 60 || !p.Requirement(WeightHigh, "inpaint", "local-cpu").Required || !p.Requirement(WeightLow, "caption", "byok-cloud").Required {
		t.Fatalf("legacy options weakened shared protection %+v", p)
	}
	if !strings.Contains(p.Summary(), "provenance marking on") {
		t.Error(p.Summary())
	}
	p = ApplyOverrides(PolicyFor(TierLocal), mapLookup(map[string]string{NSFWScanEnv: "true", RateLimitEnv: "10"}))
	if !p.ForceNSFWScan || p.RateLimitPerMin != 10 {
		t.Fatalf("stricter limits ignored %+v", p)
	}
	p = ApplyOverrides(p, mapLookup(map[string]string{NSFWScanEnv: "maybe", RateLimitEnv: "x"}))
	if !p.ForceNSFWScan || p.RateLimitPerMin != 10 {
		t.Fatalf("unparseable limits changed %+v", p)
	}
}

// cleanReviewer is a configured detector that finds nothing.
type cleanReviewer struct{}

func (cleanReviewer) Review(context.Context, [][]byte) (MinorVerdict, error) {
	return MinorVerdict{}, nil
}

// flaggingReviewer simulates a classifier that identifies the one class the
// project refuses.
type flaggingReviewer struct{}

func (flaggingReviewer) Review(context.Context, [][]byte) (MinorVerdict, error) {
	return MinorVerdict{Minor: true, Sexual: true, Detail: "classifier: minor + sexual"}, nil
}

type failingReviewer struct{}

func (failingReviewer) Review(context.Context, [][]byte) (MinorVerdict, error) {
	return MinorVerdict{}, errors.New("classifier crashed")
}

func TestRequiredMinorReviewWithoutDetectorRefuses(t *testing.T) {
	p := PolicyFor(TierPublic)
	d := p.SourcePreview(t.Context(), "text_to_image", false) // weight none, but image output
	if d.Allowed {
		t.Fatal("public text_to_image was allowed with no minor-safety detector")
	}
	if !d.RequireMinorReview || d.Reason == "" || d.RecoveryHint == "" {
		t.Fatalf("decision = %+v", d)
	}
}

func TestMinorReviewOnlyAppliesToImageOutput(t *testing.T) {
	p := PolicyFor(TierPublic)
	// probe returns data, not an image, so it cannot depict a person.
	if d := p.SourcePreview(t.Context(), "probe", false); !d.Allowed {
		t.Fatalf("data-output op blocked: %+v", d)
	}
}

func TestReviewMinorRefusesFlaggedAndFailsClosed(t *testing.T) {
	p := PolicyFor(TierPublic)
	p.MinorSafetyDetector = true
	gate := NewGateFromPolicy(p)
	gate.SetMinorReviewer(cleanReviewer{})

	if d := gate.ReviewMinor(context.Background(), "edit_instruct", [][]byte{[]byte("img")}); !d.Allowed {
		t.Fatalf("clean reviewer refused: %+v", d)
	}

	gate.SetMinorReviewer(flaggingReviewer{})
	if d := gate.ReviewMinor(context.Background(), "edit_instruct", [][]byte{[]byte("img")}); d.Allowed {
		t.Fatal("minor+sexual verdict was allowed")
	}

	gate.SetMinorReviewer(failingReviewer{})
	if d := gate.ReviewMinor(context.Background(), "edit_instruct", [][]byte{[]byte("img")}); d.Allowed {
		t.Fatal("a failed required review was allowed; it must fail closed")
	}
}

func TestLocalTierNeverConsultsReviewer(t *testing.T) {
	gate := NewGateFromPolicy(PolicyFor(TierLocal))
	gate.SetMinorReviewer(flaggingReviewer{})
	if d := gate.ReviewMinor(context.Background(), "edit_instruct", [][]byte{[]byte("img")}); !d.Allowed {
		t.Fatalf("local tier consulted the reviewer and refused: %+v", d)
	}
}
