package ai

import (
	"context"
	"errors"
	"log"
	"strings"

	"connectrpc.com/connect"

	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/ai"
	internalai "web-console/internal/ai"
	"web-console/internal/errorcontract"
)

// Deps wires the seams the Connect AI handler needs.
type Deps struct {
	Service Service
	Logger  *log.Logger
}

type connectHandler struct {
	deps Deps
}

// NewConnectHandler constructs the Connect-RPC handler implementing
// AIServiceHandler.
func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

// ErrInvalidBody is the sentinel for malformed/empty request fields. Mapped
// to CodeInvalidArgument.
var ErrInvalidBody = errors.New("invalid request body")

// ErrProviderUnavailable is the sentinel the Service implementation returns
// when no AI provider produced a response. Mapped to CodeUnavailable.
var ErrProviderUnavailable = errors.New("ai provider unavailable")

// ErrUnknownProvider is returned by UpdateConfig when name does not match a
// known provider. Mapped to CodeInvalidArgument.
var ErrUnknownProvider = errors.New("unknown provider")

func (h *connectHandler) Generate(ctx context.Context, req *connect.Request[aiv1.GenerateRequest]) (*connect.Response[aiv1.GenerateResponse], error) {
	ctx = internalai.WithConsumerToken(ctx, consumerAuthorization(ctx, req.Header().Get("Authorization")))
	ctx = internalai.WithPrivacyConsentGrant(ctx, req.Header().Get("X-Vrooli-AI-Consent-Grant"), req.Header().Get("X-Vrooli-AI-Consent-Source"))
	operationID := req.Header().Get("X-Idempotency-Key")
	ctx = internalai.WithRootOperationID(ctx, operationID)
	if req.Header().Get("X-Vrooli-AI-Source") == "vrooli-credits" {
		if !internalai.ValidPaidCommandRoot(operationID) {
			return nil, h.failure("ai.Generate", req.Header().Get("X-Request-ID"), operationID, "invalid_argument", connect.CodeInvalidArgument, "Set X-Idempotency-Key to a valid operation ID for credit-backed generation", false, nil)
		}
		ctx = internalai.WithPaidCommand(ctx)
	}
	prompt := strings.TrimSpace(req.Msg.GetPrompt())
	if prompt == "" {
		return nil, h.failure("ai.Generate", req.Header().Get("X-Request-ID"), operationID, "invalid_argument", connect.CodeInvalidArgument, "Prompt is required", false, nil)
	}
	command, provider, err := h.deps.Service.Generate(ctx, prompt, req.Msg.GetContext())
	if err != nil {
		return nil, h.serviceFailure("ai.Generate", req.Header().Get("X-Request-ID"), operationID, err)
	}
	return connect.NewResponse(&aiv1.GenerateResponse{Command: command, Provider: provider}), nil
}

func (h *connectHandler) Suggest(ctx context.Context, req *connect.Request[aiv1.SuggestRequest]) (*connect.Response[aiv1.SuggestResponse], error) {
	ctx = internalai.WithConsumerToken(ctx, consumerAuthorization(ctx, req.Header().Get("Authorization")))
	ctx = internalai.WithPrivacyConsentGrant(ctx, req.Header().Get("X-Vrooli-AI-Consent-Grant"), req.Header().Get("X-Vrooli-AI-Consent-Source"))
	operationID := req.Header().Get("X-Idempotency-Key")
	ctx = internalai.WithRootOperationID(ctx, operationID)
	if req.Header().Get("X-Vrooli-AI-Source") == "vrooli-credits" {
		if !internalai.ValidPaidCommandRoot(operationID) {
			return nil, h.failure("ai.Suggest", req.Header().Get("X-Request-ID"), operationID, "invalid_argument", connect.CodeInvalidArgument, "Set X-Idempotency-Key to a valid operation ID for credit-backed suggestions", false, nil)
		}
		ctx = internalai.WithPaidCommand(ctx)
	}
	prompt := strings.TrimSpace(req.Msg.GetPrompt())
	if prompt == "" {
		return nil, h.failure("ai.Suggest", req.Header().Get("X-Request-ID"), operationID, "invalid_argument", connect.CodeInvalidArgument, "Prompt is required", false, nil)
	}
	commands, provider, err := h.deps.Service.Suggest(ctx, prompt, req.Msg.GetContext())
	if err != nil {
		return nil, h.serviceFailure("ai.Suggest", req.Header().Get("X-Request-ID"), operationID, err)
	}
	return connect.NewResponse(&aiv1.SuggestResponse{Commands: commands, Provider: provider}), nil
}

func (h *connectHandler) serviceFailure(operation, requestID, operationID string, cause error) *connect.Error {
	switch {
	case errors.Is(cause, internalai.ErrCreditsRequired):
		return h.failure(operation, requestID, operationID, monetization.ErrorCreditsRequired, connect.CodeResourceExhausted, "Credits are required for routed inference", false, cause)
	case errors.Is(cause, internalai.ErrOutcomeUncertain):
		return h.failure(operation, requestID, operationID, "outcome_uncertain", connect.CodeUnavailable, "The AI operation may have completed, but its result was not recovered.", true, cause)
	default:
		return h.failure(operation, requestID, operationID, "ai_provider_unavailable", connect.CodeUnavailable, ErrProviderUnavailable.Error(), false, cause)
	}
}

func (h *connectHandler) failure(operation, requestID, operationID, code string, connectCode connect.Code, message string, retry bool, cause error) *connect.Error {
	if !internalai.ValidPaidCommandRoot(operationID) {
		operationID = ""
	}
	extra := make(map[string]string, 1)
	if code == monetization.ErrorCreditsRequired {
		extra["X-Vrooli-Error-Type"] = code
	}
	return errorcontract.NewConnectError(errorcontract.ConnectFailure{
		Logger: h.deps.Logger, Operation: operation, OperationID: operationID, RequestID: requestID,
		Code: code, ConnectCode: connectCode, Retry: retry, Message: message,
		Cause: cause, Metadata: extra,
	})
}

func consumerAuthorization(ctx context.Context, fallback string) string {
	if token := monetization.AccessTokenFromContext(ctx); token != "" {
		return "Bearer " + token
	}
	return fallback
}

func (h *connectHandler) GetConfig(ctx context.Context, _ *connect.Request[aiv1.GetConfigRequest]) (*connect.Response[aiv1.GetConfigResponse], error) {
	snap := h.deps.Service.GetConfig(ctx)
	return connect.NewResponse(&aiv1.GetConfigResponse{
		Providers: configsToProto(snap.Providers),
		Health:    healthsToProto(snap.Health),
	}), nil
}

func (h *connectHandler) UpdateConfig(ctx context.Context, req *connect.Request[aiv1.UpdateConfigRequest]) (*connect.Response[aiv1.UpdateConfigResponse], error) {
	if strings.TrimSpace(req.Msg.GetName()) == "" {
		return nil, h.failure("ai.UpdateConfig", req.Header().Get("X-Request-ID"), "", "invalid_argument", connect.CodeInvalidArgument, "Provider name is required", false, nil)
	}
	in := UpdateConfigRequest{
		Name:          req.Msg.GetName(),
		Enabled:       req.Msg.GetEnabled(),
		HasEnabled:    req.Msg.GetHasEnabled(),
		Priority:      int(req.Msg.GetPriority()),
		HasPriority:   req.Msg.GetHasPriority(),
		TimeoutSec:    int(req.Msg.GetTimeoutSec()),
		HasTimeoutSec: req.Msg.GetHasTimeoutSec(),
		MaxRetries:    int(req.Msg.GetMaxRetries()),
		HasMaxRetries: req.Msg.GetHasMaxRetries(),
	}
	snap, err := h.deps.Service.UpdateConfig(ctx, in)
	if err != nil {
		if errors.Is(err, ErrUnknownProvider) || errors.Is(err, ErrInvalidBody) {
			return nil, h.failure("ai.UpdateConfig", req.Header().Get("X-Request-ID"), "", "invalid_argument", connect.CodeInvalidArgument, "The provider configuration is invalid", false, err)
		}
		return nil, h.failure("ai.UpdateConfig", req.Header().Get("X-Request-ID"), "", "internal_error", connect.CodeInternal, "AI provider configuration could not be updated", false, err)
	}
	return connect.NewResponse(&aiv1.UpdateConfigResponse{
		Providers: configsToProto(snap.Providers),
		Health:    healthsToProto(snap.Health),
	}), nil
}

func (h *connectHandler) GetHealth(ctx context.Context, _ *connect.Request[aiv1.GetHealthRequest]) (*connect.Response[aiv1.GetHealthResponse], error) {
	return connect.NewResponse(&aiv1.GetHealthResponse{
		Health: healthsToProto(h.deps.Service.GetHealth(ctx)),
	}), nil
}

func configToProto(c ProviderConfig) *aiv1.ProviderConfig {
	return &aiv1.ProviderConfig{
		Name:          c.Name,
		Enabled:       c.Enabled,
		Priority:      int32(c.Priority),
		TimeoutSec:    int32(c.TimeoutSec),
		MaxRetries:    int32(c.MaxRetries),
		KeyConfigured: c.KeyConfigured,
		KeySource:     c.KeySource,
	}
}

func configsToProto(in []ProviderConfig) []*aiv1.ProviderConfig {
	out := make([]*aiv1.ProviderConfig, 0, len(in))
	for _, c := range in {
		out = append(out, configToProto(c))
	}
	return out
}

func healthToProto(h ProviderHealth) *aiv1.ProviderHealth {
	return &aiv1.ProviderHealth{
		Name:         h.Name,
		Available:    h.Available,
		LastCheck:    h.LastCheck,
		LastLatency:  h.LastLatency,
		ErrorCount:   h.ErrorCount,
		SuccessCount: h.SuccessCount,
		ErrorRate:    h.ErrorRate,
	}
}

func healthsToProto(in []ProviderHealth) []*aiv1.ProviderHealth {
	out := make([]*aiv1.ProviderHealth, 0, len(in))
	for _, h := range in {
		out = append(out, healthToProto(h))
	}
	return out
}
