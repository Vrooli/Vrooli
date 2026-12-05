package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	hostedH "audio-tools/handlers/hosted"
	"audio-tools/internal/tts"
	"github.com/vrooli/api-core/lpbsbatch"
)

// HostedSpeech declares the independently qualified prepared-result routes.
// The zero value keeps both clients unavailable.
type HostedSpeech struct {
	BatchSTT     bool
	PresetVoices tts.AdapterVoiceMap
}

func loadHostedSpeech() (HostedSpeech, error) {
	policy, err := lpbsbatch.LoadDeploymentPolicy(os.Getenv(lpbsbatch.HostedSpeechPolicyPathEnv))
	if err != nil {
		return HostedSpeech{}, fmt.Errorf("load hosted speech deployment policy: %w", err)
	}
	declaration := HostedSpeech{BatchSTT: policy.Transcription != nil}
	if policy.PresetSynthesis != nil {
		declaration.PresetVoices = policy.PresetSynthesis.Voices
	}
	return declaration, nil
}

func hostedOptions(env Env, config providerConfigReader) hostedH.OptionsReader {
	presets := slices.Sorted(maps.Keys(env.hostedSpeech.PresetVoices))
	return func(ctx context.Context) (hostedH.Options, error) {
		if !env.EnableVrooli {
			return hostedH.Options{}, nil
		}
		stored, err := config.Get(ctx)
		if err != nil || !stored.VrooliEnabled {
			return hostedH.Options{}, err
		}
		return hostedH.Options{
			TranscriptionAvailable: env.hostedSpeech.BatchSTT,
			PresetVoiceIDs:         slices.Clone(presets),
		}, nil
	}
}

func validateHostedSpeech(declaration HostedSpeech, endpoint string) (HostedSpeech, error) {
	if !declaration.BatchSTT && len(declaration.PresetVoices) == 0 {
		return HostedSpeech{}, nil
	}
	base, err := url.Parse(endpoint)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" ||
		base.ForceQuery || base.Fragment != "" || (base.Path != "" && base.Path != "/") || base.RawPath != "" {
		return HostedSpeech{}, errors.New("hosted speech requires an LPBS base origin")
	}
	ip := net.ParseIP(base.Hostname())
	loopback := strings.EqualFold(base.Hostname(), "localhost") || (ip != nil && ip.IsLoopback())
	if base.Scheme != "https" && (base.Scheme != "http" || !loopback) {
		return HostedSpeech{}, errors.New("hosted speech requires HTTPS or loopback HTTP for LPBS")
	}
	for voice, preset := range declaration.PresetVoices {
		if !slices.Contains(tts.CanonicalVoiceIDs, voice) || !lpbsbatch.ValidPresetID(preset) {
			return HostedSpeech{}, fmt.Errorf("invalid hosted speech preset mapping for %q", voice)
		}
	}
	declaration.PresetVoices = maps.Clone(declaration.PresetVoices)
	return declaration, nil
}
