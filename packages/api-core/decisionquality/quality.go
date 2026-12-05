// Package decisionquality turns the checks a decision already passes through
// into one operator-facing readiness report. It is deliberately pure: callers
// hand it the cover facts and the findings they already produced, and it
// returns a grade, a score for trends, and the findings in the producer's
// language. It performs no I/O and holds no policy.
package decisionquality

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Severity is how much a finding matters. Blocking refuses the ask for a
// producer the Hub may refuse; advice is returned to the producer and shown to
// the operator.
type Severity string

const (
	Advice   Severity = "advice"
	Blocking Severity = "blocking"
)

// Owner says who can fix a finding.
type Owner string

const (
	Producer Owner = "producer"
	Page     Owner = "page"
	Hub      Owner = "hub"
)

// Grade is the readiness of the decision as a whole.
type Grade string

const (
	Ready     Grade = "ready"
	NeedsWork Grade = "needs_work"
	Refused   Grade = "refused"
	Unknown   Grade = ""
)

// Finding is one reason a decision is not ready.
type Finding struct {
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	Field    string   `json:"field,omitempty"`
	Owner    Owner    `json:"owner"`
	Message  string   `json:"message"`
}

// Option is one answer choice as the operator reads it.
type Option struct {
	Key   string
	Label string
}

// Input is everything the model needs. Findings are the checks the caller
// already ran (the Hub's packet check, a page check); Cover is the ask itself.
type Input struct {
	Question             string
	Title                string
	Options              []Option
	Recommended          string
	RecommendationReason string
	BigPicture           string
	Packet               string
	QuestionCount        int
	// IndependentJudgment is true when the operator's own assessment is the evidence.
	IndependentJudgment bool
	// Refusable says the caller may refuse this ask (an agent-sent ask). An
	// event or service ask is never refused for framing, so its blocking
	// findings grade it needs_work instead.
	Refusable bool
	// Findings are findings the caller already produced. They are copied, not
	// re-derived, so the same rule never runs twice under two names.
	Findings []Finding
}

// Report is the readiness of one decision.
type Report struct {
	Grade    Grade     `json:"grade"`
	Score    int       `json:"score"`
	Findings []Finding `json:"findings"`
	// Basis names the checks that ran, so an absent check is visible rather
	// than silently passing.
	Basis []string `json:"basis"`
}

var localPath = regexp.MustCompile(`(/home/|/Users/|/tmp/|\.vrooli/|\b[A-Za-z]:\\)`)

// shopWords are build and test words an operator would have to decode. Kept
// short and deliberately blunt; a page that needs them is telling the operator
// how the work was checked instead of what it showed. The pattern uses word
// boundaries so "mockup" or "stubborn" do not match.
var shopWords = []string{
	"fixture", "sandbox", "verifier", "harness", "stub", "mock", "endpoint",
	"localhost", "preflight", "readiness probe", "smoke test",
}

var shopPattern = regexp.MustCompile(`(?i)\b(?:` + func() string {
	escaped := make([]string, len(shopWords))
	for i, word := range shopWords {
		escaped[i] = regexp.QuoteMeta(word)
	}
	return strings.Join(escaped, "|")
}() + `)\b`)

// Assess merges the caller's findings with the cover checks an operator cares
// about and returns one report. It never invents a finding it cannot point at.
func Assess(in Input) Report {
	findings := append([]Finding(nil), in.Findings...)
	basis := []string{"caller"}

	add := func(code, field string, severity Severity, owner Owner, message string) {
		findings = append(findings, Finding{Code: code, Severity: severity, Field: field, Owner: owner, Message: message})
	}

	question := strings.TrimSpace(in.Question)
	if question == "" {
		add("no_question", "question", Blocking, Producer, "The decision has no question the operator can answer.")
	} else {
		if utf8.RuneCountInString(question) > 240 {
			add("question_too_long", "question", Advice, Producer, "Shorten the question to one sentence; the detail belongs in the situation, not the prompt.")
		}
		if localPath.MatchString(question) {
			add("path_in_question", "question", Advice, Producer, "The question names a local path the operator cannot open. Describe the place in words.")
		}
	}

	if len(in.Options) == 0 && in.QuestionCount == 0 {
		add("no_options", "options", Advice, Producer, "Offer at least two ways to answer so the operator is not writing an essay.")
	}
	seen := map[string]bool{}
	for _, option := range in.Options {
		label := strings.TrimSpace(option.Label)
		if label == "" {
			add("option_without_effect", "options", Advice, Producer, "Every option needs a label that says what choosing it does.")
			break
		}
		if seen[label] {
			add("duplicate_options", "options", Advice, Producer, "Two options say the same thing. Merge them or make the difference explicit.")
			break
		}
		seen[label] = true
	}

	if strings.TrimSpace(in.Recommended) == "" && !in.IndependentJudgment {
		// A recommendation with no reason is the caller's finding
		// (missing_recommend_reason in the Hub); this model does not repeat it.
		add("no_recommendation", "recommended", Advice, Producer, "Say what you would do. A recommendation is the producer's judgment, not a decision for the operator.")
	}
	if rec := strings.TrimSpace(in.Recommended); rec != "" && len(in.Options) > 0 {
		found := false
		for _, option := range in.Options {
			if option.Key == rec {
				found = true
				break
			}
		}
		if !found {
			add("recommendation_not_an_option", "recommended", Blocking, Producer, "The recommendation names no offered option, so accepting it would send nothing.")
		}
	}

	// The big picture, the packet and the recommendation's reason are the
	// caller's findings (the Hub's packet check, the steward's page gate). One
	// rule, one owner: repeating them here would show the producer two names
	// for one problem.

	if jargon := jargonIn(question + " " + in.BigPicture); len(jargon) > 0 {
		add("jargon", "question", Advice, Producer, "Replace build or test words the operator would have to decode: "+strings.Join(jargon, ", ")+".")
	}

	basis = append(basis, "cover")
	findings = dedupe(findings)
	if !in.Refusable {
		for i := range findings {
			if findings[i].Severity == Blocking {
				findings[i].Severity = Advice
			}
		}
	}
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Severity != findings[j].Severity {
			return findings[i].Severity == Blocking
		}
		return findings[i].Code < findings[j].Code
	})

	report := Report{Findings: findings, Basis: basis}
	blocking, advice := 0, 0
	for _, finding := range findings {
		if finding.Severity == Blocking {
			blocking++
		} else {
			advice++
		}
	}
	switch {
	case blocking > 0:
		report.Grade = Refused
	case advice > 0:
		report.Grade = NeedsWork
	default:
		report.Grade = Ready
	}
	report.Score = 100 - 25*blocking - 6*advice
	if report.Score < 0 {
		report.Score = 0
	}
	return report
}

func jargonIn(text string) []string {
	matches := shopPattern.FindAllString(text, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := map[string]bool{}
	found := make([]string, 0, len(matches))
	for _, match := range matches {
		match = strings.ToLower(match)
		if !seen[match] {
			seen[match] = true
			found = append(found, match)
		}
	}
	return found
}

func dedupe(findings []Finding) []Finding {
	seen := map[string]bool{}
	out := make([]Finding, 0, len(findings))
	for _, finding := range findings {
		key := finding.Code + "|" + finding.Field
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, finding)
	}
	return out
}

// Summary is one line a list row can show without the whole report.
func (r Report) Summary() string {
	switch r.Grade {
	case Ready:
		return "Ready to answer"
	case NeedsWork:
		return fmt.Sprintf("%d thing(s) to improve before it is ready", len(r.Findings))
	case Refused:
		blocking := 0
		for _, finding := range r.Findings {
			if finding.Severity == Blocking {
				blocking++
			}
		}
		return fmt.Sprintf("Returned: %d blocking finding(s)", blocking)
	default:
		return "Not assessed"
	}
}
