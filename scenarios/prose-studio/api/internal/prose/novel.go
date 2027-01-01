package prose

import (
	"regexp"
	"strings"
)

const novelEndingMarker = "The final sentence is fixed by the author. Finish with these exact words and stop immediately after them:"

var novelTermsLine = regexp.MustCompile(`(?m)^(?:Use|Include) these exact terms:\s*(.+)$`)

var novelDelimiterLine = regexp.MustCompile(`literal delimiter (\[\[END [0-9]+\]\])`)

type novelContract struct {
	anchors   []string
	ending    string
	delimiter string
}

func novelRequestDelimiter(text string) string {
	if m := novelDelimiterLine.FindStringSubmatch(text); len(m) > 1 {
		return m[1]
	}
	return ""
}

func (r *Run) novelContract() novelContract {
	if !r.fictionChapter() || r.Request.Passage != nil {
		return novelContract{}
	}
	return novelContract{
		anchors:   novelContractAnchors(r.Request.Message, r.Request.Context),
		ending:    novelContractEnding(r.Request.Message, r.Request.Context),
		delimiter: novelContractDelimiter(r.Request.Message, r.Request.Context),
	}
}

func novelContractEnding(message, context string) string {
	if i := strings.LastIndex(message, novelEndingMarker); i >= 0 {
		ending := strings.TrimSpace(message[i+len(novelEndingMarker):])
		if ending != "" && !strings.ContainsAny(ending, "\r\n") {
			return ending
		}
	}
	if i := strings.LastIndex(context, "Exact closing line: "); i >= 0 {
		line := context[i+len("Exact closing line: "):]
		if end := strings.IndexAny(line, "\r\n"); end >= 0 {
			line = line[:end]
		}
		return strings.TrimSpace(line)
	}
	return ""
}

func novelContractDelimiter(message, context string) string {
	if delimiter := novelRequestDelimiter(message); delimiter != "" {
		return delimiter
	}
	return novelRequestDelimiter(context)
}

func novelContractAnchors(message, context string) []string {
	if anchors := novelTermsIn(message); len(anchors) > 0 {
		return anchors
	}
	return novelTermsIn(context)
}

func novelTermsIn(source string) []string {
	m := novelTermsLine.FindStringSubmatch(source)
	if len(m) <= 1 {
		return nil
	}
	var anchors []string
	for _, term := range strings.Split(m[1], ",") {
		if term = strings.TrimSpace(term); term != "" {
			anchors = append(anchors, term)
		}
	}
	return anchors
}

func (c novelContract) ok(text string) bool {
	trimmed := strings.TrimSpace(text)
	body := trimmed
	if c.delimiter != "" {
		normalized := strings.ReplaceAll(trimmed, "\r\n", "\n")
		if strings.Count(normalized, c.delimiter) != 1 || !strings.HasSuffix(normalized, "\n"+c.delimiter) {
			return false
		}
		body = strings.TrimSpace(strings.TrimSuffix(normalized, "\n"+c.delimiter))
		if strings.Contains(body, "[[END ") {
			return false
		}
	}
	for _, anchor := range c.anchors {
		if !strings.Contains(body, anchor) {
			return false
		}
	}
	if c.ending != "" {
		if !strings.HasSuffix(body, c.ending) || strings.Count(body, c.ending) != 1 {
			return false
		}
	}
	return true
}

func (r *Run) novelContractOK(text string) bool {
	return r.novelContract().ok(text)
}

// novelCompleteDraft reports whether a fiction chapter already satisfies its
// literal contract and requested length. A destructive post-processing rewrite
// must not replace such a chapter with a shorter incomplete revision.
func (r *Run) novelCompleteDraft(text string) bool {
	if !r.fictionChapter() || r.Request.Passage != nil {
		return true
	}
	if !r.novelContractOK(text) {
		return false
	}
	if w, ok := r.lengthTarget(); ok && w.distance(r.draftWordCount(text)) > 0 {
		return false
	}
	return true
}

func (r *Run) novelChapterInstructions() string {
	c := r.novelContract()
	var b strings.Builder
	b.WriteString("\nBuild the chapter to its requested length through distinct scene beats with concrete action, sensory detail and dialogue; never stop early, pad with summary, repeat a beat or add a false ending. Reach the planned outcome and stop. ")
	if len(c.anchors) > 0 {
		b.WriteString("Use every required term verbatim with the exact spelling and capitalization: " + strings.Join(c.anchors, ", ") + ". ")
	}
	if c.ending != "" {
		b.WriteString("Make the fixed closing line the natural last sentence of the closing action. The fixed closing line is exactly: " + c.ending + " Copy it exactly as its own sentence and stop immediately after it; never paraphrase, merge, lowercase, repeat or continue after it.")
	}
	if c.delimiter != "" {
		b.WriteString(" Put the literal transport delimiter " + c.delimiter + " alone on the final line after the complete prose; include the brackets and do not mention or repeat it in the prose.")
	}
	openings := novelOpeningMemoryFromPrompt(r.Request.Message)
	if len(openings) == 0 {
		openings = novelOpeningMemoryFromPrompt(r.Request.Context)
	}
	if guidance := novelOpeningGuidance(openings); guidance != "" {
		b.WriteString(" " + strings.ReplaceAll(strings.TrimSpace(guidance), "\n", " "))
	}
	return b.String()
}
