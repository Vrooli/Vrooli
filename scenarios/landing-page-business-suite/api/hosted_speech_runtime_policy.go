package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/lpbsbatch"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/envx"
)

func newServerFromRuntimePolicy() (*Server, error) {
	dependencies, err := loadHostedSpeechRuntimeDependencies(envx.Get(lpbsbatch.HostedSpeechPolicyPathEnv))
	if err != nil {
		return nil, err
	}
	return NewServerWithHostedSpeech(dependencies)
}

func loadHostedSpeechRuntimeDependencies(path string) (HostedSpeechBatchDependencies, error) {
	var dependencies HostedSpeechBatchDependencies
	policy, err := lpbsbatch.LoadDeploymentPolicy(path)
	if err != nil {
		return dependencies, fmt.Errorf("load hosted speech runtime policy: %w", err)
	}
	if policy.Transcription != nil {
		dependencies.Transcription = hostedSpeechRuntimeFeature(*policy.Transcription, lpbsbatch.TranscriptionFeature, nil)
	}
	if policy.PresetSynthesis != nil {
		qualifiedPresets := make(map[string]struct{}, len(policy.PresetSynthesis.Voices))
		for _, providerPreset := range policy.PresetSynthesis.Voices {
			qualifiedPresets[providerPreset] = struct{}{}
		}
		dependencies.PresetSynthesis = hostedSpeechRuntimeFeature(policy.PresetSynthesis.DeploymentBatchPolicy, lpbsbatch.PresetSynthesisFeature, qualifiedPresets)
	}
	return dependencies, nil
}

func hostedSpeechRuntimeFeature(policy lpbsbatch.DeploymentBatchPolicy, featureID string, qualifiedPresets map[string]struct{}) *HostedSpeechBatchPolicy {
	fullDelivery := featureID == lpbsbatch.PresetSynthesisFeature
	feature := aidoor.BatchFeature{
		AppKey: lpbsbatch.SpeechApp, MeterVersion: policy.MeterVersion, UnitsPerCredit: policy.UnitsPerCredit,
		MaxInputBytes: lpbsbatch.MaxLPBSRequestBytes, MaxCostMicros: policy.MaxCostMicros, FullDelivery: fullDelivery,
	}
	if fullDelivery {
		feature.InputUnits = func(raw json.RawMessage) (int64, error) {
			input, err := lpbsbatch.DecodePresetSynthesisInput(raw)
			if err != nil {
				return 0, err
			}
			if _, approved := qualifiedPresets[input.Voice]; !approved {
				return 0, errors.New("voice is not a qualified provider preset")
			}
			units, err := input.Units()
			return int64(units), err
		}
	} else {
		feature.InputUnits = func(raw json.RawMessage) (int64, error) {
			units, err := hostedSpeechUnits(featureID, raw)
			return int64(units), err
		}
	}
	feature.ValidateOutput = func(raw json.RawMessage, result aidoor.BatchResult) error {
		// Gateway verifies supplier receipt provenance. LPBS pins the approved
		// provider/model and validates the shape before retaining a delivery.
		if result.Provider != policy.Provider || result.Model != policy.Model ||
			result.ReceiptID == "" || len(result.ReceiptID) > 128 || strings.TrimSpace(result.ReceiptID) != result.ReceiptID ||
			len(result.Language) > lpbsbatch.MaxSpeechLanguageBytes || !utf8.ValidString(result.Language) {
			return errors.New("unapproved hosted speech receipt")
		}
		if fullDelivery {
			// BatchDoor additionally verifies full scalar delivery, matching
			// preset and canonical WAV before this policy is consulted.
			input, err := lpbsbatch.DecodePresetSynthesisInput(raw)
			if err != nil {
				return err
			}
			if result.Language == "" || (input.Language != "" && result.Language != input.Language) || result.Text != "" {
				return errors.New("invalid hosted synthesis result")
			}
		} else if len(result.Text) > 32<<10 || !utf8.ValidString(result.Text) ||
			len(result.Audio) != 0 || result.Format != "" || result.Voice != "" || result.ProcessedUnits != 0 {
			// Empty text is a valid result for a processed silent window.
			return errors.New("invalid hosted transcription result")
		}
		return nil
	}
	return &HostedSpeechBatchPolicy{
		Feature: feature, WorkTimeout: time.Duration(policy.WorkTimeoutSeconds) * time.Second,
		DeliveryWindow: time.Duration(policy.DeliveryWindowSeconds) * time.Second,
	}
}
