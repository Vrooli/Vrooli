package lpbsbatch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	HostedSpeechPolicyPathEnv = "VROOLI_HOSTED_SPEECH_POLICY_PATH"
	maxDeploymentPolicyBytes  = 16 << 10
)

// DeploymentPolicy pins the matching Audio Tools, LPBS, and Gateway release
// declarations. Supply the same non-secret policy to the three service owners.
type DeploymentPolicy struct {
	Version         int                     `json:"version"`
	Transcription   *DeploymentBatchPolicy  `json:"transcription,omitempty"`
	PresetSynthesis *DeploymentPresetPolicy `json:"preset_synthesis,omitempty"`
}

type DeploymentBatchPolicy struct {
	Provider              string `json:"provider"`
	Model                 string `json:"model"`
	ReceiptOrigin         string `json:"receipt_origin"`
	MeterVersion          string `json:"meter_version"`
	UnitsPerCredit        int64  `json:"units_per_credit"`
	MaxCostMicros         int64  `json:"max_cost_micros"`
	WorkTimeoutSeconds    int    `json:"work_timeout_seconds"`
	DeliveryWindowSeconds int    `json:"delivery_window_seconds"`
}

type DeploymentPresetPolicy struct {
	DeploymentBatchPolicy
	Voices map[string]string `json:"voices"`
}

// LoadDeploymentPolicy treats an unset path as disabled. An explicit path
// must contain one valid policy before a service opens a hosted route.
func LoadDeploymentPolicy(path string) (DeploymentPolicy, error) {
	if path == "" {
		return DeploymentPolicy{}, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return DeploymentPolicy{}, fmt.Errorf("inspect hosted speech policy: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxDeploymentPolicyBytes {
		return DeploymentPolicy{}, errors.New("hosted speech policy must be a regular file of at most 16 KiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return DeploymentPolicy{}, fmt.Errorf("open hosted speech policy: %w", err)
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, maxDeploymentPolicyBytes+1))
	if err != nil {
		return DeploymentPolicy{}, fmt.Errorf("read hosted speech policy: %w", err)
	}
	if len(raw) > maxDeploymentPolicyBytes || !utf8.Valid(raw) {
		return DeploymentPolicy{}, errors.New("hosted speech policy exceeds 16 KiB or contains invalid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var policy DeploymentPolicy
	if err := decoder.Decode(&policy); err != nil {
		return DeploymentPolicy{}, fmt.Errorf("decode hosted speech policy: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return DeploymentPolicy{}, errors.New("expected exactly one hosted speech policy")
	}
	if err := policy.validate(); err != nil {
		return DeploymentPolicy{}, err
	}
	return policy, nil
}

func (p DeploymentPolicy) validate() error {
	if p.Version != 1 {
		return errors.New("hosted speech policy requires version 1")
	}
	if p.Transcription != nil {
		if err := p.Transcription.validate(); err != nil {
			return fmt.Errorf("transcription: %w", err)
		}
	}
	if p.PresetSynthesis != nil {
		if err := p.PresetSynthesis.DeploymentBatchPolicy.validate(); err != nil {
			return fmt.Errorf("preset synthesis: %w", err)
		}
		if len(p.PresetSynthesis.Voices) == 0 {
			return errors.New("preset synthesis requires qualified voices")
		}
		for canonical, provider := range p.PresetSynthesis.Voices {
			if canonical == "voice." || !strings.HasPrefix(canonical, "voice.") || !validDeploymentID(canonical) || !validDeploymentID(provider) {
				return errors.New("preset synthesis contains an invalid voice mapping")
			}
		}
	}
	return nil
}

func (p DeploymentBatchPolicy) validate() error {
	if !validDeploymentID(p.Provider) || !validDeploymentID(p.Model) || !validDeploymentID(p.MeterVersion) {
		return errors.New("hosted speech requires a provider, model and versioned meter")
	}
	if p.UnitsPerCredit <= 0 || p.MaxCostMicros <= 0 {
		return errors.New("hosted speech requires positive meter units and a positive cost ceiling")
	}
	if p.WorkTimeoutSeconds <= 0 || p.DeliveryWindowSeconds <= p.WorkTimeoutSeconds || p.DeliveryWindowSeconds >= 9*60 {
		return errors.New("hosted speech delivery window must exceed its work timeout and be shorter than nine minutes")
	}
	_, err := ParseReceiptServiceOrigin(p.ReceiptOrigin)
	return err
}

// ParseReceiptServiceOrigin accepts an HTTPS origin, or a literal loopback
// HTTP origin for isolated receipts. Callers append the fixed operation path.
func ParseReceiptServiceOrigin(address string) (*url.URL, error) {
	origin, err := url.Parse(address)
	if err != nil || origin.Hostname() == "" || origin.User != nil || (origin.Path != "" && origin.Path != "/") ||
		origin.RawPath != "" || origin.RawQuery != "" || origin.ForceQuery || origin.Fragment != "" || strings.Contains(address, "#") {
		return nil, errors.New("hosted speech requires a receipt service base origin")
	}
	ip := net.ParseIP(origin.Hostname())
	if origin.Scheme != "https" && (origin.Scheme != "http" || ip == nil || !ip.IsLoopback()) {
		return nil, errors.New("hosted speech receipt service requires HTTPS or an HTTP loopback address")
	}
	return origin, nil
}

func validDeploymentID(id string) bool {
	if !ValidPresetID(id) {
		return false
	}
	for _, c := range id {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.ContainsRune("._:/-", c)) {
			return false
		}
	}
	return true
}
