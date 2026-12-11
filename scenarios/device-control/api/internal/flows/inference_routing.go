package flows

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/cli-core/cliutil"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

const (
	InferenceSourceLocal        = "local"
	InferenceSourceOwnKey       = "own-key"
	InferenceSourceVrooliCredit = "vrooli-credits"
)

// InferenceRouting carries caller-selected funding and caller-supplied Gateway
// credentials only for the duration of an agent run. The Gateway remains
// responsible for authenticating the principal, checking consent, and
// selecting an eligible provider route.
type InferenceRouting struct {
	Source                    string
	Authorization             string
	ConsentGrant              string
	CreditCallerAuthorization string
	AgentManagerIdentityToken string
	AgentOperationToken       string
	ProgramRuntimeSessionID   string
	ProgramRuntimeProgramID   string
	MaxSpendMicros            int64
	MaxInferenceCalls         int
}

type inferenceRoutingKey struct{}

func WithInferenceRouting(ctx context.Context, routing InferenceRouting) (context.Context, error) {
	source := strings.ToLower(strings.TrimSpace(routing.Source))
	if source == "" {
		source = InferenceSourceLocal
	}
	switch source {
	case InferenceSourceLocal:
		routing.Authorization = ""
		routing.ConsentGrant = ""
	case InferenceSourceOwnKey, InferenceSourceVrooliCredit:
		if routing.AgentManagerIdentityToken != "" {
			if !validRunBoundAgentCredential(routing) {
				return nil, fmt.Errorf("run-bound remote inference proof is incomplete")
			}
			routing.Authorization, routing.ConsentGrant = "", ""
			if source == InferenceSourceVrooliCredit && strings.TrimSpace(routing.CreditCallerAuthorization) == "" {
				return nil, fmt.Errorf("run-bound Vrooli-credit inference requires an LPBS caller identity")
			}
		} else {
			authorization := strings.TrimSpace(routing.Authorization)
			fields := strings.Fields(authorization)
			if len(fields) != 2 || !strings.EqualFold(fields[0], "Bearer") || len(authorization) > 16*1024 || strings.ContainsAny(authorization, "\r\n") {
				return nil, fmt.Errorf("remote inference source requires a valid caller bearer token")
			}
			routing.Authorization = "Bearer " + fields[1]
			routing.ConsentGrant = strings.TrimSpace(routing.ConsentGrant)
			if routing.ConsentGrant == "" || len(routing.ConsentGrant) > 512 || strings.ContainsAny(routing.ConsentGrant, "\r\n") {
				return nil, fmt.Errorf("remote inference source requires a source-scoped privacy consent receipt")
			}
		}
	default:
		return nil, fmt.Errorf("unsupported inference source %q", source)
	}
	routing.Source = source
	if source == InferenceSourceVrooliCredit && (routing.MaxSpendMicros <= 0 || routing.MaxInferenceCalls <= 0 || routing.MaxSpendMicros/int64(routing.MaxInferenceCalls) <= 0) {
		return nil, fmt.Errorf("Vrooli-credit inference requires a positive spend ceiling divided across bounded inference calls")
	}
	routing.CreditCallerAuthorization = strings.TrimSpace(routing.CreditCallerAuthorization)
	if source != InferenceSourceVrooliCredit {
		routing.CreditCallerAuthorization = ""
	} else if strings.ContainsAny(routing.CreditCallerAuthorization, " \t\r\n") || len(routing.CreditCallerAuthorization) > 16*1024 {
		return nil, fmt.Errorf("Vrooli-credit inference caller identity is invalid")
	}
	return context.WithValue(ctx, inferenceRoutingKey{}, routing), nil
}

func validRunBoundAgentCredential(r InferenceRouting) bool {
	return len(r.AgentManagerIdentityToken) <= 16*1024 && !strings.ContainsAny(r.AgentManagerIdentityToken, "\r\n,") &&
		strings.TrimSpace(r.AgentOperationToken) != "" && len(r.AgentOperationToken) <= 16*1024 && !strings.ContainsAny(r.AgentOperationToken, "\r\n,") &&
		validRunBoundInvocationID(r.ProgramRuntimeSessionID) && validRunBoundInvocationID(r.ProgramRuntimeProgramID) && r.MaxSpendMicros > 0 &&
		!cliutil.IsWorkspaceTargetCredential(r.AgentManagerIdentityToken)
}

func validRunBoundInvocationID(value string) bool {
	return value != "" && len(value) <= 256 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\r\n")
}

func inferenceRoutingFromContext(ctx context.Context) InferenceRouting {
	if routing, ok := ctx.Value(inferenceRoutingKey{}).(InferenceRouting); ok {
		return routing
	}
	return InferenceRouting{Source: InferenceSourceLocal}
}

// InferenceSourceFromContext reports the selected, non-secret source for run
// evidence. Missing routing remains the conservative local source.
func InferenceSourceFromContext(ctx context.Context) string {
	return inferenceRoutingFromContext(ctx).Source
}

func UsesAgentManagerRunInference(ctx context.Context) bool {
	return inferenceRoutingFromContext(ctx).AgentManagerIdentityToken != ""
}

func inferenceProfile(ctx context.Context) sharedv1.Profile {
	if inferenceRoutingFromContext(ctx).Source == InferenceSourceLocal {
		return sharedv1.Profile_PROFILE_LOCAL_ONLY
	}
	return sharedv1.Profile_PROFILE_REMOTE_ONLY
}

func applyInferenceRouting[T any](ctx context.Context, req *connect.Request[T]) {
	routing := inferenceRoutingFromContext(ctx)
	req.Header().Del("Authorization")
	req.Header().Del("X-Vrooli-AI-Consent-Grant")
	req.Header().Del("X-Vrooli-AI-Source")
	req.Header().Del(lpbsidentity.CreditCallerAuthorizationHeader)
	req.Header().Set("X-Vrooli-AI-Source", routing.Source)
	if routing.Authorization != "" {
		req.Header().Set("Authorization", routing.Authorization)
	}
	if routing.ConsentGrant != "" {
		req.Header().Set("X-Vrooli-AI-Consent-Grant", routing.ConsentGrant)
	}
	if routing.Source == InferenceSourceVrooliCredit && routing.CreditCallerAuthorization != "" {
		req.Header().Set(lpbsidentity.CreditCallerAuthorizationHeader, "Bearer "+routing.CreditCallerAuthorization)
	}
	if routing.AgentManagerIdentityToken != "" {
		req.Header().Del(cliutil.HeaderAgentIdentityToken)
		req.Header().Del(cliutil.HeaderWorkspaceTargetCredential)
		req.Header().Del(cliutil.HeaderAgentOperationToken)
		req.Header().Del("X-Vrooli-Program-Runtime-Session-ID")
		req.Header().Del("X-Vrooli-Program-Runtime-Program-ID")
		req.Header().Set(cliutil.HeaderAgentIdentityToken, routing.AgentManagerIdentityToken)
		req.Header().Set(cliutil.HeaderAgentOperationToken, routing.AgentOperationToken)
		req.Header().Set("X-Vrooli-Program-Runtime-Session-ID", routing.ProgramRuntimeSessionID)
		req.Header().Set("X-Vrooli-Program-Runtime-Program-ID", routing.ProgramRuntimeProgramID)
	}
	if req.Msg != nil {
		perCallSpendLimit := runBoundPerCallSpendLimit(routing.MaxSpendMicros, routing.MaxInferenceCalls)
		switch msg := any(req.Msg).(type) {
		case *inferencev1.RunRequest:
			msg.Profile = inferenceProfile(ctx)
			if (routing.Source == InferenceSourceVrooliCredit || routing.AgentManagerIdentityToken != "") && strings.TrimSpace(msg.GetRootOperationId()) == "" {
				msg.RootOperationId = uuid.NewString()
			}
			if routing.Source == InferenceSourceVrooliCredit {
				limit := &inferencev1.SpendLimit{
					MaxCostMicros: routing.MaxSpendMicros / int64(routing.MaxInferenceCalls),
					OperationId:   msg.GetRootOperationId(), FundingRoute: "vrooli_credits",
				}
				for _, attachment := range msg.GetAttachments() {
					if attachment == nil || attachment.GetModality() != sharedv1.Modality_MODALITY_IMAGE || attachment.GetInlineBytes() == nil {
						continue
					}
					digest := sha256.Sum256(attachment.GetInlineBytes())
					limit.ReferenceSha256 = append(limit.ReferenceSha256, hex.EncodeToString(digest[:]))
				}
				limit.ImageCount = int32(len(limit.ReferenceSha256))
				msg.SpendLimit = limit
			}
			if routing.AgentManagerIdentityToken != "" && routing.Source != InferenceSourceVrooliCredit {
				msg.SpendLimit = &inferencev1.SpendLimit{MaxCostMicros: perCallSpendLimit, FundingRoute: "byok"}
			}
		case *inferencev1.DecideRequest:
			msg.Profile = inferenceProfile(ctx)
			if routing.AgentManagerIdentityToken != "" && strings.TrimSpace(msg.GetRootOperationId()) == "" {
				msg.RootOperationId = uuid.NewString()
			}
			if routing.AgentManagerIdentityToken != "" && routing.Source != InferenceSourceVrooliCredit {
				msg.SpendLimit = &inferencev1.SpendLimit{MaxCostMicros: perCallSpendLimit, FundingRoute: "byok"}
			}
		}
	}
}

func runBoundPerCallSpendLimit(totalMicros int64, maxCalls int) int64 {
	if totalMicros <= 0 {
		return 0
	}
	if maxCalls <= 0 {
		maxCalls = 1
	}
	perCall := totalMicros / int64(maxCalls)
	if totalMicros%int64(maxCalls) != 0 {
		perCall++
	}
	if perCall < 1 {
		return 1
	}
	return perCall
}
