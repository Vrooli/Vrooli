package stt

import (
	"context"
	"errors"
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
	qualification  *evidence.Qualification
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

// Bind one immutable local model and optional transform before dispatch.
// An unknown selection cannot prove that even the fallback is permitted.
func (h *connectHandler) resolveEvidenceRoute(ctx context.Context, req *sttchain.Request) (evidenceRouteDecision, error) {
	router := h.deps.EvidenceRouter
	match := evidence.MatchRequest{Job: evidence.JobDictate, Platform: evidenceHostPlatform(), Condition: h.dictationCondition()}
	explanation, err := router.Explain(ctx, match)
	if err != nil {
		return evidenceRouteDecision{}, fmt.Errorf("evidence selection unavailable: %w", err)
	}
	choice := explanation.Choice
	d := evidenceRouteDecision{Present: true, Job: string(match.Job), Platform: match.Platform, Condition: match.Condition,
		RuleID: choice.RuleID, RuleSHA256: choice.RuleSHA256, Summary: explanation.Summary, Reason: choice.Reason,
		ChoiceRoute: choice.RouteID, ChoiceDegraded: choice.Degraded, ServedRoute: choice.RouteID, Degraded: choice.Degraded, qualification: choice.Qualification}
	if choice.Degraded {
		if !h.deps.Chain.SupportsLocalBatchModel(d.ServedRoute) {
			d.ServedRoute = h.deps.Chain.DefaultLocalBatchModel()
			if !choice.AllowsFallback(d.ServedRoute) || !h.deps.Chain.SupportsLocalBatchModel(d.ServedRoute) {
				return d, errors.New("no permitted local fallback worker")
			}
			d.Reason += "; pinned replacement local worker " + d.ServedRoute
			if _, err := router.RecordUnservable(ctx, match, d.ChoiceRoute, d.ServedRoute, d.Reason); err != nil {
				return d, err
			}
		}
		d.BaseModel = d.ServedRoute
	} else {
		q := choice.Qualification
		if q == nil {
			return d, errors.New("missing dictation qualification")
		}
		d.BaseModel = q.BaseModel
		d.Applied = true
		if q.ContractSHA256 != "" {
			plan, ok, _ := router.ServingPlan(d.ServedRoute, match.Job)
			if !ok || plan.SHA256() != q.ContractSHA256 {
				return d, errors.New("serving contract changed")
			}
			d.postPlan = &plan
			d.PostProcessor = plan.Version
			d.Transforms = plan.Transforms
		}
	}
	req.Model = d.BaseModel
	return d, nil
}

// Verify the worker that actually processed the audio. A restart can change
// its artifact between admission and inference. Never apply a stale transform.
func (h *connectHandler) executeEvidenceRoute(ctx context.Context, req *sttchain.Request, d *evidenceRouteDecision) (*sttchain.Result, error) {
	for attempt := 0; ; attempt++ {
		res, err := h.deps.Chain.Execute(ctx, *req)
		if !d.Present || ctx.Err() != nil {
			return res, err
		}
		q := d.qualification
		if err != nil && !errors.Is(err, sttchain.ErrUnaryModelUnconfigured) && !errors.Is(err, sttchain.ErrUnaryModelUnavailable) {
			return nil, err
		}
		if err == nil {
			if res == nil || res.Tier != sttchain.TierLocal || res.ModelID != d.BaseModel {
				err = fmt.Errorf("%w: local model mismatch", sttchain.ErrUnaryModelUnavailable)
			} else if q != nil {
				id := res.ManagedWhisper
				var class, mode string
				if id != nil {
					class, mode = h.deps.EngineResolver.WhisperPlacement(res.ProviderID, *id)
				}
				if id == nil || id.SelectedModelSHA256 != q.ModelSHA256 || id.RuntimeSHA256 != q.RuntimeSHA256 || class != q.Condition || mode != q.Mode {
					err = fmt.Errorf("%w: measured runtime identity changed", sttchain.ErrUnaryModelUnavailable)
				}
			}
		}
		if err == nil || q == nil {
			return res, err
		}
		router := h.deps.EvidenceRouter
		cause := err.Error()
		if revokeErr := router.Store.RevokeQualification(ctx, q.ResultSHA256, cause); revokeErr != nil {
			return nil, fmt.Errorf("record failed qualification: %w", revokeErr)
		}
		if attempt > 0 {
			return nil, err
		}
		next, selectErr := h.resolveEvidenceRoute(ctx, req)
		match := evidence.MatchRequest{Job: evidence.JobDictate, Platform: d.Platform, Condition: d.Condition}
		if _, recErr := router.RecordUnservable(ctx, match, d.ServedRoute, next.ServedRoute, cause); recErr != nil {
			return nil, recErr
		}
		if selectErr != nil {
			return nil, err
		}
		next.ChoiceRoute = d.ChoiceRoute
		next.ChoiceDegraded = d.ChoiceDegraded
		next.Reason = cause + "; " + next.Reason
		*d = next
	}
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
	if q := d.qualification; q != nil {
		resp.PolicyDetails["evidence_result_sha256"] = q.ResultSHA256
		resp.PolicyDetails["evidence_scope"] = q.Scope
		resp.PolicyDetails["evidence_cohort_sha256"] = q.CohortSHA256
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
