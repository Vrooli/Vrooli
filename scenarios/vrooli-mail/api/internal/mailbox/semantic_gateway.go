package mailbox

import (
	"context"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type GatewayEmbeddingClient interface {
	Embed(context.Context, *connect.Request[inferencev1.EmbedRequest]) (*connect.Response[inferencev1.EmbedResponse], error)
}

// GatewaySemanticEmbedder uses one typed, local-only batch. It does not log
// inputs, vectors, or provider errors. The caller supplies a trusted client.
type GatewaySemanticEmbedder struct {
	Client     GatewayEmbeddingClient
	ResolveURL func(context.Context) (string, error)
	HTTPClient *http.Client
}

// NewGatewaySemanticEmbedder resolves the local gateway lazily; absence never
// prevents Mail from starting and a failed request never falls back remotely.
func NewGatewaySemanticEmbedder() GatewaySemanticEmbedder {
	return GatewaySemanticEmbedder{ResolveURL: func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "ai-gateway")
	}}
}
func (g GatewaySemanticEmbedder) client(ctx context.Context) (GatewayEmbeddingClient, error) {
	if g.Client != nil {
		return g.Client, nil
	}
	if g.ResolveURL == nil {
		return nil, ErrSemanticUnavailable
	}
	base, err := g.ResolveURL(ctx)
	if err != nil {
		return nil, ErrSemanticUnavailable
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Port() == "" {
		return nil, ErrSemanticUnavailable
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, ErrSemanticUnavailable
	}
	client := g.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	isolated := *client
	isolated.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	isolated.Transport = provenance.ForwardingTransport{Base: client.Transport}
	return inferenceconnect.NewInferenceServiceClient(&isolated, strings.TrimRight(u.String(), "/")), nil
}

func (g GatewaySemanticEmbedder) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	if database.IsTestMode(ctx) || len(texts) < 1 || len(texts) > 21 {
		return nil, ErrSemanticUnavailable
	}
	total := 0
	for _, text := range texts {
		if strings.TrimSpace(text) == "" || !utf8.ValidString(text) || len(text) > 16384 {
			return nil, ErrSemanticUnavailable
		}
		total += len(text)
	}
	if total > 256<<10 {
		return nil, ErrSemanticUnavailable
	}
	client, err := g.client(ctx)
	if err != nil {
		return nil, ErrSemanticUnavailable
	}
	response, err := client.Embed(ctx, connect.NewRequest(&inferencev1.EmbedRequest{Texts: append([]string(nil), texts...), Role: "embedding.default", Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, PrivacyClass: sharedv1.PrivacyClass_PRIVACY_CLASS_SECRET, PrivacyProvenance: "vrooli-mail.captured-message-search"}))
	if err != nil || response == nil || response.Msg == nil || response.Msg.GetError() != nil {
		return nil, ErrSemanticUnavailable
	}
	msg := response.Msg
	dim := int(msg.GetDimension())
	if strings.TrimSpace(msg.GetModel()) == "" || dim < 1 || dim > 65536 || len(msg.GetVectors()) != len(texts) {
		return nil, ErrSemanticUnavailable
	}
	vectors := make([][]float64, 0, len(texts))
	for _, v := range msg.GetVectors() {
		values := v.GetValues()
		if len(values) != dim {
			return nil, ErrSemanticUnavailable
		}
		var norm float64
		for _, x := range values {
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, ErrSemanticUnavailable
			}
			norm += x * x
		}
		if norm == 0 || math.IsInf(norm, 0) {
			return nil, ErrSemanticUnavailable
		}
		vectors = append(vectors, append([]float64(nil), values...))
	}
	return vectors, nil
}
