package releasedesk

import (
	"regexp"
	"sort"
	"strings"
)

// The privacy check runs on the exact text that would leave the machine. It is
// deterministic and offline: no AI decides what is safe to publish. A finding
// is resolved when its text is removed, reworded (it no longer matches) or
// explicitly kept by the operator. Copy-out stays locked while any is open.

// PrivateTerm is an operator-supplied term that must not be published as-is,
// such as a partner's name or an unpublished plan title.
type PrivateTerm struct {
	Category string `json:"category"` // partner, private_plan, money, internal_id
	Text     string `json:"text"`
	Reason   string `json:"reason,omitempty"`
}

type privacyRule struct {
	category string
	pattern  *regexp.Regexp
	message  string
	action   string
}

var privacyRules = []privacyRule{
	{"redaction", regexp.MustCompile(`(?i)\[redacted\]`), "The evidence contained a redaction. Reword this passage using information suitable for release.", "reword"},
	{"internal_id", regexp.MustCompile(`\b[a-z][a-z0-9]*(?:-[a-z0-9]+)+-20\d{6}\b`), "Dated internal identifier (restart packet, plan or run slug). Readers can't use it.", "remove"},
	{"internal_id", regexp.MustCompile(`\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`), "UUID of an internal record.", "remove"},
	{"internal_id", regexp.MustCompile(`\b(?:run|exec|execution|job|session|attempt|message|collection|release|snap|desk)[-_][0-9a-f]{8,}\b`), "Internal run or job identifier.", "remove"},
	{"internal_id", regexp.MustCompile(`\bsha256:[0-9a-f]{12,}\b`), "Internal content digest.", "remove"},
	{"local_path", regexp.MustCompile(`(?:~|\$HOME)/\.vrooli\b[^\s)]*|/home/[a-z_][a-z0-9_-]*/[^\s)]*|/Users/[A-Za-z0-9._-]+/[^\s)]*|[A-Z]:\\Users\\[^\s)]+`), "Local machine path.", "remove"},
	{"local_path", regexp.MustCompile(`\.vrooli/(?:work|plans|research|plan-artifacts|portfolio)/[^\s)]*`), "Path into private working records.", "remove"},
	{"contact", regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`), "Email address.", "remove"},
	{"money", regexp.MustCompile(`(?:[$€£]\s?\d[\d,]*(?:\.\d+)?(?:\s?[kKmM]\b)?(?:\s*(?:/|per)\s*(?:month|mo|year|yr|week|day))?)|\b\d[\d,.]*\s?(?:USD|EUR|GBP|dollars|euros)\b`), "Money amount. Check it is meant to be public.", "remove"},
	{"money", regexp.MustCompile(`(?i)\b(?:MRR|ARR|revenue|monthly recurring|run rate|burn rate|invoice[ds]?|salary|payout|spend cap of)\b`), "Business or money detail.", "reword"},
	{"private_plan", regexp.MustCompile(`(?i)\b(?:private|internal|unpublished|confidential)\s+(?:plan|roadmap|milestone|deadline|programme|program)s?\b`), "Refers to a private plan.", "reword"},
	{"private_plan", regexp.MustCompile(`(?i)\b(?:restart packet|launch packet|operator decision|steward|portfolio ledger|weekly promise)s?\b`), "Internal planning vocabulary.", "reword"},
	{"partner", regexp.MustCompile(`(?i)\b(?:my|our|his|her|their)\s+(?:partner|wife|husband|girlfriend|boyfriend|spouse|fianc[eé]e?)\b`), "Personal partner detail.", "remove"},
}

// Finding is one privacy flag on the draft text.
type Finding struct {
	ID       string
	Category string
	Excerpt  string
	Section  string
	Heading  string
	Message  string
	Action   string
	// Unsourced marks generated text that cites no evidence.
	Unsourced bool
}

// ScanPrivacy flags private details in the draft. Terms add operator-specific
// checks such as partner names and unpublished plan titles.
func ScanPrivacy(d *Draft, terms []PrivateTerm) []Finding {
	var findings []Finding
	seen := map[string]bool{}
	add := func(f Finding) {
		f.ID = "pf-" + shortDigest(f.Category+"\x00"+f.Section+"\x00"+strings.ToLower(f.Excerpt))
		if !seen[f.ID] {
			seen[f.ID] = true
			findings = append(findings, f)
		}
	}
	patterns := compilePrivateTerms(terms)
	scan := func(section, heading, text string) { scanPrivateText(section, heading, text, patterns, add) }
	scan("title", "Title", d.Title)
	for _, s := range d.Sections {
		scan(s.ID, s.Heading, s.Heading+"\n"+s.Markdown)
		if s.Kind == "theme" && !s.Edited {
			for _, b := range s.Blocks {
				if len(b.Sources) == 0 {
					add(Finding{Category: "unsourced", Excerpt: boundText(b.Text, 120), Section: s.ID, Heading: s.Heading, Message: "Generated sentence with no source. Keep it only if you can vouch for it.", Action: "remove", Unsourced: true})
				}
			}
		}
	}
	sort.SliceStable(findings, func(i, j int) bool { return categoryRank(findings[i].Category) < categoryRank(findings[j].Category) })
	return findings
}

func categoryRank(c string) int {
	switch c {
	case "internal_id":
		return 0
	case "money":
		return 1
	case "private_plan":
		return 2
	case "partner":
		return 3
	case "contact":
		return 4
	case "local_path":
		return 5
	default:
		return 6
	}
}

// removeExcerpt deletes excerpt from a section, tidying the surrounding
// punctuation, and reports whether anything changed.
func removeExcerpt(s *Section, excerpt string, unsourced bool) bool {
	changed := false
	if unsourced {
		return removeUnsourcedBlock(s, excerpt)
	}
	tidy := func(text string) string {
		out := strings.ReplaceAll(text, excerpt, "")
		out = regexp.MustCompile(`[ \t]{2,}`).ReplaceAllString(out, " ")
		out = regexp.MustCompile(`\s+([.,;:])`).ReplaceAllString(out, "$1")
		out = regexp.MustCompile(`\(\s*\)|“\s*”|"\s*"|`+"``").ReplaceAllString(out, "")
		return strings.TrimSpace(out)
	}
	for i := range s.Blocks {
		if strings.Contains(s.Blocks[i].Text, excerpt) {
			s.Blocks[i].Text = tidy(s.Blocks[i].Text)
			changed = true
		}
	}
	if len(s.Blocks) > 0 && changed {
		s.Markdown = RenderBlocks(s.Blocks)
	} else if strings.Contains(s.Markdown, excerpt) {
		s.Markdown = tidy(s.Markdown)
		changed = true
	}
	if strings.Contains(s.Heading, excerpt) {
		s.Heading = tidy(s.Heading)
		changed = true
	}
	return changed
}

func removeUnsourcedBlock(s *Section, excerpt string) bool {
	changed := false
	var kept []Block
	for _, b := range s.Blocks {
		if len(b.Sources) == 0 && boundText(b.Text, 120) == excerpt {
			changed = true
			continue
		}
		kept = append(kept, b)
	}
	s.Blocks = kept
	if changed {
		s.Markdown = RenderBlocks(s.Blocks)
	}

	return changed
}

func compilePrivateTerms(terms []PrivateTerm) []termPattern {
	var patterns []termPattern
	for _, term := range terms {
		if t := strings.TrimSpace(term.Text); len(t) >= 3 {
			patterns = append(patterns, termPattern{term, regexp.MustCompile("(?i)" + regexp.QuoteMeta(t))})
		}
	}

	return patterns
}

type termPattern struct {
	PrivateTerm
	pattern *regexp.Regexp
}

func scanPrivateText(section, heading, text string, patterns []termPattern, add func(Finding)) {
	for _, rule := range privacyRules {
		for _, match := range rule.pattern.FindAllString(text, -1) {
			add(Finding{Category: rule.category, Excerpt: strings.TrimSpace(match), Section: section, Heading: heading, Message: rule.message, Action: rule.action})
		}
	}
	for _, term := range patterns {
		if excerpt := term.pattern.FindString(text); excerpt != "" {
			message := term.Reason
			if message == "" {
				message = "Matches a private term you listed."
			}
			add(Finding{Category: term.Category, Excerpt: excerpt, Section: section, Heading: heading, Message: message, Action: "reword"})
		}
	}
}
