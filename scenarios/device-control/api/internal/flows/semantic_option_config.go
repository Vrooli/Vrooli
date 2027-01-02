package flows

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxSemanticOptionPolicyBytes = 64 << 10

type semanticOptionPolicyFile struct {
	Version                    int                                  `json:"version"`
	WarmTimeoutMS              *int64                               `json:"warm_timeout_ms,omitempty"`
	ColdStartTimeoutMS         *int64                               `json:"cold_start_timeout_ms,omitempty"`
	FallbackTimeoutMS          *int64                               `json:"fallback_timeout_ms,omitempty"`
	WarmModelTTLMS             *int64                               `json:"warm_model_ttl_ms,omitempty"`
	DefaultAcceptanceThreshold *float64                             `json:"default_acceptance_threshold,omitempty"`
	Models                     map[string]semanticOptionModelPolicy `json:"models,omitempty"`
}

type semanticOptionModelPolicy struct {
	WarmTimeoutMS       *int64   `json:"warm_timeout_ms,omitempty"`
	ColdStartTimeoutMS  *int64   `json:"cold_start_timeout_ms,omitempty"`
	AcceptanceThreshold *float64 `json:"acceptance_threshold,omitempty"`
}

// NewSemanticOptionControllerFromFile loads the optional operator policy and
// pins the exact file contents into decision evidence. An empty path checks
// the standard per-user Vrooli config location before retaining compiled
// defaults. Invalid configured policy is a startup error.
func NewSemanticOptionControllerFromFile(gateway DecisionRunner, path string) (*SemanticOptionController, error) {
	controller := NewSemanticOptionController(gateway)
	controller.PolicyRevision = "builtin-semantic-policy-v1"
	path = strings.TrimSpace(path)
	optionalDefault := false
	if path == "" {
		configDir, err := os.UserConfigDir()
		if err != nil || strings.TrimSpace(configDir) == "" {
			return controller, nil
		}
		path = filepath.Join(configDir, "vrooli", "device-control", "semantic-option-policy.json")
		optionalDefault = true
	}

	file, err := os.Open(path)
	if err != nil {
		if optionalDefault && os.IsNotExist(err) {
			return controller, nil
		}
		return nil, fmt.Errorf("open semantic decision policy: %w", err)
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxSemanticOptionPolicyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read semantic decision policy: %w", err)
	}
	if len(data) == 0 || len(data) > maxSemanticOptionPolicyBytes {
		return nil, fmt.Errorf("semantic decision policy must contain 1 to %d bytes", maxSemanticOptionPolicyBytes)
	}
	var policy semanticOptionPolicyFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		return nil, fmt.Errorf("decode semantic decision policy: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, errors.New("semantic decision policy must contain exactly one JSON object")
	}
	if policy.Version != 1 {
		return nil, fmt.Errorf("unsupported semantic decision policy version %d", policy.Version)
	}
	if err := applySemanticOptionPolicy(controller, policy); err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	controller.PolicyRevision = "sha256:" + hex.EncodeToString(digest[:])
	return controller, nil
}

func applySemanticOptionPolicy(controller *SemanticOptionController, policy semanticOptionPolicyFile) error {
	if policy.WarmTimeoutMS != nil {
		if err := validatePolicyDuration("warm_timeout_ms", *policy.WarmTimeoutMS, 50, 15_000); err != nil {
			return err
		}
		controller.Timeout = time.Duration(*policy.WarmTimeoutMS) * time.Millisecond
	}
	if policy.ColdStartTimeoutMS != nil {
		if err := validatePolicyDuration("cold_start_timeout_ms", *policy.ColdStartTimeoutMS, 50, 120_000); err != nil {
			return err
		}
		controller.ColdStartTimeout = time.Duration(*policy.ColdStartTimeoutMS) * time.Millisecond
	}
	if policy.FallbackTimeoutMS != nil {
		if err := validatePolicyDuration("fallback_timeout_ms", *policy.FallbackTimeoutMS, 50, 15_000); err != nil {
			return err
		}
		controller.FallbackTimeout = time.Duration(*policy.FallbackTimeoutMS) * time.Millisecond
	}
	if policy.WarmModelTTLMS != nil {
		if err := validatePolicyDuration("warm_model_ttl_ms", *policy.WarmModelTTLMS, 1_000, 3_600_000); err != nil {
			return err
		}
		controller.WarmModelTTL = time.Duration(*policy.WarmModelTTLMS) * time.Millisecond
	}
	if policy.DefaultAcceptanceThreshold != nil {
		if err := validateAcceptanceThreshold("default_acceptance_threshold", *policy.DefaultAcceptanceThreshold); err != nil {
			return err
		}
		controller.DefaultThreshold = *policy.DefaultAcceptanceThreshold
	}
	controller.DeadlinesByModel = map[string]SemanticOptionDeadlines{}
	controller.ThresholdByModel = map[string]float64{}
	for model, modelPolicy := range policy.Models {
		if strings.TrimSpace(model) == "" || strings.TrimSpace(model) != model {
			return errors.New("semantic decision policy model names must be non-empty and have no surrounding whitespace")
		}
		deadlines := SemanticOptionDeadlines{}
		if modelPolicy.WarmTimeoutMS != nil {
			if err := validatePolicyDuration("models."+model+".warm_timeout_ms", *modelPolicy.WarmTimeoutMS, 50, 15_000); err != nil {
				return err
			}
			deadlines.Warm = time.Duration(*modelPolicy.WarmTimeoutMS) * time.Millisecond
		}
		if modelPolicy.ColdStartTimeoutMS != nil {
			if err := validatePolicyDuration("models."+model+".cold_start_timeout_ms", *modelPolicy.ColdStartTimeoutMS, 50, 120_000); err != nil {
				return err
			}
			deadlines.ColdStart = time.Duration(*modelPolicy.ColdStartTimeoutMS) * time.Millisecond
		}
		if deadlines.Warm > 0 || deadlines.ColdStart > 0 {
			controller.DeadlinesByModel[model] = deadlines
		}
		if modelPolicy.AcceptanceThreshold != nil {
			if err := validateAcceptanceThreshold("models."+model+".acceptance_threshold", *modelPolicy.AcceptanceThreshold); err != nil {
				return err
			}
			controller.ThresholdByModel[model] = *modelPolicy.AcceptanceThreshold
		}
	}
	return nil
}

func validatePolicyDuration(name string, value, minimum, maximum int64) error {
	if value < minimum || value > maximum {
		return fmt.Errorf("%s must be between %d and %d ms", name, minimum, maximum)
	}
	return nil
}

func validateAcceptanceThreshold(name string, value float64) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0.5 || value > 1 {
		return fmt.Errorf("%s must be between 0.5 and 1", name)
	}
	return nil
}
