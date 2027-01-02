package inspection

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

//go:embed resume.json
var vocabulary []byte

type resumeVocabulary struct {
	Sections map[string][]string
	Skills   []string
	Aliases  map[string]string
	Ignore   []string
}

var lexicon = func() resumeVocabulary {
	var v resumeVocabulary
	if err := json.Unmarshal(vocabulary, &v); err != nil {
		panic(err)
	}
	return v
}()

type ResumeParse struct {
	Name        string   `json:"name,omitempty"`
	Email       string   `json:"email,omitempty"`
	Phone       string   `json:"phone,omitempty"`
	Sections    []string `json:"sections"`
	Skills      []string `json:"skills"`
	Dates       []string `json:"dates"`
	Warnings    []string `json:"warnings"`
	Limitations []string `json:"limitations"`
}

var emailRE = regexp.MustCompile(`(?i)\b[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}\b`)
var phoneRE = regexp.MustCompile(`(?:\+?\(?)\d[\d(). -]{7,}\d`)
var datesRE = regexp.MustCompile(`(?i)\b(?:(?:(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?\s+|\d{1,2}/))?(?:19|20)\d\d\s*(?:–|—|-|to)\s*(?:(?:(?:(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?\s+|\d{1,2}/))?(?:19|20)\d\d|present|current|now)\b`)
var skillToken = regexp.MustCompile(`(?i)\.net\b|[\p{L}\p{N}]+(?:\.[\p{L}\p{N}]+)*(?:\+\+|#)?`)

func tokens(line string) []string {
	words := skillToken.FindAllString(strings.ToLower(line), -1)
	for i, w := range words {
		if canonical := lexicon.Aliases[w]; canonical != "" {
			words[i] = canonical
		}
	}
	return words
}

func heading(line string) string {
	key := strings.ToLower(strings.Trim(line, " #*:\t\r"))
	for name, aliases := range lexicon.Sections {
		if key == name {
			return name
		}
		for _, alias := range aliases {
			if key == alias {
				return name
			}
		}
	}
	return ""
}

func ParseResume(text string) ResumeParse {
	out := ResumeParse{Sections: []string{}, Warnings: []string{}, Dates: []string{}, Limitations: []string{"These fields are inferred from text. A hiring system may group names, dates or skills differently."}}
	out.Email = emailRE.FindString(text)
	sections := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.Trim(strings.TrimSpace(line), "#* ")
		if line == "" {
			continue
		}
		if name := heading(line); name != "" {
			if !sections[name] {
				out.Sections = append(out.Sections, name)
				sections[name] = true
			}
			continue
		}
		if out.Name == "" && len(out.Sections) == 0 {
			out.Name = resumeName(line)
		}
		out.Dates = append(out.Dates, datesRE.FindAllString(line, -1)...)
		if out.Phone == "" {
			out.Phone = resumePhone(line)
		}
	}
	out.Skills = resumeSkills(text)
	out.checkFields(text, sections["experience"])
	return out
}

func resumeName(line string) string {
	candidate := strings.Trim(strings.SplitN(line, "|", 2)[0], " *")
	if candidate != "" && !strings.ContainsAny(candidate, "@:/0123456789") && len(strings.Fields(candidate)) <= 6 && strings.ContainsFunc(candidate, unicode.IsLetter) {
		return candidate
	}
	return ""
}

func resumePhone(line string) string {
	for _, phone := range phoneRE.FindAllString(datesRE.ReplaceAllString(line, ""), -1) {
		n := len(strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) {
				return r
			}
			return -1
		}, phone))
		if n >= 9 && n <= 15 {
			return phone
		}
	}
	return ""
}

func resumeSkills(text string) []string {
	skills := []string{}
	terms := map[string]bool{}
	for _, w := range tokens(text) {
		terms[w] = true
	}
	for _, w := range lexicon.Skills {
		if terms[w] {
			skills = append(skills, w)
		}
	}
	sort.Strings(skills)

	return skills
}

func (out *ResumeParse) checkFields(text string, hasExperience bool) {
	if out.Name == "" {
		out.Warnings = append(out.Warnings, "No name found before the first section. Check the first line.")
	}
	if out.Email == "" {
		out.Warnings = append(out.Warnings, "No email address was extracted. Check contact details in the document body.")
	}
	if len(out.Sections) == 0 {
		out.Warnings = append(out.Warnings, "No section headings were recognized. Try a standalone heading such as Experience or Education.")
	}
	if hasExperience && len(out.Dates) == 0 {
		out.Warnings = append(out.Warnings, "No employment date ranges were recognized. Check whether start and end dates remain together.")
	}
	if strings.ContainsRune(text, '�') {
		out.Warnings = append(out.Warnings, "Some characters were unreadable. Check the file's fonts and encoding.")
	}
}

type Match struct {
	Score       int             `json:"score"`
	Matched     []string        `json:"matched"`
	Missing     []string        `json:"missing"`
	Evidence    []MatchEvidence `json:"evidence"`
	Limitations []string        `json:"limitations"`
}
type MatchEvidence struct {
	Line  int      `json:"line"`
	Text  string   `json:"text"`
	Terms []string `json:"terms"`
}

func MatchResume(resume, job string) Match {
	// Only compare terms from the maintained vocabulary. Arbitrary job prose is
	// not a reliable source of requirements and produces misleading scores.
	skills := make(map[string]bool, len(lexicon.Skills))
	for _, skill := range lexicon.Skills {
		skills[skill] = true
	}
	targets := map[string]bool{}
	for _, w := range matchTokens(job, skills) {
		targets[w] = false
	}
	m := Match{Matched: []string{}, Missing: []string{}, Evidence: []MatchEvidence{}, Limitations: []string{"The score is the share of recognized skills in the job text also mentioned in the resume; it is not an ATS score or prediction of hiring outcomes.", "Only skills in the built-in vocabulary and their aliases are compared; other requirements may be missed. Lowercase 'go' is ignored because it may be a verb.", "Mentions can be ambiguous or negated and do not establish experience or proficiency. Check the evidence lines."}}
	for i, line := range strings.Split(resume, "\n") {
		var matched []string
		for _, w := range matchTokens(line, skills) {
			if found, wanted := targets[w]; wanted && !found {
				targets[w] = true
				matched = append(matched, w)
				m.Matched = append(m.Matched, w)
			}
		}
		if len(matched) > 0 {
			m.Evidence = append(m.Evidence, MatchEvidence{i + 1, strings.TrimSpace(line), matched})
		}
	}
	m.scoreTargets(targets)
	return m
}

func matchTokens(text string, skills map[string]bool) []string {
	var result []string
	for _, raw := range skillToken.FindAllString(text, -1) {
		word := strings.ToLower(raw)
		// Lowercase "go" is commonly a verb, not the programming language.
		if word == "go" && raw == "go" {
			continue
		}
		if canonical := lexicon.Aliases[word]; canonical != "" {
			word = canonical
		}
		if skills[word] {
			result = append(result, word)
		}
	}
	return result
}

func (m *Match) scoreTargets(targets map[string]bool) {
	for w, found := range targets {
		if !found {
			m.Missing = append(m.Missing, w)
		}
	}
	sort.Strings(m.Matched)
	sort.Strings(m.Missing)
	if len(targets) > 0 {
		m.Score = len(m.Matched) * 100 / len(targets)
	} else {
		m.Limitations = append(m.Limitations, "No recognized skills were found in the job description; the zero score does not indicate a lack of fit.")
	}
}
