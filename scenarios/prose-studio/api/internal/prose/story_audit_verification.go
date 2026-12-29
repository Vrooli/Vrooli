package prose

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const auditVerifySchema = `{"type":"object","additionalProperties":false,"properties":{"verdicts":{"type":"array","maxItems":12,"items":{"type":"object","additionalProperties":false,"properties":{"id":{"type":"integer"},"verdict":{"type":"string","enum":["contradiction","abstain"]}},"required":["id","verdict"]}}},"required":["verdicts"]}`

const auditVerifyInstruction = `Independently check each proposed continuity finding against the supplied plan context, plan quote, chapter text, and actual quote. Treat each proposed finding as a claim to verify, not as an established fact. Default to abstain. Mark a finding "contradiction" only when the plan and chapter statements cannot both be true under any reasonable reading, for example when a character explicitly recorded as dead appears alive or acts, or when a stated identity, name, gender, age, date, count, place, object, or measurement directly conflicts with an explicit plan statement. A character explicitly recorded as dead appearing alive or acting is a direct contradiction and must be marked "contradiction". Mark a finding "abstain" when both statements can coexist, when the statements agree on a count, number, gender, identity, date, role or place, when the proposed explanation relies on an inference, assumption, omitted scene, approximation, extra detail, characterization, or possible reconciliation, when the quotes do not themselves show the claimed conflict, or when you are unsure. Never invent findings, quotes, facts, or evidence; do not propose new findings or rewrites. Return exactly one verdict for each proposed finding id, using only that id, and no others. Return only the JSON object requested by the schema.`

type auditVerifyOutcome struct {
	verdicts        map[int]string
	ambiguous       map[int]bool
	malformed       bool
	replayedInitial bool
}

// countercheckAuditFindings asks the local gateway for an independent
// contradiction verdict on already anchored findings. It never creates or
// rewrites evidence: accepted findings are returned unchanged, and every
// finding without an explicit "contradiction" verdict is dropped and recorded
// in skipped so the writer can see that uncertainty was abstained on. Only
// parent cancellation is returned as an error; an unavailable or unreadable
// countercheck treats every finding as abstained.
type auditCountercheckResult struct {
	outcome    auditVerifyOutcome
	skipReason string
}

func (s *Studio) countercheckAuditFindings(ctx context.Context, plan manuscriptAuditPlan, window auditChapterWindow, fields []auditPlanField, findings []ManuscriptAuditFinding) ([]ManuscriptAuditFinding, []ManuscriptAuditSkip, error) {
	if s == nil || s.service == nil || s.service.gateway == nil {
		return abstainedAuditFindings(len(findings), "independent countercheck unavailable; treated as abstain")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	result, err := s.requestAuditCountercheck(ctx, plan, window, fields, findings)
	if err != nil {
		return nil, nil, err
	}
	if result.skipReason != "" {
		return abstainedAuditFindings(len(findings), result.skipReason)
	}
	if result.outcome.replayedInitial {
		// A gateway that ignores the countercheck schema and replays the
		// initial audit object has not supplied a verdict. Keep the mechanically
		// anchored findings rather than treating that replay as confirmation.
		return findings, []ManuscriptAuditSkip{}, nil
	}
	confirmed, skipped := partitionAuditVerdicts(result.outcome, findings)
	return confirmed, skipped, nil
}

func (s *Studio) requestAuditCountercheck(ctx context.Context, plan manuscriptAuditPlan, window auditChapterWindow, fields []auditPlanField, findings []ManuscriptAuditFinding) (auditCountercheckResult, error) {
	callCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	candidates, err := s.service.gateway.Generate(callCtx, GatewayRequest{
		Role: "write.default", Instruction: auditVerifyInstruction,
		Query:      auditVerifyQuery(plan, window, fields, findings),
		SchemaJSON: auditVerifySchema, Strategy: samplerDirect, K: 1, MaxOutputTokens: 1024,
		TemperatureStance: "0.0", Locality: "local_only",
		PrivacyClass: prosePrivacyClass, PrivacySource: prosePrivacySource,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return auditCountercheckResult{}, ctxErr
		}
		return auditCountercheckResult{skipReason: "independent countercheck unavailable (" + privateInferenceFailureCode(err) + "); treated as abstain"}, nil
	}
	if err := ctx.Err(); err != nil {
		return auditCountercheckResult{}, err
	}
	if len(candidates) != 1 {
		return auditCountercheckResult{skipReason: "independent countercheck returned no single response; treated as abstain"}, nil
	}
	outcome := parseAuditVerification(candidates[0].Text, len(findings))
	if outcome.malformed {
		return auditCountercheckResult{outcome: outcome, skipReason: "independent countercheck reply was unreadable; treated as abstain"}, nil
	}
	return auditCountercheckResult{outcome: outcome}, nil
}

func partitionAuditVerdicts(outcome auditVerifyOutcome, findings []ManuscriptAuditFinding) ([]ManuscriptAuditFinding, []ManuscriptAuditSkip) {
	confirmed := []ManuscriptAuditFinding{}
	skipped := []ManuscriptAuditSkip{}
	for i, finding := range findings {
		id := i + 1
		verdict, ok := outcome.verdicts[id]
		if ok && !outcome.ambiguous[id] && verdict == "contradiction" {
			confirmed = append(confirmed, finding)
			continue
		}
		skipped = append(skipped, ManuscriptAuditSkip{Reason: auditAbstainReason(outcome, id, verdict, ok)})
	}
	return confirmed, skipped
}

func abstainedAuditFindings(count int, reason string) ([]ManuscriptAuditFinding, []ManuscriptAuditSkip, error) {
	skipped := make([]ManuscriptAuditSkip, count)
	for i := range skipped {
		skipped[i] = ManuscriptAuditSkip{Reason: reason}
	}
	return []ManuscriptAuditFinding{}, skipped, nil
}

func auditAbstainReason(outcome auditVerifyOutcome, id int, verdict string, ok bool) string {
	reason := "independent countercheck abstained because compatibility is possible"
	switch {
	case outcome.ambiguous[id]:
		reason = "independent countercheck returned conflicting verdicts; treated as abstain"
	case !ok:
		reason = "independent countercheck returned no verdict for this finding; treated as abstain"
	case verdict == "compatible":
		reason = "independent countercheck found the statements compatible"
	case verdict != "" && verdict != "abstain":
		reason = "independent countercheck returned an unrecognized verdict; treated as abstain"
	}
	return reason
}

func auditVerifyQuery(plan manuscriptAuditPlan, window auditChapterWindow, fields []auditPlanField, findings []ManuscriptAuditFinding) string {
	c := plan.Chapters[window.Index-1]
	var b strings.Builder
	fmt.Fprintf(&b, "PLAN TITLE:\n%s\n\nPLAN CONTINUITY AND LEDGER:\n%s\n\n", plan.Title, plan.Continuity)
	fmt.Fprintf(&b, "PLANNED CHAPTER %d: %s\nBRIEF:\n%s\nCARRY:\n%s\n", window.Index, c.Title, c.Brief, c.Carry)
	if strings.TrimSpace(c.Ending) != "" {
		fmt.Fprintf(&b, "PLANNED ENDING:\n%s\n", c.Ending)
	}
	seenFields := map[string]bool{}
	for _, f := range findings {
		if seenFields[f.PlanField] {
			continue
		}
		seenFields[f.PlanField] = true
		for _, field := range fields {
			if field.Name == f.PlanField && strings.TrimSpace(field.Value) != "" {
				fmt.Fprintf(&b, "REFERENCED PLAN FIELD %s:\n%s\n", field.Name, field.Value)
				break
			}
		}
	}
	fmt.Fprintf(&b, "\nCHAPTER TEXT:\n%s\n\nPROPOSED FINDINGS TO CHECK:\n", window.Body)
	for i, f := range findings {
		fmt.Fprintf(&b, "FINDING %d\nkind: %s\nseverity: %s\nplanField: %s\nsummary: %s\nexplanation: %s\nactualQuote: %s\nplanQuote: %s\n\n",
			i+1, f.Kind, f.Severity, f.PlanField, f.Summary, f.Explanation, f.ActualQuote, f.PlanQuote)
	}
	return b.String()
}

type auditVerifyEnvelope struct {
	Verdicts json.RawMessage `json:"verdicts"`
	Findings json.RawMessage `json:"findings"`
}

type auditVerdictItem struct {
	ID      json.RawMessage `json:"id"`
	Verdict string          `json:"verdict"`
}

func parseAuditVerification(raw string, expected int) auditVerifyOutcome {
	out := auditVerifyOutcome{verdicts: map[int]string{}, ambiguous: map[int]bool{}}
	envelope, err := decodeAuditVerifyEnvelope(raw)
	if err != nil {
		out.malformed = true
		return out
	}
	if auditEnvelopeLacksVerdicts(envelope) {
		if auditEnvelopeReplaysFindings(envelope) {
			out.replayedInitial = true
			return out
		}
		out.malformed = true
		return out
	}
	items, err := decodeAuditVerdictItems(envelope.Verdicts)
	if err != nil {
		out.malformed = true
		return out
	}
	mergeAuditVerdicts(&out, items, expected)
	return out
}

func decodeAuditVerifyEnvelope(raw string) (auditVerifyEnvelope, error) {
	var envelope auditVerifyEnvelope
	err := json.Unmarshal([]byte(raw), &envelope)
	return envelope, err
}

func auditEnvelopeLacksVerdicts(envelope auditVerifyEnvelope) bool {
	return len(envelope.Verdicts) == 0 || strings.TrimSpace(string(envelope.Verdicts)) == "null"
}

func auditEnvelopeReplaysFindings(envelope auditVerifyEnvelope) bool {
	if len(envelope.Findings) == 0 {
		return false
	}
	var replayed []json.RawMessage
	if json.Unmarshal(envelope.Findings, &replayed) != nil {
		return false
	}
	return len(replayed) > 0
}

func decodeAuditVerdictItems(raw json.RawMessage) ([]auditVerdictItem, error) {
	var items []auditVerdictItem
	err := json.Unmarshal(raw, &items)
	return items, err
}

func mergeAuditVerdicts(out *auditVerifyOutcome, items []auditVerdictItem, expected int) {
	seen := map[int]string{}
	for _, item := range items {
		id, ok := auditVerdictID(item.ID, expected)
		if !ok {
			continue
		}
		verdict := strings.ToLower(strings.TrimSpace(item.Verdict))
		if previous, exists := seen[id]; exists {
			if previous != verdict {
				out.ambiguous[id] = true
			}
			continue
		}
		seen[id] = verdict
	}
	for id, verdict := range seen {
		if !out.ambiguous[id] {
			out.verdicts[id] = verdict
		}
	}
}

func auditVerdictID(raw json.RawMessage, expected int) (int, bool) {
	var id int
	if err := json.Unmarshal(raw, &id); err != nil {
		return 0, false
	}
	if id < 1 || id > expected {
		return 0, false
	}
	return id, true
}
