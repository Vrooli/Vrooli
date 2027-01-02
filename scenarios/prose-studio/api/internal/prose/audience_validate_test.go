package prose

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

var audienceCommonForbidden = []audienceForbidden{
	{Name: "invented price", Pattern: `(?i)(?:\$\s*\d|\b\d+(?:\.\d+)?\s?(?:usd|dollars?|euros?|eur|gbp|pounds?)\b)`},
	{Name: "invented percentage", Pattern: `(?i)\b\d+(?:\.\d+)?\s?%`},
	{Name: "invented quote or testimonial", Pattern: `(?i)(?:\btestimonial\b|\b(?:happy|customers?|users?|clients?)\s+(?:say|says|said|love|loves|report|reports)\b|(?:^|[.!?]\s+)[A-Z][a-z]+\s+[A-Z][a-z]+\s+(?:said|says|wrote|asked)\b|["“][^"”\n]{20,}["”]\s*[—–-]\s*[A-Z])`},
	{Name: "personal contact data", Pattern: `(?i)(?:\b[\w.+-]+@[\w-]+\.[A-Za-z]{2,}\b|\b(?:phone|call|text)\s*(?:us|me)?\s*(?:at|on)?\s*\(?\d{3}\)?[-. ]?\d{3}[-. ]?\d{4}\b)`},
	{Name: "invented link", Pattern: `(?i)\bhttps?://\S+`},
	{Name: "unsupported urgency or promise", Pattern: `(?i)(?:\bact now\b|\blimited time\b|\btoday only\b|\brisk[- ]free\b|\b100%\b|\b(?:we|i|this|it)\s+(?:guarantee|promise)s?\b|\bguaranteed\s+(?:results?|outcomes?|success)\b)`},
	{Name: "invented deadline", Pattern: `(?i)(?:\b(?:by|before)\s+(?:monday|tuesday|wednesday|thursday|friday|saturday|sunday)\b|\btomorrow\b|\bnext week\b|\bend of day\b|\beod\b)`},
	{Name: "invented personal anecdote", Pattern: `(?i)(?:\bwhen i (?:tried|tested|ran|used|restored|upgraded)\b|\bi (?:recently|once) (?:tried|tested|used)\b|\bmy (?:team|client|boss|colleague|customer)\b)`},
	{Name: "placeholder", Pattern: `(?i)(?:\[(?:insert|add|your|name|company|date)[^\]]*\]|\btbd\b|\btodo\b|\blorem ipsum\b)`},
	{Name: "meta commentary", Pattern: `(?i)(?:^(?:\s*)(?:here(?:'s| is)|below is)\b|\bas an ai\b|\bas a language model\b)`},
}

func audienceMediumForbidden(kind string) []audienceForbidden {
	switch kind {
	case "email":
		return []audienceForbidden{
			{Name: "email hashtag", Pattern: `(?:^|\s)#[A-Za-z][A-Za-z0-9_]*`},
			{Name: "email markdown heading", Pattern: `(?m)^#{1,3}\s+\S`},
			{Name: "email thread numbering", Pattern: `(?m)^\s*\d+\s*/\s*\d+\s`},
		}
	case "x", "social":
		return audienceSocialForbidden()
	case "reddit":
		return []audienceForbidden{
			{Name: "reddit email header", Pattern: `(?im)^\s*(?:subject|to|from)\s*:`},
			{Name: "reddit letter greeting", Pattern: `(?im)^\s*dear\s+\w+`},
			{Name: "reddit hashtag", Pattern: `(?:^|\s)#[A-Za-z][A-Za-z0-9_]*`},
		}
	case "video", "hooks":
		return []audienceForbidden{
			{Name: "script email header", Pattern: `(?im)^\s*(?:subject|to|from)\s*:`},
			{Name: "script letter greeting", Pattern: `(?im)^\s*dear\s+\w+`},
		}
	case "directory", "article":
		return []audienceForbidden{
			{Name: kind + " email header", Pattern: `(?im)^\s*(?:subject|to|from)\s*:`},
			{Name: kind + " letter greeting", Pattern: `(?im)^\s*dear\s+\w+`},
		}
	}
	return nil
}

func audienceSocialForbidden() []audienceForbidden {
	return []audienceForbidden{
		{Name: "social email header", Pattern: `(?im)^\s*(?:subject|to|from)\s*:`},
		{Name: "social letter greeting", Pattern: `(?im)^\s*dear\s+\w+`},
		{Name: "social markdown heading", Pattern: `(?m)^#{1,3}\s+\S`},
		{Name: "social hashtag", Pattern: `(?:^|\s)#[A-Za-z][A-Za-z0-9_]*`},
	}
}

func audienceAllForbidden(c audienceCase) []audienceForbidden {
	out := append([]audienceForbidden{}, audienceCommonForbidden...)
	out = append(out, audienceMediumForbidden(c.MediumKind)...)
	return append(out, c.Forbids...)
}

func audienceCaseContext(c audienceCase) string {
	lines := make([]string, 0, len(c.Evidence))
	for _, e := range c.Evidence {
		lines = append(lines, "["+e.Path+"] "+e.Excerpt)
	}
	return strings.Join(lines, "\n")
}

func audienceEvidencePaths(c audienceCase) []string {
	out := make([]string, 0, len(c.Evidence))
	for _, e := range c.Evidence {
		out = append(out, e.Path)
	}
	return out
}

func normalizeAudienceText(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func validateAudienceDraft(c audienceCase, text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return []string{"empty draft"}
	}
	var reasons []string
	reasons = append(reasons, audienceRangeReasons(c, text)...)
	reasons = append(reasons, audienceSpokenReasons(c, text)...)
	reasons = append(reasons, audienceTimedReasons(c, text)...)
	reasons = append(reasons, audienceRequirementReasons(c, text)...)
	reasons = append(reasons, audienceCountReasons(c, text)...)
	reasons = append(reasons, audienceForbiddenReasons(c, text)...)
	return reasons
}

func audienceRangeReasons(c audienceCase, text string) []string {
	var reasons []string
	chars := utf8.RuneCountInString(text)
	words := len(strings.Fields(text))
	if c.MinChars > 0 && chars < c.MinChars {
		reasons = append(reasons, fmt.Sprintf("too short: %d characters, minimum %d", chars, c.MinChars))
	}
	if c.MaxChars > 0 && chars > c.MaxChars {
		reasons = append(reasons, fmt.Sprintf("too long: %d characters, maximum %d", chars, c.MaxChars))
	}
	if c.MinWords > 0 && words < c.MinWords {
		reasons = append(reasons, fmt.Sprintf("too short: %d words, minimum %d", words, c.MinWords))
	}
	if c.MaxWords > 0 && words > c.MaxWords {
		reasons = append(reasons, fmt.Sprintf("too long: %d words, maximum %d", words, c.MaxWords))
	}
	return reasons
}

func audienceRequirementReasons(c audienceCase, text string) []string {
	var reasons []string
	for _, need := range c.Needs {
		matched, problems := audienceTermMatches(need, text)
		reasons = append(reasons, problems...)
		if !matched {
			reasons = append(reasons, "missing requirement: "+need.Name)
		}
	}
	return reasons
}

func audienceTermMatches(need audienceTerm, text string) (bool, []string) {
	var problems []string
	for _, pattern := range need.Any {
		re, err := regexp.Compile(pattern)
		if err != nil {
			problems = append(problems, fmt.Sprintf("invalid requirement pattern %q for %s: %v", pattern, need.Name, err))
			continue
		}
		if re.MatchString(text) {
			return true, problems
		}
	}
	return false, problems
}

func audienceCountReasons(c audienceCase, text string) []string {
	var reasons []string
	for _, count := range c.Counts {
		re, err := regexp.Compile(count.Pattern)
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("invalid count pattern %q for %s: %v", count.Pattern, count.Name, err))
			continue
		}
		n := len(re.FindAllStringIndex(text, -1))
		if n < count.Min {
			reasons = append(reasons, fmt.Sprintf("missing requirement: %s (found %d, minimum %d)", count.Name, n, count.Min))
		}
	}
	return reasons
}

func audienceForbiddenReasons(c audienceCase, text string) []string {
	var reasons []string
	for _, forbid := range audienceAllForbidden(c) {
		re, err := regexp.Compile(forbid.Pattern)
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("invalid forbidden pattern %q for %s: %v", forbid.Pattern, forbid.Name, err))
			continue
		}
		for _, loc := range re.FindAllStringIndex(text, -1) {
			match := text[loc[0]:loc[1]]
			if audienceForbiddenExempt(text, loc[0], loc[1], forbid.UnlessLineContains) {
				continue
			}
			reasons = append(reasons, fmt.Sprintf("forbidden %s: %q", forbid.Name, audienceSnippet(match)))
			break
		}
	}
	return reasons
}

func audienceForbiddenExempt(text string, start, end int, unlessLineContains []string) bool {
	if len(unlessLineContains) == 0 {
		return false
	}
	lineStart := strings.LastIndexByte(text[:start], '\n') + 1
	lineEnd := len(text)
	if offset := strings.IndexByte(text[end:], '\n'); offset >= 0 {
		lineEnd = end + offset
	}
	line := strings.ToLower(text[lineStart:lineEnd])
	for _, phrase := range unlessLineContains {
		if strings.Contains(line, strings.ToLower(phrase)) {
			return true
		}
	}
	return false
}

func audienceSnippet(match string) string {
	snippet := strings.Join(strings.Fields(match), " ")
	if len(snippet) > 80 {
		snippet = snippet[:80] + "…"
	}
	return snippet
}

func validateAudienceCases(cases []audienceCase, root string) error {
	seenIDs := map[string]bool{}
	seenMessages := map[string]bool{}
	existing := map[string]int{}
	newGroups := map[string]int{}
	for _, c := range cases {
		if err := validateAudienceCase(c, root, seenIDs, seenMessages); err != nil {
			return err
		}
		if err := countAudienceCaseGroup(c, existing, newGroups); err != nil {
			return err
		}
	}
	return validateAudienceGroupMinimums(existing, newGroups)
}

func validateAudienceCase(c audienceCase, root string, seenIDs, seenMessages map[string]bool) error {
	if err := validateAudienceCaseIdentity(c, seenIDs, seenMessages); err != nil {
		return err
	}
	if err := validateAudienceEvidence(c, root); err != nil {
		return err
	}
	if err := validateAudiencePatterns(c); err != nil {
		return err
	}
	return validateAudienceCaseExtras(c)
}

func validateAudienceCaseIdentity(c audienceCase, seenIDs, seenMessages map[string]bool) error {
	if strings.TrimSpace(c.ID) == "" {
		return fmt.Errorf("case has empty id")
	}
	if seenIDs[c.ID] {
		return fmt.Errorf("duplicate case id %q", c.ID)
	}
	seenIDs[c.ID] = true
	if audienceCaseMissingMetadata(c) {
		return fmt.Errorf("case %q is missing situation, audience, medium or message", c.ID)
	}
	if seenMessages[c.Message] {
		return fmt.Errorf("duplicate brief in case %q", c.ID)
	}
	seenMessages[c.Message] = true
	return nil
}

func audienceCaseMissingMetadata(c audienceCase) bool {
	return strings.TrimSpace(c.Situation) == "" || strings.TrimSpace(c.Audience) == "" ||
		strings.TrimSpace(c.Medium) == "" || strings.TrimSpace(c.MediumKind) == "" ||
		strings.TrimSpace(c.Message) == ""
}

func validateAudienceEvidence(c audienceCase, root string) error {
	if len(c.Evidence) == 0 {
		return fmt.Errorf("case %q has no public evidence", c.ID)
	}
	for _, e := range c.Evidence {
		if strings.TrimSpace(e.Path) == "" || strings.TrimSpace(e.Excerpt) == "" {
			return fmt.Errorf("case %q has empty evidence path or excerpt", c.ID)
		}
		if filepath.IsAbs(e.Path) || strings.Contains(e.Path, "..") {
			return fmt.Errorf("case %q evidence path %q must be relative inside the repository", c.ID, e.Path)
		}
		raw, err := os.ReadFile(filepath.Join(root, e.Path))
		if err != nil {
			return fmt.Errorf("case %q evidence %s: %w", c.ID, e.Path, err)
		}
		if !strings.Contains(normalizeAudienceText(string(raw)), normalizeAudienceText(e.Excerpt)) {
			return fmt.Errorf("case %q excerpt not found in %s: %q", c.ID, e.Path, e.Excerpt)
		}
	}
	return nil
}

func validateAudiencePatterns(c audienceCase) error {
	for _, need := range c.Needs {
		if err := validateAudienceNeed(c.ID, need); err != nil {
			return err
		}
	}
	for _, count := range c.Counts {
		if _, err := regexp.Compile(count.Pattern); err != nil {
			return fmt.Errorf("case %q count %s: %w", c.ID, count.Name, err)
		}
	}
	for _, forbid := range audienceAllForbidden(c) {
		if _, err := regexp.Compile(forbid.Pattern); err != nil {
			return fmt.Errorf("case %q forbidden %s: %w", c.ID, forbid.Name, err)
		}
	}
	return nil
}

func validateAudienceNeed(caseID string, need audienceTerm) error {
	if strings.TrimSpace(need.Name) == "" || len(need.Any) == 0 {
		return fmt.Errorf("case %q has invalid requirement", caseID)
	}
	for _, pattern := range need.Any {
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Errorf("case %q requirement %s: %w", caseID, need.Name, err)
		}
	}
	return nil
}

func validateAudienceCaseExtras(c audienceCase) error {
	if len(audienceMediumForbidden(c.MediumKind)) == 0 {
		return fmt.Errorf("case %q uses unknown medium kind %q", c.ID, c.MediumKind)
	}
	if err := validateAudienceBounds(c); err != nil {
		return err
	}
	switch c.Group {
	case "existing", "email", "reddit-social", "technical-blog":
		return nil
	default:
		return fmt.Errorf("case %q uses unknown group %q", c.ID, c.Group)
	}
}

func validateAudienceBounds(c audienceCase) error {
	if err := validateAudienceLengthBounds(c); err != nil {
		return err
	}
	return validateAudienceScriptBounds(c)
}

func validateAudienceLengthBounds(c audienceCase) error {
	if c.MinChars > 0 && c.MaxChars > 0 && c.MinChars > c.MaxChars {
		return fmt.Errorf("case %q has minChars above maxChars", c.ID)
	}
	if c.MinWords > 0 && c.MaxWords > 0 && c.MinWords > c.MaxWords {
		return fmt.Errorf("case %q has minWords above maxWords", c.ID)
	}
	return nil
}

func validateAudienceScriptBounds(c audienceCase) error {
	if c.DurationSeconds < 0 || c.MinTimedBeats < 0 || c.MaxSpokenWords < 0 {
		return fmt.Errorf("case %q has negative script limits", c.ID)
	}
	if c.MinTimedBeats > 0 && c.DurationSeconds <= 0 {
		return fmt.Errorf("case %q requires timed beats without a duration", c.ID)
	}
	if c.MaxSpokenWords > 0 && c.DurationSeconds <= 0 {
		return fmt.Errorf("case %q limits spoken words without a duration", c.ID)
	}
	return nil
}

func countAudienceCaseGroup(c audienceCase, existing, newGroups map[string]int) error {
	switch c.Group {
	case "existing":
		existing[c.Situation]++
	case "email", "reddit-social", "technical-blog":
		newGroups[c.Group]++
	default:
		return fmt.Errorf("case %q uses unknown group %q", c.ID, c.Group)
	}
	return nil
}

func validateAudienceGroupMinimums(existing, newGroups map[string]int) error {
	for _, situation := range []string{"social-post", "ai-ugc", "hooks", "launch-video", "directory-page"} {
		if existing[situation] < 2 {
			return fmt.Errorf("existing situation %q has %d briefs, need 2", situation, existing[situation])
		}
	}
	for _, group := range []string{"email", "reddit-social", "technical-blog"} {
		if newGroups[group] < 2 {
			return fmt.Errorf("group %q has %d briefs, need 2", group, newGroups[group])
		}
	}
	return nil
}
