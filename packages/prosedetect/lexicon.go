package prosedetect

import "regexp"

// The lexicons below are the *tells* the detector counts. They are deliberately
// short, explicit and lowercase: a detector should be able to name the phrase
// that moved its score. They are data, not a model; a fitted calibration learns
// how much each tell is worth.
//
// The slop list overlaps packages/modelvariant/evalrun's deterministic rubric on
// purpose. That rubric is a pass/fail gate for a model's own output; this list is
// one input feature of a calibrated detector. Keeping the detector's copy here
// means the detector is a self-contained module that a fitter or a scorer can
// load without pulling the whole model-forge evaluation stack.

var slopTerms = []string{
	"as an ai",
	"i hope this helps",
	"i hope that helps",
	"it's important to note",
	"it is important to note",
	"in today's fast-paced",
	"in today's world",
	"delve into",
	"navigate the complexities",
	"unlock the power",
	"game-changer",
	"let's dive in",
	"in conclusion",
	"that being said",
	"needless to say",
	"at the end of the day",
	"here's a comprehensive",
	"here is a comprehensive",
	"whether you're a",
	"look no further",
	"in the realm of",
	"a testament to",
	"when it comes to",
	"embark on",
	"in summary",
	"it goes without saying",
	"rest assured",
}

var hedgeTerms = []string{
	"arguably",
	"generally speaking",
	"in many cases",
	"in most cases",
	"more often than not",
	"broadly speaking",
	"it is worth noting",
	"it's worth noting",
	"keep in mind",
	"on the other hand",
	"tends to",
	"can be seen",
	"to some extent",
	"somewhat",
	"relatively",
	"that said",
	"it depends",
}

// functionWords is a closed list of high-frequency function words. It measures
// how much of the text is glue rather than content; AI prose often leans on it.
var functionWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "of": true, "to": true,
	"in": true, "on": true, "for": true, "is": true, "are": true, "was": true, "were": true,
	"be": true, "been": true, "being": true, "that": true, "this": true, "it": true,
	"its": true, "as": true, "with": true, "by": true, "at": true, "from": true,
	"we": true, "our": true, "you": true, "your": true, "they": true, "their": true,
	"he": true, "she": true, "him": true, "her": true, "his": true, "them": true,
	"i": true, "me": true, "my": true, "mine": true, "us": true, "these": true, "those": true,
	"but": true, "not": true, "have": true, "has": true, "had": true, "will": true,
	"would": true, "can": true, "could": true, "should": true, "may": true, "might": true,
	"must": true, "do": true, "does": true, "did": true, "so": true, "if": true, "then": true,
	"than": true, "there": true, "here": true, "what": true, "which": true, "who": true,
	"when": true, "where": true, "how": true, "all": true, "any": true, "both": true,
	"each": true, "more": true, "most": true, "other": true, "some": true, "only": true,
	"own": true, "same": true, "too": true, "very": true, "just": true, "also": true,
	"about": true, "into": true, "over": true, "under": true, "up": true, "down": true,
	"out": true, "off": true, "again": true, "once": true, "between": true, "through": true,
	"during": true, "before": true, "after": true, "above": true, "below": true, "while": true,
}

var (
	slopRE          = phraseRegex(slopTerms)
	hedgeRE         = phraseRegex(hedgeTerms)
	contractionRE   = regexp.MustCompile(`\b[a-z]+'(?:s|t|re|ve|ll|d|m)\b`)
	listMarkerRE    = regexp.MustCompile(`(?m)^\s*(?:[-*•]|\d+[.)])\s+`)
	sentenceSplitRE = regexp.MustCompile(`[.!?。！？]+`)
)

// phraseRegex builds a case-insensitive, word-bounded alternation over the
// given phrases. An empty list yields a regex that never matches.
func phraseRegex(terms []string) *regexp.Regexp {
	if len(terms) == 0 {
		return regexp.MustCompile(`\b\B`)
	}
	pattern := `\b(?:`
	for i, term := range terms {
		if i > 0 {
			pattern += "|"
		}
		pattern += regexp.QuoteMeta(term)
	}
	pattern += `)\b`
	return regexp.MustCompile(pattern)
}
