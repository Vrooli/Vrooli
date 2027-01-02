package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"connectrpc.com/connect"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

const analysisInstruction = `You are reviewing one failed browser run. The input gives a user-selected issue category, observed action, one-based step, recorded steps, total elapsed time and response language (locale). A zero step means the failure could not be tied to an action. Give one tentative explanation and one to three short, concrete checks a developer can perform. Refer to the supplied facts only. Never claim to have seen the page. Do not suggest submitting a form, running code, disabling security or sharing credentials. Plain text only. Respond in the requested language.`
const analysisSchema = `{"type":"object","properties":{"hypothesis":{"type":"string"},"checks":{"type":"array","items":{"type":"string"}}},"required":["hypothesis","checks"],"additionalProperties":false}`

type suggestion struct {
	Hypothesis string   `json:"hypothesis"`
	Checks     []string `json:"checks"`
}

type analysisResult struct {
	suggestion
	Source    string `json:"source"`
	Model     string `json:"model,omitempty"`
	Operation string `json:"operation_id"`
	Cost      *int64 `json:"cost_micros,omitempty"`
	Credits   *int64 `json:"credits_charged,omitempty"`
}

func (a RunAnalysis) request(ctx context.Context, key string, route GatewayRoute, facts analysisFacts) (int, any) {
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	source, _ := json.Marshal(facts)
	request := connect.NewRequest(&inferencev1.RunRequest{
		Role: analysisRole, Source: string(source), Instruction: analysisInstruction, SchemaJson: analysisSchema,
		Profile: route.Profile, RootOperationId: key, MaxOutputTokens: analysisTokens, MaxProviderCalls: 1,
		PrivacyClass:      sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL,
		PrivacyProvenance: "device_control.reviewed_execution_summary",
	})
	response, err := a.Gateway.run(ctx, route, request)
	refused := map[string]string{"reason": "unavailable"}
	uncertain := map[string]string{"reason": "outcome_unknown", "operation_id": key}
	if err != nil {
		var rpc *connect.Error
		if errors.As(err, &rpc) {
			switch rpc.Code() {
			case connect.CodePermissionDenied, connect.CodeUnauthenticated:
				return 403, map[string]string{"reason": "access_denied"}
			}
			if rpc.Meta().Get("X-Vrooli-AI-Gateway-Error-Code") == inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE.String() {
				return 503, refused
			}
			if route.Source != "local" && rpc.Meta().Get("X-Vrooli-Root-Operation-ID") != "" {
				return 502, uncertain
			}
		}
		return 503, refused
	}
	msg := response.Msg
	result := analysisResult{Source: route.Source, Operation: key}
	if route.Source == "vrooli-credits" {
		permit := msg.GetSpendAuthorization()
		if permit.GetStatus() != "authorized" || permit.GetAuthorizationId() == "" || permit.GetOperationId() != key ||
			permit.GetFundingRoute() != "vrooli_credits" || permit.GetMaxCostMicros() != route.MaxCostMicros ||
			permit.GetOutputTokensBound() != analysisTokens || permit.GetModel() != msg.GetModel() {
			return 502, uncertain
		}
		if usage := msg.GetUsage(); usage != nil {
			if usage.GetCostMicros() > route.MaxCostMicros || usage.GetCostMicros() < 0 || usage.GetCreditsCharged() < 0 {
				return 502, uncertain
			}
			if usage.GetCostProvenance() == inferencev1.UsageProvenance_USAGE_PROVENANCE_PROVIDER_REPORTED {
				amount := usage.GetCostMicros()
				result.Cost = &amount
			}
			result.Credits = usage.CreditsCharged
		}
	}
	if !msg.GetValidated() || msg.GetProviderCallsMade() > 1 || !result.suggestion.decode(msg.GetValueJson()) {
		if route.Source != "local" {
			return 502, uncertain
		}
		return 503, refused
	}
	if plain(msg.GetModel(), 128) {
		result.Model = msg.GetModel()
	}
	return 200, result
}

func plain(value string, maxRunes int) bool {
	return strings.TrimSpace(value) != "" && utf8.RuneCountInString(value) <= maxRunes &&
		strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control) }) < 0 &&
		!strings.ContainsAny(value, "<>\x60") && !strings.Contains(value, "://")
}

func (s *suggestion) decode(raw string) bool {
	if len(raw) > 8192 || json.Unmarshal([]byte(raw), s) != nil || !plain(s.Hypothesis, 480) || len(s.Checks) < 1 || len(s.Checks) > 3 {
		return false
	}
	for _, check := range s.Checks {
		if !plain(check, 260) {
			return false
		}
	}
	return true
}
