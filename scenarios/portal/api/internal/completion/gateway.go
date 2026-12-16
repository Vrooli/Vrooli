package completion

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	routing "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/routing/routing_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"portal/internal/integrations/openrouter"
)

var (
	ErrGatewayUnavailable = errors.New("AI Gateway could not complete this request. Check the selected route or choose another model.")
	ErrGatewayInput       = errors.New("AI Gateway chat currently accepts text only. For web search or images, choose a compatible model.")
	ErrGatewayModel       = errors.New("Unknown AI Gateway chat route. Choose a model.")
)

type gatewayReply struct {
	text, provider, model string
	usage                 openrouter.Usage
}

func isGatewayModel(model string) bool { return strings.HasPrefix(strings.ToLower(model), "gateway/") }

func gatewayRequest(req openrouter.CompletionRequest) (*routing.ExecuteRouteRequest, error) {
	var profile shared.Profile
	privacy := shared.PrivacyClass_PRIVACY_CLASS_INTERNAL
	switch req.Model {
	case "gateway/local":
		profile = shared.Profile_PROFILE_LOCAL_ONLY
		privacy = shared.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL
	case "gateway/auto":
		profile = shared.Profile_PROFILE_LOCAL_FIRST
	case "gateway/cloud":
		profile = shared.Profile_PROFILE_REMOTE_ONLY
	default:
		return nil, ErrGatewayModel
	}
	if len(req.Plugins) > 0 {
		return nil, ErrGatewayInput
	}
	for _, m := range req.Messages {
		if len(m.Images) > 0 {
			return nil, ErrGatewayInput
		}
	}
	// ExecuteRoute takes one text input. Encode turns separately so a quote or
	// newline in dictated text cannot change the transcript's role boundaries.
	turns, err := json.Marshal(req.Messages)
	if err != nil {
		return nil, ErrGatewayInput
	}
	return &routing.ExecuteRouteRequest{
		Request:   &shared.GatewayRequest{Kind: shared.RequestKind_REQUEST_KIND_TEXT_GENERATION, Role: "chat.default", Profile: profile, PrivacyClass: privacy, PrivacyProvenance: "portal.user_chat", Scenario: "portal", Operation: "chat", TimeoutMs: 90000, MaxOutputTokens: 768},
		InputText: "Answer the last user turn in this JSON conversation. Follow the system guidance. Return only your assistant reply, without a JSON wrapper.\n" + string(turns),
	}, nil
}

func gatewayCompletion(ctx context.Context, req openrouter.CompletionRequest) (gatewayReply, error) {
	request, err := gatewayRequest(req)
	if err != nil {
		return gatewayReply{}, err
	}
	resolveCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	url, err := discovery.ResolveScenarioURL(resolveCtx, "ai-gateway", "API_PORT")
	cancel()
	if err != nil {
		return gatewayReply{}, ErrGatewayUnavailable
	}
	client := rpc.NewRoutingServiceClient(&http.Client{Timeout: 95 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, url)
	response, err := client.ExecuteRoute(ctx, connect.NewRequest(request))
	if err != nil {
		if ctx.Err() != nil {
			return gatewayReply{}, ctx.Err()
		}
		return gatewayReply{}, ErrGatewayUnavailable
	}
	return readGatewayReply(request.Request.Profile, response.Msg)
}

func readGatewayReply(profile shared.Profile, msg *routing.ExecuteRouteResponse) (gatewayReply, error) {
	ev := msg.GetEvidence()
	if !msg.GetValid() || ev.GetStatus() != "succeeded" || ev.GetSelectedProvider() == "" ||
		(profile == shared.Profile_PROFILE_LOCAL_ONLY && ev.GetSelectedLocality() != "local") ||
		(profile == shared.Profile_PROFILE_REMOTE_ONLY && ev.GetSelectedLocality() != "remote") {
		return gatewayReply{}, ErrGatewayUnavailable
	}
	reply := gatewayReply{provider: ev.GetSelectedProvider(), model: ev.GetSelectedModel(), text: strings.TrimSpace(msg.GetOutputText())}
	// The owner returns provider-native envelopes as well as plain text.
	var body struct {
		Response *string         `json:"response"`
		Done     *bool           `json:"done"`
		Prompt   int64           `json:"prompt_eval_count"`
		Output   int64           `json:"eval_count"`
		Error    json.RawMessage `json:"error"`
		Choices  []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt int64 `json:"prompt_tokens"`
			Output int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	in, out := ev.GetInputTokens(), ev.GetOutputTokens()
	if strings.HasPrefix(reply.text, "{") {
		if json.Unmarshal([]byte(reply.text), &body) != nil || len(body.Error) != 0 || body.Done != nil && !*body.Done {
			return gatewayReply{}, ErrGatewayUnavailable
		}
		switch {
		case body.Response != nil:
			reply.text = *body.Response
		case len(body.Choices) > 0:
			reply.text = body.Choices[0].Message.Content
			body.Prompt, body.Output = body.Usage.Prompt, body.Usage.Output
		default:
			return gatewayReply{}, ErrGatewayUnavailable
		}
		if in == 0 {
			in = body.Prompt
		}
		if out == 0 {
			out = body.Output
		}
	}
	if strings.TrimSpace(reply.text) == "" || in < 0 || out < 0 || in > math.MaxInt32 || out > math.MaxInt32-in {
		return gatewayReply{}, ErrGatewayUnavailable
	}
	reply.usage = openrouter.Usage{PromptTokens: int32(in), CompletionTokens: int32(out), TotalTokens: int32(in + out)}
	return reply, nil
}
