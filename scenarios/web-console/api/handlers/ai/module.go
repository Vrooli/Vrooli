// Package ai is the HTTP-handler home for the AI domain.
// It exposes the generated Connect-RPC AIService (proto schema:
// packages/proto/schemas/web-console/v1/ai).
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/discovery"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"

	aiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/ai/ai_v1connect"

	aidomain "web-console/internal/ai"
	"web-console/internal/errorcontract"
	"web-console/internal/module"
	"web-console/internal/proxyresponse"
)

// ProviderConfig and ProviderHealth re-export the canonical types from
// internal/ai so handler code can keep its short local names.
type (
	ProviderConfig = aidomain.Config
	ProviderHealth = aidomain.Health
)

// Service is the seam the Connect handler depends on. The concrete
// implementation lives in package main (adapts the AI provider chain +
// AIConfigStore to satisfy this interface).
type Service interface {
	Generate(ctx context.Context, prompt, terminalContext string) (command, provider string, err error)
	Suggest(ctx context.Context, prompt, terminalContext string) (commands []string, provider string, err error)
	GetConfig(ctx context.Context) ConfigSnapshot
	UpdateConfig(ctx context.Context, req UpdateConfigRequest) (ConfigSnapshot, error)
	GetHealth(ctx context.Context) []ProviderHealth
}

// ConfigSnapshot bundles current configs and health.
type ConfigSnapshot struct {
	Providers []ProviderConfig
	Health    []ProviderHealth
}

// UpdateConfigRequest carries the provider name plus optional field overrides.
// Each Has* flag indicates whether the paired field should be applied.
type UpdateConfigRequest struct {
	Name string

	Enabled       bool
	HasEnabled    bool
	Priority      int
	HasPriority   bool
	TimeoutSec    int
	HasTimeoutSec bool
	MaxRetries    int
	HasMaxRetries bool
}

// Module wires the AI domain into the API server.
func Module(svc Service, logger *log.Logger) module.Module {
	if logger == nil {
		logger = log.Default()
	}
	connectPath, connectHandler := aiconnect.NewAIServiceHandler(NewConnectHandler(Deps{
		Service: svc,
		Logger:  logger,
	}), connect.WithInterceptors(errorcontract.ConnectFailureInterceptor(logger)))
	return module.Module{
		Name: "ai",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
			r.Handle("/api/v1/ai/generate", restGenerateHandler(svc)).Methods(http.MethodPost)
			r.Handle("/api/v1/ai/privacy-consent", privacyConsentProxy()).Methods(http.MethodGet, http.MethodPost)
			r.Handle("/api/v1/ai/privacy-consent/{id}", privacyConsentProxy()).Methods(http.MethodDelete)
		},
		Endpoints: Endpoints,
	}
}

// privacyConsentProxy keeps browser requests same-origin while Gateway remains
// the shared consent authority. It forwards only the original authentication
// material, which Gateway independently verifies to derive the grant owner.
func privacyConsentProxy() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base, err := discovery.ResolveScenarioURLDefault(r.Context(), "ai-gateway")
		if err != nil {
			errorcontract.WriteRequestFailure(w, r, "ai.privacy_consent", "dependency_unavailable", "AI consent authority is unavailable", true, nil, err)
			return
		}
		url := strings.TrimRight(base, "/") + r.URL.RequestURI()
		request, err := http.NewRequestWithContext(r.Context(), r.Method, url, r.Body)
		if err != nil {
			errorcontract.WriteRequestFailure(w, r, "ai.privacy_consent", "internal_error", "AI consent request could not be prepared", false, nil, err)
			return
		}
		for _, name := range []string{"Authorization", "Cookie", "Content-Type", "X-Request-ID"} {
			for _, value := range r.Header.Values(name) {
				request.Header.Add(name, value)
			}
		}
		response, err := (&http.Client{Timeout: 15 * time.Second}).Do(request)
		if err != nil {
			// Do can fail after the authority has accepted a mutation but before
			// its response reaches us. Only GET is safe to replay without an
			// operation-specific idempotency contract.
			retrySafe := r.Method == http.MethodGet
			errorcontract.WriteRequestFailure(w, r, "ai.privacy_consent", "dependency_unavailable", "AI consent authority is unavailable", retrySafe, nil, err)
			return
		}
		defer response.Body.Close()
		for _, value := range response.Header.Values("Content-Type") {
			w.Header().Add("Content-Type", value)
		}
		w.WriteHeader(response.StatusCode)
		proxyresponse.CopyBody(w, r, response, "ai.privacy_consent", "upstream_failed", proxyresponse.DefaultMaxBodyBytes)
	})
}

type restGenerateRequest struct {
	Prompt  string `json:"prompt"`
	Context string `json:"context"`
}

// restGenerateHandler is the browser-safe REST exception for clients that
// need payment-required semantics. Connect maps resource exhaustion to 429;
// this explicit feature endpoint preserves the paid-surface 402 contract.
func restGenerateHandler(svc Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request, ok := decodeAIRestRequest(w, r, "ai.generate")
		if !ok {
			return
		}
		ctx, root, paidRequest, ok := aiRESTContext(w, r)
		if !ok {
			return
		}
		command, provider, err := svc.Generate(ctx, request.Prompt, request.Context)
		if err != nil {
			if errors.Is(err, aidomain.ErrOutcomeUncertain) {
				writeAIRestError(w, r, "ai.generate", "outcome_uncertain", "The command result is unavailable. Credit usage may remain unresolved.", true, aiOperationDetails(root, paidRequest), err)
				return
			}
			if errors.Is(err, aidomain.ErrCreditsRequired) {
				writeAICreditsRequired(w, r, "ai.generate", err)
				return
			}
			writeAIRestError(w, r, "ai.generate", "ai_provider_unavailable", "AI provider is unavailable", paidRequest, aiOperationDetails(root, paidRequest), err)
			return
		}
		if err := apihttp.WriteJSONResponse(w, http.StatusOK, map[string]string{"command": command, "provider": provider}); err != nil {
			apihttp.ReportAPIResponseWriteFailure(log.Default(), w, apihttp.APIResponseWriteFailure{
				Operation: "ai.generate", RequestID: r.Header.Get("X-Request-ID"), Status: http.StatusOK, Cause: err,
			})
		}
	})
}

func decodeAIRestRequest(w http.ResponseWriter, r *http.Request, operation string) (restGenerateRequest, bool) {
	var request restGenerateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&request); err != nil {
		code, message := "invalid_argument", "Request body is not valid JSON"
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			code, message = "request_too_large", "Request body exceeds the allowed size"
		}
		writeAIRestError(w, r, operation, code, message, false, nil, nil)
		return restGenerateRequest{}, false
	}
	request.Prompt = strings.TrimSpace(request.Prompt)
	if request.Prompt == "" {
		writeAIRestError(w, r, operation, "invalid_argument", "Prompt is required", false, nil, nil)
		return restGenerateRequest{}, false
	}
	return request, true
}

func aiRESTContext(w http.ResponseWriter, r *http.Request) (context.Context, string, bool, bool) {
	ctx := aidomain.WithConsumerToken(r.Context(), r.Header.Get("Authorization"))
	ctx = aidomain.WithPrivacyConsentGrant(ctx, r.Header.Get("X-Vrooli-AI-Consent-Grant"), r.Header.Get("X-Vrooli-AI-Consent-Source"))
	root := r.Header.Get("X-Idempotency-Key")
	paidRequest := r.Header.Get("X-Vrooli-AI-Source") == "vrooli-credits"
	if paidRequest {
		if !aidomain.ValidPaidCommandRoot(root) {
			writeAIRestError(w, r, "ai.generate", "invalid_argument", "Set X-Idempotency-Key to a valid operation ID for credit-backed generation", false, nil, nil)
			return nil, "", false, false
		}
		ctx = aidomain.WithPaidCommand(ctx)
	}
	return aidomain.WithRootOperationID(ctx, root), root, paidRequest, true
}

func writeAICreditsRequired(w http.ResponseWriter, r *http.Request, operation string, cause error) {
	upgradePath, _ := discovery.ResolveExternalURL(r.Context(), "landing-page-business-suite", discovery.ExternalHost(r))
	details := map[string]string{}
	if upgradePath != "" {
		details["upgrade_path"] = upgradePath
	}
	writeAIRestError(w, r, operation, monetization.ErrorCreditsRequired, "Credits are required for routed inference", false, details, cause)
}

func writeAIRestError(w http.ResponseWriter, r *http.Request, operation, code, message string, retry bool, details map[string]string, cause error) {
	errorcontract.WriteRequestFailure(w, r, operation, code, message, retry, details, cause)
}

func aiOperationDetails(operationID string, paidRequest bool) map[string]string {
	if !paidRequest || operationID == "" {
		return nil
	}
	return map[string]string{"operation_id": operationID}
}
