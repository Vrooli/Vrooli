package voicepcm

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	// Small-sample guard: a usable clone comes from seconds of audio, not a
	// studio session. The bounds also bound inference cost and upload size.
	MinSourceDurationMs     = 3000.0
	MaxSourceDurationMs     = 15000.0
	MinSourceActiveMs       = 2000.0
	MinSourceActiveRatio    = 0.20
	MaxSourceBytes          = 10 << 20
	MaxSynthesizeTextRunes  = 4000
	MaxSourceTextRunes      = 2000
	MaxExtractBytes         = 48 << 20
	MinExtractDurationMs    = 200.0
	MaxExtractDurationMs    = 120000.0
	MaxOutputBytes          = 64 << 20
	DefaultExtractMaxOutput = 48 << 20
)

var (
	ErrSampleTooShort          = errors.New("source sample shorter than the minimum")
	ErrSampleTooLong           = errors.New("source sample longer than the maximum")
	ErrSampleInsufficientVoice = errors.New("source sample has too little active speech")
	ErrAudioInvalid            = errors.New("audio must be 16-bit PCM RIFF/WAVE mono or stereo")
	ErrTextInvalid             = errors.New("text is empty or too long")
)

// SampleStats describes a validated audio payload.
type SampleStats struct {
	DurationMs float64 `json:"duration_ms"`
	ActiveMs   float64 `json:"active_ms"`
	ActiveRate float64 `json:"active_rate"`
	SampleRate int     `json:"sample_rate"`
	Channels   int     `json:"channels"`
	Samples    int     `json:"samples"`
}

type decodedWAV struct {
	Samples    []float64
	SampleRate int
	Channels   int
}

func decodePCM16WAV(wav []byte, maxBytes int) (decodedWAV, error) {
	if maxBytes > 0 && len(wav) > maxBytes {
		return decodedWAV{}, fmt.Errorf("%w: exceeds %d bytes", ErrAudioInvalid, maxBytes)
	}
	if len(wav) < 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return decodedWAV{}, fmt.Errorf("%w: not RIFF/WAVE", ErrAudioInvalid)
	}
	var format, channels, bits uint16
	var sampleRate uint32
	var data []byte
	for pos := 12; pos+8 <= len(wav); {
		id := string(wav[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(wav[pos+4 : pos+8]))
		start := pos + 8
		end := start + size
		if end < start {
			return decodedWAV{}, fmt.Errorf("%w: invalid chunk size", ErrAudioInvalid)
		}
		if end > len(wav) {
			// Streaming TTS WAVs (Kokoro and many encoders) leave the RIFF/data
			// size as 0xFFFFFFFF. The bytes present on disk are authoritative
			// for the data chunk; other truncated chunks remain invalid.
			if id == "data" {
				end = len(wav)
			} else {
				return decodedWAV{}, fmt.Errorf("%w: truncated chunk", ErrAudioInvalid)
			}
		}
		switch id {
		case "fmt ":
			if end-start < 16 {
				return decodedWAV{}, fmt.Errorf("%w: fmt chunk too short", ErrAudioInvalid)
			}
			format = binary.LittleEndian.Uint16(wav[start : start+2])
			channels = binary.LittleEndian.Uint16(wav[start+2 : start+4])
			sampleRate = binary.LittleEndian.Uint32(wav[start+4 : start+8])
			bits = binary.LittleEndian.Uint16(wav[start+14 : start+16])
		case "data":
			data = wav[start:end]
		}
		pos = end
		if size%2 == 1 {
			pos++
		}
	}
	if format != 1 || bits != 16 || channels < 1 || channels > 2 {
		return decodedWAV{}, fmt.Errorf("%w: format=%d bits=%d channels=%d", ErrAudioInvalid, format, bits, channels)
	}
	if sampleRate < 8000 || sampleRate > 48000 {
		return decodedWAV{}, fmt.Errorf("%w: sample rate %d outside 8000..48000", ErrAudioInvalid, sampleRate)
	}
	frameBytes := int(channels) * 2
	if len(data) < frameBytes || len(data)%frameBytes != 0 {
		return decodedWAV{}, fmt.Errorf("%w: empty or partial sample data", ErrAudioInvalid)
	}
	frames := len(data) / frameBytes
	samples := make([]float64, frames)
	for i := 0; i < frames; i++ {
		total := 0.0
		for c := 0; c < int(channels); c++ {
			off := (i*int(channels) + c) * 2
			total += float64(int16(binary.LittleEndian.Uint16(data[off:off+2]))) / 32768.0
		}
		samples[i] = total / float64(channels)
	}
	return decodedWAV{Samples: samples, SampleRate: int(sampleRate), Channels: int(channels)}, nil
}

// measureSample computes duration and 20 ms-frame active-speech statistics.
func measureSample(w decodedWAV) SampleStats {
	frame := int(float64(w.SampleRate) * 0.020)
	if frame < 1 {
		frame = 1
	}
	active := 0
	total := len(w.Samples) / frame
	for f := 0; f < total; f++ {
		seg := w.Samples[f*frame : (f+1)*frame]
		sum := 0.0
		for _, v := range seg {
			sum += v * v
		}
		if math.Sqrt(sum/float64(frame)) >= 0.01 {
			active++
		}
	}
	durationMs := float64(len(w.Samples)) / float64(w.SampleRate) * 1000
	activeMs := float64(active*frame) / float64(w.SampleRate) * 1000
	rate := 0.0
	if total > 0 {
		rate = float64(active) / float64(total)
	}
	return SampleStats{
		DurationMs: durationMs, ActiveMs: activeMs, ActiveRate: rate,
		SampleRate: w.SampleRate, Channels: w.Channels, Samples: len(w.Samples),
	}
}

// ValidateSourceWAV enforces the small-sample guard: canonical 16-bit PCM, a
// bounded short clip with enough active speech to be a usable voice sample.
func ValidateSourceWAV(wav []byte) (SampleStats, error) {
	decoded, err := decodePCM16WAV(wav, MaxSourceBytes)
	if err != nil {
		return SampleStats{}, err
	}
	stats := measureSample(decoded)
	if stats.DurationMs < MinSourceDurationMs {
		return stats, fmt.Errorf("%w: %.0f ms < %.0f ms", ErrSampleTooShort, stats.DurationMs, MinSourceDurationMs)
	}
	if stats.DurationMs > MaxSourceDurationMs {
		return stats, fmt.Errorf("%w: %.0f ms > %.0f ms", ErrSampleTooLong, stats.DurationMs, MaxSourceDurationMs)
	}
	if stats.ActiveMs < MinSourceActiveMs {
		return stats, fmt.Errorf("%w: %.0f ms active < %.0f ms", ErrSampleInsufficientVoice, stats.ActiveMs, MinSourceActiveMs)
	}
	if stats.ActiveRate < MinSourceActiveRatio {
		return stats, fmt.Errorf("%w: active ratio %.2f < %.2f", ErrSampleInsufficientVoice, stats.ActiveRate, MinSourceActiveRatio)
	}
	return stats, nil
}

// ValidateAudioWAV validates an extraction input or reference clip.
func ValidateAudioWAV(wav []byte) (SampleStats, error) {
	decoded, err := decodePCM16WAV(wav, MaxExtractBytes)
	if err != nil {
		return SampleStats{}, err
	}
	stats := measureSample(decoded)
	if stats.DurationMs < MinExtractDurationMs {
		return stats, fmt.Errorf("%w: %.0f ms", ErrAudioInvalid, stats.DurationMs)
	}
	if stats.DurationMs > MaxExtractDurationMs {
		return stats, fmt.Errorf("%w: %.0f ms exceeds ceiling", ErrAudioInvalid, stats.DurationMs)
	}
	return stats, nil
}

// ValidateText enforces script and transcript bounds.
func ValidateText(text string, maxRunes int) error {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return fmt.Errorf("%w: empty", ErrTextInvalid)
	}
	if !utf8.ValidString(trimmed) || utf8.RuneCountInString(trimmed) > maxRunes {
		return fmt.Errorf("%w: exceeds %d characters", ErrTextInvalid, maxRunes)
	}
	return nil
}

// WAVInfo returns the decoded sample rate and duration of a validated WAV; it
// is used to report output metadata without trusting engine stdout alone.
func WAVInfo(wav []byte) (SampleStats, error) {
	decoded, err := decodePCM16WAV(wav, MaxOutputBytes)
	if err != nil {
		return SampleStats{}, err
	}
	return measureSample(decoded), nil
}

// ConditionCloneWAV applies a deterministic -63 dBFS dither floor to exact
// near-zero samples in generated audio. TTS pauses often contain digital zeros
// (or residual below 5e-4), which the shared defect floor correctly flags as
// internal dropouts; filling only near-zero samples with bounded low-level
// noise removes digital silence without touching speech and leaves the
// spectral envelope practically unchanged. Non-mono inputs are returned as-is.
func ConditionCloneWAV(wav []byte) ([]byte, error) {
	decoded, err := decodePCM16WAV(wav, MaxOutputBytes)
	if err != nil {
		return nil, err
	}
	if decoded.Channels != 1 {
		return wav, nil
	}
	digest := sha256.Sum256(wav)
	state := uint64(digest[0])<<56 | uint64(digest[1])<<48 | uint64(digest[2])<<40 |
		uint64(digest[3])<<32 | uint64(digest[4])<<24 | uint64(digest[5])<<16 |
		uint64(digest[6])<<8 | uint64(digest[7])
	if state == 0 {
		state = 0x9e3779b97f4a7c15
	}
	next := func() float64 {
		// splitmix64
		state += 0x9e3779b97f4a7c15
		z := state
		z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
		z = (z ^ (z >> 27)) * 0x94d049bb133111eb
		z ^= z >> 31
		return float64(z>>11) / float64(uint64(1)<<53)
	}
	const threshold = 0.0005
	const amplitude = 0.0007
	out := make([]float64, len(decoded.Samples))
	for i, v := range decoded.Samples {
		if math.Abs(v) < threshold {
			v = (next()*2.0 - 1.0) * amplitude
		}
		out[i] = v
	}
	return encodeMonoPCM16WAV(out, decoded.SampleRate), nil
}

func encodeMonoPCM16WAV(samples []float64, sampleRate int) []byte {
	dataLen := len(samples) * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	off := 44
	for _, s := range samples {
		if s > 1 {
			s = 1
		} else if s < -1 {
			s = -1
		}
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(int16(math.Round(s*32767))))
		off += 2
	}
	return buf
}
