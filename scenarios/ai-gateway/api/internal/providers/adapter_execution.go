package providers

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	sharedtelemetry "github.com/vrooli/ai-provider-go/telemetry"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

func (a Adapter) Execute(ctx context.Context, req ExecutionRequest) (ExecutionResult, error) {
	if req.CPUOnly {
		if err := a.validateCPUOnlyExecution(req); err != nil {
			return ExecutionResult{}, err
		}
	}
	if a.Door != nil {
		return a.Door.Run(ctx, req)
	}
	if a.HTTP != nil {
		return a.HTTP.Execute(ctx, req)
	}
	if a.Provider == ProviderMetered {
		return a.executeMetered(ctx, req)
	}
	command, err := a.executionCommand(req)
	if err != nil {
		return ExecutionResult{}, err
	}
	result, err := a.runner().Run(ctx, command)
	if err != nil {
		// A resource can emit a complete error envelope alongside a nonzero
		// command exit. Keep its typed timing when present; the failed output is
		// never returned to the caller or used to change failure classification.
		return ExecutionResult{ExitCode: result.ExitCode, Timing: reportedProviderTiming(a.Provider, strings.TrimSpace(result.Stdout))}, mapCommandError(a.Provider, err)
	}
	output := strings.TrimSpace(result.Stdout)
	var spendAuthorization *inferencev1.SpendAuthorization
	if a.Provider == ProviderOpenRouter && req.SpendLimit != nil {
		output, spendAuthorization, err = cleanOpenRouterResponse(output)
		if err != nil {
			return ExecutionResult{}, err
		}
	}
	execution := ExecutionResult{OutputText: output, ExitCode: result.ExitCode, SpendAuthorization: spendAuthorization, Timing: reportedProviderTiming(a.Provider, output)}
	if req.CPUOnly {
		execution.CPUWorker, err = readCPUWorkerReceipt(output, req)
		if err != nil {
			execution.OutputText = ""
			return execution, err
		}
	}
	return execution, nil
}

func (a Adapter) validateCPUOnlyExecution(req ExecutionRequest) error {
	if a.Provider != ProviderOllama || a.family() != FamilyOllama || a.Locality != "local" || a.Door != nil || a.HTTP != nil ||
		req.Profile != sharedv1.Profile_PROFILE_LOCAL_ONLY ||
		(req.Kind != sharedv1.RequestKind_REQUEST_KIND_TEXT_GENERATION && req.Kind != sharedv1.RequestKind_REQUEST_KIND_STRUCTURED_EXTRACTION) {
		return &CommandError{Code: "invalid_request", Command: a.Provider, ExitCode: -1, Err: errors.New("CPU-only execution requires local-only Ollama generation")}
	}
	digest, err := hex.DecodeString(cpuDigest(req.ExpectedArtifactDigest))
	if strings.TrimSpace(req.ExpectedModel) == "" || err != nil || len(digest) != 32 {
		return &CommandError{Code: "invalid_request", Command: a.Provider, ExitCode: -1, Err: errors.New("CPU-only execution requires a resolved model and SHA-256 digest")}
	}
	return nil
}

func cpuDigest(value string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(value)), "sha256:")
}

func readCPUWorkerReceipt(output string, req ExecutionRequest) (*CPUWorkerReceipt, error) {
	var payload struct {
		Worker *struct {
			Model      string `json:"model"`
			Digest     string `json:"digest"`
			Processor  string `json:"processor"`
			VRAMBytes  *int64 `json:"size_vram_bytes"`
			ObservedAt string `json:"observed_at"`
		} `json:"worker"`
		CleanupVerified bool `json:"worker_cleanup_verified"`
	}
	invalid := errors.New("resource did not return a matching CPU worker and cleanup receipt")
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		return nil, invalid
	}
	worker := payload.Worker
	if worker == nil || !payload.CleanupVerified || worker.Model != strings.TrimSpace(req.ExpectedModel) ||
		cpuDigest(worker.Digest) != cpuDigest(req.ExpectedArtifactDigest) ||
		worker.VRAMBytes == nil || *worker.VRAMBytes != 0 ||
		worker.Processor != "cpu" {
		return nil, invalid
	}
	observedAt, err := time.Parse(time.RFC3339Nano, worker.ObservedAt)
	if err != nil || observedAt.IsZero() {
		return nil, invalid
	}
	return &CPUWorkerReceipt{Model: worker.Model, Digest: cpuDigest(worker.Digest), ObservedAt: observedAt}, nil
}

// reportedProviderTiming reads the timing a resource command reports beside
// its answer (`admission_wait_ns`, `provider_duration_ns`). Output that is not
// a JSON object, or that reports nothing, yields zero timing.
func reportedProviderTiming(provider, output string) ProviderTiming {
	if !strings.HasPrefix(output, "{") {
		return ProviderTiming{}
	}
	var reported struct {
		AdmissionWaitNS        int64           `json:"admission_wait_ns"`
		ProviderDurationNS     int64           `json:"provider_duration_ns"`
		RuntimeTotalDurationNS int64           `json:"runtime_total_duration_ns"`
		TotalDurationNS        int64           `json:"total_duration_ns"`
		RequestTelemetry       json.RawMessage `json:"request_telemetry"`
	}
	if err := json.Unmarshal([]byte(output), &reported); err != nil {
		return ProviderTiming{}
	}
	runtimeNS := max(reported.ProviderDurationNS, 0)
	var telemetry *ResourceRequestTelemetry
	if provider == ProviderOllama && len(reported.RequestTelemetry) > 0 {
		var parsed ResourceRequestTelemetry
		if err := json.Unmarshal(reported.RequestTelemetry, &parsed); err == nil && parsed.ContractVersion == sharedtelemetry.OllamaGatewayContractVersion {
			telemetry = &parsed
			if runtimeNS == 0 {
				runtimeNS = max(parsed.ProviderDurationNS, 0)
			}
		}
	}
	if runtimeNS == 0 && provider == ProviderOllama {
		// The Ollama generate command returns its own /api/generate total as
		// total_duration_ns. Embedding already reports provider_duration_ns
		// around the call; use runtime-reported totals only when that wrapper
		// duration is absent, and never reinterpret another provider's fields.
		runtimeNS = max(reported.RuntimeTotalDurationNS, 0)
		if runtimeNS == 0 {
			runtimeNS = max(reported.TotalDurationNS, 0)
		}
	}
	admissionWaitNS := reported.AdmissionWaitNS
	if admissionWaitNS == 0 && telemetry != nil {
		admissionWaitNS = telemetry.AdmissionWaitNS
	}
	return ProviderTiming{AdmissionWaitNS: max(admissionWaitNS, 0), RuntimeNS: runtimeNS, RequestTelemetry: telemetry}
}

func (a Adapter) executeMetered(ctx context.Context, req ExecutionRequest) (ExecutionResult, error) {
	if a.Metered == nil {
		return ExecutionResult{}, &CommandError{Code: "unavailable", Command: a.Provider, ExitCode: -1, Err: errors.New("metered inference client is not configured")}
	}
	images := make([]MeteredImage, 0, len(req.Attachments))
	for _, attachment := range req.Attachments {
		if attachment == nil || attachment.GetInlineBytes() == nil {
			return ExecutionResult{}, errors.New("metered route requires inline image references")
		}
		images = append(images, MeteredImage{Data: base64.StdEncoding.EncodeToString(attachment.GetInlineBytes()), MediaType: attachment.GetMediaType(), SHA256: digestBytes(attachment.GetInlineBytes())})
	}
	var browserSession *MeteredBrowserSession
	if req.BrowserSession != nil {
		browserSession = &MeteredBrowserSession{ReservationID: req.BrowserSession.GetReservationId(), RunID: req.BrowserSession.GetRunId(), SessionID: req.BrowserSession.GetSessionId(), GrantReceipt: req.BrowserSession.GetGrantReceipt()}
	}
	result, err := a.Metered.Run(ctx, MeteredRequest{
		Role: req.Role, GatewayRole: req.GatewayRole, Messages: []MeteredMessage{{Role: "user", Content: req.InputText}},
		ConstraintsJSON: req.SchemaJSON, MaxTokens: int(req.MaxOutputTokens),
		Profile: req.Profile, SpendLimit: req.SpendLimit, Images: images,
		RootOperationID: req.RootOperationID,
		Metadata:        map[string]string{"gateway_root_operation_id": req.RootOperationID},
		BrowserSession:  browserSession,
	})
	if err != nil {
		return ExecutionResult{}, mapCommandError(a.Provider, err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return ExecutionResult{}, fmt.Errorf("encode metered inference result: %w", err)
	}
	return ExecutionResult{OutputText: string(encoded), SpendAuthorization: result.SpendAuthorization, BillingOperationID: result.BillingOperationID}, nil
}

func cleanOpenRouterResponse(output string) (string, *inferencev1.SpendAuthorization, error) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		return "", nil, fmt.Errorf("decode OpenRouter capped response: %w", err)
	}
	authorizationJSON := envelope["vrooli_spend_authorization"]
	if len(authorizationJSON) == 0 {
		return "", nil, errors.New("OpenRouter owner omitted spend authorization evidence")
	}
	spendAuthorization := &inferencev1.SpendAuthorization{}
	if err := json.Unmarshal(authorizationJSON, spendAuthorization); err != nil {
		return "", nil, fmt.Errorf("decode OpenRouter spend authorization: %w", err)
	}
	delete(envelope, "vrooli_spend_authorization")
	clean, err := json.Marshal(envelope)
	if err != nil {
		return "", nil, err
	}
	return string(clean), spendAuthorization, nil
}
