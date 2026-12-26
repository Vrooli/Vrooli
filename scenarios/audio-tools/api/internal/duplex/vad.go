package duplex

import (
	"math"
	"time"
)

// VADTransition is one speech-state change with the exact frame timestamp.
type VADTransition struct {
	Kind        string    `json:"kind"` // speech_start | speech_end
	At          time.Time `json:"at"`
	LastVoiceAt time.Time `json:"last_voice_at"`
	RMSDB       float64   `json:"rms_db"`
	NoiseAt     float64   `json:"noise_floor_db"`
}

// VADConfig holds the data thresholds for the local energy VAD. Zero values
// use the defaults below so callers only override what they measured.
type VADConfig struct {
	FrameMs         int     `json:"frame_ms"`
	AbsoluteStartDB float64 `json:"absolute_start_db"`
	AbsoluteEndDB   float64 `json:"absolute_end_db"`
	NoiseMarginDB   float64 `json:"noise_margin_db"`
	MinSpeechMs     int     `json:"min_speech_ms"`
	EndSilenceMs    int     `json:"end_silence_ms"`
	MaxTurnMs       int     `json:"max_turn_ms"`
	CalibrationMs   int     `json:"calibration_ms"`
	NoiseRiseAlpha  float64 `json:"noise_rise_alpha"`
	NoiseFallAlpha  float64 `json:"noise_fall_alpha"`
}

func DefaultVADConfig() VADConfig {
	return VADConfig{
		FrameMs:         20,
		AbsoluteStartDB: -34,
		AbsoluteEndDB:   -40,
		NoiseMarginDB:   12,
		MinSpeechMs:     100,
		EndSilenceMs:    500,
		MaxTurnMs:       120000,
		CalibrationMs:   160,
		NoiseRiseAlpha:  0.002,
		NoiseFallAlpha:  0.35,
	}
}

func (c VADConfig) withDefaults() VADConfig {
	d := DefaultVADConfig()
	if c.FrameMs <= 0 {
		c.FrameMs = d.FrameMs
	}
	if c.AbsoluteStartDB == 0 {
		c.AbsoluteStartDB = d.AbsoluteStartDB
	}
	if c.AbsoluteEndDB == 0 {
		c.AbsoluteEndDB = d.AbsoluteEndDB
	}
	if c.NoiseMarginDB == 0 {
		c.NoiseMarginDB = d.NoiseMarginDB
	}
	if c.MinSpeechMs <= 0 {
		c.MinSpeechMs = d.MinSpeechMs
	}
	if c.EndSilenceMs <= 0 {
		c.EndSilenceMs = d.EndSilenceMs
	}
	if c.MaxTurnMs <= 0 {
		c.MaxTurnMs = d.MaxTurnMs
	}
	if c.CalibrationMs <= 0 {
		c.CalibrationMs = d.CalibrationMs
	}
	if c.NoiseRiseAlpha <= 0 {
		c.NoiseRiseAlpha = d.NoiseRiseAlpha
	}
	if c.NoiseFallAlpha <= 0 {
		c.NoiseFallAlpha = d.NoiseFallAlpha
	}
	return c
}

// EnergyVAD tracks an adaptive noise floor and emits speech_start only after
// MinSpeechMs consecutive voiced frames, rejecting clicks and transient
// noise. In speech, silence of EndSilenceMs ends the turn; MaxTurnMs is a
// safety ceiling only, far above any planned long turn.
type EnergyVAD struct {
	cfg VADConfig

	startedAt      time.Time
	lastFrameAt    time.Time
	noiseDB        float64
	speaking       bool
	voicedMs       int
	silenceMs      int
	lastVoiceAt    time.Time
	lastTransition string
	speechStartAt  time.Time
}

func NewEnergyVAD(cfg VADConfig) *EnergyVAD {
	return &EnergyVAD{cfg: cfg.withDefaults(), noiseDB: -70}
}

// Process consumes one PCM16 mono frame at timestamp at and returns a
// transition when the speech state changes.
func (v *EnergyVAD) Process(frame []byte, at time.Time) *VADTransition {
	if len(frame) < 2 {
		return nil
	}
	at = at.UTC()
	if v.startedAt.IsZero() {
		v.startedAt = at
	}
	v.lastFrameAt = at
	rmsDB := RMSDBFS(frame)
	elapsed := at.Sub(v.startedAt)
	calibrating := elapsed < time.Duration(v.cfg.CalibrationMs)*time.Millisecond

	startThreshold := math.Max(v.cfg.AbsoluteStartDB, v.noiseDB+v.cfg.NoiseMarginDB)
	endThreshold := math.Max(v.cfg.AbsoluteEndDB, v.noiseDB+v.cfg.NoiseMarginDB*0.75)

	if !v.speaking {
		voiced := rmsDB >= startThreshold
		// Learn the steady background from genuinely quiet frames. A clean
		// speech onset can be the very first frame of a session, so a loud
		// frame must never become the noise floor; that would create a
		// self-defeating threshold that ignores the caller.
		if calibrating && rmsDB < v.cfg.AbsoluteStartDB {
			v.noiseDB = v.noiseDB*(1-v.cfg.NoiseFallAlpha) + rmsDB*v.cfg.NoiseFallAlpha
		} else if !voiced {
			if rmsDB < v.noiseDB {
				v.noiseDB = v.noiseDB*(1-v.cfg.NoiseFallAlpha) + rmsDB*v.cfg.NoiseFallAlpha
			} else {
				v.noiseDB = v.noiseDB*(1-v.cfg.NoiseRiseAlpha) + rmsDB*v.cfg.NoiseRiseAlpha
			}
		}
		if voiced {
			v.voicedMs += v.cfg.FrameMs
			v.lastVoiceAt = at
		} else {
			v.voicedMs = 0
		}
		if v.voicedMs >= v.cfg.MinSpeechMs {
			v.speaking = true
			v.silenceMs = 0
			v.lastTransition = "speech_start"
			v.speechStartAt = at
			return &VADTransition{Kind: "speech_start", At: at, LastVoiceAt: v.lastVoiceAt, RMSDB: rmsDB, NoiseAt: v.noiseDB}
		}
		return nil
	}

	// Speaking: every voiced frame updates LastVoiceAt; low-energy frames
	// accumulate silence. A louder background inside speech may update the
	// noise floor slowly but must never cut off the turn early.
	voiced := rmsDB >= endThreshold
	if voiced {
		v.lastVoiceAt = at
		v.silenceMs = 0
		v.voicedMs += v.cfg.FrameMs
	} else {
		v.silenceMs += v.cfg.FrameMs
		if v.silenceMs >= v.cfg.EndSilenceMs {
			v.speaking = false
			v.voicedMs = 0
			v.lastTransition = "speech_end"
			return &VADTransition{Kind: "speech_end", At: at, LastVoiceAt: v.lastVoiceAt, RMSDB: rmsDB, NoiseAt: v.noiseDB}
		}
	}
	if at.Sub(v.speechStartAt) >= time.Duration(v.cfg.MaxTurnMs)*time.Millisecond {
		v.speaking = false
		v.voicedMs = 0
		v.silenceMs = 0
		v.lastTransition = "speech_end"
		return &VADTransition{Kind: "speech_end", At: at, LastVoiceAt: v.lastVoiceAt, RMSDB: rmsDB, NoiseAt: v.noiseDB}
	}
	return nil
}

// Reopen returns the detector to the speaking state after a silence
// transition was withheld because the caller's partial transcript ended on a
// continuation cue. It restarts the silence accumulator so the caller gets a
// full silence window to continue the same turn.
func (v *EnergyVAD) Reopen() {
	v.speaking = true
	v.silenceMs = 0
	v.lastTransition = "speech_continue"
}

// Speaking reports whether the detector is currently inside a caller turn.
func (v *EnergyVAD) Speaking() bool { return v.speaking }

// VoicedFrame reports whether a frame is above the current voiced floor. The
// local chain uses it to timestamp the true end of caller speech (last voiced
// frame) independently of the later silence-confirmation event.
func (v *EnergyVAD) VoicedFrame(frame []byte) bool {
	rmsDB := RMSDBFS(frame)
	return rmsDB >= math.Max(v.cfg.AbsoluteEndDB, v.noiseDB+v.cfg.NoiseMarginDB*0.75)
}

// LastVoiceAt returns the timestamp of the last frame above the end floor.
func (v *EnergyVAD) LastVoiceAt() time.Time { return v.lastVoiceAt }

// NoiseFloorDB returns the current adaptive background estimate.
func (v *EnergyVAD) NoiseFloorDB() float64 { return v.noiseDB }

// RMSDBFS computes the RMS level of mono PCM16 little-endian audio in dBFS.
func RMSDBFS(frame []byte) float64 {
	if len(frame) < 2 {
		return -120
	}
	n := len(frame) / 2
	var sum float64
	for i := 0; i < n; i++ {
		s := int16(uint16(frame[i*2]) | uint16(frame[i*2+1])<<8)
		f := float64(s) / 32768.0
		sum += f * f
	}
	rms := math.Sqrt(sum / float64(n))
	if rms < 1e-9 {
		return -120
	}
	return 20 * math.Log10(rms)
}
