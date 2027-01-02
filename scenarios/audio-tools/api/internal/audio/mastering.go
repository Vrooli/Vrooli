package audio

import (
	"encoding/binary"
	"math"
)

// speechMasteringLowPassHz is the gentle high-frequency roll-off applied to
// product speech output. It tames synthesis hiss above the core speech band
// while leaving intelligibility and voice timbre intact (the shared 16 kHz
// defect-floor sensor only measures up to 8 kHz).
const speechMasteringLowPassHz = 7200.0

// MasterSpeechWAV is the deterministic speech mastering step applied to local
// product TTS output before caching or delivery: a second-order (Q = 1/sqrt2)
// low-pass at 7.2 kHz followed by the silence floor that fills dead digital
// gaps between sentences. Inputs that are not 16-bit PCM mono/stereo WAV are
// returned untouched so callers can pass any synthesized payload safely.
func MasterSpeechWAV(wav []byte) []byte {
	return AddSilenceFloor(lowPassWAV(wav, speechMasteringLowPassHz))
}

// lowPassWAV applies a unit-gain second-order Butterworth low-pass biquad
// (RBJ cookbook coefficients, Q = 1/sqrt(2)) independently to every channel
// of a 16-bit PCM WAV. It does not reallocate when nothing can be applied.
func lowPassWAV(wav []byte, cutoffHz float64) []byte {
	if !isRIFFWAV(wav) {
		return wav
	}
	info, err := findWAVData(wav)
	if err != nil || info.sampleRate == 0 || info.blockAlign < 2 || int(info.blockAlign)%2 != 0 || info.blockAlign > 4 {
		return wav
	}
	sampleRate := float64(info.sampleRate)
	if cutoffHz <= 0 || cutoffHz >= sampleRate/2 {
		return wav
	}
	start := info.offset + 8
	dataSize := int(info.size)
	if dataSize == math.MaxUint32 || start+dataSize > len(wav) {
		return wav
	}
	blockAlign := int(info.blockAlign)
	if dataSize < blockAlign {
		return wav
	}

	w0 := 2 * math.Pi * cutoffHz / sampleRate
	cosW0 := math.Cos(w0)
	// Q = 1/sqrt(2), so 2*Q = sqrt(2).
	alpha := math.Sin(w0) / math.Sqrt2
	a0 := 1 + alpha
	b0 := (1 - cosW0) / 2 / a0
	b1 := (1 - cosW0) / a0
	b2 := b0
	a1 := -2 * cosW0 / a0
	a2 := (1 - alpha) / a0

	out := append([]byte(nil), wav...)
	raw := out[start : start+dataSize]
	channels := blockAlign / 2
	// Direct form II transposed state per channel.
	z1 := make([]float64, channels)
	z2 := make([]float64, channels)
	frames := dataSize / blockAlign
	for frame := 0; frame < frames; frame++ {
		base := frame * blockAlign
		for channel := 0; channel < channels; channel++ {
			offset := base + channel*2
			x := float64(int16(binary.LittleEndian.Uint16(raw[offset:]))) / 32768.0
			y := b0*x + z1[channel]
			z1[channel] = b1*x - a1*y + z2[channel]
			z2[channel] = b2*x - a2*y
			scaled := math.Round(y * 32768.0)
			if scaled > 32767 {
				scaled = 32767
			} else if scaled < -32768 {
				scaled = -32768
			}
			binary.LittleEndian.PutUint16(raw[offset:], uint16(int16(scaled)))
		}
	}
	return out
}
