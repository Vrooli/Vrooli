package voiceclone

import (
	"os"
	"path/filepath"
	"time"
)

const (
	// RouteID is the explicit local cloning route declared in the catalog as a
	// candidate. It is never selected by ordinary TTS requests.
	RouteID                = "qwen3-tts-12hz-0.6b-base"
	QwenModelRepo          = "Qwen/Qwen3-TTS-12Hz-0.6B-Base"
	QwenModelRev           = "5d83992436eae1d760afd27aff78a71d676296fc"
	ExtractionRoute        = "local-adaptive-extract-v3"
	ExtractNeuralModelName = "dpdfnet8"
	defaultLanguage        = "English"
	voiceCloneKeyDir       = "voiceclone"
)

// Config holds the filesystem and process settings for the clone/extract
// service. Every path is overridable from the environment at bootstrap.
type Config struct {
	ModelDir           string
	QwenPython         string
	ExtractPython      string
	ExtractNeuralModel string
	ExtractNeuralSite  string
	ConsentKeyFile     string
	RevocationFile     string
	CloneTimeout       time.Duration
	ExtractTimeout     time.Duration
	MaxExtractTasks    int
}

// DefaultConfig points at the scenario-owned data tree, which keeps acquired
// model weights, the local runtime, the consent authority key and the
// revocation log out of the repository.
func DefaultConfig() Config {
	home, _ := os.UserHomeDir()
	dataRoot := filepath.Join(home, ".local", "share", "vrooli", "audio-tools")
	return Config{
		ModelDir: filepath.Join(
			dataRoot, "clone-models", "qwen3-tts-12hz-0.6b-base", QwenModelRev,
		),
		QwenPython: filepath.Join(
			dataRoot, "clone-runtime", "qwen3-tts-venv", "bin", "python",
		),
		ExtractPython:      "python3",
		ExtractNeuralModel: filepath.Join(dataRoot, "extract-models", ExtractNeuralModelName+".onnx"),
		ExtractNeuralSite:  filepath.Join(dataRoot, "extract-runtime", "site-packages"),
		ConsentKeyFile:     filepath.Join(dataRoot, voiceCloneKeyDir, "consent.key"),
		RevocationFile:     filepath.Join(dataRoot, voiceCloneKeyDir, "revocations.jsonl"),
		CloneTimeout:       180 * time.Second,
		ExtractTimeout:     60 * time.Second,
		MaxExtractTasks:    2,
	}
}

func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.ModelDir == "" {
		c.ModelDir = d.ModelDir
	}
	if c.QwenPython == "" {
		c.QwenPython = d.QwenPython
	}
	if c.ExtractPython == "" {
		c.ExtractPython = d.ExtractPython
	}
	if c.ExtractNeuralModel == "" {
		c.ExtractNeuralModel = d.ExtractNeuralModel
	}
	if c.ExtractNeuralSite == "" {
		c.ExtractNeuralSite = d.ExtractNeuralSite
	}
	if c.ConsentKeyFile == "" {
		c.ConsentKeyFile = d.ConsentKeyFile
	}
	if c.RevocationFile == "" {
		c.RevocationFile = d.RevocationFile
	}
	if c.CloneTimeout <= 0 {
		c.CloneTimeout = d.CloneTimeout
	}
	if c.ExtractTimeout <= 0 {
		c.ExtractTimeout = d.ExtractTimeout
	}
	if c.MaxExtractTasks <= 0 {
		c.MaxExtractTasks = d.MaxExtractTasks
	}
	return c
}
