package duplexfixture

import (
	. "audio-tools/internal/duplex"
	"context"
	"encoding/binary"
	"math"
	"strings"
	"time"
)

const (
	localSampleRate = 16000
	localFrameMs    = 20
	localFrameBytes = localSampleRate / 1000 * localFrameMs * 2 // 640 bytes = 320 PCM16 samples
	localBaseFreq   = 420.0
	localFreqStep   = 26.0
	localCharMin    = 32
	localCharMax    = 122
	localFramesChar = 3 // 60 ms of tone per decoded character
)

// ToneSymbols maps a small local acoustic alphabet onto printable ASCII. It is
// the fixture transport for the simulated caller and the in-process local
// recognizer/synthesizer doubles; every character is a real sine tone that the
// recognizer decodes from PCM frames with a Goertzel filter, so the chain
// processes actual audio rather than a side-channel script.
func toneFrequency(ch byte) float64 {
	return localBaseFreq + float64(int(ch)-localCharMin)*localFreqStep
}

func frequencyToChar(freq float64) (byte, bool) {
	idx := int(math.Round((freq - localBaseFreq) / localFreqStep))
	if idx < 0 || idx > localCharMax-localCharMin {
		return 0, false
	}
	ch := byte(localCharMin + idx)
	return ch, true
}

// EncodeToneSpeech turns text into 20 ms mono PCM16 frames at 16 kHz. Each
// character is a continuous tone; noiseDB adds deterministic broadband noise
// (use -120 or 0 for clean audio).
func EncodeToneSpeech(text string, noiseDB float64, amplitude float64) [][]byte {
	if amplitude <= 0 {
		amplitude = 0.24
	}
	if amplitude > 0.9 {
		amplitude = 0.9
	}
	samplesPerFrame := localFrameBytes / 2
	totalFrames := len(text) * localFramesChar
	if totalFrames == 0 {
		totalFrames = 1
	}
	frames := make([][]byte, 0, totalFrames)
	var noiseRMS float64
	if noiseDB > -110 {
		noiseRMS = math.Pow(10, noiseDB/20)
	}
	rng := uint64(0x9e3779b97f4a7c15)
	nextNoise := func() float64 {
		rng ^= rng << 13
		rng ^= rng >> 7
		rng ^= rng << 17
		// uniform [-1,1]
		return float64(int64(rng%2001)-1000) / 1000.0
	}
	phase := 0.0
	for _, ch := range []byte(text) {
		freq := toneFrequency(ch)
		for f := 0; f < localFramesChar; f++ {
			frame := make([]byte, localFrameBytes)
			for i := 0; i < samplesPerFrame; i++ {
				sample := amplitude * math.Sin(phase)
				phase += 2 * math.Pi * freq / float64(localSampleRate)
				if phase > 2*math.Pi {
					phase -= 2 * math.Pi
				}
				if noiseRMS > 0 {
					sample += noiseRMS * nextNoise() * 1.7
				}
				if sample > 1 {
					sample = 1
				} else if sample < -1 {
					sample = -1
				}
				binary.LittleEndian.PutUint16(frame[i*2:i*2+2], uint16(int16(math.Round(sample*32767))))
			}
			frames = append(frames, frame)
		}
	}
	return frames
}

// SilenceFrames returns count frames of silence with optional background noise.
func SilenceFrames(count int, noiseDB float64, seed uint64) [][]byte {
	if count < 0 {
		count = 0
	}
	frames := make([][]byte, 0, count)
	samplesPerFrame := localFrameBytes / 2
	var noiseRMS float64
	if noiseDB > -110 {
		noiseRMS = math.Pow(10, noiseDB/20)
	}
	rng := seed
	if rng == 0 {
		rng = 0x123456789abcdef
	}
	for f := 0; f < count; f++ {
		frame := make([]byte, localFrameBytes)
		for i := 0; i < samplesPerFrame; i++ {
			rng ^= rng << 13
			rng ^= rng >> 7
			rng ^= rng << 17
			sample := 0.0
			if noiseRMS > 0 {
				sample = noiseRMS * float64(int64(rng%2001)-1000) / 1000.0 * 1.7
			}
			if sample > 1 {
				sample = 1
			} else if sample < -1 {
				sample = -1
			}
			binary.LittleEndian.PutUint16(frame[i*2:i*2+2], uint16(int16(math.Round(sample*32767))))
		}
		frames = append(frames, frame)
	}
	return frames
}

// MixNoiseFrames overlays deterministic noise on existing PCM frames.
func MixNoiseFrames(frames [][]byte, noiseDB float64, seed uint64) [][]byte {
	out := make([][]byte, len(frames))
	var noiseRMS float64
	if noiseDB > -110 {
		noiseRMS = math.Pow(10, noiseDB/20)
	}
	rng := seed
	if rng == 0 {
		rng = 0xfeedface
	}
	for i, frame := range frames {
		copyFrame := append([]byte(nil), frame...)
		for j := 0; j+1 < len(copyFrame); j += 2 {
			rng ^= rng << 13
			rng ^= rng >> 7
			rng ^= rng << 17
			n := 0.0
			if noiseRMS > 0 {
				n = noiseRMS * float64(int64(rng%2001)-1000) / 1000.0 * 1.7
			}
			s := float64(int16(uint16(copyFrame[j])|uint16(copyFrame[j+1])<<8))/32767.0 + n
			if s > 1 {
				s = 1
			} else if s < -1 {
				s = -1
			}
			binary.LittleEndian.PutUint16(copyFrame[j:j+2], uint16(int16(math.Round(s*32767))))
		}
		out[i] = copyFrame
	}
	return out
}

// Goertzel returns the normalized tone energy at freq in a PCM16 frame.
func Goertzel(frame []byte, freq float64) float64 {
	n := len(frame) / 2
	if n == 0 {
		return 0
	}
	omega := 2 * math.Pi * freq / float64(localSampleRate)
	coeff := 2 * math.Cos(omega)
	var s0, s1, s2 float64
	for i := 0; i < n; i++ {
		sample := float64(int16(uint16(frame[i*2])|uint16(frame[i*2+1])<<8)) / 32768.0
		s0 = sample + coeff*s1 - s2
		s2 = s1
		s1 = s0
	}
	power := s1*s1 + s2*s2 - coeff*s1*s2
	return power / float64(n*n)
}

// DecodeToneFrame returns the most likely character and its tone confidence
// for one frame. Confidence is the best tone energy over the frame energy.
func DecodeToneFrame(frame []byte) (byte, float64) {
	bestCh := byte(0)
	bestPower := 0.0
	for ch := localCharMin; ch <= localCharMax; ch++ {
		p := Goertzel(frame, toneFrequency(byte(ch)))
		if p > bestPower {
			bestPower = p
			bestCh = byte(ch)
		}
	}
	framePower := 0.0
	for i := 0; i+1 < len(frame); i += 2 {
		s := float64(int16(uint16(frame[i])|uint16(frame[i+1])<<8)) / 32768.0
		framePower += s * s
	}
	framePower /= float64(len(frame) / 2)
	if framePower <= 0 {
		return 0, 0
	}
	// A pure sine at amplitude ~0.24 has frame energy ~0.029; Goertzel power
	// concentrates half the energy into the tone, so ratio approaches ~0.5.
	ratio := bestPower / framePower
	// Require a clear spectral peak and a minimum absolute level so silence or
	// noise cannot decode into text.
	if ratio < 0.25 || bestPower < 0.004 {
		return 0, ratio
	}
	return bestCh, ratio
}

// ToneRecognizer is the in-process local streaming recognizer double. It
// decodes the tone alphabet incrementally from PCM frames, emits partial
// hypotheses, and finalizes on Finish. It has no external dependency and is
// deterministic; the process-local production adapters (Whisper/Nemotron) plug
// into the same StreamingRecognizer interface.
type ToneRecognizer struct {
	// FinalizeDelay simulates the final decode latency of a local model. Zero
	// keeps the chain overhead visible in evidence.
	FinalizeDelayMs int
}

func NewToneRecognizer() *ToneRecognizer { return &ToneRecognizer{} }

func (r *ToneRecognizer) Start(ctx context.Context, _ Request) (RecognizerSession, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	return &toneRecognizerSession{parent: r, ctx: ctx}, nil
}

type toneRecognizerSession struct {
	parent *ToneRecognizer
	ctx    context.Context
	buf    [][]byte
	text   []byte
}

func (s *toneRecognizerSession) Accept(frame []byte) error {
	if s.ctx != nil && s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	s.buf = append(s.buf, append([]byte(nil), frame...))
	if len(s.buf) < localFramesChar {
		return nil
	}
	bestCh := byte(0)
	bestScore := 0.0
	for ch := localCharMin; ch <= localCharMax; ch++ {
		freq := toneFrequency(byte(ch))
		score := 0.0
		for _, f := range s.buf {
			score += Goertzel(f, freq)
		}
		if score > bestScore {
			bestScore = score
			bestCh = byte(ch)
		}
	}
	energy := 0.0
	for _, f := range s.buf {
		for i := 0; i+1 < len(f); i += 2 {
			v := float64(int16(uint16(f[i])|uint16(f[i+1])<<8)) / 32768.0
			energy += v * v
		}
	}
	energy /= float64(len(s.buf) * (len(s.buf[0]) / 2))
	if energy > 0 && bestScore/float64(localFramesChar)/energy >= 0.18 && bestScore/float64(localFramesChar) >= 0.002 && bestCh != 0 {
		s.text = append(s.text, bestCh)
	}
	s.buf = s.buf[:0]
	return nil
}

func (s *toneRecognizerSession) Partial() string { return string(s.text) }

func (s *toneRecognizerSession) Finish() (string, error) {
	if s.parent != nil && s.parent.FinalizeDelayMs > 0 {
		if err := waitMillis(s.ctx, s.parent.FinalizeDelayMs); err != nil {
			return "", err
		}
	}
	return strings.TrimSpace(string(s.text)), nil
}

func (s *toneRecognizerSession) Close() error { return nil }

// ToneSynthesizer is the in-process local streaming synthesizer double. It
// produces real PCM tone frames for arbitrary text, with a bounded cold/first
// frame delay that is visible to the latency evidence.
type ToneSynthesizer struct {
	FirstFrameDelayMs int
	Amplitude         float64
}

func NewToneSynthesizer() *ToneSynthesizer {
	return &ToneSynthesizer{FirstFrameDelayMs: 60, Amplitude: 0.24}
}

func (s *ToneSynthesizer) Start(ctx context.Context, _ Request, text string) (SpeechStream, error) {
	if ctx == nil {
		return nil, ErrNilContext
	}
	frames := EncodeToneSpeech(text, -120, s.Amplitude)
	stream := &toneSpeechStream{ctx: ctx, frames: frames, delayMs: s.FirstFrameDelayMs, cancel: make(chan struct{})}
	return stream, nil
}

type toneSpeechStream struct {
	ctx     context.Context
	frames  [][]byte
	delayMs int
	index   int
	cancel  chan struct{}
	closed  bool
}

func (s *toneSpeechStream) Next(ctx context.Context) ([]byte, bool, error) {
	if s.index == 0 && s.delayMs > 0 {
		if err := waitMillis(ctx, s.delayMs); err != nil {
			return nil, false, err
		}
	}
	if s.closed || s.index >= len(s.frames) {
		return nil, false, nil
	}
	frame := append([]byte(nil), s.frames[s.index]...)
	s.index++
	return frame, true, nil
}

func (s *toneSpeechStream) Cancel() {
	if !s.closed {
		s.closed = true
		close(s.cancel)
	}
}

func (s *toneSpeechStream) Close() error {
	s.Cancel()
	return nil
}

func waitMillis(ctx context.Context, ms int) error {
	if ms <= 0 {
		return nil
	}
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
