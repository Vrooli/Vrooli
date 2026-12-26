package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/lpbsidentity"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"

	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"google.golang.org/protobuf/proto"
)

const (
	browserPrivacySource = "device_control.browser_prompt_and_owner_context"
	browserStringSchema  = `{"type":"string"}`
)

// gatewayRolePromptClient routes browser AI requests through AI Gateway. The
// request-scoped source preference selects the route; signed session,
// entitlement and Gateway consent checks independently authorize remote work.
type gatewayRolePromptClient struct {
	resolveURL                       func(context.Context) (string, error)
	httpClient                       *http.Client
	resolveCreditCallerAuthorization func(context.Context) (string, error)
}

var defaultCreditCallerAuthorization struct {
	sync.RWMutex
	resolve func(context.Context) (string, error)
}

// SetDefaultGatewayCreditCallerAuthorization installs the process-owned,
// Credential Authority-backed scenario identity used by Gateway clients.
// Missing identity keeps paid inference unavailable while local and own-key
// paths remain independent.
func SetDefaultGatewayCreditCallerAuthorization(resolve func(context.Context) (string, error)) {
	defaultCreditCallerAuthorization.Lock()
	defaultCreditCallerAuthorization.resolve = resolve
	defaultCreditCallerAuthorization.Unlock()
}

func processCreditCallerAuthorization(ctx context.Context) (string, error) {
	defaultCreditCallerAuthorization.RLock()
	resolve := defaultCreditCallerAuthorization.resolve
	defaultCreditCallerAuthorization.RUnlock()
	if resolve == nil {
		return "", errors.New("Device Control credit caller identity is unavailable")
	}
	return resolve(ctx)
}

// GatewayInferenceReceipt is the server-owned metadata needed to reconcile a
// browser prompt with Gateway accounting. Browser-time remains measured by Device Control.
type GatewayInferenceReceipt struct {
	RootOperationID        string                  `json:"rootOperationId"`
	BillingOperationID     string                  `json:"billingOperationId,omitempty"`
	Source                 string                  `json:"source"`
	Provider               string                  `json:"provider,omitempty"`
	Model                  string                  `json:"model,omitempty"`
	ProviderCallsMade      int32                   `json:"providerCallsMade,omitempty"`
	InputTokens            int64                   `json:"inputTokens,string"`
	OutputTokens           int64                   `json:"outputTokens,string"`
	InputTokensProvenance  string                  `json:"inputTokensProvenance,omitempty"`
	OutputTokensProvenance string                  `json:"outputTokensProvenance,omitempty"`
	CostMicros             int64                   `json:"costMicros,string,omitempty"`
	CostProvenance         string                  `json:"costProvenance,omitempty"`
	CreditsCharged         *int64                  `json:"creditsCharged,string,omitempty"`
	AccountingStatus       string                  `json:"accountingStatus,omitempty"`
	Applied                *GatewayAppliedSettings `json:"applied,omitempty"`
}

type GatewayAppliedSettings struct {
	MaxOutputTokensEffective int32    `json:"maxOutputTokensEffective,omitempty"`
	MaxOutputTokensSource    string   `json:"maxOutputTokensSource,omitempty"`
	TemperatureSent          *float64 `json:"temperatureSent,omitempty"`
	TemperatureSupport       string   `json:"temperatureSupport,omitempty"`
}

// GatewayPromptResult keeps content and its Gateway accounting receipt
// together so adapter consumers do not have to reconstruct provenance.
type GatewayPromptResult struct {
	Value   string                  `json:"value"`
	Receipt GatewayInferenceReceipt `json:"receipt"`
}

type gatewayReceiptCollectorContextKey struct{}

// GatewayInferenceReceiptCollector lets a request handler attach the result
// receipt to its own response while existing prompt interfaces stay stable.
type GatewayInferenceReceiptCollector struct {
	mu      sync.Mutex
	receipt *GatewayInferenceReceipt
}

func NewGatewayInferenceReceiptCollector() *GatewayInferenceReceiptCollector {
	return &GatewayInferenceReceiptCollector{}
}

func WithGatewayInferenceReceiptCollector(ctx context.Context, collector *GatewayInferenceReceiptCollector) context.Context {
	return context.WithValue(ctx, gatewayReceiptCollectorContextKey{}, collector)
}

func (c *GatewayInferenceReceiptCollector) Receipt() *GatewayInferenceReceipt {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.receipt == nil {
		return nil
	}
	copy := *c.receipt
	if c.receipt.CreditsCharged != nil {
		credits := *c.receipt.CreditsCharged
		copy.CreditsCharged = &credits
	}
	if c.receipt.Applied != nil {
		applied := *c.receipt.Applied
		if c.receipt.Applied.TemperatureSent != nil {
			temperature := *c.receipt.Applied.TemperatureSent
			applied.TemperatureSent = &temperature
		}
		copy.Applied = &applied
	}
	return &copy
}

func collectGatewayInferenceReceipt(ctx context.Context, receipt GatewayInferenceReceipt) {
	collector, _ := ctx.Value(gatewayReceiptCollectorContextKey{}).(*GatewayInferenceReceiptCollector)
	if collector == nil {
		return
	}
	collector.mu.Lock()
	defer collector.mu.Unlock()
	copy := receipt
	collector.receipt = &copy
}

func newGatewayRolePromptClient() *gatewayRolePromptClient {
	return &gatewayRolePromptClient{
		resolveURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "ai-gateway")
		},
		httpClient:                       &http.Client{Timeout: 90 * time.Second},
		resolveCreditCallerAuthorization: processCreditCallerAuthorization,
	}
}

// NewGatewayRolePromptClient returns the shared Gateway client for browser workflow
// generation and other role-based text operations.
func NewGatewayRolePromptClient() *gatewayRolePromptClient {
	return newGatewayRolePromptClient()
}

// NewGatewayRolePromptClientWithResolver constructs the production Gateway
// client with an explicit endpoint resolver. The default constructor remains
// discovery-backed; this seam also supports controlled local deployments and
// end-to-end tests without changing process-wide discovery state.
func NewGatewayRolePromptClientWithResolver(resolveURL func(context.Context) (string, error), client *http.Client) *gatewayRolePromptClient {
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	return &gatewayRolePromptClient{
		resolveURL:                       resolveURL,
		httpClient:                       client,
		resolveCreditCallerAuthorization: processCreditCallerAuthorization,
	}
}

// ExecutePrompt implements the workflow AIClient contract with the standard
// prose generation role. Structured output requirements are included in the
// caller's prompt and validated by the workflow service.
func (c *gatewayRolePromptClient) ExecutePrompt(ctx context.Context, prompt string) (string, error) {
	return c.ExecutePromptWithRole(ctx, "write.default", prompt)
}

// Model identifies this role-routed client without claiming a concrete model;
// AI Gateway resolves the model per request.
func (c *gatewayRolePromptClient) Model() string {
	return "ai-gateway/write.default"
}

func (c *gatewayRolePromptClient) ExecutePromptWithRole(ctx context.Context, role, prompt string) (string, error) {
	result, err := c.ExecutePromptWithReceipt(ctx, role, prompt)
	if err != nil {
		return "", err
	}
	return result.Value, nil
}

// ExecutePromptWithReceipt returns the same typed inference receipt shape for
// every browser adapter using this Gateway client.
func (c *gatewayRolePromptClient) ExecutePromptWithReceipt(ctx context.Context, role, prompt string) (GatewayPromptResult, error) {
	if strings.TrimSpace(prompt) == "" {
		return GatewayPromptResult{}, errors.New("prompt is required")
	}
	route, err := ResolveGatewayRoute(ctx, "")
	if err != nil {
		return GatewayPromptResult{}, err
	}
	rootOperationID := gatewayRootOperationIDFromContext(ctx)
	if rootOperationID == "" {
		rootOperationID, err = newGatewayRootOperationID()
		if err != nil {
			return GatewayPromptResult{}, fmt.Errorf("create AI Gateway root operation ID: %w", err)
		}
	}
	request := connect.NewRequest(&inferencev1.RunRequest{
		Source:            prompt,
		SchemaJson:        browserStringSchema,
		Instruction:       "Return the requested result as a JSON string. Preserve valid JSON text when the task requests JSON.",
		Role:              strings.TrimSpace(role),
		Profile:           route.Profile,
		PrivacyClass:      sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL,
		PrivacyProvenance: browserPrivacySource,
		MaxOutputTokens:   4096,
		RootOperationId:   rootOperationID,
		BrowserSession:    gatewayBrowserSessionBindingFromContext(ctx),
	})
	response, err := c.run(ctx, route, request)
	if err != nil {
		return GatewayPromptResult{}, err
	}
	var result string
	if err := json.Unmarshal([]byte(response.Msg.GetValueJson()), &result); err != nil {
		return GatewayPromptResult{}, fmt.Errorf("decode AI Gateway string response: %w", err)
	}
	if strings.TrimSpace(result) == "" {
		return GatewayPromptResult{}, errors.New("AI Gateway returned an empty response")
	}
	promptResult := GatewayPromptResult{Value: result, Receipt: gatewayInferenceReceipt(rootOperationID, route.Source, response.Msg)}
	collectGatewayInferenceReceipt(ctx, promptResult.Receipt)
	return promptResult, nil
}

// run owns the transport, credential separation and charge envelope for
// typed browser inference. AI Gateway derives the fingerprint from the actual
// request and the billing authority enforces the provider-cost ceiling.
func (c *gatewayRolePromptClient) run(ctx context.Context, route GatewayRoute, request *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	if c == nil || c.resolveURL == nil {
		return nil, errors.New("AI Gateway is not configured")
	}
	baseURL, err := c.resolveURL(ctx)
	if err != nil || credentialclient.ValidateSubscriptionAuthority(strings.TrimRight(baseURL, "/")) != nil {
		return nil, errors.New("AI Gateway address is unavailable")
	}
	rootOperationID := request.Msg.GetRootOperationId()
	request.Header().Set("X-Vrooli-AI-Source", route.Source)
	if route.Grant != "" {
		request.Header().Set("X-Vrooli-AI-Consent-Grant", route.Grant)
		request.Header().Set("Authorization", "Bearer "+route.AccessToken)
	}
	if route.Source == "vrooli-credits" {
		id, err := uuid.Parse(rootOperationID)
		if err != nil || id == uuid.Nil || id.String() != rootOperationID || route.MaxCostMicros <= 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("credit inference requires a UUID operation and an explicit positive cost limit"))
		}
		request.Msg.SpendLimit = &inferencev1.SpendLimit{MaxCostMicros: route.MaxCostMicros, OperationId: rootOperationID, FundingRoute: "vrooli_credits"}
		request.Msg.MaxProviderCalls = 1
		if c.resolveCreditCallerAuthorization == nil {
			return nil, errors.New("Device Control credit caller identity is unavailable")
		}
		callerToken, err := c.resolveCreditCallerAuthorization(ctx)
		if err != nil || strings.TrimSpace(callerToken) == "" {
			return nil, errors.New("Device Control credit caller identity is unavailable")
		}
		request.Header().Set(lpbsidentity.CreditCallerAuthorizationHeader, "Bearer "+strings.TrimSpace(callerToken))
	}
	client := c.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	transport := *client
	transport.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := inferenceconnect.NewInferenceServiceClient(&transport, strings.TrimRight(baseURL, "/")).Run(ctx, request)
	if err != nil {
		code := connect.CodeOf(err)
		if code == connect.CodeUnknown {
			code = connect.CodeUnavailable
		}
		gatewayConnectErr := connect.NewError(code, fmt.Errorf("AI Gateway transport failed; if the request may have reached a hosted provider, reuse root_operation_id=%s before retrying: %w", rootOperationID, err))
		gatewayConnectErr.Meta().Set("X-Vrooli-Root-Operation-ID", rootOperationID)
		return nil, gatewayConnectErr
	}
	if gatewayErr := response.Msg.GetError(); gatewayErr != nil {
		message := gatewayErr.GetMessage()
		if gatewayErr.GetCode() == inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN {
			message = fmt.Sprintf("%s; root_operation_id=%s", message, rootOperationID)
		}
		gatewayConnectErr := connect.NewError(gatewayConnectCode(gatewayErr.GetCode()), errors.New(message))
		gatewayConnectErr.Meta().Set("X-Vrooli-AI-Gateway-Error-Code", gatewayErr.GetCode().String())
		if gatewayErr.GetCode() == inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE {
			// Source is routing context, not authority. Returning it with a
			// pre-dispatch refusal lets the existing UI explain the right next
			// configuration step without probing another route or spending.
			gatewayConnectErr.Meta().Set("X-Vrooli-AI-Source", route.Source)
		} else {
			gatewayConnectErr.Meta().Set("X-Vrooli-Root-Operation-ID", rootOperationID)
		}
		return nil, gatewayConnectErr
	}
	return response, nil
}

func gatewayInferenceReceipt(rootOperationID, source string, response *inferencev1.RunResponse) GatewayInferenceReceipt {
	receipt := GatewayInferenceReceipt{RootOperationID: rootOperationID, Source: source}
	if response == nil {
		return receipt
	}
	receipt.Provider = response.GetProvider()
	receipt.BillingOperationID = response.GetBillingOperationId()
	receipt.Model = response.GetModel()
	receipt.ProviderCallsMade = response.GetProviderCallsMade()
	if usage := response.GetUsage(); usage != nil {
		receipt.InputTokens = usage.GetInputTokens()
		receipt.OutputTokens = usage.GetOutputTokens()
		receipt.CostMicros = usage.GetCostMicros()
		receipt.InputTokensProvenance = usage.GetInputTokensProvenance().String()
		receipt.OutputTokensProvenance = usage.GetOutputTokensProvenance().String()
		receipt.CostProvenance = usage.GetCostProvenance().String()
		if usage.CreditsCharged != nil {
			credits := usage.GetCreditsCharged()
			receipt.CreditsCharged = &credits
		}
		receipt.AccountingStatus = usage.GetAccountingStatus()
	}
	if applied := response.GetApplied(); applied != nil {
		receipt.Applied = &GatewayAppliedSettings{
			MaxOutputTokensEffective: applied.GetMaxOutputTokensEffective(),
			MaxOutputTokensSource:    applied.GetMaxOutputTokensSource().String(),
			TemperatureSupport:       applied.GetTemperatureSupport().String(),
		}
		if applied.TemperatureSent != nil {
			v := applied.GetTemperatureSent()
			receipt.Applied.TemperatureSent = &v
		}
	}
	return receipt
}

type gatewayRootOperationIDKey struct{}

type gatewayBrowserSessionBindingKey struct{}

// WithGatewayBrowserSessionBinding carries a binding resolved by a browser owner
// from the active run/grant/session. It is correlation input only; Gateway
// and LPBS still validate authority and reservation identity independently.
func WithGatewayBrowserSessionBinding(ctx context.Context, binding *inferencev1.BrowserSessionBinding) context.Context {
	if binding == nil {
		return ctx
	}
	return context.WithValue(ctx, gatewayBrowserSessionBindingKey{}, proto.Clone(binding).(*inferencev1.BrowserSessionBinding))
}

func gatewayBrowserSessionBindingFromContext(ctx context.Context) *inferencev1.BrowserSessionBinding {
	binding, _ := ctx.Value(gatewayBrowserSessionBindingKey{}).(*inferencev1.BrowserSessionBinding)
	if binding == nil {
		return nil
	}
	return proto.Clone(binding).(*inferencev1.BrowserSessionBinding)
}

// WithGatewayRootOperationID attaches a caller-generated idempotency ID for a
// hosted Gateway operation. It is a recovery key, never an authorization token.
func WithGatewayRootOperationID(ctx context.Context, operationID string) context.Context {
	return context.WithValue(ctx, gatewayRootOperationIDKey{}, strings.TrimSpace(operationID))
}

func gatewayRootOperationIDFromContext(ctx context.Context) string {
	operationID, _ := ctx.Value(gatewayRootOperationIDKey{}).(string)
	return strings.TrimSpace(operationID)
}

func newGatewayRootOperationID() (string, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

func gatewayConnectCode(code inferencev1.InferenceErrorCode) connect.Code {
	switch code {
	case inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST,
		inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNSUPPORTED_SCHEMA,
		inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_VALIDATION_FAILED:
		return connect.CodeInvalidArgument
	case inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNSUPPORTED_SAMPLING:
		return connect.CodeFailedPrecondition
	case inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE:
		return connect.CodeFailedPrecondition
	case inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_CONTEXT_OVERFLOW:
		return connect.CodeResourceExhausted
	case inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE,
		inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_PROVIDER_FAILED,
		inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN:
		return connect.CodeUnavailable
	default:
		return connect.CodeInternal
	}
}

var _ interface {
	ExecutePromptWithRole(context.Context, string, string) (string, error)
} = (*gatewayRolePromptClient)(nil)

var _ interface {
	ExecutePrompt(context.Context, string) (string, error)
	Model() string
} = (*gatewayRolePromptClient)(nil)
