package evidence

import (
	"math"
	"testing"
)

func TestCloneMatchComparesSameFrequenciesAtDifferentRates(t *testing.T) {
	target := goodWAV(t)
	for _, rate := range []int{8000, 16000, 24000, 44100, 48000} {
		for _, pitch := range []float64{220, 660} {
			samples := make([]float64, rate)
			for i := range samples {
				phase := 2 * math.Pi * pitch * float64(i) / float64(rate)
				samples[i] = .22*math.Sin(phase) + .10*math.Sin(2*phase) + .05*math.Sin(3*phase)
			}
			clip := WAVFromSamples(samples, rate)
			result, err := EvaluateTake(DefaultSensors(), EvaluateInput{Job: JobClone, TargetWAV: target, AudioWAV: clip})
			if err != nil {
				t.Fatalf("rate=%d pitch=%v: %v", rate, pitch, err)
			}
			found := false
			for _, r := range result.Readings {
				if r.Metric == "match" {
					found = true
					if r.Passed != (pitch == 220) {
						t.Errorf("rate=%d pitch=%v: match=%v, passed=%t", rate, pitch, r.Value, r.Passed)
					}
				}
			}
			if !found {
				t.Fatal("missing clone match measurement")
			}
		}
	}
}

func BenchmarkCloneMatch(b *testing.B) {
	target := WAVFromSamples(goodToneSamples(2000, 220, 0), 16000)
	clip := WAVFromSamples(goodToneSamples(1500, 220, .25), 16000)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := CloneMatch(target, clip, CloneConfig{}); err != nil {
			b.Fatal(err)
		}
	}
}
