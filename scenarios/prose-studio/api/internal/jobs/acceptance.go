package jobs

// Job-material acceptance
//
// This file turns the operator's acceptance criteria for generated job
// materials into named, runnable checks. Each check reports pass / warn / fail /
// skipped with its input and evidence, so a reviewer (or an agent) can see why a
// résumé or cover letter was accepted before anything is sent.
//
// The checks are:
//
//   - ai-detection      local, offline AI-text detection score (packages/prosedetect)
//   - employment-gap    possible gaps between recognized experience dates
//   - ats-parse         ATS/HR-style structural parse of the document
//   - used-facts        every claim and figure is supported by a linked fact
//   - one-company       material names only its target company, no other employer
//   - stale-posting     the posting is fresh (captured within the last 7 days)
//
// None of these checks send or submit anything. The AI detector is the only one
// that needs an external process, and it runs entirely on this host.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"prose-studio/internal/inspection"
)

// Material kinds accepted by the acceptance review.
const (
	KindResume      = "resume"
	KindCoverLetter = "cover-letter"
)

// StalePostingDays is the freshness window: a posting captured more than this
// many days ago is treated as stale.
const StalePostingDays = 7

// Check statuses. "pass" and "fail" are the binary acceptance outcomes; "warn"
// is an advisory result a human should read (for example, a possible employment
// gap that may be legitimate); "skipped" is an honest abstention where the input
// needed for the check is absent.
const (
	StatusPass    = "pass"
	StatusWarn    = "warn"
	StatusFail    = "fail"
	StatusSkipped = "skipped"
)

// Check is one named acceptance criterion and its outcome.
type Check struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Status   string   `json:"status"`
	Blocking bool     `json:"blocking"`
	Detail   string   `json:"detail"`
	Evidence []string `json:"evidence,omitempty"`
	Score    *float64 `json:"score,omitempty"`
}

// DetectorScore is the accepted AI-text evidence: whether the on-host detector
// ran, and if so its reading. It is a signal, never a verdict. Calibrated is
// true only when the reading came from a fitted calibration; an uncalibrated
// prior is reported but can never pass or block acceptance.
type DetectorScore struct {
	Available     bool    `json:"available"`
	Confident     bool    `json:"confident"`
	Calibrated    bool    `json:"calibrated"`
	AILikelihood  float64 `json:"aiLikelihood"`
	Band          string  `json:"band,omitempty"`
	Reliability   string  `json:"reliability,omitempty"`
	CalibrationID string  `json:"calibrationId,omitempty"`
	Detail        string  `json:"detail,omitempty"`
}

// ClaimSource records which linked facts (and their recorded sources) support
// one claim-like sentence in the material.
type ClaimSource struct {
	Claim     string   `json:"claim"`
	FactIDs   []string `json:"factIds"`
	Sources   []string `json:"sources,omitempty"`
	Supported bool     `json:"supported"`
}

// AcceptanceReport is the full result of reviewing one job material.
type AcceptanceReport struct {
	Kind         string        `json:"kind"`
	MaterialID   string        `json:"materialId,omitempty"`
	Company      string        `json:"company,omitempty"`
	GeneratedAt  time.Time     `json:"generatedAt"`
	Verdict      string        `json:"verdict"` // pass | review | fail
	Checks       []Check       `json:"checks"`
	Detector     DetectorScore `json:"detector"`
	ClaimSources []ClaimSource `json:"claimSources,omitempty"`
	Limitations  []string      `json:"limitations"`
}

// AcceptanceInput is everything one review needs. Times are explicit so a run
// is reproducible; a zero time is an abstention, not "now".
type AcceptanceInput struct {
	Kind           string
	MaterialID     string
	Content        string
	Company        string
	JobDescription string
	Facts          []Fact
	OtherCompanies []string
	CapturedAt     time.Time
	PostedAt       time.Time
	Now            time.Time
	// Detector runs the local AI-text detector. A nil detector uses the
	// on-host prosedetect binary.
	Detector func(context.Context, string) (inspection.LocalReading, bool)
}

// Evaluate runs every acceptance check over one material. It performs no I/O of
// its own except the injected detector.
func Evaluate(ctx context.Context, in AcceptanceInput) AcceptanceReport {
	if in.Now.IsZero() {
		in.Now = time.Now().UTC()
	}
	detector := in.Detector
	if detector == nil {
		detector = inspection.LocalScore
	}
	report := AcceptanceReport{
		Kind:        in.Kind,
		MaterialID:  in.MaterialID,
		Company:     in.Company,
		GeneratedAt: in.Now,
		Limitations: []string{
			"These checks are deterministic and heuristic. They do not verify the truth of a claim, simulate a specific employer's ATS, or replace reading the material.",
			"The AI-text detector is a signal, not proof of authorship; AI-assisted writing is legitimate and machine-generation disclosure is preserved.",
			"An employment gap is flagged for context, not penalized; time away is legitimate and needs no explanation.",
		},
	}
	detectorScore, detectorChecks := detectorCheck(ctx, detector, in.Content)
	report.Detector = detectorScore
	if detectorScore.Available && !detectorScore.Calibrated {
		calibration := detectorScore.CalibrationID
		if calibration == "" {
			calibration = detectorScore.Reliability
		}
		report.Limitations = append(report.Limitations, fmt.Sprintf(
			"The local detector is running an uncalibrated calibration (%s, reliability %q). Its ai-detection reading is advisory only: it neither passes nor blocks the material until a fitted calibration is configured.",
			calibration, detectorScore.Reliability))
	}
	report.Checks = detectorChecks
	parse := inspection.ParseResume(in.Content)
	usedFacts, claimSources := usedFactsCheck(in.Content, in.Facts)
	report.ClaimSources = claimSources
	report.Checks = append(report.Checks,
		employmentGapCheck(in.Content, parse),
		atsCheck(in.Kind, in.Content, in.JobDescription, parse),
		usedFacts,
		oneCompanyCheck(in.Kind, in.Content, in.Company, in.OtherCompanies),
		stalePostingCheck(in.PostedAt, in.CapturedAt, in.Now),
	)
	report.Verdict = verdict(report.Checks)
	return report
}

func verdict(checks []Check) string {
	hardFail := false
	soft := false
	for _, c := range checks {
		switch c.Status {
		case StatusFail:
			if c.Blocking {
				hardFail = true
			} else {
				soft = true
			}
		case StatusWarn:
			soft = true
		}
	}
	switch {
	case hardFail:
		return "fail"
	case soft:
		return "review"
	default:
		return "pass"
	}
}

func floatPtr(v float64) *float64 { return &v }

// detectorCheck runs the local AI-text detector and turns its reading into an
// acceptance criterion: confident "human" passes, a confident "ai" band fails,
// "mixed" warns, and an unavailable or too-short reading abstains.
func detectorCheck(ctx context.Context, detector func(context.Context, string) (inspection.LocalReading, bool), content string) (DetectorScore, []Check) {
	reading, ok := detector(ctx, content)
	if !ok {
		return DetectorScore{Available: false, Detail: "The local detector binary was unavailable; no number was produced."},
			[]Check{{ID: "ai-detection", Label: "AI-text detection", Status: StatusSkipped,
				Detail: "The on-host detector did not run, so no AI-text score was produced. Install the detector binary or set PROSEDETECT_BIN to include this criterion."}}
	}
	calibration := reading.CalibrationID
	if calibration == "" {
		calibration = reading.Reliability
	}
	score := DetectorScore{
		Available: true, Confident: reading.Confident, Calibrated: reading.Reliability == "fitted",
		AILikelihood: reading.AILikelihood, Band: reading.Band, Reliability: reading.Reliability, CalibrationID: reading.CalibrationID,
	}
	if !reading.Confident {
		score.Detail = "Sample is below the detector's minimum length; the reading abstains."
		return score, []Check{{ID: "ai-detection", Label: "AI-text detection", Status: StatusSkipped,
			Detail: fmt.Sprintf("Too short to score (ai_likelihood %.2f, band %s). Treat as inconclusive, not as human.", reading.AILikelihood, reading.Band)}}
	}
	check := Check{ID: "ai-detection", Label: "AI-text detection", Score: floatPtr(reading.AILikelihood),
		Evidence: []string{fmt.Sprintf("ai_likelihood=%.2f band=%s calibration=%s reliability=%s", reading.AILikelihood, reading.Band, calibration, reading.Reliability)}}
	if !score.Calibrated {
		// A documented prior is a useful reading, not a measured decision. It is
		// always advisory: it never passes the material and never blocks it.
		check.Status = StatusWarn
		check.Blocking = false
		check.Evidence = append(check.Evidence, "uncalibrated=true")
		if reading.Band == "ai" {
			check.Detail = fmt.Sprintf("Uncalibrated reading looks machine-like (ai_likelihood %.2f, band %s, calibration %s). Revise toward the writer's real voice, but treat this as advisory: no fitted calibration is configured, so it does not decide acceptance.", reading.AILikelihood, reading.Band, calibration)
		} else {
			check.Detail = fmt.Sprintf("Uncalibrated reading (ai_likelihood %.2f, band %s, calibration %s). No fitted calibration is configured, so this is advisory and does not decide acceptance.", reading.AILikelihood, reading.Band, calibration)
		}
		return score, []Check{check}
	}
	switch reading.Band {
	case "human":
		check.Status = StatusPass
		check.Detail = fmt.Sprintf("Reads human-like (ai_likelihood %.2f, band %s, calibration %s). A signal, not a verdict.", reading.AILikelihood, reading.Band, calibration)
	case "mixed":
		check.Status = StatusWarn
		check.Detail = fmt.Sprintf("Mixed reading (ai_likelihood %.2f, calibration %s). Review for formulaic filler before sending; this is advisory.", reading.AILikelihood, calibration)
	default: // "ai" or any unexpected band
		check.Status = StatusFail
		check.Blocking = true
		check.Detail = fmt.Sprintf("Reads machine-generated (ai_likelihood %.2f, band %s, calibration %s). Revise toward the writer's real voice; machine-generation disclosure stays on.", reading.AILikelihood, reading.Band, calibration)
	}
	return score, []Check{check}
}

func employmentGapCheck(content string, parse inspection.ResumeParse) Check {
	check := Check{ID: "employment-gap", Label: "Employment-gap check"}
	findings := inspection.EmploymentGaps(content)
	if len(parse.Dates) == 0 {
		check.Status = StatusSkipped
		check.Detail = "No experience date ranges were recognized, so there is no interval to check."
		return check
	}
	if len(findings) == 0 {
		check.Status = StatusPass
		check.Detail = "No gap of six months or more was found between recognized experience dates."
		return check
	}
	check.Status = StatusWarn
	check.Detail = "At least one possible gap of six months or more was found. Time away is legitimate and needs no explanation; confirm the dates and decide whether context helps."
	for _, f := range findings {
		check.Evidence = append(check.Evidence, f.Evidence)
	}
	return check
}

var letterGreeting = regexp.MustCompile(`(?i)^\s*(?:dear|hello|hi|greetings)\b|^\s*to whom it may concern\b`)

func atsCheck(kind, content, jobDescription string, parse inspection.ResumeParse) Check {
	check := Check{ID: "ats-parse", Label: "ATS / HR-style parse"}
	if kind == KindCoverLetter {
		words := len(reviewWords.FindAllString(content, -1))
		unfinished := inspection.UnfinishedDetails(content)
		hasGreeting := false
		for _, line := range strings.Split(content, "\n") {
			if letterGreeting.MatchString(line) {
				hasGreeting = true
				break
			}
		}
		var missing []string
		if !hasGreeting {
			missing = append(missing, "no greeting line")
		}
		if words < 60 {
			missing = append(missing, fmt.Sprintf("only %d words", words))
		}
		for _, f := range unfinished {
			missing = append(missing, fmt.Sprintf("unfinished detail %q on line %d", f.Evidence, f.Line))
		}
		if len(missing) == 0 {
			check.Status = StatusPass
			check.Detail = fmt.Sprintf("Reads as a complete letter (%d words, greeting present, no unresolved placeholders).", words)
			return check
		}
		check.Status = StatusFail
		check.Blocking = true
		check.Detail = "The letter does not parse as a complete, sendable document."
		check.Evidence = missing
		return check
	}
	// résumé
	var missing []string
	if parse.Name == "" {
		missing = append(missing, "no name line")
	}
	if parse.Email == "" {
		missing = append(missing, "no email address")
	}
	if len(parse.Sections) == 0 {
		missing = append(missing, "no recognized section headings")
	}
	missing = append(missing, parse.Warnings...)
	if jobDescription != "" {
		match := inspection.MatchResume(content, jobDescription)
		check.Evidence = append(check.Evidence, fmt.Sprintf("role-keyword match %d%% (matched %v; missing %v)", match.Score, match.Matched, match.Missing))
	}
	if len(missing) == 0 {
		check.Status = StatusPass
		check.Detail = fmt.Sprintf("Parses cleanly (name, email, %d sections, %d date ranges recognized).", len(parse.Sections), len(parse.Dates))
		return check
	}
	check.Status = StatusFail
	check.Blocking = true
	check.Detail = "A hiring system or a reader may not extract the expected fields."
	check.Evidence = append(missing, check.Evidence...)
	return check
}

// claimVerb and strongFigure narrow the broader claim signal used by
// ReviewClaims. A bare date range or a lone year is not a factual claim, and
// flagging it as unsupported would fail every ordinary résumé.
var claimVerb = regexp.MustCompile(`(?i)\b(led|managed|built|created|increased|reduced|improved|delivered|achieved|generated|grew|saved|owned|launched|drove|designed|developed|shipped|architected|founded|spearheaded|streamlined|negotiated|trained|mentored|partnered|migrated|automated|scaled|cut|reviewed)\b`)
var strongFigure = regexp.MustCompile(`[$€£]\s?\d|\d[\d.,]*\s*(?:%|percent\b|x\b|[kKmM]\b)`)

// A realistic cover letter often joins two supported achievements in one
// sentence ("I cut latency ..., and I mentored ..."). Splitting at a
// coordinating conjunction only when the whole sentence has no single-fact
// match lets each clause cite its own fact without weakening the exact-figure
// match. Every claim-like clause must still match at least one fact.
var claimClauseSplit = regexp.MustCompile(`(?i)\s*;\s*|,\s*(?:and|but)\s+|\s+(?:and|but)\s+`)

func claimClauseFacts(sentence string, facts []Fact) ([]string, bool) {
	parts := claimClauseSplit.Split(sentence, -1)
	if len(parts) < 2 {
		return nil, false
	}
	var ids []string
	seen := map[string]bool{}
	checked := 0
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || (!claimVerb.MatchString(part) && !strongFigure.MatchString(part)) {
			continue
		}
		checked++
		matched := false
		for _, fact := range facts {
			if supportedByFacts(part, fact.Content) {
				matched = true
				if !seen[fact.ID] {
					seen[fact.ID] = true
					ids = append(ids, fact.ID)
				}
			}
		}
		if !matched {
			return nil, false
		}
	}
	if checked == 0 {
		return nil, false
	}
	return ids, true
}

func usedFactsCheck(content string, facts []Fact) (Check, []ClaimSource) {
	check := Check{ID: "used-facts", Label: "Used-fact source verification"}
	byID := make(map[string]Fact, len(facts))
	for _, fact := range facts {
		byID[fact.ID] = fact
	}
	var claims []ClaimReview
	for _, claim := range ReviewClaims(content, facts) {
		if claimVerb.MatchString(claim.Text) || strongFigure.MatchString(claim.Text) {
			if len(claim.FactIDs) == 0 {
				if ids, ok := claimClauseFacts(claim.Text, facts); ok {
					claim.FactIDs = ids
				}
			}
			claims = append(claims, claim)
		}
	}
	var unsupported []string
	var sources []ClaimSource
	for _, claim := range claims {
		entry := ClaimSource{Claim: claim.Text, FactIDs: claim.FactIDs, Supported: len(claim.FactIDs) > 0}
		if len(entry.FactIDs) == 0 {
			entry.FactIDs = []string{}
		}
		seenSource := map[string]bool{}
		for _, factID := range claim.FactIDs {
			source := strings.TrimSpace(byID[factID].Source)
			if source != "" && !seenSource[source] {
				seenSource[source] = true
				entry.Sources = append(entry.Sources, source)
			}
		}
		sources = append(sources, entry)
		if len(claim.FactIDs) == 0 {
			unsupported = append(unsupported, claim.Text)
			check.Evidence = append(check.Evidence, "unsupported claim: "+claim.Text)
			continue
		}
		evidence := fmt.Sprintf("supported: %q ← %s", claim.Text, strings.Join(claim.FactIDs, ", "))
		if len(entry.Sources) > 0 {
			evidence += " (source: " + strings.Join(entry.Sources, "; ") + ")"
		}
		check.Evidence = append(check.Evidence, evidence)
	}
	if len(claims) == 0 {
		check.Status = StatusSkipped
		check.Detail = "No claim-like or quantified sentences were found to verify against linked facts."
		return check, sources
	}
	if len(unsupported) == 0 {
		check.Status = StatusPass
		check.Detail = fmt.Sprintf("Claims matched to linked facts: %d.", len(claims))
		return check, sources
	}
	check.Status = StatusFail
	check.Blocking = true
	check.Detail = "Some claims or figures are not supported by a linked fact. Link the fact that proves it or change the claim."
	return check, sources
}

func mentions(content, name string) bool {
	name = strings.TrimSpace(name)
	if len([]rune(name)) < 3 {
		return false
	}
	re, err := regexp.Compile(`(?i)(?:^|[^\pL\pN])` + regexp.QuoteMeta(name) + `(?:$|[^\pL\pN])`)
	if err != nil {
		return false
	}
	return re.MatchString(content)
}

func oneCompanyCheck(kind, content, company string, otherCompanies []string) Check {
	check := Check{ID: "one-company", Label: "One-company materials"}
	seen := map[string]bool{}
	var foreign []string
	for _, name := range otherCompanies {
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if key == "" || seen[key] || strings.EqualFold(name, company) {
			continue
		}
		seen[key] = true
		if mentions(content, name) {
			foreign = append(foreign, name)
		}
	}
	if len(foreign) > 0 {
		sort.Strings(foreign)
		check.Status = StatusFail
		check.Blocking = true
		check.Detail = "The material names an employer other than its target. This usually means a reused template was not re-tailored."
		for _, name := range foreign {
			check.Evidence = append(check.Evidence, "mentions other company: "+name)
		}
		return check
	}
	if kind == KindCoverLetter && strings.TrimSpace(company) != "" && !mentions(content, company) {
		check.Status = StatusWarn
		check.Detail = fmt.Sprintf("The letter does not name its target company %q; confirm it is tailored to this opening.", company)
		return check
	}
	check.Status = StatusPass
	if strings.TrimSpace(company) == "" {
		check.Detail = "No other saved employer is named. Confirm the material targets one company when it is sent."
	} else {
		check.Detail = fmt.Sprintf("Material names only its target company %q and no other saved employer.", company)
	}
	return check
}

func stalePostingCheck(postedAt, capturedAt, now time.Time) Check {
	check := Check{ID: "stale-posting", Label: "Stale-posting filter"}
	when := postedAt
	source := "posted"
	if when.IsZero() {
		source = "saved"
		when = capturedAt
	}
	if when.IsZero() {
		check.Status = StatusSkipped
		check.Detail = "No posting or capture date is known, so freshness cannot be checked."
		return check
	}
	age := now.Sub(when)
	if age < 0 {
		check.Status = StatusWarn
		check.Detail = fmt.Sprintf("The %s date %s is in the future. Verify the listing date.", source, when.UTC().Format(time.DateOnly))
		return check
	}
	days := int(age.Hours() / 24)
	check.Evidence = []string{fmt.Sprintf("%s %s (%d days ago)", source, when.UTC().Format(time.RFC3339), days)}
	if days > StalePostingDays {
		check.Status = StatusFail
		check.Blocking = true
		check.Detail = fmt.Sprintf("The posting is older than %d days; re-check it is still open before spending time on it.", StalePostingDays)
		return check
	}
	check.Status = StatusPass
	check.Detail = fmt.Sprintf("Posting is within the %d-day freshness window.", StalePostingDays)
	if source == "saved" {
		check.Detail = "Saved recently. The employer’s posting date is unknown."
	}
	return check
}

// AcceptanceRequest is the serialized input for the acceptance endpoint. A
// saved material is named by kind+id; an unsaved one by kind+content. An
// opening may be supplied to resolve the target company, description, and
// capture date. Times are RFC3339 and optional (now defaults to the server
// clock, postedAt to the opening's capture time).
type AcceptanceRequest struct {
	Kind      string   `json:"kind"`
	ID        string   `json:"id,omitempty"`
	Content   string   `json:"content,omitempty"`
	Company   string   `json:"company,omitempty"`
	OpeningID string   `json:"openingId,omitempty"`
	FactIDs   []string `json:"factIds,omitempty"`
	Facts     []Fact   `json:"facts,omitempty"`
	PostedAt  string   `json:"postedAt,omitempty"`
	Now       string   `json:"now,omitempty"`
}

// Acceptance reviews a job material against the acceptance criteria. When ID is
// set the material and its links are loaded from persisted records; otherwise
// the supplied content is reviewed directly.
func (s *Service) Acceptance(ctx context.Context, req AcceptanceRequest) (AcceptanceReport, error) {
	if req.Kind != KindResume && req.Kind != KindCoverLetter {
		return AcceptanceReport{}, fmt.Errorf("%w: kind must be %q or %q", ErrInvalid, KindResume, KindCoverLetter)
	}
	in := AcceptanceInput{Kind: req.Kind, MaterialID: strings.TrimSpace(req.ID), Company: strings.TrimSpace(req.Company)}
	openingID, factIDs := strings.TrimSpace(req.OpeningID), req.FactIDs
	if in.MaterialID != "" {
		content, materialOpening, materialFacts, err := s.material(ctx, req.Kind, in.MaterialID)
		if err != nil {
			return AcceptanceReport{}, err
		}
		in.Content = content
		if materialOpening != "" {
			openingID = materialOpening
		}
		factIDs = append(append([]string(nil), factIDs...), materialFacts...)
	} else {
		if strings.TrimSpace(req.Content) == "" {
			return AcceptanceReport{}, fmt.Errorf("%w: provide content or a saved material id", ErrInvalid)
		}
		in.Content = req.Content
	}
	facts, err := s.resolveFacts(ctx, factIDs, req.Facts)
	if err != nil {
		return AcceptanceReport{}, err
	}
	in.Facts = facts
	if openingID != "" {
		opening, capturedAt, err := s.openingForAcceptance(ctx, openingID)
		if err != nil {
			return AcceptanceReport{}, err
		}
		if in.Company == "" {
			in.Company = opening.Company
		}
		in.JobDescription = opening.Description
		in.CapturedAt = capturedAt
		if opening.PostedOn != "" {
			in.PostedAt, err = time.Parse(time.DateOnly, opening.PostedOn)
			if err != nil {
				return AcceptanceReport{}, fmt.Errorf("%w: invalid saved posting date", ErrInvalid)
			}
		}
	}
	otherCompanies, err := s.otherCompanies(ctx, in.Company)
	if err != nil {
		return AcceptanceReport{}, err
	}
	in.OtherCompanies = otherCompanies
	if strings.TrimSpace(req.PostedAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(req.PostedAt))
		if err != nil {
			return AcceptanceReport{}, fmt.Errorf("%w: postedAt must be RFC3339", ErrInvalid)
		}
		in.PostedAt = parsed
	}
	in.Now = time.Now().UTC()
	if strings.TrimSpace(req.Now) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(req.Now))
		if err != nil {
			return AcceptanceReport{}, fmt.Errorf("%w: now must be RFC3339", ErrInvalid)
		}
		in.Now = parsed
	}
	return Evaluate(ctx, in), nil
}

// PacketRequest names a paired résumé and cover letter that belong to one
// opening. The pair is reviewed together so a packet cannot pass on one
// material while its companion fails or targets a different opening.
type PacketRequest struct {
	OpeningID     string `json:"openingId,omitempty"`
	ResumeID      string `json:"resumeId"`
	CoverLetterID string `json:"coverLetterId"`
	Company       string `json:"company,omitempty"`
	PostedAt      string `json:"postedAt,omitempty"`
	Now           string `json:"now,omitempty"`
}

// PacketReport is the combined acceptance result for one paired packet. Each
// material keeps its own full report, claim sources and detector reading.
type PacketReport struct {
	OpeningID   string           `json:"openingId,omitempty"`
	Company     string           `json:"company,omitempty"`
	GeneratedAt time.Time        `json:"generatedAt"`
	Verdict     string           `json:"verdict"` // pass | review | fail
	Resume      AcceptanceReport `json:"resume"`
	CoverLetter AcceptanceReport `json:"coverLetter"`
	Limitations []string         `json:"limitations,omitempty"`
}

// PacketAcceptance reviews a paired résumé and cover letter against the same
// acceptance criteria. The combined verdict is fail if either material fails,
// review if either needs review, and pass otherwise.
func (s *Service) PacketAcceptance(ctx context.Context, req PacketRequest) (PacketReport, error) {
	resumeID := strings.TrimSpace(req.ResumeID)
	letterID := strings.TrimSpace(req.CoverLetterID)
	if resumeID == "" || letterID == "" {
		return PacketReport{}, fmt.Errorf("%w: provide both resumeId and coverLetterId", ErrInvalid)
	}
	_, resumeOpening, _, err := s.material(ctx, KindResume, resumeID)
	if err != nil {
		return PacketReport{}, err
	}
	_, letterOpening, _, err := s.material(ctx, KindCoverLetter, letterID)
	if err != nil {
		return PacketReport{}, err
	}
	targetOpening := strings.TrimSpace(req.OpeningID)
	if resumeOpening != "" && letterOpening != "" && resumeOpening != letterOpening {
		return PacketReport{}, fmt.Errorf("%w: resume and cover letter target different openings", ErrInvalid)
	}
	if targetOpening == "" {
		if resumeOpening != "" {
			targetOpening = resumeOpening
		} else {
			targetOpening = letterOpening
		}
	}
	if targetOpening != "" {
		if resumeOpening != "" && resumeOpening != targetOpening {
			return PacketReport{}, fmt.Errorf("%w: resume targets a different opening", ErrInvalid)
		}
		if letterOpening != "" && letterOpening != targetOpening {
			return PacketReport{}, fmt.Errorf("%w: cover letter targets a different opening", ErrInvalid)
		}
	}
	now := time.Now().UTC()
	if raw := strings.TrimSpace(req.Now); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return PacketReport{}, fmt.Errorf("%w: now must be RFC3339", ErrInvalid)
		}
		now = parsed
	}
	postedAt := strings.TrimSpace(req.PostedAt)
	if postedAt != "" {
		if _, err := time.Parse(time.RFC3339, postedAt); err != nil {
			return PacketReport{}, fmt.Errorf("%w: postedAt must be RFC3339", ErrInvalid)
		}
	}
	base := AcceptanceRequest{
		OpeningID: targetOpening,
		Company:   strings.TrimSpace(req.Company),
		PostedAt:  postedAt,
		Now:       now.UTC().Format(time.RFC3339),
	}
	resumeReq := base
	resumeReq.Kind, resumeReq.ID = KindResume, resumeID
	letterReq := base
	letterReq.Kind, letterReq.ID = KindCoverLetter, letterID
	resumeReport, err := s.Acceptance(ctx, resumeReq)
	if err != nil {
		return PacketReport{}, err
	}
	letterReport, err := s.Acceptance(ctx, letterReq)
	if err != nil {
		return PacketReport{}, err
	}
	report := PacketReport{
		OpeningID:   targetOpening,
		Company:     resumeReport.Company,
		GeneratedAt: now,
		Resume:      resumeReport,
		CoverLetter: letterReport,
		Limitations: []string{
			"The résumé and cover letter are each reviewed against their own linked facts and the same opening; a claim supported in one material does not support the other.",
			"The combined verdict fails if either material fails, needs review if either needs review, and passes only when both pass.",
		},
	}
	if report.Company == "" {
		report.Company = letterReport.Company
	}
	switch {
	case resumeReport.Verdict == "fail" || letterReport.Verdict == "fail":
		report.Verdict = "fail"
	case resumeReport.Verdict == "review" || letterReport.Verdict == "review":
		report.Verdict = "review"
	default:
		report.Verdict = "pass"
	}
	return report, nil
}

func (s *Service) material(ctx context.Context, kind, id string) (content, openingID string, factIDs []string, err error) {
	table := "job_resumes"
	if kind == KindCoverLetter {
		table = "job_cover_letters"
	}
	var payload []byte
	if err = s.db.QueryRowContext(ctx, "SELECT payload FROM "+table+" WHERE id=?", id).Scan(&payload); err != nil {
		return "", "", nil, err
	}
	if kind == KindResume {
		var r Resume
		if err = json.Unmarshal(payload, &r); err != nil {
			return "", "", nil, err
		}
		return r.Content, r.OpeningID, r.FactIDs, nil
	}
	var l CoverLetter
	if err = json.Unmarshal(payload, &l); err != nil {
		return "", "", nil, err
	}
	return l.Content, l.OpeningID, l.FactIDs, nil
}

func (s *Service) resolveFacts(ctx context.Context, ids []string, inline []Fact) ([]Fact, error) {
	facts := append([]Fact(nil), inline...)
	seen := map[string]bool{}
	for _, f := range facts {
		seen[f.ID] = true
	}
	for _, factID := range ids {
		if factID == "" || seen[factID] {
			continue
		}
		seen[factID] = true
		var payload []byte
		if err := s.db.QueryRowContext(ctx, "SELECT payload FROM job_facts WHERE id=?", factID).Scan(&payload); err != nil {
			return nil, fmt.Errorf("load fact %q: %w", factID, err)
		}
		var f Fact
		if err := json.Unmarshal(payload, &f); err != nil {
			return nil, err
		}
		facts = append(facts, f)
	}
	return facts, nil
}

func (s *Service) openingForAcceptance(ctx context.Context, id string) (Opening, time.Time, error) {
	var payload []byte
	var captured string
	if err := s.db.QueryRowContext(ctx, "SELECT payload, created_at FROM job_openings WHERE id=?", id).Scan(&payload, &captured); err != nil {
		return Opening{}, time.Time{}, err
	}
	var opening Opening
	if err := json.Unmarshal(payload, &opening); err != nil {
		return Opening{}, time.Time{}, err
	}
	when, _ := time.Parse(time.RFC3339Nano, captured)
	if when.IsZero() {
		when, _ = time.Parse(time.RFC3339, captured)
	}
	return opening, when, nil
}

func (s *Service) otherCompanies(ctx context.Context, target string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT payload FROM job_openings")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var companies []string
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var opening Opening
		if err := json.Unmarshal(payload, &opening); err != nil {
			continue
		}
		if name := strings.TrimSpace(opening.Company); name != "" && !strings.EqualFold(name, target) {
			companies = append(companies, name)
		}
	}
	return companies, rows.Err()
}
