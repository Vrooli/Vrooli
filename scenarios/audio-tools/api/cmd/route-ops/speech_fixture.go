package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"audio-tools/internal/diagnostics/smokedata"
	"audio-tools/internal/transcriptmetrics"
)

// Keep one immutable input across phases, including concurrent requests.
type speechFixture struct {
	audio     []byte
	reference []string
}

func loadSpeechFixture(path, referencePath string, record bool) (speechFixture, error) {
	f := speechFixture{audio: smokedata.QualitySpeechWAV()}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return f, err
		}
		if len(data) == 0 {
			return f, errors.New("empty speech fixture")
		}
		f.audio = data
	}
	var text string
	switch {
	case bytes.Equal(f.audio, smokedata.QualitySpeechWAV()):
		if referencePath != "" {
			return f, errors.New("bundled fixture has a fixed reference")
		}
		text = smokedata.QualitySpeechReference
	case referencePath != "":
		raw, err := os.ReadFile(referencePath)
		if err != nil {
			return f, err
		}
		if !utf8.Valid(raw) {
			return f, errors.New("expected UTF-8 reference text")
		}
		text = string(raw)
	case !record:
		return f, nil
	default:
		return f, errors.New("recording custom speech requires --reference FILE, use --record=false for unscored timing")
	}
	f.reference = transcriptmetrics.Tokenize(text, transcriptmetrics.DefaultNormalizeOptions())
	if len(f.reference) == 0 {
		return f, errors.New("speech reference contains no words")
	}
	return f, nil
}

func (f speechFixture) validate(text string) error {
	words := transcriptmetrics.Tokenize(text, transcriptmetrics.DefaultNormalizeOptions())
	if len(words) == 0 {
		return errEmptyTranscript
	}
	if len(f.reference) == 0 {
		return nil
	}
	result := transcriptmetrics.WER(f.reference, words)
	if result.Rate() > smokedata.QualitySpeechWERThreshold {
		return fmt.Errorf("speech smoke failed: %d edits over %d reference words (WER %.3f exceeds %.3f)", result.Total(), result.RefWords, result.Rate(), smokedata.QualitySpeechWERThreshold)
	}
	return nil
}

func (f speechFixture) provenance() string {
	if len(f.reference) == 0 {
		return "unscored"
	}
	return fmt.Sprintf("audio=%x reference=%x max_wer=%g", sha256.Sum256(f.audio), sha256.Sum256([]byte(strings.Join(f.reference, " "))), smokedata.QualitySpeechWERThreshold)
}
