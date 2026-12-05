//go:build audio_lab

package recipe

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"strings"
	"testing"

	inteval "audio-tools/internal/eval"
)

func TestApplyAugmentationDeterministicNoise(t *testing.T) {
	base := []inteval.Clip{{ID: "clip", PCM: bytes.Repeat([]byte{0x20, 0x03}, 16000), SampleRate: CanonicalSampleRate, Reference: "hello", Format: "pcm_s16le"}}
	spec := AugmentationSpec{Seed: 7, NoiseTypes: []string{"white", "fan"}, SNRDB: []float64{18, 6}}
	first, firstCond, err := ApplyAugmentation(context.Background(), base, spec)
	if err != nil {
		t.Fatal(err)
	}
	second, secondCond, err := ApplyAugmentation(context.Background(), base, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != len(second) || len(firstCond) != len(secondCond) {
		t.Fatalf("different realization sizes")
	}
	for i := range first {
		if first[i].ID != second[i].ID || !bytes.Equal(first[i].PCM, second[i].PCM) {
			t.Fatalf("condition %d differs between seeded runs", i)
		}
	}
}

func TestApplyAugmentationGainConditionsPreserveAudioShapeAndAreDeterministic(t *testing.T) {
	base := []inteval.Clip{{ID: "clip", PCM: []byte{0xff, 0x3f, 0x00, 0xc0}, SampleRate: CanonicalSampleRate, Reference: "hello", Format: "pcm_s16le"}}
	spec := AugmentationSpec{InputGainDB: []float64{-20, -40}}
	first, firstConditions, err := ApplyAugmentation(context.Background(), base, spec)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := ApplyAugmentation(context.Background(), base, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 3 || len(firstConditions) != 3 {
		t.Fatalf("got %d clips and %d conditions; want clean plus two gain conditions", len(first), len(firstConditions))
	}
	for i := range first {
		if first[i].ID != second[i].ID || !bytes.Equal(first[i].PCM, second[i].PCM) {
			t.Fatalf("condition %d differs between runs", i)
		}
		if len(first[i].PCM) != len(base[0].PCM) || first[i].SampleRate != base[0].SampleRate {
			t.Fatalf("condition %q changed audio shape", first[i].ID)
		}
	}
	if bytes.Equal(first[1].PCM, base[0].PCM) || bytes.Equal(first[2].PCM, base[0].PCM) {
		t.Fatal("attenuation did not change PCM samples")
	}
	groups := GroupClipsByAugCondition(first)
	if len(groups) != 3 || groups[1].ID != "gain:-20db" || groups[2].ID != "gain:-40db" {
		t.Fatalf("gain groups = %#v", groups)
	}
}

func TestApplyAugmentationCrossesNoiseThenAppliesGainDeterministically(t *testing.T) {
	base := []inteval.Clip{{ID: "clip", PCM: bytes.Repeat([]byte{0xe8, 0x03}, 1600), SampleRate: CanonicalSampleRate, Reference: "hello", Format: "pcm_s16le"}}
	spec := AugmentationSpec{Seed: 9, NoiseTypes: []string{"fan"}, SNRDB: []float64{6}, InputGainDB: []float64{-20}, CrossNoiseWithInputGain: true}
	first, conditions, err := ApplyAugmentation(context.Background(), base, spec)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := ApplyAugmentation(context.Background(), base, spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 4 || len(conditions) != 4 {
		t.Fatalf("got %d clips and %d conditions; want clean, gain-only, noise-only and crossed", len(first), len(conditions))
	}
	if first[2].ID != "clip/noise:fan/6db" || first[3].ID != "clip/noise:fan/6db/input_gain:-20db" {
		t.Fatalf("noise conditions have ambiguous identities: %q, %q", first[2].ID, first[3].ID)
	}
	expected, _ := ApplyGainDB(first[2].PCM, -20)
	if !bytes.Equal(first[3].PCM, expected) {
		t.Fatal("cross condition did not apply gain after the exact noise mix")
	}
	if !bytes.Equal(first[3].PCM, second[3].PCM) || first[3].SampleRate != base[0].SampleRate || len(first[3].PCM) != len(base[0].PCM) {
		t.Fatal("cross condition is not deterministic or changed audio shape")
	}
	groups := GroupClipsByAugCondition(first)
	if len(groups) != 4 || groups[3].ID != "noise:fan/6db/input_gain:-20db" {
		t.Fatalf("cross condition report identity = %#v", groups)
	}
	if !strings.Contains(conditions[3].Note, "gain follows noise mix") {
		t.Fatalf("cross condition lacks signal meaning: %q", conditions[3].Note)
	}
}

func TestApplyGainDBReportsClippingForPositiveGain(t *testing.T) {
	input := []byte{0xff, 0x3f} // 16383
	output, clipped := ApplyGainDB(input, 12)
	if clipped != 1 || int16(binary.LittleEndian.Uint16(output)) != math.MaxInt16 {
		t.Fatalf("ApplyGainDB() = sample %d, clipped %d; want saturated MaxInt16 and one clipped sample", int16(binary.LittleEndian.Uint16(output)), clipped)
	}
}

func TestApplyAugmentationRecordsCompetingVoiceSkip(t *testing.T) {
	base := []inteval.Clip{{ID: "clip", PCM: bytes.Repeat([]byte{1, 0}, 100), SampleRate: CanonicalSampleRate, Reference: "hello", Format: "pcm_s16le"}}
	_, conditions, err := ApplyAugmentation(context.Background(), base, AugmentationSpec{CompetingVoices: []string{"af_bella"}})
	if err != nil {
		t.Fatal(err)
	}
	var skipped bool
	for _, c := range conditions {
		if c.Kind == "competing_voice" && c.Skipped {
			skipped = true
		}
	}
	if !skipped {
		t.Fatalf("expected skipped competing voice condition")
	}
}

func TestGroupClipsByAugConditionGroupsAcrossBaseClips(t *testing.T) {
	clips := []inteval.Clip{
		{ID: "clip-a", Reference: "clean a"},
		{ID: "clip-b", Reference: "clean b"},
		{ID: "clip-a/noise:fan/6db", Reference: "fan a"},
		{ID: "clip-b/noise:fan/6db", Reference: "fan b"},
		{ID: "clip-a/noise:white/15db", Reference: "white a"},
	}

	groups := GroupClipsByAugCondition(clips)
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups, got %d: %#v", len(groups), groups)
	}
	if groups[0].ID != "clean" || len(groups[0].Clips) != 2 {
		t.Fatalf("clean group = %#v, want two clean clips", groups[0])
	}
	if groups[1].ID != "noise:fan/6db" || len(groups[1].Clips) != 2 {
		t.Fatalf("fan group = %#v, want two fan clips", groups[1])
	}
	if groups[2].ID != "noise:white/15db" || len(groups[2].Clips) != 1 {
		t.Fatalf("white group = %#v, want one white clip", groups[2])
	}
}
