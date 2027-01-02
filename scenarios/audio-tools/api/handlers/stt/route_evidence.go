package stt

import (
	"context"
	"errors"

	"audio-tools/internal/evidence"
	"connectrpc.com/connect"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// GetRouteEvidence previews the current host decision. Only serving may
// record fallback events. Keep take IDs and raw evaluation details private.
func (h *connectHandler) GetRouteEvidence(ctx context.Context, _ *connect.Request[sttv1.GetRouteEvidenceRequest]) (*connect.Response[sttv1.GetRouteEvidenceResponse], error) {
	router := h.deps.EvidenceRouter
	if router == nil || router.Store == nil || router.Rule.ID == "" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("route evidence unavailable"))
	}
	choice, err := evidence.Select(ctx, router.Store, router.Rule, evidence.ChoiceRequest{
		Job: evidence.JobDictate, Platform: evidenceHostPlatform(), Condition: h.dictationCondition(), WriteFallback: false,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("route evidence lookup failed"))
	}
	out := &sttv1.GetRouteEvidenceResponse{Job: string(choice.Job), Platform: choice.Platform, Condition: choice.Condition, RuleSha256: choice.RuleSHA256, RouteId: choice.RouteID, Degraded: choice.Degraded, Fallback: choice.Fallback}
	for _, c := range choice.Candidates {
		if c.Eligible {
			out.EligibleRouteIds = append(out.EligibleRouteIds, c.RouteID)
		}
	}
	if len(out.EligibleRouteIds) > 128 {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("route inventory exceeds limit"))
	}
	return connect.NewResponse(out), nil
}
