package prose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"prose-studio/internal/models"
)

type WritingStep struct {
	Name         string `json:"name"`
	Role         string `json:"role"`
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	PromptHash   string `json:"promptHash"`
	InputTokens  int    `json:"inputTokens"`
	OutputTokens int    `json:"outputTokens"`
	CostMicros   int64  `json:"costMicros"`
}

func (r *Run) namedDraft() bool {
	return r.Request.Passage == nil && (r.Request.Model == "write.cadence" || (r.Situation != nil && r.Situation.NamedDraft))
}

const completeDraftContract = "\nThe completeDraft field must contain the complete deliverable, including all requested parts. Use real paragraph and line breaks as needed; never print escaped sequences such as \\n or \\t, and never return JSON or key-value field dumps unless the brief explicitly asks for JSON. Never stop at the opening line or omit a requested section. Keep every supplied fact and relationship exact. Use only facts from Source. Never invent an offer or ask for a keyword comment. If the brief uses a synthetic presenter, include the words AI-generated presenter in the first visible overlay and caption."

func (s *Studio) infer(ctx context.Context, r *Run, name, role, instruction, source string, k int, choices ...string) ([]string, error) {
	return s.inferCapped(ctx, r, name, role, instruction, source, k, 0, choices...)
}

// inferCapped is the ordinary writing call with an optional per-call output
// cap. Bounded scene beats use it so one local completion cannot run past its
// share of the chapter budget.
func (s *Studio) inferCapped(ctx context.Context, r *Run, name, role, instruction, source string, k, maxTokens int, choices ...string) ([]string, error) {
	req, named := r.writingRequest(name, role, instruction, source, k, choices)
	if maxTokens > 0 {
		req.MaxOutputTokens = maxTokens
	}
	var verified models.PrivateVoice
	if r.PrivateVoice != nil && name != "route" {
		voice, e := models.VerifyBinding(ctx, s.service.db, *r.PrivateVoice)
		if e != nil {
			return nil, e
		}
		verified = voice
		req.Locality = "local_only"
		req.Role = voice.Role
		role = voice.Role
	}
	candidates, err := s.service.gateway.Generate(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if len(candidates) != req.K {
		return nil, fmt.Errorf("%s returned %d of %d requested results", name, len(candidates), req.K)
	}
	if verified.Job != "" {
		if err := s.checkPrivateWriter(ctx, r, verified, candidates); err != nil {
			return nil, err
		}
	}
	c := candidates[0]
	r.Steps = append(r.Steps, WritingStep{Name: name, Role: role, Provider: c.Provider, Model: c.Model, PromptHash: generationPromptSHA256(req), InputTokens: c.InputTokens, OutputTokens: c.OutputTokens, CostMicros: c.CostMicros})
	return decodeWriting(name, candidates, named)
}

func (r *Run) writingRequest(name, role, instruction, source string, k int, choices []string) (GatewayRequest, bool) {
	req := GatewayRequest{Query: source, Instruction: instruction, K: k, Role: role, Locality: "local_first", PrivacyClass: prosePrivacyClass, PrivacySource: prosePrivacySource}
	if name == "outline" {
		req.SchemaJSON = outlineSchema
	}
	if len(choices) > 0 {
		schema, _ := json.Marshal(map[string]any{"type": "string", "enum": choices})
		req.SchemaJSON = string(schema)
	}
	// Permission to look up unread pages does not cover sending an observation to a hosted writer.
	if r.Request.LocalOnly || r.RecoveredFrom != "" || r.Request.Model == "write.cadence" {
		req.Locality = "local_only"
	}
	if k == 1 {
		req.Strategy = samplerDirect
	}
	named := r.needsDraftField(name, req)
	if named {
		req.K, req.Strategy = 1, samplerDirect
		req.SchemaJSON = `{"type":"object","properties":{"completeDraft":{"type":"string"}},"required":["completeDraft"]}`
		switch name {
		case "develop argument", "explain example":
			req.Instruction += "\nThe completeDraft field is only the new passage to insert. Exclude all surrounding text and references. Use real paragraph breaks."
		default:
			req.Instruction += completeDraftContract
		}
	}
	return req, named
}

func (r *Run) needsDraftField(name string, req GatewayRequest) bool {
	// A bare string can end after a hook or even a comma. Give each single
	// deliverable its own required field without altering typed outlines or a
	// multi-candidate request (the narration beat path still asks for an array).
	return req.K == 1 && req.SchemaJSON == "" && r.Request.Passage == nil && name != "cold-read" && name != "claim review" && (req.Role == "write.cadence" || r.namedDraft() && name != "plan")
}

func (s *Studio) checkPrivateWriter(ctx context.Context, r *Run, verified models.PrivateVoice, candidates []GatewayCandidate) error {
	for _, candidate := range candidates {
		if candidate.Provider != verified.Provider || candidate.Model != verified.Model {
			return errors.New("the private writer changed during generation. No proposal was saved")
		}
	}
	_, err := models.VerifyBinding(ctx, s.service.db, *r.PrivateVoice)
	return err
}

func decodeWriting(name string, candidates []GatewayCandidate, named bool) ([]string, error) {
	k := len(candidates)
	out := make([]string, k)
	if named {
		var fields struct {
			CompleteDraft string `json:"completeDraft"`
		}
		if err := json.Unmarshal([]byte(candidates[0].Text), &fields); err != nil {
			return nil, fmt.Errorf("%s: decode draft fields: %w", name, err)
		}
		out[0] = fields.CompleteDraft
	} else {
		for i, candidate := range candidates {
			out[i] = candidate.Text
		}
	}
	return validateWriting(name, out, named)
}

func validateWriting(name string, out []string, named bool) ([]string, error) {
	for i, text := range out {
		out[i] = strings.TrimSpace(text)
		if named && strings.IndexFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) < 0 {
			return nil, fmt.Errorf("%s produced no usable prose in version %d", name, i+1)
		}
		if out[i] == "" {
			return nil, fmt.Errorf("%s produced empty text", name)
		}
	}
	if len(out) == 2 && out[0] == out[1] {
		return nil, errors.New("the two drafts were identical")
	}
	return out, nil
}
