package stt

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	"audio-tools/internal/catalog"
	"audio-tools/internal/evidence"
	"audio-tools/internal/stt/chain"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

// evidenceRouteDecision is the request-path trace of one evidence selection.
// It is attached to every automatic dictation response so a fallback is never
// silent: the rule, chosen route, degraded state and reason travel with the
// reply.
type evidenceRouteDecision struct {
	Present        bool
	Job            string
	Platform       string
	Condition      string
	RuleID         string
	RuleSHA256     string
	ChoiceRoute    string
	ChoiceDegraded bool
	ServedRoute    string
	BaseModel      string
	PostProcessor  string
	Transforms     []string
	Applied        bool
	Degraded       bool
	Reason         string
	Summary        string
	postPlan       *evidence.ServingRouteContract
}

// evidenceHostPlatform is the evidence platform key for this host.
func evidenceHostPlatform() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}

// The automatic batch cell describes the local baseline engine. A host
// device node cannot tell us which backend this process actually launched.
func (h *connectHandler) dictationCondition() string {
	model, ok := catalog.DefaultModels().ByID(h.deps.EvidenceRouter.FallbackRoute(evidence.JobDictate))
	if !ok || len(model.EngineIDs) != 1 {
		return "unobserved"
	}
	return h.deps.EngineResolver.ObservedDeviceClass(model.EngineIDs[0])
}

// resolveEvidenceRoute consults the checked evidence store before automatic
// dictation routing. It returns the decision and any model pin the chain
// should use. A selection error fails closed when the fallback cannot be
// recorded; a degraded or unservable choice keeps the declared fallback route
// but is always marked degraded with its cause in the response.
func (h *connectHandler) resolveEvidenceRoute(ctx context.Context, chainReq *sttchain.Request) (evidenceRouteDecision, error) {
	router := h.deps.EvidenceRouter
	if router == nil {
		return evidenceRouteDecision{}, nil
	}
	match := evidence.MatchRequest{
		Job:       evidence.JobDictate,
		Platform:  evidenceHostPlatform(),
		Condition: h.dictationCondition(),
	}
	d := evidenceRouteDecision{
		Present: true, Job: string(match.Job), Platform: match.Platform, Condition: match.Condition,
	}
	// Pin the declared local fallback too. Leaving Model empty executes the
	// chain default, which may be a different model from the route in the trace.
	fallback := func(route string) (evidenceRouteDecision, error) {
		d.Degraded = true
		d.ServedRoute = route
		bound := h.deps.Chain.SupportsLocalBatchModel(route)
		if !bound {
			d.ServedRoute = h.deps.Chain.DefaultLocalBatchModel()
			bound = h.deps.Chain.SupportsLocalBatchModel(d.ServedRoute)
			d.Reason += "; declared fallback unavailable, using local default"
		}
		d.BaseModel = d.ServedRoute
		if chainReq != nil && bound {
			chainReq.Model = d.BaseModel
		}
		return d, nil
	}
	explain, err := router.Explain(ctx, match)
	if err != nil {
		fb, recErr := router.RecordSelectionError(ctx, match, err.Error())
		if recErr != nil {
			return d, fmt.Errorf("evidence selection unavailable for %s on %s/%s: %v (recording degraded fallback failed: %v)",
				match.Job, match.Platform, match.Condition, err, recErr)
		}
		d.RuleID = router.Rule.ID
		d.RuleSHA256 = evidence.RuleSHA256()
		d.ChoiceRoute = fb.FallbackRouteID
		d.ChoiceDegraded = true
		d.Reason = fb.Cause
		d.Summary = "evidence selection failed; degraded fallback recorded"
		return fallback(fb.FallbackRouteID)
	}
	d.RuleID = explain.Rule.ID
	d.RuleSHA256 = explain.Rule.SHA256
	d.Summary = explain.Summary
	d.ChoiceRoute = explain.Choice.RouteID
	d.ChoiceDegraded = explain.Choice.Degraded
	d.Reason = explain.Choice.Reason
	if explain.Choice.Degraded {
		return fallback(explain.Choice.RouteID)
	}
	if chainReq != nil && h.deps.Chain != nil && h.deps.Chain.SupportsLocalBatchModel(explain.Choice.RouteID) {
		chainReq.Model = explain.Choice.RouteID
		d.Applied = true
		d.ServedRoute = explain.Choice.RouteID
		d.BaseModel = explain.Choice.RouteID
		return d, nil
	}
	// A kept post-processor version (for example a curated dictionary) is a
	// measured route of its own. Serve it by pinning its declared base model
	// and applying the contract's transforms to the transcript; otherwise
	// record why it cannot be served rather than silently using a default.
	cause := "no local batch adapter or currently loaded model for this route id"
	if contract, ok, planReason := router.ServingPlan(explain.Choice.RouteID, match.Job); ok {
		if chainReq != nil && h.deps.Chain != nil && h.deps.Chain.SupportsLocalBatchModel(contract.BaseModel) {
			plan := contract
			chainReq.Model = contract.BaseModel
			d.Applied = true
			d.ServedRoute = explain.Choice.RouteID
			d.BaseModel = contract.BaseModel
			d.PostProcessor = contract.Version
			d.Transforms = append([]string(nil), contract.Transforms...)
			d.postPlan = &plan
			return d, nil
		}
		cause = fmt.Sprintf("post-processor %s requires base model %s which is not configured on this request path",
			contract.Version, contract.BaseModel)
	} else if planReason != "" {
		cause = planReason
	}
	fb, recErr := router.RecordUnservable(ctx, match, explain.Choice.RouteID, cause)
	if recErr != nil {
		return d, fmt.Errorf("evidence selected route %s which cannot be served and recording the degraded fallback failed: %w",
			explain.Choice.RouteID, recErr)
	}
	d.Reason = fb.Cause
	return fallback(fb.FallbackRouteID)
}

// applyEvidencePostProcessor applies the selected contract's transforms to the
// user-visible transcript. The base recognition result is untouched when the
// pipeline filtered the transcript; policy details record what ran and why.
func (h *connectHandler) applyEvidencePostProcessor(resp *sttv1.TranscribeResponse, d evidenceRouteDecision) {
	if resp == nil || d.postPlan == nil || !d.Applied || resp.GetFiltered() {
		return
	}
	resp.Text = d.postPlan.Apply(resp.GetText())
	if resp.PolicyDetails == nil {
		resp.PolicyDetails = map[string]string{}
	}
	resp.PolicyDetails["evidence_post_processor"] = d.PostProcessor
	resp.PolicyDetails["evidence_post_processor_applied"] = "true"
	resp.PolicyDetails["evidence_post_processor_transforms"] = strings.Join(d.Transforms, ",")
	resp.PolicyDetails["evidence_base_model"] = d.BaseModel
	if _, ok := resp.PolicyDetails["final_transcript_length"]; ok {
		resp.PolicyDetails["final_transcript_length"] = fmt.Sprintf("%d", len(resp.GetText()))
	}
}

func isZeroEvidenceDecision(d evidenceRouteDecision) bool { return !d.Present }

func (h *connectHandler) addEvidenceRoutePolicy(resp *sttv1.TranscribeResponse, d evidenceRouteDecision) {
	if resp == nil || isZeroEvidenceDecision(d) {
		return
	}
	if resp.PolicyDetails == nil {
		resp.PolicyDetails = map[string]string{}
	}
	resp.PolicyDetails["evidence_job"] = d.Job
	resp.PolicyDetails["evidence_platform"] = d.Platform
	resp.PolicyDetails["evidence_condition"] = d.Condition
	resp.PolicyDetails["evidence_rule_id"] = d.RuleID
	resp.PolicyDetails["evidence_rule_sha256"] = d.RuleSHA256
	resp.PolicyDetails["evidence_choice_route"] = d.ChoiceRoute
	resp.PolicyDetails["evidence_choice_degraded"] = fmt.Sprintf("%t", d.ChoiceDegraded)
	resp.PolicyDetails["evidence_served_route"] = d.ServedRoute
	if strings.TrimSpace(d.BaseModel) != "" {
		resp.PolicyDetails["evidence_base_model"] = d.BaseModel
	}
	if strings.TrimSpace(d.PostProcessor) != "" {
		resp.PolicyDetails["evidence_post_processor"] = d.PostProcessor
	}
	resp.PolicyDetails["evidence_applied"] = fmt.Sprintf("%t", d.Applied)
	resp.PolicyDetails["evidence_degraded"] = fmt.Sprintf("%t", d.Degraded)
	if strings.TrimSpace(d.Reason) != "" {
		resp.PolicyDetails["evidence_reason"] = d.Reason
	}
	if strings.TrimSpace(d.Summary) != "" {
		resp.PolicyDetails["evidence_summary"] = d.Summary
	}
}

// EvidenceRouteHeader formats the compact routing trace carried on response
// headers for clients that cannot read policy_details.
func EvidenceRouteHeader(d evidenceRouteDecision) string {
	if isZeroEvidenceDecision(d) {
		return ""
	}
	trace := fmt.Sprintf("rule=%s;choice=%s;served=%s;degraded=%t;applied=%t",
		d.RuleID, d.ChoiceRoute, d.ServedRoute, d.Degraded, d.Applied)
	if strings.TrimSpace(d.BaseModel) != "" {
		trace += ";base=" + d.BaseModel
	}
	if strings.TrimSpace(d.PostProcessor) != "" {
		trace += ";post=" + d.PostProcessor
	}
	return trace
}
