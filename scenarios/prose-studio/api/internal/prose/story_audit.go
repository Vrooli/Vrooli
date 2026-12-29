package prose

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ManuscriptAuditRequest compares a private manuscript copy with its plan.
// It is deliberately stateless: nothing here reads or writes the library.
type ManuscriptAuditRequest struct {
	Plan       string `json:"plan"`
	Manuscript string `json:"manuscript"`
	Chapter    int    `json:"chapter,omitempty"`
}

type ManuscriptAuditFinding struct {
	Kind         string `json:"kind"`
	Severity     string `json:"severity"`
	Summary      string `json:"summary"`
	Explanation  string `json:"explanation"`
	ActualQuote  string `json:"actualQuote"`
	PlanQuote    string `json:"planQuote"`
	Chapter      int    `json:"chapter"`
	ChapterTitle string `json:"chapterTitle"`
	Line         int    `json:"line"`
	EndLine      int    `json:"endLine"`
	ChapterLine  int    `json:"chapterLine"`
	PlanField    string `json:"planField"`
	PlanLine     int    `json:"planLine,omitempty"`
}

type ManuscriptAuditSkip struct {
	Reason string `json:"reason"`
}

type ManuscriptAuditChapter struct {
	Chapter           int                      `json:"chapter"`
	Title             string                   `json:"title"`
	HeadingLine       int                      `json:"headingLine"`
	Status            string                   `json:"status"`
	UnavailableReason string                   `json:"unavailableReason,omitempty"`
	Provider          string                   `json:"provider,omitempty"`
	Model             string                   `json:"model,omitempty"`
	Findings          []ManuscriptAuditFinding `json:"findings"`
	Skipped           []ManuscriptAuditSkip    `json:"skipped,omitempty"`
}

type ManuscriptAuditSummary struct {
	ChaptersRequested int `json:"chaptersRequested"`
	ChaptersAudited   int `json:"chaptersAudited"`
	Assertions        int `json:"assertions"`
	Skipped           int `json:"skipped"`
}

type ManuscriptAuditResponse struct {
	Workflow          string                   `json:"workflow"`
	Status            string                   `json:"status"`
	Notice            string                   `json:"notice"`
	PlanTitle         string                   `json:"planTitle,omitempty"`
	PlanSHA256        string                   `json:"planSha256,omitempty"`
	ManuscriptSHA256  string                   `json:"manuscriptSha256,omitempty"`
	Role              string                   `json:"role"`
	Provider          string                   `json:"provider,omitempty"`
	Model             string                   `json:"model,omitempty"`
	LocalOnly         bool                     `json:"localOnly"`
	CPUOnly           bool                     `json:"cpuOnly"`
	Uploaded          bool                     `json:"uploaded"`
	Stored            bool                     `json:"stored"`
	AutomaticApproval bool                     `json:"automaticApproval"`
	HumanReview       string                   `json:"humanReview"`
	Decision          string                   `json:"decision"`
	Guarantee         string                   `json:"guarantee"`
	UnavailableReason string                   `json:"unavailableReason,omitempty"`
	Summary           ManuscriptAuditSummary   `json:"summary"`
	Chapters          []ManuscriptAuditChapter `json:"chapters"`
}

const auditNotice = "Local-only semantic continuity comparison for a writer's review. Each finding quotes substrings mechanically checked against this copy and its plan. This does not grade prose, replace literal anchors or word-count checks, prove completeness or factual accuracy, or accept the manuscript; a human decides."

type manuscriptAuditPlan struct {
	Title      string `json:"title"`
	Situation  string `json:"situation"`
	Audience   string `json:"audience"`
	Purpose    string `json:"purpose"`
	Continuity string `json:"continuity"`
	Chapters   []struct {
		Title, Brief, Carry, Ending string
		MinWords, MaxWords          int
		Anchors                     []string
	} `json:"chapters"`
}

type auditChapterWindow struct {
	Index         int
	Title         string
	HeadingLine   int
	BodyStartByte int
	Body          string
}

type auditPlanField struct {
	Name  string
	Value string
}

type auditGatewayReplyFinding struct {
	Kind, Severity, Summary, Explanation, ActualQuote, PlanQuote string
}

type auditGatewayReply struct {
	Findings []auditGatewayReplyFinding `json:"findings"`
}

const auditSchema = `{"type":"object","additionalProperties":false,"properties":{"findings":{"type":"array","maxItems":12,"items":{"type":"object","additionalProperties":false,"properties":{"kind":{"type":"string"},"severity":{"type":"string","enum":["blocking","major","minor"]},"summary":{"type":"string"},"explanation":{"type":"string"},"actualQuote":{"type":"string"},"planQuote":{"type":"string"}},"required":["kind","severity","summary","explanation","actualQuote","planQuote"]}}},"required":["findings"]}`

const auditInstruction = `Compare only the supplied chapter text with the supplied plan ledger and planned chapter details. Report direct semantic contradictions only: a character acting after death, wrong age or date, impossible chronology, wrong role, identity, name or gender, wrong object, setting or place, wrong count or measurement, or a character knowing something that contradicts the plan. Report a finding only when the quoted statements cannot both be true; do not flag a more precise figure that is consistent with the plan's approximation. Equal counts or matching numbers, and matching gender, identity, date, role or place, are compatible and must not be reported. Skip prose style, grammar, pacing, repetition, word count, missing anchors, missing scenes, and anything not contradicted by both texts. Do not propose rewrites or approve the work. For each finding, actualQuote must be copied verbatim as one contiguous substring from CHAPTER TEXT; planQuote must be copied verbatim as one contiguous substring from PLAN CONTINUITY or PLANNED CHAPTER fields. Keep each quote between 20 and 240 characters. If exact quotes cannot be copied from both, omit the finding. Use severity blocking for a direct identity, death or chronology contradiction, major for another clear contradiction, minor for a small factual mismatch. Return only the JSON object requested by the schema.`

func newManuscriptAuditResponse() ManuscriptAuditResponse {
	return ManuscriptAuditResponse{
		Workflow: "manuscript-continuity-audit", Notice: auditNotice,
		Role: "write.default", LocalOnly: true, CPUOnly: false, Uploaded: false, Stored: false,
		AutomaticApproval: false, HumanReview: "required", Decision: "none", Guarantee: "none",
		Chapters: []ManuscriptAuditChapter{},
	}
}

func validateAuditRequest(req ManuscriptAuditRequest) error {
	if strings.TrimSpace(req.Plan) == "" || strings.TrimSpace(req.Manuscript) == "" {
		return errors.New("provide plan JSON and manuscript Markdown")
	}
	if len(req.Plan)+len(req.Manuscript) > 4<<20 {
		return errors.New("plan and manuscript exceed the 4 MiB audit limit")
	}
	return nil
}

func parseManuscriptAuditPlan(raw string) (manuscriptAuditPlan, error) {
	var plan manuscriptAuditPlan
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		return plan, fmt.Errorf("manuscript plan: %w", err)
	}
	if strings.TrimSpace(plan.Title) == "" || strings.TrimSpace(plan.Continuity) == "" || len(plan.Chapters) == 0 {
		return plan, errors.New("plan needs a title, continuity and ordered chapters")
	}
	if err := validateAuditPlanChapters(plan); err != nil {
		return plan, err
	}
	return plan, nil
}

func validateAuditPlanChapters(plan manuscriptAuditPlan) error {
	for i := range plan.Chapters {
		c := &plan.Chapters[i]
		if strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Brief) == "" || strings.TrimSpace(c.Carry) == "" {
			return fmt.Errorf("plan chapter %d needs a title, brief and carry", i+1)
		}
	}
	return nil
}

func auditChapterIndices(requested, total int) []int {
	if requested == 0 {
		indices := make([]int, 0, total)
		for i := 0; i < total; i++ {
			indices = append(indices, i+1)
		}
		return indices
	}
	return []int{requested}
}

func (s *Studio) AuditManuscriptContinuity(ctx context.Context, req ManuscriptAuditRequest) (ManuscriptAuditResponse, error) {
	resp := newManuscriptAuditResponse()
	if err := validateAuditRequest(req); err != nil {
		return resp, err
	}
	plan, err := parseManuscriptAuditPlan(req.Plan)
	if err != nil {
		return resp, err
	}
	if req.Chapter < 0 || req.Chapter > len(plan.Chapters) {
		return resp, fmt.Errorf("choose chapter 1 to %d, or 0 for every chapter", len(plan.Chapters))
	}
	resp.PlanTitle = plan.Title
	resp.PlanSHA256 = auditDigest(req.Plan)
	resp.ManuscriptSHA256 = auditDigest(req.Manuscript)

	indices := auditChapterIndices(req.Chapter, len(plan.Chapters))
	resp.Summary.ChaptersRequested = len(indices)
	fields := manuscriptPlanFields(plan)
	firstReason := ""
	for _, n := range indices {
		if err := ctx.Err(); err != nil {
			return resp, err
		}
		item, audited, err := s.processAuditChapter(ctx, plan, req, fields, n, &firstReason)
		if err != nil {
			return resp, err
		}
		resp.Chapters = append(resp.Chapters, item)
		accumulateAuditChapter(&resp, item, audited)
	}
	finalizeAuditStatus(&resp, firstReason)
	return resp, nil
}

func (s *Studio) processAuditChapter(ctx context.Context, plan manuscriptAuditPlan, req ManuscriptAuditRequest, fields []auditPlanField, n int, firstReason *string) (ManuscriptAuditChapter, bool, error) {
	window, err := extractAuditChapter(req.Manuscript, plan, n)
	if err != nil {
		return ManuscriptAuditChapter{}, false, err
	}
	item := ManuscriptAuditChapter{
		Chapter: n, Title: plan.Chapters[n-1].Title, HeadingLine: window.HeadingLine,
		Status: "unavailable", Findings: []ManuscriptAuditFinding{},
	}
	if *firstReason != "" {
		item.UnavailableReason = "not attempted because the local AI Gateway audit became unavailable"
		return item, false, nil
	}
	reply, provider, model, err := s.auditChapter(ctx, plan, window)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return item, false, ctxErr
		}
		item.UnavailableReason = "local AI Gateway audit unavailable: " + err.Error()
		*firstReason = item.UnavailableReason
		return item, false, nil
	}
	findings, skipped := validateAuditFindings(reply, fields, req.Plan, req.Manuscript, window)
	if len(findings) > 0 {
		confirmed, dropped, err := s.countercheckAuditFindings(ctx, plan, window, fields, findings)
		if err != nil {
			return item, false, err
		}
		findings = confirmed
		skipped = append(skipped, dropped...)
	}
	item.Status, item.Provider, item.Model = "complete", provider, model
	item.Findings, item.Skipped = findings, skipped
	return item, true, nil
}

func accumulateAuditChapter(resp *ManuscriptAuditResponse, item ManuscriptAuditChapter, audited bool) {
	if !audited {
		return
	}
	resp.Summary.ChaptersAudited++
	resp.Summary.Assertions += len(item.Findings)
	resp.Summary.Skipped += len(item.Skipped)
	if resp.Provider == "" {
		resp.Provider, resp.Model = item.Provider, item.Model
	}
}

func finalizeAuditStatus(resp *ManuscriptAuditResponse, firstReason string) {
	switch {
	case resp.Summary.ChaptersAudited == resp.Summary.ChaptersRequested:
		resp.Status = "complete"
	case resp.Summary.ChaptersAudited == 0:
		resp.Status = "unavailable"
	default:
		resp.Status = "partial"
	}
	if resp.Status != "complete" {
		resp.UnavailableReason = firstReason
		if resp.UnavailableReason == "" {
			resp.UnavailableReason = "no chapter could be audited"
		}
	}
}

func (s *Studio) auditChapter(ctx context.Context, plan manuscriptAuditPlan, window auditChapterWindow) (auditGatewayReply, string, string, error) {
	var reply auditGatewayReply
	if s == nil || s.service == nil || s.service.gateway == nil {
		return reply, "", "", errors.New("AI Gateway is not configured")
	}
	callCtx, cancel := context.WithTimeout(ctx, 8*time.Minute)
	defer cancel()
	candidates, err := s.service.gateway.Generate(callCtx, GatewayRequest{
		Role: "write.default", Instruction: auditInstruction, Query: auditQuery(plan, window),
		SchemaJSON: auditSchema, Strategy: samplerDirect, K: 1, MaxOutputTokens: 4096,
		TemperatureStance: "0.1", Locality: "local_only",
		PrivacyClass: prosePrivacyClass, PrivacySource: prosePrivacySource,
	})
	if err != nil {
		return reply, "", "", fmt.Errorf("%s: %w", privateInferenceFailureCode(err), err)
	}
	if len(candidates) != 1 {
		return reply, "", "", fmt.Errorf("gateway returned %d responses, expected 1", len(candidates))
	}
	if err := json.Unmarshal([]byte(candidates[0].Text), &reply); err != nil {
		return reply, candidates[0].Provider, candidates[0].Model, errors.New("gateway returned unreadable audit JSON")
	}
	return reply, candidates[0].Provider, candidates[0].Model, nil
}

func auditQuery(plan manuscriptAuditPlan, window auditChapterWindow) string {
	c := plan.Chapters[window.Index-1]
	var b strings.Builder
	fmt.Fprintf(&b, "PLAN TITLE:\n%s\n\nPLAN CONTINUITY AND LEDGER:\n%s\n\n", plan.Title, plan.Continuity)
	fmt.Fprintf(&b, "PLANNED CHAPTER %d: %s\nBRIEF:\n%s\nCARRY:\n%s\n", window.Index, c.Title, c.Brief, c.Carry)
	if strings.TrimSpace(c.Ending) != "" {
		fmt.Fprintf(&b, "PLANNED ENDING:\n%s\n", c.Ending)
	}
	fmt.Fprintf(&b, "\nCHAPTER TEXT:\n%s\n", window.Body)
	return b.String()
}

func validateAuditFindings(reply auditGatewayReply, fields []auditPlanField, rawPlan, fullText string, window auditChapterWindow) ([]ManuscriptAuditFinding, []ManuscriptAuditSkip) {
	findings := []ManuscriptAuditFinding{}
	skipped := []ManuscriptAuditSkip{}
	for _, f := range reply.Findings {
		if len(findings) >= 12 {
			skipped = append(skipped, ManuscriptAuditSkip{Reason: "finding limit reached"})
			continue
		}
		finding, reason := buildAuditFinding(f, fields, rawPlan, fullText, window)
		if reason != "" {
			skipped = append(skipped, ManuscriptAuditSkip{Reason: reason})
			continue
		}
		findings = append(findings, finding)
	}
	return findings, skipped
}

func buildAuditFinding(f auditGatewayReplyFinding, fields []auditPlanField, rawPlan, fullText string, window auditChapterWindow) (ManuscriptAuditFinding, string) {
	summary, explanation := strings.TrimSpace(f.Summary), strings.TrimSpace(f.Explanation)
	if summary == "" || explanation == "" {
		return ManuscriptAuditFinding{}, "missing summary or explanation"
	}
	actualStart, actualEnd, ok := locateAuditQuote(window.Body, f.ActualQuote)
	if !ok {
		return ManuscriptAuditFinding{}, "actualQuote is not present in this chapter"
	}
	planField, planQuote, planLine, ok := findAuditPlanQuote(fields, rawPlan, f.PlanQuote)
	if !ok {
		return ManuscriptAuditFinding{}, "planQuote is not present in the plan"
	}
	actualQuote := strings.TrimSpace(window.Body[actualStart:actualEnd])
	line := auditLineAt(fullText, window.BodyStartByte+actualStart)
	endLine := auditLineAt(fullText, window.BodyStartByte+actualEnd)
	return ManuscriptAuditFinding{
		Kind: normalizeAuditKind(f.Kind), Severity: normalizeAuditSeverity(f.Severity),
		Summary: summary, Explanation: explanation,
		ActualQuote: actualQuote, PlanQuote: planQuote, Chapter: window.Index,
		ChapterTitle: window.Title, Line: line, EndLine: endLine,
		ChapterLine: line - window.HeadingLine + 1, PlanField: planField, PlanLine: planLine,
	}, ""
}

func normalizeAuditKind(kind string) string {
	kind = strings.TrimSpace(kind)
	if kind == "" {
		return "contradiction"
	}
	return kind
}

func normalizeAuditSeverity(severity string) string {
	severity = strings.ToLower(strings.TrimSpace(severity))
	if severity != "blocking" && severity != "major" && severity != "minor" {
		return "major"
	}
	return severity
}
