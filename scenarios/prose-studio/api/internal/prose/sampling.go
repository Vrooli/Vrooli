package prose

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/vrooli/textmetrics"
)

// samplingKeyOf builds a round's effective generation identity. The output cap
// comes from what the gateway reported imposing rather than what the profile
// requested, because a set generated under a role-policy cap is not comparable
// to one generated under a caller cap even when the numbers coincide — which is
// exactly why SamplingKey carries the source alongside the value.
func samplingKeyOf(sampler Sampler, responses []GatewayCandidate) textmetrics.SamplingKey {
	// Tau is not carried: it is a parameter of the verbalized strategy, and the
	// strategy is the variable an experiment varies. It stays recorded in full on
	// Round.Strategy, which is provenance rather than a comparability condition.
	key := textmetrics.SamplingKey{
		K:                 sampler.K,
		TemperatureStance: sampler.TemperatureStance,
		MeasurementTier:   "deterministic",
	}
	if len(responses) > 0 {
		key.MaxOutputTokens = responses[0].MaxOutputTokensEffective
		key.MaxOutputTokenSource = responses[0].MaxOutputTokensSource
	}
	return key
}

// CompareRounds refuses two rounds whose generation conditions differ, so a
// caller cannot place two set-diversity numbers side by side unless they were
// produced under the same effective sampling. This is OT-P0-024's enforcement
// point: comparability is decided from recorded keys, not from the caller's
// assurance that the two runs were "the same except for the strategy".
func (s *Service) CompareRounds(ctx context.Context, leftID, rightID string) error {
	left, err := s.loadRound(ctx, leftID)
	if err != nil {
		return err
	}
	right, err := s.loadRound(ctx, rightID)
	if err != nil {
		return err
	}
	return textmetrics.Comparable(left.SamplingKey, right.SamplingKey)
}

func (s *Service) loadRound(ctx context.Context, id string) (Round, error) {
	var round Round
	if err := s.loadJSON(ctx, "prose_rounds", id, &round); err != nil {
		return Round{}, fmt.Errorf("load round %s: %w", id, err)
	}
	return round, nil
}

// vsCandidateSchema elicits the verbalized distribution: each entry pairs the
// prose with the model's own probability for it. minItems is deliberately absent
// because the gateway's enforceable schema subset does not carry it, so the
// candidate count rides in the instruction and is checked after decode. The
// probability bounds are in-schema precisely because minimum/maximum are in that
// subset, which makes the gateway's local validator the one enforcing them.
const vsCandidateSchema = `{"type":"array","items":{"type":"object","properties":{"text":{"type":"string"},"probability":{"type":"number","minimum":0,"maximum":1}},"required":["text","probability"]}}`

// The gateway schema subset does not enforce array cardinality. Fixed object
// slots make the three-section blog contract enforceable at generation time;
// decodeOutline also accepts the legacy array form for injected gateways.
// outlineSchema describes an ordered outline. The previous form was an object
// with exactly section_1, section_2 and section_3 as required properties, which
// pinned every document to three sections in the one place a prompt cannot
// argue with: a model asked in prose for four sections still returned three,
// because the schema required exactly three named keys.
//
// The length band is deliberately NOT expressed here. minItems and maxItems are
// outside the gateway's enforceable schema subset and are refused rather than
// ignored, so the band lives in the outline instruction and is enforced by
// decodeOutline against what actually came back.
const outlineSchema = `{"type":"array","items":{"type":"object","properties":{"intent":{"type":"string"},"summary":{"type":"string"},"target_words":{"type":"integer"}},"required":["intent","summary","target_words"]}}`

func gatewaySchema(req GatewayRequest) string {
	if strings.TrimSpace(req.SchemaJSON) != "" {
		return req.SchemaJSON
	}
	if req.Strategy == samplerVSStandard {
		return vsCandidateSchema
	}
	if req.K > 1 {
		return `{"type":"array","items":{"type":"string"}}`
	}
	return `{"type":"string"}`
}

// generationPromptSHA256 records a stable hash of the prompt components sent
// for one candidate set. It deliberately excludes source prose from durable
// diagnostics while allowing an owner to correlate the exact request later.
func generationPromptSHA256(req GatewayRequest) string {
	payload, _ := json.Marshal(struct {
		Role        string          `json:"role"`
		Instruction string          `json:"instruction"`
		Query       string          `json:"query"`
		Schema      string          `json:"schema"`
		Negative    NegativeContext `json:"negative"`
	}{Role: req.Role, Instruction: req.Instruction, Query: req.Query, Schema: gatewaySchema(req), Negative: req.Negative})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// verbalizedCandidate is the wire shape of one entry in a verbalized
// distribution. It exists only inside the decode: the probability is read to
// derive a rank and then dropped, and never reaches a stored record.
type verbalizedCandidate struct {
	Text        string  `json:"text"`
	Probability float64 `json:"probability"`
}

// decodeCandidates turns a gateway value into prose plus, for a verbalized
// strategy, the rank each candidate holds under the model's own probabilities.
// Order is the model's emission order throughout; ranks are carried alongside
// rather than applied as a sort, because reordering the set by the model's
// probability would make a quality proxy the presentation order.
func decodeCandidates(req GatewayRequest, valueJSON string) ([]string, []int, error) {
	if req.Strategy == samplerVSStandard {
		return decodeVerbalizedSet(valueJSON)
	}
	if req.K == 1 && strings.TrimSpace(req.SchemaJSON) != "" {
		// Structured calls such as the typed outline deliberately return an
		// object/array as the candidate itself. Preserve that JSON verbatim so
		// the caller can decode its declared shape after the normal candidate
		// lifecycle, rather than forcing every schema into a prose string.
		value, _, err := singleJSONValue(valueJSON)
		if err != nil {
			return nil, nil, fmt.Errorf("decode structured candidate: %w", err)
		}
		return []string{value}, []int{0}, nil
	}
	return decodeProseSet(req.K, valueJSON)
}

// singleJSONValue returns exactly one complete JSON value from raw. The
// gateway owns local-model framing normalization before schema validation; this
// client boundary fails closed on any trailing token, extra JSON value or
// arbitrary suffix.
func singleJSONValue(raw string) (string, string, error) {
	valueText := strings.TrimSpace(raw)
	if valueText == "" {
		return "", "", errors.New("empty JSON value")
	}
	if !json.Valid([]byte(valueText)) {
		return "", valueText, errors.New("value is not a single complete JSON value")
	}
	return valueText, "", nil
}

func decodeStrictJSON(raw string, dest any) error {
	value, _, err := singleJSONValue(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(value), dest)
}

func decodeProseSet(k int, valueJSON string) ([]string, []int, error) {
	var texts []string
	if k == 1 {
		if err := decodeStrictJSON(valueJSON, &texts); err != nil {
			var text string
			if err := decodeStrictJSON(valueJSON, &text); err != nil {
				return nil, nil, fmt.Errorf("decode ai-gateway text: %w", err)
			}
			texts = []string{text}
		}
	} else if err := decodeStrictJSON(valueJSON, &texts); err != nil {
		return nil, nil, fmt.Errorf("decode ai-gateway candidate set: %w", err)
	}
	if len(texts) == 0 {
		return nil, nil, errors.New("ai-gateway returned no prose candidates")
	}
	for i, text := range texts {
		texts[i] = unquoteModelText(text)
	}
	// A strategy that elicits no probability carries no ordering signal. Zero
	// says that, where a positional index would have claimed a signal that the
	// model never gave.
	return texts, make([]int, len(texts)), nil
}

func decodeVerbalizedSet(valueJSON string) ([]string, []int, error) {
	var entries []verbalizedCandidate
	if err := decodeStrictJSON(valueJSON, &entries); err != nil {
		return nil, nil, fmt.Errorf("decode verbalized candidate set: %w", err)
	}
	if len(entries) == 0 {
		return nil, nil, errors.New("ai-gateway returned no prose candidates")
	}
	texts := make([]string, len(entries))
	for i, entry := range entries {
		if strings.TrimSpace(entry.Text) == "" {
			return nil, nil, fmt.Errorf("%w: candidate %d carries no text", ErrMalformedCandidateSet, i+1)
		}
		// The gateway validates these bounds too. Re-checking here keeps the
		// rank honest even if this package is ever pointed at a seam that does
		// not, which is how the ordinal became a fabrication the first time.
		if entry.Probability < 0 || entry.Probability > 1 {
			return nil, nil, fmt.Errorf("%w: candidate %d reports probability %v outside [0,1]", ErrMalformedCandidateSet, i+1, entry.Probability)
		}
		texts[i] = entry.Text
	}
	return texts, verbalizedOrdinals(entries), nil
}

// unquoteModelText unwraps one JSON-string layer when a model answers a string
// request with a *string literal* — the whole answer quoted, its newlines left
// escaped as \n — instead of the bare string. The gateway passes a validated
// string through verbatim, so without this the enclosing quotes and literal
// "\n" leak into the prose and the piece reads as a JSON dump. Correct prose
// never starts and ends with a bare quote and parses as a JSON string, so the
// rewrite is safe to attempt on every candidate.
func unquoteModelText(text string) string {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) < 2 || trimmed[0] != '"' || trimmed[len(trimmed)-1] != '"' {
		return text
	}
	var inner string
	if err := json.Unmarshal([]byte(trimmed), &inner); err != nil || strings.TrimSpace(inner) == "" {
		return text
	}
	return inner
}

// verbalizedOrdinals ranks entries by descending verbalized probability, 1 being
// the highest. Ties keep emission order so the rank is deterministic.
func verbalizedOrdinals(entries []verbalizedCandidate) []int {
	order := make([]int, len(entries))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return entries[order[a]].Probability > entries[order[b]].Probability
	})
	ordinals := make([]int, len(entries))
	for rank, index := range order {
		ordinals[index] = rank + 1
	}
	return ordinals
}

// verbalizedInstruction asks the model to enumerate a distribution rather than
// answer once. The tail clause is what does the work: an instance-level request
// lands on the mode, so the threshold pushes the set off it. The final clause is
// not decoration either — without it a model reads "unlikely" as "strange" and
// spends the set on novelty instead of on genuinely different readings.
func verbalizedInstruction(k int, tau float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Return %d substantially different responses to the request, as a JSON array.\n", k)
	b.WriteString("Give each entry the response text and an estimated probability, between 0 and 1, that the response carries relative to the full distribution of plausible responses.\n")
	if tau > 0 {
		fmt.Fprintf(&b, "Sample from the tail of that distribution: prefer valid responses that ordinary prompting would leave with little probability mass, and aim for each candidate's probability to fall below %.2f.\n", tau)
	}
	b.WriteString("Vary the assumption, the framing, the structure, and the angle between candidates, not merely the wording.\n")
	b.WriteString("Do not make a candidate strange for the sake of novelty. Every candidate must stay logically sound, relevant to the request, and useful on its own, and must obey the voice above.")
	return b.String()
}
