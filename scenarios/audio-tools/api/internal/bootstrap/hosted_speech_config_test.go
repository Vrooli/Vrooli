package bootstrap

import (
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/tts"
)

func TestValidateHostedSpeechOrigin(t *testing.T) {
	decl := HostedSpeech{BatchSTT: true}
	for _, endpoint := range []string{
		"", "http://lpbs.example.invalid", "ftp://localhost", "https://user@localhost",
		"https://localhost/prefix", "https://localhost?redirect=1", "https://localhost#secret",
	} {
		_, err := validateHostedSpeech(decl, endpoint)
		require.Error(t, err, endpoint)
	}
	for _, endpoint := range []string{"https://lpbs.example.invalid", "http://127.0.0.1:8080", "http://[::1]:8080/"} {
		_, err := validateHostedSpeech(decl, endpoint)
		require.NoError(t, err, endpoint)
	}
}

func TestValidateHostedSpeechCopiesQualifiedPresets(t *testing.T) {
	const canonical = "voice.neutral.default"
	decl := HostedSpeech{PresetVoices: tts.AdapterVoiceMap{canonical: "qualified"}}
	verified, err := validateHostedSpeech(decl, "https://lpbs.example.invalid")
	require.NoError(t, err)
	decl.PresetVoices[canonical] = "changed"
	require.Equal(t, "qualified", verified.PresetVoices[canonical])
	decl.PresetVoices["local:kokoro:fixture"] = "fixture"
	_, err = validateHostedSpeech(decl, "https://lpbs.example.invalid")
	require.Error(t, err)
}
