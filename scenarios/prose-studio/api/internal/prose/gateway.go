package prose

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

// localityNames maps the profile-facing locality vocabulary onto the gateway's
// Profile enum. The names are the enum's own, minus the PROFILE_ prefix, so a
// declaration file never has to know the proto spelling.
var localityNames = map[string]sharedv1.Profile{
	"local_only":        sharedv1.Profile_PROFILE_LOCAL_ONLY,
	"local_first":       sharedv1.Profile_PROFILE_LOCAL_FIRST,
	"remote_only":       sharedv1.Profile_PROFILE_REMOTE_ONLY,
	"quality_first":     sharedv1.Profile_PROFILE_QUALITY_FIRST,
	"cheap_first":       sharedv1.Profile_PROFILE_CHEAP_FIRST,
	"privacy_sensitive": sharedv1.Profile_PROFILE_PRIVACY_SENSITIVE,
}

// localityProfile resolves a declared locality. An empty stance keeps the
// historical local-first default; an unrecognised one is a request defect
// rather than a silent fallback, because a profile that asks for remote-only
// and quietly runs locally is the failure this field exists to prevent.
func localityProfile(name string) (sharedv1.Profile, error) {
	trimmed := strings.TrimSpace(strings.ToLower(name))
	if trimmed == "" {
		return sharedv1.Profile_PROFILE_LOCAL_FIRST, nil
	}
	profile, ok := localityNames[trimmed]
	if !ok {
		return sharedv1.Profile_PROFILE_UNSPECIFIED, fmt.Errorf("%w: %q", ErrUnknownLocality, name)
	}
	return profile, nil
}

// transformLocality preserves the original profile stance for newly generated
// candidates. Older persisted candidates did not record locality, so their
// follow-up transform is constrained to local execution rather than gaining a
// remote route from missing provenance.
func transformLocality(name string) string {
	trimmed := strings.TrimSpace(strings.ToLower(name))
	if trimmed == "" {
		return "local_only"
	}
	if _, ok := localityNames[trimmed]; !ok {
		return "local_only"
	}
	return trimmed
}

// samplingControls turns a profile's temperature stance into an explicit
// gateway control. "ignored" and "role_default" send nothing, which the gateway
// reads as "use the role's declared sampling". Any other value must parse as a
// temperature; an unparseable stance is a defect rather than a silent no-op,
// which is what the stance previously was.
func samplingControls(stance string) (*sharedv1.SamplingControls, error) {
	trimmed := strings.TrimSpace(strings.ToLower(stance))
	switch trimmed {
	case "", "ignored", "role_default":
		return nil, nil
	}
	temperature, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is neither a role-default stance nor a temperature", ErrUnknownTemperature, stance)
	}
	return &sharedv1.SamplingControls{Temperature: &temperature}, nil
}

const (
	samplerDirect     = "direct"
	samplerVSStandard = "vs_standard"
	samplerComposite  = "composite"
)

// Gateway is the only inference seam. Production uses HTTPGateway, which
// talks to ai-gateway; tests inject a fake. No vendor SDK or credential is
// present in this package.
type Gateway interface {
	Generate(context.Context, GatewayRequest) ([]GatewayCandidate, error)
}

// EmbeddingGateway is optional so lexical-only test gateways remain tiny while
// production HTTPGateway exposes the gateway-owned semantic tier.
type EmbeddingGateway interface {
	Embed(context.Context, EmbeddingRequest) (EmbeddingResponse, error)
}

type EmbeddingRequest struct {
	Role              string                `json:"role"`
	Texts             []string              `json:"texts"`
	Profile           sharedv1.Profile      `json:"profile"`
	PrivacyClass      sharedv1.PrivacyClass `json:"privacy_class"`
	PrivacyProvenance string                `json:"privacy_provenance"`
}

type EmbeddingResponse struct {
	Vectors    [][]float64 `json:"vectors"`
	Provider   string      `json:"provider"`
	Model      string      `json:"model"`
	Dimension  int         `json:"dimension"`
	CostMicros int64       `json:"cost_micros"`
}

type HTTPGateway struct {
	BaseURL string
	Client  *http.Client
}

type gatewayInferenceError struct {
	code    inferencev1.InferenceErrorCode
	message string
}

func (e *gatewayInferenceError) Error() string {
	return "ai-gateway inference: " + e.message
}

func privateInferenceFailureCode(err error) string {
	var inference *gatewayInferenceError
	switch {
	case errors.As(err, &inference):
		return inference.code.String()
	case errors.Is(err, ErrContextInfeasible):
		return "context_infeasible"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return connect.CodeOf(err).String()
	}
}

func (g HTTPGateway) Generate(ctx context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	if strings.TrimSpace(g.BaseURL) == "" {
		return nil, errors.New("ai-gateway endpoint is not configured")
	}
	if strings.TrimSpace(req.Query) == "" {
		return nil, ErrEmptyQuery
	}
	if strings.TrimSpace(req.PrivacySource) == "" {
		return nil, errors.New("Prose Studio inference requires privacy provenance")
	}
	// The direct strategy is one draft per call by definition, so a k-slot direct
	// set is k governed requests. vs_standard is one request that enumerates the
	// whole set. This keys on the strategy, not the role: the strategy decides
	// how many calls a set costs, and a role is free to serve either.
	if req.Strategy == samplerDirect && req.K > 1 {
		return g.generateDirectSet(ctx, req)
	}
	request, err := req.inferenceRequest()
	if err != nil {
		return nil, err
	}
	resp, err := g.inferenceClient().Run(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, fmt.Errorf("ai-gateway request: %w", err)
	}
	return req.gatewayCandidates(resp.Msg)
}

func (g HTTPGateway) generateDirectSet(ctx context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	out := make([]GatewayCandidate, 0, req.K)
	for i := 0; i < req.K; i++ {
		single := req
		single.K = 1
		candidates, err := g.Generate(ctx, single)
		if err != nil {
			return nil, err
		}
		out = append(out, candidates...)
	}
	return out, nil
}

func (g HTTPGateway) inferenceClient() inferenceconnect.InferenceServiceClient {
	client := g.Client
	if client == nil {
		client = http.DefaultClient
	}
	return inferenceconnect.NewInferenceServiceClient(client, g.BaseURL)
}

func (req GatewayRequest) generationInstruction() (string, error) {
	instruction := req.Instruction
	if len(req.Negative.Pinned) > 0 || len(req.Negative.Rejected) > 0 {
		instruction += "\nDo not repeat these previously reviewed passages. Preserve the request's intent while changing the angle, structure, or assumption:\n"
		for _, text := range append(append([]string{}, req.Negative.Pinned...), req.Negative.Rejected...) {
			if strings.TrimSpace(text) != "" {
				if recordIdentifierPattern.MatchString(text) {
					return "", fmt.Errorf("%w: negative conditioning", ErrPromptContainsIdentifier)
				}
				instruction += "- " + text + "\n"
			}
		}
	}
	return instruction, nil
}

func (req GatewayRequest) inferenceRequest() (*inferencev1.RunRequest, error) {
	schema := gatewaySchema(req)
	instruction, err := req.generationInstruction()
	if err != nil {
		return nil, err
	}
	locality, err := localityProfile(req.Locality)
	if err != nil {
		return nil, err
	}
	privacyClass, err := localityPrivacyClass(req.PrivacyClass)
	if err != nil {
		return nil, err
	}
	sampling, err := samplingControls(req.TemperatureStance)
	if err != nil {
		return nil, err
	}
	// Source carries what the caller asked for; Instruction carries how to write
	// it. Sending the query as Source is what makes the request about anything.
	return &inferencev1.RunRequest{
		Source:            req.Query,
		SchemaJson:        schema,
		Instruction:       instruction,
		Role:              req.Role,
		Profile:           locality,
		PrivacyClass:      privacyClass,
		PrivacyProvenance: req.PrivacySource,
		Sampling:          sampling,
		MaxOutputTokens:   int32(req.MaxOutputTokens),
		CpuOnly:           req.CPUOnly,
	}, nil
}

func (req GatewayRequest) gatewayCandidates(msg *inferencev1.RunResponse) ([]GatewayCandidate, error) {
	if msg.GetError() != nil {
		if msg.GetError().GetCode() == inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_CONTEXT_OVERFLOW {
			return nil, fmt.Errorf("%w: gateway refused the assembled context before provider dispatch: %s", ErrContextInfeasible, msg.GetError().GetMessage())
		}
		return nil, &gatewayInferenceError{code: msg.GetError().GetCode(), message: msg.GetError().GetMessage()}
	}
	texts, ordinals, err := decodeCandidates(req, msg.GetValueJson())
	if err != nil {
		return nil, err
	}
	provider, model := msg.GetProvider(), msg.GetModel()
	var cpuWorker CPUWorkerReceipt
	if req.CPUOnly {
		worker := msg.GetCpuWorker()
		cpuWorker = CPUWorkerReceipt{Model: worker.GetModel(), ArtifactDigestSHA256: worker.GetArtifactDigestSha256(), ObservedAt: worker.GetObservedAt()}
		if !validCPUWorker(cpuWorker, provider, model) || !msg.GetValidated() {
			return nil, errors.New("ai-gateway did not verify CPU-only generation")
		}
	}
	usage := msg.GetUsage()
	settings := msg.GetApplied()
	out := make([]GatewayCandidate, len(texts))
	for i, text := range texts {
		// The gateway reports no model context window today: AppliedSettings
		// carries sampling and output-cap facts only, and no resource policy
		// declares a window. Undeclared is therefore the truth, and a constant
		// invented here would be indistinguishable from a measured one.
		candidate := GatewayCandidate{Text: text, Provider: provider, Model: model, CPUWorker: cpuWorker, HintOrdinal: ordinals[i], ContextWindow: int(msg.GetSpendAuthorization().GetContextWindowTokens())}
		if usage != nil {
			candidate.InputTokens = int(usage.GetInputTokens())
			candidate.OutputTokens = int(usage.GetOutputTokens())
			candidate.CostMicros = usage.GetCostMicros()
		}
		if settings != nil {
			candidate.TemperatureSupport = settings.GetTemperatureSupport().String()
			candidate.Temperature = settings.GetTemperatureSent()
			// The cap the gateway imposed, from the gateway. Echoing the profile's
			// requested cap back as provenance would report the request rather
			// than what happened, which is the one thing provenance must not do.
			candidate.MaxOutputTokensEffective = int(settings.GetMaxOutputTokensEffective())
			candidate.MaxOutputTokensSource = settings.GetMaxOutputTokensSource().String()
		}
		out[i] = candidate
	}
	return out, nil
}

// profilePrivacyClass resolves the channel sensitivity a profile declares.
// Empty keeps the scenario's historical CONFIDENTIAL default; an unknown value
// is a request defect rather than a silent downgrade.
func profilePrivacyClass(profile Profile) (string, error) {
	name := strings.TrimSpace(profile.PrivacyClass)
	if name == "" {
		name = prosePrivacyClass
	}
	if _, err := localityPrivacyClass(name); err != nil {
		return "", err
	}
	return strings.ToUpper(name), nil
}

func localityPrivacyClass(name string) (sharedv1.PrivacyClass, error) {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "PUBLIC":
		return sharedv1.PrivacyClass_PRIVACY_CLASS_PUBLIC, nil
	case "INTERNAL":
		return sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL, nil
	case "CONFIDENTIAL":
		return sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, nil
	case "SECRET":
		return sharedv1.PrivacyClass_PRIVACY_CLASS_SECRET, nil
	default:
		return sharedv1.PrivacyClass_PRIVACY_CLASS_UNSPECIFIED, fmt.Errorf("%w: %q", ErrUnknownPrivacyClass, name)
	}
}

func (g HTTPGateway) Embed(ctx context.Context, req EmbeddingRequest) (EmbeddingResponse, error) {
	if strings.TrimSpace(g.BaseURL) == "" {
		return EmbeddingResponse{}, errors.New("ai-gateway endpoint is not configured")
	}
	if len(req.Texts) == 0 {
		return EmbeddingResponse{}, errors.New("embedding texts are required")
	}
	if err := req.checkPrivacy(); err != nil {
		return EmbeddingResponse{}, err
	}
	connectClient := g.inferenceClient()
	resp, err := connectClient.Embed(ctx, connect.NewRequest(&inferencev1.EmbedRequest{
		Role: req.Role, Texts: req.Texts, Profile: req.Profile,
		PrivacyClass: req.PrivacyClass, PrivacyProvenance: req.PrivacyProvenance,
	}))
	if err != nil {
		return EmbeddingResponse{}, fmt.Errorf("ai-gateway embedding request: %w", err)
	}
	if resp.Msg.GetError() != nil {
		return EmbeddingResponse{}, fmt.Errorf("ai-gateway embedding: %s", resp.Msg.GetError().GetMessage())
	}
	out := EmbeddingResponse{Provider: resp.Msg.GetProvider(), Model: resp.Msg.GetModel(), Dimension: int(resp.Msg.GetDimension()), CostMicros: resp.Msg.GetUsage().GetCostMicros(), Vectors: make([][]float64, 0, len(resp.Msg.GetVectors()))}
	for _, vector := range resp.Msg.GetVectors() {
		if len(vector.GetValues()) != out.Dimension {
			return EmbeddingResponse{}, errors.New("embedding_dimension_mismatch")
		}
		out.Vectors = append(out.Vectors, append([]float64(nil), vector.GetValues()...))
	}
	if len(out.Vectors) != len(req.Texts) {
		return EmbeddingResponse{}, errors.New("embedding_vector_count_mismatch")
	}
	return out, nil
}

func (req EmbeddingRequest) checkPrivacy() error {
	if req.Profile != sharedv1.Profile_PROFILE_LOCAL_ONLY || req.PrivacyClass != sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL || strings.TrimSpace(req.PrivacyProvenance) != prosePrivacySource {
		return errors.New("Prose Studio semantic measurements require a sourced confidential local-only contract")
	}
	return nil
}
