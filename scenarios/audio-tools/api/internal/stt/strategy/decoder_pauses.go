package strategy

import (
	"slices"

	"audio-tools/internal/stt/chain"
)

// A decoder splice is measured in seconds on the shortened request clock.
type decoderSplice struct {
	at, removed float64
}

// shortenPauses only changes the local decoder input. Keep both edges of
// completed quiet intervals and leave leading and trailing quiet untouched.
func (s *vadRunState) shortenPauses(audio []byte) ([]byte, []decoderSplice) {
	if s.v.DecodePauseMs <= 0 || !s.start.Dictation || s.neural != nil || s.lastPauseCut <= s.segStart {
		return audio, nil
	}
	pad := (s.v.SampleRate * s.v.DecodePauseMs / 2000) * 2
	if pad <= 0 || 2*pad >= s.silenceFramesNeeded*s.frameBytes {
		return audio, nil
	}
	var shortened []byte
	var cuts []decoderSplice
	start, quiet := 0, 0
	for i := 0; i+s.frameBytes <= len(audio); i += s.frameBytes {
		if frameRMS(audio[i:i+s.frameBytes]) < s.v.SilenceRMS {
			quiet += s.frameBytes
			continue
		}
		if i > quiet && quiet >= s.silenceFramesNeeded*s.frameBytes {
			left, right := i-quiet+pad, i-pad
			if observe := s.v.ObserveDecoderOmission; observe != nil {
				origin := s.bufStartSample + int64(s.segStart/2)
				observe(origin+int64(left/2), origin+int64(right/2))
			}
			shortened = append(shortened, audio[start:left]...)
			start = right
			rate := 2 * float64(s.v.SampleRate)
			cuts = append(cuts, decoderSplice{float64(len(shortened)) / rate, float64(right-left) / rate})
		}
		quiet = 0
	}
	if len(cuts) == 0 {
		return audio, nil
	}
	return append(shortened, audio[start:]...), cuts
}

// A word ending exactly at a splice belongs to the left side. A word
// starting there belongs to the right. Never infer alignment across a gap.
func restoreWordClock(words []sttchain.TimedWord, cuts []decoderSplice) []sttchain.TimedWord {
	restored := slices.Clone(words)
	for i, w := range words {
		for _, cut := range cuts {
			if w.Start >= cut.at {
				restored[i].Start += cut.removed
				restored[i].End += cut.removed
			} else if w.End > cut.at {
				return nil
			}
		}
	}
	return restored
}
