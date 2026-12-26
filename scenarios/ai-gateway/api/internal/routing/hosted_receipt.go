package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/lpbsbatch"
)

const (
	HostedReceiptCredentialIdentity = "vrooli/ai-gateway"
	HostedSTTReceiptTokenField      = "hosted-stt-receipt-token"
	HostedTTSReceiptTokenField      = "hosted-tts-receipt-token"

	transcribeReceiptPath = "/v1/hosted-speech/transcribe"
	synthesizeReceiptPath = "/v1/hosted-speech/synthesize"
)

var errHostedReceipt = errors.New("hosted speech receipt is unavailable or invalid")

type hostedReceiptCredentialResolver func(context.Context, string, string) (string, error)

// LoadHostedSpeechRoutes composes the opt-in routes used by the Gateway binary.
// Credentials are looked up only for features present in a valid policy.
func LoadHostedSpeechRoutes(ctx context.Context, policyPath string, resolve func(context.Context, string, string) (string, error)) (PrivateBatchSpeechRoute, PrivateBatchSynthesisRoute, error) {
	var speech PrivateBatchSpeechRoute
	var synthesis PrivateBatchSynthesisRoute
	policy, err := lpbsbatch.LoadDeploymentPolicy(policyPath)
	if err != nil {
		return speech, synthesis, err
	}
	if policy.Transcription != nil {
		speech, err = newHostedTranscriptionRoute(ctx, *policy.Transcription, resolve)
		if err != nil {
			return PrivateBatchSpeechRoute{}, PrivateBatchSynthesisRoute{}, fmt.Errorf("transcription: %w", err)
		}
	}
	if policy.PresetSynthesis != nil {
		synthesis, err = newHostedPresetRoute(ctx, *policy.PresetSynthesis, resolve)
		if err != nil {
			return PrivateBatchSpeechRoute{}, PrivateBatchSynthesisRoute{}, fmt.Errorf("preset synthesis: %w", err)
		}
	}
	return speech, synthesis, nil
}

func resolveHostedReceiptToken(ctx context.Context, resolve hostedReceiptCredentialResolver, field string) (string, error) {
	if resolve != nil {
		token, err := resolve(ctx, HostedReceiptCredentialIdentity, field)
		if err == nil && token != "" && !strings.ContainsFunc(token, func(r rune) bool { return r < 0x21 || r > 0x7e }) {
			return token, nil
		}
	}
	return "", fmt.Errorf("hosted speech receipt credential %q unavailable", field)
}

// hostedReceiptEndpoint sends canonical inputs only to one operator-selected
// feature endpoint. Credentials and URLs never come from the request scope.
type hostedReceiptEndpoint struct {
	endpoint   string
	credential func(context.Context) (string, error)
	provider   string
	model      string
	http       *http.Client
}

func newHostedTranscriptionRoute(ctx context.Context, policy lpbsbatch.DeploymentBatchPolicy, resolve hostedReceiptCredentialResolver) (PrivateBatchSpeechRoute, error) {
	endpoint, err := newHostedReceiptEndpoint(ctx, policy, transcribeReceiptPath, HostedSTTReceiptTokenField, resolve)
	if err != nil {
		return PrivateBatchSpeechRoute{}, err
	}
	return PrivateBatchSpeechRoute{
		Provider: policy.Provider, Model: policy.Model, MaxCostMicros: policy.MaxCostMicros,
		WorkTimeout: time.Duration(policy.WorkTimeoutSeconds) * time.Second, Transcriber: endpoint,
	}, nil
}

func newHostedPresetRoute(ctx context.Context, policy lpbsbatch.DeploymentPresetPolicy, resolve hostedReceiptCredentialResolver) (PrivateBatchSynthesisRoute, error) {
	endpoint, err := newHostedReceiptEndpoint(ctx, policy.DeploymentBatchPolicy, synthesizeReceiptPath, HostedTTSReceiptTokenField, resolve)
	if err != nil {
		return PrivateBatchSynthesisRoute{}, err
	}
	presets := make([]string, 0, len(policy.Voices))
	for _, voice := range policy.Voices {
		presets = append(presets, voice)
	}
	slices.Sort(presets)
	return PrivateBatchSynthesisRoute{
		Provider: policy.Provider, Model: policy.Model, MaxCostMicros: policy.MaxCostMicros,
		WorkTimeout: time.Duration(policy.WorkTimeoutSeconds) * time.Second, Presets: slices.Compact(presets), Synthesizer: endpoint,
	}, nil
}

func newHostedReceiptEndpoint(ctx context.Context, policy lpbsbatch.DeploymentBatchPolicy, path, field string, resolve hostedReceiptCredentialResolver) (*hostedReceiptEndpoint, error) {
	credential := func(ctx context.Context) (string, error) {
		return resolveHostedReceiptToken(ctx, resolve, field)
	}
	if _, err := credential(ctx); err != nil {
		return nil, err
	}
	origin, err := lpbsbatch.ParseReceiptServiceOrigin(policy.ReceiptOrigin)
	if err != nil {
		return nil, err
	}
	origin.Path = path
	return &hostedReceiptEndpoint{
		endpoint: origin.String(), credential: credential, provider: policy.Provider, model: policy.Model,
		http: &http.Client{
			Transport: &http.Transport{
				DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				TLSHandshakeTimeout: 10 * time.Second,
				IdleConnTimeout:     30 * time.Second,
				ForceAttemptHTTP2:   true,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (e *hostedReceiptEndpoint) TranscribeBatch(ctx context.Context, operationID string, maxCostMicros int64, input PrivateBatchSpeechInput) (PrivateBatchSpeechResult, error) {
	var receipt struct {
		PrivateBatchSpeechResult
		Text       *string `json:"text"`
		CostMicros *int64  `json:"cost_micros"`
	}
	if err := e.execute(ctx, operationID, lpbsbatch.TranscriptionFeature, maxCostMicros, input, &receipt); err != nil {
		return PrivateBatchSpeechResult{}, err
	}
	result := receipt.PrivateBatchSpeechResult
	if receipt.Text == nil || receipt.CostMicros == nil || result.Provider != e.provider || result.Model != e.model {
		return PrivateBatchSpeechResult{}, errHostedReceipt
	}
	result.Text = *receipt.Text
	result.CostMicros = *receipt.CostMicros
	return result, nil
}

func (e *hostedReceiptEndpoint) SynthesizeBatch(ctx context.Context, operationID string, maxCostMicros int64, input PrivateBatchSynthesisInput) (PrivateBatchSynthesisResult, error) {
	var receipt struct {
		PrivateBatchSynthesisResult
		CostMicros *int64 `json:"cost_micros"`
	}
	if err := e.execute(ctx, operationID, lpbsbatch.PresetSynthesisFeature, maxCostMicros, input, &receipt); err != nil {
		return PrivateBatchSynthesisResult{}, err
	}
	result := receipt.PrivateBatchSynthesisResult
	if receipt.CostMicros == nil || result.Provider != e.provider || result.Model != e.model {
		return PrivateBatchSynthesisResult{}, errHostedReceipt
	}
	result.CostMicros = *receipt.CostMicros
	return result, nil
}

func (e *hostedReceiptEndpoint) execute(ctx context.Context, operationID, feature string, maxCostMicros int64, input, receipt any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return errHostedReceipt
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(payload))
	if err != nil {
		return errHostedReceipt
	}
	// A replayed POST must go through dispatch and resolve the credential again.
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Idempotency-Key", operationID)
	req.Header.Set(lpbsbatch.ReceiptMaxCostHeader, strconv.FormatInt(maxCostMicros, 10))
	token, err := e.credential(ctx)
	if err != nil {
		return errHostedReceipt
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := e.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errHostedReceipt
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errHostedReceipt
	}
	contentType, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" || lpbsbatch.DecodeReceipt(res.Body, feature, receipt) != nil {
		return errHostedReceipt
	}
	return nil
}
