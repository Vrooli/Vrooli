package bootstrap

import "testing"

func TestSpeechActivityURLUsesScenarioOverrideThenResourceInjection(t *testing.T) {
	t.Setenv("AUDIO_SPEECH_ACTIVITY_URL", "http://audio-tools:8123")
	t.Setenv("SPEECH_ACTIVITY_URL", "http://speech-activity:8123")
	if got := Load().SpeechActivityURL; got != "http://audio-tools:8123" {
		t.Fatalf("scenario override = %q", got)
	}
	t.Setenv("AUDIO_SPEECH_ACTIVITY_URL", "")
	if got := Load().SpeechActivityURL; got != "http://speech-activity:8123" {
		t.Fatalf("resource injection = %q", got)
	}
	t.Setenv("SPEECH_ACTIVITY_URL", "")
	if got := Load().SpeechActivityURL; got != "" {
		t.Fatalf("unset optional endpoint = %q", got)
	}
}
