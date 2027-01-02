package ops

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"audio-tools/internal/evidence"
	"audio-tools/internal/stt"
	"audio-tools/internal/stt/quality"
)

type DictationDrafts struct {
	Texts          []string `json:"texts"`
	ContractSHA256 string   `json:"serving_contract_sha256,omitempty"`
	Declared       bool     `json:"declared"`
	TextPolicy     bool     `json:"text_policy,omitempty"`
}

// ApplyDictation applies a serving transform or the default unary text policy.
// Only raw texts enter the transform. References and grades stay with the caller.
func ApplyDictation(input io.Reader) (DictationDrafts, error) {
	var req struct {
		Contract   *evidence.ServingRouteContract `json:"contract"`
		TextPolicy bool                           `json:"text_policy"`
		Texts      []string                       `json:"texts"`
	}
	dec := json.NewDecoder(input)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return DictationDrafts{}, err
	}
	if dec.Decode(new(any)) != io.EOF || len(req.Texts) == 0 || req.TextPolicy == (req.Contract != nil) {
		return DictationDrafts{}, errors.New("expected texts and exactly one of contract or text_policy")
	}
	if req.TextPolicy {
		// Match compare-dictation --text-policy. No audio, speaker or
		// provider confidence is available on an archived text alone.
		policy := quality.New(stt.Defaults(), nil, nil)
		for i, text := range req.Texts {
			req.Texts[i] = policy.Apply(context.Background(), text, "", nil, nil).Text
		}
		return DictationDrafts{Texts: req.Texts, TextPolicy: true}, nil
	}
	plan := *req.Contract
	stored, declared := evidence.DefaultServingRoutes().Resolve(plan.RouteID)
	if declared {
		if plan.BaseModel != stored.BaseModel || plan.Version != stored.Version || plan.Job != stored.Job ||
			!slices.Equal(plan.Transforms, stored.Transforms) || !slices.Equal(plan.Dictionary, stored.Dictionary) ||
			(plan.SourceDictionarySHA != "" && plan.SourceDictionarySHA != stored.SourceDictionarySHA) {
			return DictationDrafts{}, errors.New("candidate differs from the declared serving contract")
		}
		plan = stored
	}
	if err := plan.ValidateForJob(evidence.JobDictate); err != nil {
		return DictationDrafts{}, err
	}
	raw, err := json.Marshal(evidence.ServingRouteData{Schema: "audio-tools.serving-routes/v1", Routes: []evidence.ServingRouteContract{plan}})
	if err != nil {
		return DictationDrafts{}, err
	}
	if err := evidence.VerifyServingRouteBytes(raw); err != nil {
		return DictationDrafts{}, err
	}
	plan.ApplyBatch(req.Texts)
	return DictationDrafts{Texts: req.Texts, ContractSHA256: plan.SHA256(), Declared: declared}, nil
}
