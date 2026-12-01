package routing

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	PrivateBatchSpeechApp       = "audio-tools"
	PrivateBatchSpeechFeature   = "audio-tools.stt"
	PrivateBatchSpeechFormat    = "pcm_s16le"
	PrivateBatchSpeechRate      = 16_000
	PrivateBatchSpeechMaxBytes  = 30 * PrivateBatchSpeechRate * 2
	privateBatchSpeechMaxPrompt = 4 << 10
	privateBatchSpeechMaxText   = 32 << 10
	privateBatchSpeechTimeout   = 30 * time.Second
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
}

type PrivateBatchSpeechRequest[Input any] struct {
	PrivateBatchSpeechScope
	Payload Input `json:"payload"`
}

func (scope PrivateBatchSpeechScope) permits(feature string) bool {
	return scope.AppKey == PrivateBatchSpeechApp && scope.FeatureID == feature && scope.MaxCredits > 0 &&
		validPrivateBatchID(scope.OperationID) && validPrivateBatchID(scope.BusinessAccountID) && validPrivateBatchID(scope.ActorID)
}

type PrivateBatchSpeechInput struct {
	Audio         []byte `json:"audio"`
	Format        string `json:"format"`
	SampleRateHz  int    `json:"sample_rate_hz"`
	Language      string `json:"language"`
	InitialPrompt string `json:"initial_prompt"`
}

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
	TranscribeBatch(ctx context.Context, operationID string, input PrivateBatchSpeechInput) (PrivateBatchSpeechResult, error)
}

// PrivateBatchSpeechRoute executes one authorized batch speech window against
// the destination selected at composition. The caller owns dispatch admission,
// durable delivery and any replay. Gateway retains neither audio nor transcript.
type PrivateBatchSpeechRoute struct {
	Provider      string
	Model         string
	MaxCostMicros int64
	Transcriber   PrivateBatchSpeechTranscriber
}

func (route PrivateBatchSpeechRoute) Dispatch(ctx context.Context, scope PrivateBatchSpeechScope, input PrivateBatchSpeechInput) (PrivateBatchSpeechResult, error) {
	if !scope.permits(PrivateBatchSpeechFeature) ||
		input.Format != PrivateBatchSpeechFormat || input.SampleRateHz != PrivateBatchSpeechRate ||
		len(input.Audio) == 0 || len(input.Audio) > PrivateBatchSpeechMaxBytes || len(input.Audio)%2 != 0 ||
		len(input.Language) > 64 || len(input.InitialPrompt) > privateBatchSpeechMaxPrompt ||
		route.Transcriber == nil || !validPrivateBatchID(route.Provider) || !validPrivateBatchID(route.Model) || route.MaxCostMicros <= 0 {
		return PrivateBatchSpeechResult{}, ErrPrivateBatchSpeechRefused
	}
	ctx, cancel := context.WithTimeout(ctx, privateBatchSpeechTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return PrivateBatchSpeechResult{}, ErrPrivateBatchSpeechPending
	}
	result, err := route.Transcriber.TranscribeBatch(ctx, scope.OperationID, input)
	if err != nil || ctx.Err() != nil || !validPrivateBatchID(result.ReceiptID) ||
		(result.ProcessedSamples <= 0 || result.ProcessedSamples > len(input.Audio)/2) ||
		result.CostMicros < 0 || result.CostMicros > route.MaxCostMicros ||
		len(result.Text) > privateBatchSpeechMaxText || !utf8.ValidString(result.Text) ||
		len(result.Language) > 64 || !utf8.ValidString(result.Language) {
		return PrivateBatchSpeechResult{}, ErrPrivateBatchSpeechPending
	}
	result.Provider, result.Model = route.Provider, route.Model
	return result, nil
}

func validPrivateBatchID(id string) bool {
	return id != "" && len(id) <= 128 && strings.TrimSpace(id) == id
}
