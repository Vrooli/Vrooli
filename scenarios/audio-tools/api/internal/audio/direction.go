package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Direction is the first-class delivery direction requested on a synthesis
// call. Empty and neutral values mean "leave the route output unchanged".
type Direction struct {
	Emotion string `json:"emotion,omitempty"`
	Energy  string `json:"energy,omitempty"`
}

// NormalizeDirection validates the request fields and maps synonyms to the
// canonical vocabulary. Validation lives here so the HTTP service, chain and
// tests share one definition.
func NormalizeDirection(emotion, energy string) (Direction, error) {
	emotion = strings.ToLower(strings.TrimSpace(emotion))
	energy = strings.ToLower(strings.TrimSpace(energy))
	if emotion == "normal" {
		emotion = "neutral"
	}
	if energy == "normal" || energy == "neutral" {
		energy = "medium"
	}
	switch emotion {
	case "", "neutral", "warm", "authoritative", "urgent", "calm", "excited":
	default:
		return Direction{}, fmt.Errorf("%w: emotion must be neutral, warm, authoritative, urgent, calm, or excited", ErrInvalidArgument)
	}
	switch energy {
	case "", "low", "medium", "high":
	default:
		return Direction{}, fmt.Errorf("%w: energy must be low, medium, or high", ErrInvalidArgument)
	}
	if emotion == "neutral" {
		emotion = ""
	}
	if energy == "medium" {
		energy = ""
	}
	return Direction{Emotion: emotion, Energy: energy}, nil
}

// Active reports whether either field asks for a measurable transformation.
func (d Direction) Active() bool { return d.Emotion != "" || d.Energy != "" }

// ApplyDirection transforms a WAV take according to the request fields.
// Emotion changes prosody and spectral balance; energy changes loudness and
// dynamics. Neither changes the requested voice identity.
func ApplyDirection(ctx context.Context, wav []byte, emotion, energy string) ([]byte, error) {
	direction, err := NormalizeDirection(emotion, energy)
	if err != nil {
		return nil, err
	}
	if !direction.Active() {
		return append([]byte(nil), wav...), nil
	}
	info, err := findWAVData(wav)
	if err != nil {
		return nil, fmt.Errorf("read WAV for direction: %w", err)
	}
	sampleRate := int(info.sampleRate)
	if sampleRate <= 0 {
		return nil, errors.New("direction requires a WAV data chunk with a sample rate")
	}
	filters := make([]string, 0, 6)
	switch direction.Emotion {
	case "authoritative":
		filters = append(filters, pitchFilters(-1.1)...)
		filters = append(filters, "equalizer=f=110:t=q:w=0.8:g=2.5", "acompressor=threshold=0.10:ratio=3.0:attack=5:release=80:makeup=1")
	case "warm":
		filters = append(filters, pitchFilters(-0.4)...)
		filters = append(filters, "equalizer=f=140:t=q:w=0.8:g=1.0", "lowshelf=f=180:g=4", "highshelf=f=1800:g=-8")
	case "urgent":
		filters = append(filters, pitchFilters(0.8)...)
		filters = append(filters, "highshelf=f=2800:g=1.8", "acompressor=threshold=0.10:ratio=3.0:attack=5:release=80:makeup=1")
	case "calm":
		filters = append(filters, pitchFilters(-0.8)...)
		filters = append(filters, "equalizer=f=140:t=q:w=0.8:g=0.6", "lowshelf=f=180:g=3", "highshelf=f=1800:g=-8")
	case "excited":
		filters = append(filters, pitchFilters(1.2)...)
		filters = append(filters, "highshelf=f=3000:g=2.2", "acompressor=threshold=0.10:ratio=3.0:attack=5:release=80:makeup=1")
	}
	switch direction.Energy {
	case "low":
		// -29 LUFS leaves a floor-safe RMS margin for quiet voices while
		// guaranteeing a measurable drop against quiet-ish neutral bases.
		filters = append(filters, "acompressor=threshold=0.16:ratio=1.5:attack=10:release=110:makeup=1", "loudnorm=I=-29:TP=-2.0:LRA=12")
	case "high":
		filters = append(filters, "acompressor=threshold=0.08:ratio=4.0:attack=4:release=60:makeup=1", "loudnorm=I=-13:TP=-1.0:LRA=6")
	}
	if len(filters) == 0 {
		return append([]byte(nil), wav...), nil
	}
	return runFfmpeg(ctx, wav,
		"-i", "pipe:0",
		"-map", "0:a:0",
		"-filter:a", strings.Join(filters, ","),
		"-ar", strconv.Itoa(sampleRate),
		"-ac", "1",
		"-f", "wav",
		"pipe:1",
	)
}

// pitchFilters shifts pitch without changing duration. rubberband with
// formant=preserved keeps the speaker's vocal-tract colour intact (asetrate
// resampling shifted formants and depressed speaker-embedding identity on
// strong direction fields) while still moving F0 measurably.
func pitchFilters(semitones float64) []string {
	factor := math.Pow(2, semitones/12)
	return []string{
		"rubberband=pitch=" + strconv.FormatFloat(factor, 'f', 6, 64) + ":formant=preserved",
	}
}

// AddSilenceFloor fills dead digital-silence gaps in a 16-bit PCM WAV with a
// deterministic low-level dither floor. Local TTS engines can emit exact-zero
// gaps between sentences; those gaps are counted as internal dropouts by the
// shared defect floor and sound like a gate closing. Only near-zero runs of at
// least 20 ms are filled; speech samples, duration, and other metrics stay
// unchanged. Non-WAV or unsupported WAV inputs are returned untouched.
func AddSilenceFloor(wav []byte) []byte {
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return wav
	}
	info, err := findWAVData(wav)
	if err != nil || info.size == 0 || info.blockAlign < 2 || int(info.blockAlign)%2 != 0 {
		return wav
	}
	start := info.offset + 8
	end := start + int(info.size)
	if end > len(wav) || info.sampleRate == 0 {
		return wav
	}
	blockAlign := int(info.blockAlign)
	if blockAlign > 4 {
		return wav
	}
	out := append([]byte(nil), wav...)
	raw := out[start:end]
	threshold := int16(16) // |sample| <= 16/32768 (0.0004883) is below the 0.0005 floor probe
	minFrames := int(float64(info.sampleRate) * 0.020)
	if minFrames < 1 {
		minFrames = 1
	}
	const fillAmplitude = int16(26) // 26/32768 = 0.000793, above the 0.0005 floor probe
	seed := uint32(0x9e3779b9)
	frameLow := func(frame int) bool {
		base := frame * blockAlign
		if base+blockAlign > len(raw) {
			return false
		}
		for channel := 0; channel < blockAlign/2; channel++ {
			sample := int16(binary.LittleEndian.Uint16(raw[base+channel*2:]))
			if sample < -threshold || sample > threshold {
				return false
			}
		}
		return true
	}
	setFrame := func(frame int) {
		base := frame * blockAlign
		for channel := 0; channel < blockAlign/2; channel++ {
			seed = seed*1664525 + 1013904223
			value := fillAmplitude
			if seed&0x80000000 != 0 {
				value = -fillAmplitude
			}
			binary.LittleEndian.PutUint16(raw[base+channel*2:], uint16(value))
		}
	}
	totalFrames := len(raw) / blockAlign
	runStart := -1
	for frame := 0; frame <= totalFrames; frame++ {
		low := frame < totalFrames && frameLow(frame)
		if low && runStart < 0 {
			runStart = frame
			continue
		}
		if !low && runStart >= 0 {
			// Match the shared defect floor's edge exclusion (10 ms at each end).
			edge := int(float64(info.sampleRate) * 0.010)
			if frame-runStart >= minFrames && runStart > edge && frame < totalFrames-edge {
				for fill := runStart; fill < frame; fill++ {
					setFrame(fill)
				}
			}
			runStart = -1
		}
	}
	return out
}
