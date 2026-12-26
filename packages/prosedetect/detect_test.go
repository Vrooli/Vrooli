package prosedetect

import (
	"math"
	"reflect"
	"testing"
)

// humanSample reads like a person: mixed sentence lengths, contractions, a
// concrete detail. slopSample is formulaic filler. The tests assert direction
// and honesty, not an accuracy claim — accuracy needs a fitted calibration and
// a labeled corpus.
const humanSample = `Rain hit the tin roof all night and nobody slept well. By morning the yard smelled
like worms and wet leaves. I made coffee, burned the first pot, and drank the second on the
porch steps while the dog chased a squirrel he never catches. It was, honestly, a good start.`

const slopSample = `In today's fast-paced world, it is important to note that effective communication is a
game-changer. As an AI, I hope this helps. It is important to note that when it comes to
productivity, you should delve into the complexities of your workflow. Furthermore, it is
important to note that unlocking the power of your tools is essential. In conclusion, I hope
that helps, and let's dive in.`

func TestScoreIsBoundedAndDeterministic(t *testing.T) {
	cal := MustDefaultCalibration()
	for _, text := range []string{humanSample, slopSample, "", "One short line."} {
		first := Score(cal, text)
		second := Score(cal, text)
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("score is not deterministic for %q", text)
		}
		if first.AILikelihood < 0 || first.AILikelihood > 1 {
			t.Fatalf("likelihood out of range: %v", first.AILikelihood)
		}
	}
}

func TestShortTextFailsClosed(t *testing.T) {
	cal := MustDefaultCalibration()
	result := Score(cal, "Paris")
	if !result.InsufficientEvidence {
		t.Fatal("short text should be insufficient evidence")
	}
	if result.Confident {
		t.Fatal("short text must not be confident")
	}
	if result.Band != BandUnknown {
		t.Fatalf("short text band = %q, want %q", result.Band, BandUnknown)
	}
	if result.Band == BandHuman {
		t.Fatal("short text must never silently read as human")
	}
}

func TestContributionsReconstructLogit(t *testing.T) {
	cal := MustDefaultCalibration()
	for _, text := range []string{humanSample, slopSample} {
		result := Score(cal, text)
		sum := cal.Intercept
		for _, contribution := range result.Contributions {
			sum += contribution.Contribution
		}
		if math.Abs(sum-result.Logit) > 1e-3 {
			t.Fatalf("contributions %.6f do not reconstruct logit %.6f", sum, result.Logit)
		}
	}
}

func TestSlopReadsMoreAILikeThanHuman(t *testing.T) {
	cal := MustDefaultCalibration()
	human := Score(cal, humanSample)
	slop := Score(cal, slopSample)
	if !human.Confident || !slop.Confident {
		t.Fatal("both fixtures should be long enough to score")
	}
	if slop.AILikelihood <= human.AILikelihood {
		t.Fatalf("slop (%.4f) should read more AI-like than human (%.4f)", slop.AILikelihood, human.AILikelihood)
	}
	if slop.Band != BandAI {
		t.Errorf("slop fixture band = %q, want %q (likelihood %.4f)", slop.Band, BandAI, slop.AILikelihood)
	}
	if human.Band == BandAI {
		t.Errorf("human fixture should not read as AI (likelihood %.4f)", human.AILikelihood)
	}
}

func TestDefaultCalibrationIsValidAndPinnedToFeatureVersion(t *testing.T) {
	cal := MustDefaultCalibration()
	if err := cal.Validate(); err != nil {
		t.Fatal(err)
	}
	if cal.FeatureVersion != FeatureVersion {
		t.Fatalf("prior feature version %q != %q", cal.FeatureVersion, FeatureVersion)
	}
	if cal.Reliability != "prior" {
		t.Fatalf("shipped calibration reliability = %q, want prior", cal.Reliability)
	}
}

func TestCalibrationValidationRejectsBadDocuments(t *testing.T) {
	base := MustDefaultCalibration()
	cases := map[string]func(c *Calibration){
		"wrong schema":         func(c *Calibration) { c.Schema = "nope" },
		"wrong feature set":    func(c *Calibration) { c.FeatureVersion = "prosedetect-features/v0" },
		"unordered thresholds": func(c *Calibration) { c.Thresholds.HumanMax = 0.9 },
		"negative scale":       func(c *Calibration) { c.Features[0].Scale = 0 },
		"unknown feature":      func(c *Calibration) { c.Features[0].Name = "made_up" },
		"no weight": func(c *Calibration) {
			for i := range c.Features {
				c.Features[i].Weight = 0
			}
		},
		"bad reliability": func(c *Calibration) { c.Reliability = "guess" },
	}
	for name, mutate := range cases {
		cal := base
		cal.Features = append([]FeatureWeight(nil), base.Features...)
		mutate(&cal)
		if err := cal.Validate(); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
}

func TestScoreDefaultUsesPrior(t *testing.T) {
	result := ScoreDefault(slopSample)
	if result.CalibrationID != MustDefaultCalibration().ID {
		t.Fatalf("ScoreDefault used calibration %q", result.CalibrationID)
	}
}
