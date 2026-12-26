package optimization

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// modelEvalReadinessCovers validates the versioned AI Gateway readiness
// contract embedded in an evaluation receipt. Hashing the complete report
// makes the gate evidence durable and prevents later mutation of its fields.
func modelEvalReadinessCovers(value any, claimedHash any, now time.Time) bool {
	report, ok := mapFromAny(value)
	if !ok || report["schema_version"] != "1.0.0" || report["ready"] != true {
		return false
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(encoded)
	gotHash, ok := claimedHash.(string)
	if !ok || strings.ToLower(strings.TrimSpace(gotHash)) != hex.EncodeToString(sum[:]) {
		return false
	}
	registered, ok := integerFromAny(report["registered_suites"])
	if !ok || registered < 35 {
		return false
	}
	required, ok := integerFromAny(report["required_retrieval_suites"])
	if !ok || required < 35 || registered < required {
		return false
	}
	if deficit, ok := integerFromAny(report["suite_inventory_deficit"]); !ok || deficit != 0 {
		return false
	}
	if !isSHA256Value(report["fixed_denominator_set_sha256"]) || !emptyArray(report["missing_denominator_suite_ids"]) || !emptyArray(report["invalid_denominator_suite_ids"]) || !emptyArray(report["missing_corpus_validation_suite_ids"]) || !emptyArray(report["invalid_corpus_validation_suite_ids"]) || !emptyArray(report["missing_coverage_inventories"]) {
		return false
	}
	if !freshCorpusValidation(report["corpus_validation"], required, now) {
		return false
	}
	for _, field := range []string{"role_coverage", "task_role_coverage", "consumer_coverage"} {
		if !completeCoverage(report[field]) {
			return false
		}
	}
	shapes, ok := report["caller_shape_coverage"].([]any)
	if !ok || len(shapes) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, item := range shapes {
		shape, ok := mapFromAny(item)
		id, idOK := shape["shape_id"].(string)
		cases, casesOK := integerFromAny(shape["accepted_cases"])
		if !ok || !idOK || !nonemptyString(id) || seen[id] || !casesOK || cases < 1 {
			return false
		}
		seen[id] = true
	}
	return true
}

// evaluationAttemptCovers binds the Gateway artifact and candidate results to
// the durable run's stable evaluation operation. This identity is unchanged
// across retries/recovery, allowing the owner to replay one receipt safely.
func evaluationAttemptCovers(request Request, evidence Evidence, prior []Evidence) bool {
	if evidence.Details == nil {
		return false
	}
	attempt, ok := mapFromAny(evidence.Details["evaluation_attempt"])
	if !ok || attempt["schema_version"] != "program-runtime.evaluation-attempt.v1" || attempt["run_id"] != request.RunID || attempt["attempt_id"] != request.RunID+":"+string(StageEvaluate) || attempt["suite_id"] != request.SuiteID || attempt["case_digest"] != digestCases(request.CaseIDs) {
		return false
	}
	acquire := findStageEvidence(prior, StageAcquire)
	if acquire == nil || attempt["acquisition_receipt_id"] != acquire.ReceiptID {
		return false
	}
	digests, ok := stringMapFromAny(attempt["candidate_artifact_digests"])
	if !ok || !reflectStringMapsEqual(digests, acquiredDigests(prior)) || attempt["scope_sha256"] != evaluationScopeDigest(request, digests) {
		return false
	}
	return true
}

func evaluationScopeDigest(request Request, digests map[string]string) string {
	scope := struct {
		Target                   string            `json:"target"`
		Subject                  map[string]any    `json:"subject"`
		SuiteID                  string            `json:"suite_id"`
		CaseIDs                  []string          `json:"case_ids"`
		MinimumCases             int               `json:"minimum_cases"`
		CandidateArtifactDigests map[string]string `json:"candidate_artifact_digests"`
	}{request.Target, request.Subject, request.SuiteID, request.CaseIDs, request.MinimumCases, digests}
	encoded, err := json.Marshal(scope)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func freshCorpusValidation(value any, required int, now time.Time) bool {
	rows, ok := value.([]any)
	if !ok || len(rows) < required {
		return false
	}
	seen := map[string]bool{}
	for _, item := range rows {
		row, ok := mapFromAny(item)
		id, idOK := row["suite_id"].(string)
		validated, dateOK := row["validated_at"].(string)
		if !ok || !idOK || !nonemptyString(id) || seen[id] || !dateOK {
			return false
		}
		seen[id] = true
		at, err := time.Parse(time.RFC3339Nano, validated)
		age := now.Sub(at)
		// Allow small wall-clock skew between Gateway and Program Runtime.
		if err != nil || age < -5*time.Minute || age > 30*24*time.Hour {
			return false
		}
		positives, pOK := integerFromAny(row["positives"])
		live, lOK := integerFromAny(row["live"])
		hard, hOK := integerFromAny(row["hard"])
		stale, sOK := integerFromAny(row["stale"])
		inconclusive, iOK := integerFromAny(row["inconclusive"])
		providerErrors, eOK := integerFromAny(row["provider_errors"])
		if !pOK || !lOK || !hOK || !sOK || !iOK || !eOK || positives < 1 || live < 0 || hard < 0 || stale < 0 || inconclusive < 0 || providerErrors < 0 || live+hard+stale+inconclusive+providerErrors != positives {
			return false
		}
	}
	return true
}

func isSHA256Value(value any) bool {
	text, ok := value.(string)
	if !ok || len(text) != 64 {
		return false
	}
	decoded, err := hex.DecodeString(text)
	return err == nil && len(decoded) == sha256.Size
}

func findStageEvidence(prior []Evidence, stage Stage) *Evidence {
	for i := len(prior) - 1; i >= 0; i-- {
		if prior[i].Stage == stage {
			return &prior[i]
		}
	}
	return nil
}

func reflectStringMapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func completeCoverage(value any) bool {
	rows, ok := value.([]any)
	if !ok || len(rows) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, item := range rows {
		row, ok := mapFromAny(item)
		name, nameOK := row["role"].(string)
		if !nameOK { // task role and consumer use their corresponding names
			name, nameOK = row["task_role"].(string)
		}
		if !nameOK {
			name, nameOK = row["consumer"].(string)
		}
		cases, casesOK := integerFromAny(row["accepted_cases"])
		required, requiredOK := integerFromAny(row["required_cases"])
		if !ok || !nameOK || !nonemptyString(name) || seen[name] || !casesOK || !requiredOK || required < 20 || cases < required || row["deficient"] != false {
			return false
		}
		seen[name] = true
	}
	return true
}

func emptyArray(value any) bool {
	items, ok := value.([]any)
	return ok && len(items) == 0
}

func nonemptyString(value any) bool {
	text, ok := value.(string)
	return ok && strings.TrimSpace(text) != ""
}
