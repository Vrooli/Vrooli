package routing

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/lpbsbatch"
)

const (
	PrivateBatchSpeechPath     = "/api/v1/private/provider-routes/batch"
	PrivateBatchSpeechApp      = lpbsbatch.SpeechApp
	PrivateBatchSpeechFeature  = lpbsbatch.TranscriptionFeature
	PrivateBatchSpeechFormat   = lpbsbatch.PCM16Format
	PrivateBatchSpeechRate     = lpbsbatch.TranscriptionRate
	PrivateBatchSpeechMaxBytes = lpbsbatch.MaxTranscriptionPCMBytes
	privateBatchSpeechMaxText  = 32 << 10
	privateBatchSpeechTimeout  = 30 * time.Second
)

var (
	ErrPrivateBatchSpeechRefused = errors.New("bounded batch speech request refused")
	ErrPrivateBatchSpeechPending = errors.New("batch speech provider outcome requires reconciliation")
)

type PrivateBatchSpeechScope struct {
	OperationID       string `json:"operation_id"`
	BusinessAccountID string `json:"business_account_id"`
	ActorID           string `json:"actor_id"`
	AppKey            string `json:"app_key"`
	FeatureID         string `json:"feature_id"`
	MaxCredits        int64  `json:"max_credits"`
	MaxCostMicros     int64  `json:"max_cost_micros"`
}

type PrivateBatchSpeechRequest[Input any] struct {
	PrivateBatchSpeechScope
	Payload Input `json:"payload"`
}

func (scope PrivateBatchSpeechScope) permits(feature string) bool {
	return scope.AppKey == PrivateBatchSpeechApp && scope.FeatureID == feature && scope.MaxCredits > 0 && scope.MaxCostMicros > 0 &&
		validPrivateBatchID(scope.OperationID) && validPrivateBatchID(scope.BusinessAccountID) && validPrivateBatchID(scope.ActorID)
}

type PrivateBatchSpeechInput = lpbsbatch.TranscriptionInput

type PrivateBatchSpeechResult struct {
	Text             string `json:"text"`
	Language         string `json:"language"`
	Provider         string `json:"provider"`
	Model            string `json:"model"`
	ReceiptID        string `json:"receipt_id"`
	ProcessedSamples int    `json:"processed_samples"`
	CostMicros       int64  `json:"cost_micros"`
}

type PrivateBatchSpeechTranscriber interface {
	TranscribeBatch(ctx context.Context, operationID string, maxCostMicros int64, input PrivateBatchSpeechInput) (PrivateBatchSpeechResult, error)
}

// PrivateBatchSpeechRoute executes one authorized batch speech window against
// the destination selected at composition. The caller owns dispatch admission,
// durable delivery and any replay. Gateway retains neither audio nor transcript.
type PrivateBatchSpeechRoute struct {
	Provider      string
	Model         string
	MaxCostMicros int64
	WorkTimeout   time.Duration
	Transcriber   PrivateBatchSpeechTranscriber
}

// Configured reports whether the route declares a bounded, executable destination.
func (route PrivateBatchSpeechRoute) Configured() bool {
	return validPrivateBatchRoute(route.Transcriber, route.Provider, route.Model, route.MaxCostMicros)
}

func (route PrivateBatchSpeechRoute) Dispatch(ctx context.Context, scope PrivateBatchSpeechScope, input PrivateBatchSpeechInput) (PrivateBatchSpeechResult, error) {
	if !scope.permits(PrivateBatchSpeechFeature) || !route.Configured() {
		return PrivateBatchSpeechResult{}, ErrPrivateBatchSpeechRefused
	}
	units, err := input.Units()
	if err != nil {
		return PrivateBatchSpeechResult{}, ErrPrivateBatchSpeechRefused
	}
	ctx, cancel := context.WithTimeout(ctx, batchSpeechWorkTimeout(route.WorkTimeout))
	defer cancel()
	if ctx.Err() != nil {
		return PrivateBatchSpeechResult{}, ErrPrivateBatchSpeechPending
	}
	maxCostMicros := min(scope.MaxCostMicros, route.MaxCostMicros)
	result, err := route.Transcriber.TranscribeBatch(ctx, scope.OperationID, maxCostMicros, input)
	if err != nil || ctx.Err() != nil || !validPrivateBatchID(result.ReceiptID) ||
		(result.ProcessedSamples <= 0 || result.ProcessedSamples > units) ||
		result.CostMicros < 0 || result.CostMicros > maxCostMicros ||
		len(result.Text) > privateBatchSpeechMaxText || !utf8.ValidString(result.Text) ||
		len(result.Language) > lpbsbatch.MaxSpeechLanguageBytes || !utf8.ValidString(result.Language) {
		return PrivateBatchSpeechResult{}, ErrPrivateBatchSpeechPending
	}
	result.Provider, result.Model = route.Provider, route.Model
	return result, nil
}

func batchSpeechWorkTimeout(configured time.Duration) time.Duration {
	if configured > 0 {
		return configured
	}
	return privateBatchSpeechTimeout
}

func validPrivateBatchRoute(executor any, provider, model string, maxCostMicros int64) bool {
	return validPrivateBatchID(provider) && validPrivateBatchID(model) && maxCostMicros > 0 && PrivateBatchDependencyProvided(executor)
}

// PrivateBatchDependencyProvided rejects nil interface implementations in batch composition.
func PrivateBatchDependencyProvided(dependency any) bool {
	if dependency == nil {
		return false
	}
	value := reflect.ValueOf(dependency)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Ptr, reflect.Slice:
		return !value.IsNil()
	default:
		return true
	}
}

func validPrivateBatchID(id string) bool {
	return id != "" && len(id) <= 128 && strings.TrimSpace(id) == id
}
