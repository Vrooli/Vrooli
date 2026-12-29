package models

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vrooli/vrooli/packages/modelvariant/evalrun"
)

type comparisonCase struct {
	ID         string `json:"case_id"`
	Base       string `json:"base_output"`
	Candidate  string `json:"candidate_output"`
	Passed     *bool  `json:"passed,omitempty"`
	BasePassed *bool  `json:"base_passed,omitempty"`
	Notes      string `json:"notes,omitempty"`
}

type comparisonSource struct {
	Input  string
	Grader string
}

type evaluation struct {
	ID               string             `json:"job_id"`
	Candidate        string             `json:"candidate_digest"`
	Base             string             `json:"base_digest"`
	Manifest         string             `json:"case_manifest_sha256"`
	BaseMetrics      map[string]float64 `json:"base_metrics"`
	CandidateMetrics map[string]float64 `json:"candidate_metrics"`
	Cases            []comparisonCase
}

var factsPattern = regexp.MustCompile(`(?i)\b([0-9]+(?:[.,][0-9]+)?|never|not|no|without|monday|tuesday|wednesday|thursday|friday|saturday|sunday|january|february|march|april|may|june|july|august|september|october|november|december)\b`)

func factCheck(original, candidate string) bool {
	if strings.TrimSpace(candidate) == "" {
		return false
	}
	values := func(text string) string {
		return strings.Join(factsPattern.FindAllString(strings.ToLower(text), -1), " ")
	}
	return values(original) == values(candidate)
}

// candidateFacts reviews the automatic screen recorded for the frozen suite.
// A reviewer's fact checkbox cannot make a known changed control label,
// privacy scope, number or qualifier eligible.
func candidateFacts(source comparisonSource, candidate string) bool {
	if !factCheck(source.Input, candidate) {
		return false
	}
	if source.Grader == "rewrite_v2" {
		ok, _ := evalrun.GradeRewriteV2(source.Input, candidate)
		return ok
	}
	return true
}

func excerpts(text string) []string {
	words := strings.Fields(strings.ToLower(text))
	out := []string{}
	for i := 0; i+16 <= len(words); i++ {
		out = append(out, checksum(strings.Join(words[i:i+16], " ")))
	}
	return out
}

func copied(path string, checks []comparisonCase) bool {
	file, e := os.Open(path)
	if e != nil {
		return true
	}
	defer file.Close()
	candidates := map[string]bool{}
	for _, c := range checks {
		for _, s := range excerpts(c.Candidate) {
			candidates[s] = true
		}
	}
	scan := bufio.NewScanner(file)
	rows := 0
	for scan.Scan() {
		var row struct{ Text string }
		if json.Unmarshal(scan.Bytes(), &row) != nil || row.Text == "" {
			return true
		}
		rows++
		for _, s := range excerpts(row.Text) {
			if candidates[s] {
				return true
			}
		}
	}
	return rows == 0 || scan.Err() != nil
}

func loadComparison(plan string, job jobRecord) (evaluation, map[string]comparisonSource, error) {
	var result evaluation

	path, ok := safeManifestPath(plan, filepath.Join(forgeRoot(), "work", "prose-studio"))
	if !ok || json.Unmarshal(job.Result.Evaluation, &result) != nil || result.ID != job.ID || !planDigest.MatchString(result.Candidate) || !planDigest.MatchString(result.Base) || len(result.Cases) == 0 {
		return result, nil, errComparison
	}
	if job.adapterPath(result.Candidate) == "" {
		return result, nil, errComparison
	}
	if !validPlan(path, job, result) {
		return result, nil, errComparison
	}
	original, e := readOriginals(path, result)
	return result, original, e
}

func validPlan(path string, job jobRecord, result evaluation) bool {
	var pin struct {
		SHA        string `json:"plan_sha256"`
		Evaluation struct {
			Manifest string `json:"case_manifest_sha256"`
		}
	}

	raw, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(raw, &pin) != nil || pin.SHA != job.SHA || pin.Evaluation.Manifest != result.Manifest || !planDigest.MatchString(result.Manifest) {
		return false
	}
	return true
}

func readOriginals(path string, result evaluation) (map[string]comparisonSource, error) {
	var suite struct {
		Cases []struct {
			ID, Input string
			Grader    struct{ Kind string }
		}
	}
	original := map[string]comparisonSource{}
	suiteFile, ok := safeManifestPath(filepath.Join(filepath.Dir(path), "suite.json"), filepath.Dir(path))
	if !ok {
		return nil, errComparison
	}
	raw, e := os.ReadFile(suiteFile)
	if e != nil || json.Unmarshal(raw, &suite) != nil || len(suite.Cases) != len(result.Cases) {
		return nil, errComparison
	}
	for _, c := range suite.Cases {
		original[c.ID] = comparisonSource{Input: c.Input, Grader: c.Grader.Kind}
	}
	if !result.complete(original) {
		return nil, errComparison
	}
	return original, nil
}

var errComparison = errors.New("No matching held-out evaluation. Run Model Forge evaluation against the exact exported adapter.")

func (result evaluation) complete(original map[string]comparisonSource) bool {
	seen := map[string]bool{}
	for _, c := range result.Cases {
		if seen[c.ID] || original[c.ID].Input == "" || c.Base == "" || c.Candidate == "" {
			return false
		}
		seen[c.ID] = true
	}
	return true
}

func (s trainingStore) currentSuite(ctx context.Context, plan string, result evaluation) bool {
	suite, e := s.forge(ctx, "evaluation", "suite", "digest", "--file", filepath.Join(filepath.Dir(plan), "suite.json"), "--json")
	var current struct {
		Manifest string `json:"case_manifest_sha256"`
	}
	if e != nil || json.Unmarshal(suite, &current) != nil || current.Manifest != result.Manifest {
		return false
	}
	return true
}

func (s trainingStore) gate(ctx context.Context, plan, file, state string, result evaluation) bool {
	gate, e := s.forge(ctx, "evaluation", "gate", "--plan", plan, "--result", file, "--json")
	var verdict struct{ Pass bool }
	eligible := e == nil && json.Unmarshal(gate, &verdict) == nil && verdict.Pass && (state == "evaluated" || state == "qualified")
	for _, metric := range []string{"pass_rate", "p95_latency_ms", "refusal_rate"} {
		_, a := result.BaseMetrics[metric]
		_, b := result.CandidateMetrics[metric]
		eligible = eligible && a && b
	}
	return eligible
}

func stageEvaluation(w http.ResponseWriter, plan string, job jobRecord) (*os.File, bool) {
	dir := filepath.Dir(plan)
	f, e := os.CreateTemp(dir, "gate-*.json")
	if e != nil {
		writeError(w, 503, "Private workspace unavailable.")
		return nil, false
	}

	_, e = f.Write(job.Result.Evaluation)
	if f.Close() != nil || e != nil {
		os.Remove(f.Name())
		writeError(w, 503, "Could not stage evaluation.")
		return nil, false
	}
	return f, true
}
