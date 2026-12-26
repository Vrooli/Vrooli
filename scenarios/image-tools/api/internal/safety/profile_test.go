package safety

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEmbeddedReviewProfilesAreValidAndComplete(t *testing.T) {
	profiles, err := EmbeddedReviewProfiles()
	require.NoError(t, err)
	for name, hours := range map[string]int{ProfileLocal: 24, ProfilePublic: 0} {
		require.Contains(t, profiles, name)
		p := profiles[name]
		require.NoError(t, p.Validate(), name)
		require.Equal(t, []string{"falconsai-nsfw", "adamcodd-vit-nsfw"}, p.ClassifierIDs())
		require.Equal(t, []string{"yunet", "fairface-vit-age"}, p.EscalationIDs())
		require.NotEmpty(t, p.SecondOpinion.Models)
		require.NotEmpty(t, p.SecondOpinion.JudgeRole)
		require.Equal(t, ReviewModeEnforce, p.Mode)
		require.Equal(t, hours, p.QuarantineHours)
	}
}

func TestPolicyForCarriesTheProfileAndSummary(t *testing.T) {
	p := PolicyFor(TierPublic)
	if p.ReviewProfile.Name == "" || len(p.ReviewProfile.Classifiers) == 0 {
		t.Fatalf("policy has no review profile: %+v", p.ReviewProfile)
	}
	if !strings.Contains(p.Summary(), "review profile") || !strings.Contains(p.Summary(), "sexual") {
		t.Errorf("summary does not describe the profile: %q", p.Summary())
	}
}

func TestResolveReviewProfileAllowsStricterThresholds(t *testing.T) {
	profile := DefaultReviewProfile(TierLocal)
	profile.Classifiers[0].Threshold = .2
	raw, _ := json.Marshal(profileSet{SchemaVersion: 1, Profiles: map[string]ReviewProfile{"custom": profile}})
	path := filepath.Join(t.TempDir(), "profiles.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveReviewProfile(TierPublic, mapLookup(map[string]string{ReviewProfileEnv: path, ReviewProfileNameEnv: "custom"}))
	if err != nil || got.Classifiers[0].Threshold != .2 {
		t.Fatalf("strict profile: %+v %v", got, err)
	}
}

func TestResolveReviewProfileRejectsMalformedOverrides(t *testing.T) {
	base := DefaultReviewProfile(TierLocal)
	raw, _ := json.Marshal(profileSet{SchemaVersion: 1, Profiles: map[string]ReviewProfile{"local": base}})
	path := filepath.Join(t.TempDir(), "profiles.json")
	_ = os.WriteFile(path, raw, 0o600)

	for name, env := range map[string]map[string]string{
		"unknown profile": {ReviewProfileEnv: path, ReviewProfileNameEnv: "missing"},
		"bad mode":        {ReviewProfileEnv: path, ReviewModeEnv: "maybe"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ResolveReviewProfile(TierLocal, mapLookup(env)); err == nil {
				t.Fatal("malformed override was accepted")
			}
		})
	}
}

func TestDefaultReviewProfileIsACopy(t *testing.T) {
	a := DefaultReviewProfile(TierLocal)
	a.Classifiers[0].Threshold = 0.99
	*a.Classifiers[0].StrictThreshold = 0.98
	b := DefaultReviewProfile(TierLocal)
	if b.Classifiers[0].Threshold == 0.99 || *b.Classifiers[0].StrictThreshold == 0.98 {
		t.Fatal("mutating one profile changed the embedded defaults")
	}
}

func TestReviewProfileValidationRejectsUnsafeConfigurations(t *testing.T) {
	base := DefaultReviewProfile(TierLocal)
	cases := map[string]func(*ReviewProfile){
		"invalid dimensions":          func(p *ReviewProfile) { p.Classifiers[0].InputHW = []int{64} },
		"negative ordinary threshold": func(p *ReviewProfile) { p.Classifiers[0].Threshold = -1 },
		"negative strict threshold":   func(p *ReviewProfile) { v := -1.0; p.Classifiers[0].StrictThreshold = &v },
		"no detector":                 func(p *ReviewProfile) { p.Face.ID = "" },
		"no age model":                func(p *ReviewProfile) { p.Age.ID = "" },
		"invalid face probability":    func(p *ReviewProfile) { p.Face.ScoreThreshold = -1 },
		"negative age probability":    func(p *ReviewProfile) { p.Age.Threshold = -1 },
		"empty model name":            func(p *ReviewProfile) { p.SecondOpinion.Models = []string{""} },
		"no classifiers":              func(p *ReviewProfile) { p.Classifiers = nil },
		"strict above normal": func(p *ReviewProfile) {
			v := 0.9
			p.Classifiers[0].Threshold = 0.2
			p.Classifiers[0].StrictThreshold = &v
		},
		"minor face overridable": func(p *ReviewProfile) { p.OnMinorFace = "flag" },
		"second opinion off":     func(p *ReviewProfile) { p.OnUnassessable = UnassessableSecondOpinion; p.SecondOpinion.Enabled = false },
		"age below adult":        func(p *ReviewProfile) { p.SecondOpinion.MinAge = 17 },
		"low confidence clears":  func(p *ReviewProfile) { p.SecondOpinion.MinConfidence = "low" },
		"zero pixels":            func(p *ReviewProfile) { p.MaxImagePixels = 0 },
		"negative quarantine":    func(p *ReviewProfile) { p.QuarantineHours = -1 },
		"quarantine over a year": func(p *ReviewProfile) { p.QuarantineHours = 8761 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := base
			p.Classifiers = append([]ClassifierProfile(nil), base.Classifiers...)
			mutate(&p)
			if err := p.Validate(); err == nil {
				t.Fatal("unsafe profile was accepted")
			}
		})
	}
}

func TestResolveReviewProfileHonorsTheQuarantineOverride(t *testing.T) {
	lookup := mapLookup(map[string]string{ReviewQuarantineHoursEnv: "24"})
	got, err := ResolveReviewProfile(TierLocal, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if got.QuarantineHours != 24 {
		t.Fatalf("quarantine hours = %d, want 24", got.QuarantineHours)
	}
	if _, err := ResolveReviewProfile(TierLocal, mapLookup(map[string]string{ReviewQuarantineHoursEnv: "-1"})); err == nil {
		t.Fatal("a negative quarantine override was accepted")
	}
}

func TestReviewProfileCanRefuseUnassessableWithoutAnAgeJudge(t *testing.T) {
	p := DefaultReviewProfile(TierLocal)
	p.OnUnassessable = UnassessableRefuse
	p.SecondOpinion = SecondOpinionProfile{}
	if err := p.Validate(); err != nil {
		t.Fatalf("an explicit refuse policy must not need a judge: %v", err)
	}
}

func TestEffectiveThresholdUsesStrictOnlyWhenSet(t *testing.T) {
	strict := 0.1
	c := ClassifierProfile{ID: "x", Threshold: 0.3, StrictThreshold: &strict}
	if got := c.EffectiveThreshold(false); got != 0.3 {
		t.Fatalf("normal threshold = %v", got)
	}
	if got := c.EffectiveThreshold(true); got != 0.1 {
		t.Fatalf("strict threshold = %v", got)
	}
	plain := ClassifierProfile{ID: "x", Threshold: 0.3}
	if got := plain.EffectiveThreshold(true); got != 0.3 {
		t.Fatalf("unset strict threshold = %v, want the normal bar", got)
	}
}

func TestClearsAdultWithProfileConfidence(t *testing.T) {
	j := AgeJudgement{ApparentAge: 30, Confidence: "medium"}
	if !j.ClearsAdultWith(25, "medium") {
		t.Error("medium confidence at the floor should clear a medium profile")
	}
	if j.ClearsAdultWith(25, "high") {
		t.Error("medium confidence must not clear a high-confidence profile")
	}
	if (AgeJudgement{ApparentAge: 40, Confidence: "low"}).ClearsAdultWith(25, "low") {
		t.Error("low confidence must never count as evidence of an adult")
	}
	if (AgeJudgement{ApparentAge: 24, Confidence: "high"}).ClearsAdultWith(25, "medium") {
		t.Error("an age below the floor must stay refused")
	}
}

func TestGateHealthReportsAnUnavailableReviewer(t *testing.T) {
	gate := NewGateFromPolicy(PolicyFor(TierPublic))
	gate.SetMinorReviewer(UnavailableReviewer(os.ErrNotExist))
	if gate.Policy().MinorSafetyDetector {
		t.Fatal("an unavailable reviewer must not be reported as a configured detector")
	}
	health := gate.ReviewerHealth()
	if health.Available || !health.Configured {
		t.Fatalf("health = %+v", health)
	}
	if !strings.Contains(gate.Summary(), "unavailable") {
		t.Fatalf("summary = %q", gate.Summary())
	}
}

func TestProfileCannotWeakenTheBundledChecker(t *testing.T) {
	if _, err := ResolveReviewProfile(TierLocal, mapLookup(map[string]string{ReviewModeEnv: "shadow"})); err == nil {
		t.Error("shadow mode enabled")
	}
	for name, change := range map[string]func(*ReviewProfile){
		"shadow":           func(p *ReviewProfile) { p.Mode = "shadow" },
		"classifier":       func(p *ReviewProfile) { p.Classifiers[0].Threshold = 1 },
		"missing":          func(p *ReviewProfile) { p.Classifiers = p.Classifiers[1:] },
		"strict threshold": func(p *ReviewProfile) { p.Classifiers[0].StrictThreshold = nil },
		"age":              func(p *ReviewProfile) { p.Age.Threshold = 1 },
		"face":             func(p *ReviewProfile) { p.Face.MinPx = 41 },
		"detector":         func(p *ReviewProfile) { p.Face.ScoreThreshold = 1 },
		"fewer faces":      func(p *ReviewProfile) { p.Face.MaxFaces = 1 },
		"small crop":       func(p *ReviewProfile) { p.Face.CropMargin = 1 },
		"swapped":          func(p *ReviewProfile) { p.Age.ID = "always-clean" },
		"opinion":          func(p *ReviewProfile) { p.SecondOpinion.MinAge = 18 },
	} {
		t.Run(name, func(t *testing.T) {
			p := DefaultReviewProfile(TierLocal)
			change(&p)
			if p.Validate() == nil {
				t.Error("weaker profile accepted")
			}
		})
	}
}

func TestAdditionalCheckerCannotOverrideTheBundledAnswer(t *testing.T) {
	for _, r := range []MinorReviewer{fixedReviewer{MinorVerdict{Minor: true, Sexual: true}}, UnavailableReviewer(os.ErrNotExist), nil} {
		got, err := WithAdditionalReviewer(r, cleanReviewer{}).Review(t.Context(), [][]byte{{1}})
		if err == nil && !got.Refuses() {
			t.Fatal("clean additional checker replaced the bundled answer")
		}
	}
}
