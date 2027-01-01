package prose

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Bound advisory work on saved pieces. Novels are skipped entirely and very
// long imports are left unchecked instead of running broad reviews on read.
const maxDeskAuthorCheckRunes = 120000

var technicalBrief = regexp.MustCompile(`(?i)\btechnical\b`)

// currentDeskAuthorChecks derives advisory checks for the exact saved text.
// It is read-only: no model generation, URL access or database writes.
func currentDeskAuthorChecks(p DeskPiece) []AuthorCheck {
	if strings.TrimSpace(p.Text) == "" || utf8.RuneCountInString(p.Text) > maxDeskAuthorCheckRunes {
		return nil
	}
	sit, skip := deskCheckSituation(p)
	if skip {
		return nil
	}
	r := Run{
		Request:   Brief{Message: p.Brief, Context: p.Source},
		Situation: sit,
		Drafts:    []string{p.Text},
	}
	if sit != nil {
		if timing := narrationTiming(r.Request.Message, sit.WordsPerMinute); timing != nil {
			r.Timing = timing
		}
		if sit.TimedScript {
			r.ScriptTiming = scriptTiming(r.Request.Message, sit.WordsPerMinute)
		}
	}
	checks := r.authorChecksFor(p.Text)
	if len(checks) == 0 {
		return nil
	}
	return checks
}

func deskCheckSituation(p DeskPiece) (*Situation, bool) {
	situation := canonicalDeskFormat(p.Situation)
	format := canonicalDeskFormat(p.Format)
	if isNovelDeskForm(situation) || isNovelDeskForm(format) {
		return nil, true
	}
	id := deskSituationID(situation, format, p.Brief)
	sit := &Situation{ID: id, TimedScript: isTimedDeskScript(id)}
	return sit, false
}

func isNovelDeskForm(id string) bool {
	switch id {
	case "novel-chapter", "novel", "book", "manuscript":
		return true
	}
	return false
}

func deskSituationID(situation, format, brief string) string {
	id := situation
	if id == "" {
		id = format
	}
	if id == "" {
		id = "article"
	}
	if isTechnicalArticleSeed(situation, format, id) || technicalBrief.MatchString(brief) && isTechnicalArticleBase(id) {
		return "technical-article"
	}
	return id
}

func isTechnicalArticleSeed(situation, format, id string) bool {
	if id == "technical-article" {
		return true
	}
	return format == "technical-article" && (situation == "" || situation == "article")
}

func isTechnicalArticleBase(id string) bool {
	return id == "article" || id == "general" || id == "blog"
}

func isTimedDeskScript(id string) bool {
	switch id {
	case "launch-video", "ai-ugc", "script", "timed-script", "video-script":
		return true
	}
	return false
}

func canonicalDeskFormat(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.NewReplacer("_", "-", "—", "-", "–", "-").Replace(s)
	s = strings.Join(strings.Fields(s), "-")
	switch s {
	case "blog", "blog-article":
		return "article"
	case "x-post", "x-social-post", "twitter-post":
		return "social-post"
	case "technical":
		return "technical-article"
	}
	return s
}
